package trailers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeFetch writes size bytes for a key (after wait), counting the fetches.
type fakeFetch struct {
	calls atomic.Int32
	size  int
	wait  time.Duration
	err   error
	seen  sync.Map
}

func (f *fakeFetch) Fetch(_ context.Context, key, dst string) error {
	f.calls.Add(1)
	f.seen.Store(key, dst)
	time.Sleep(f.wait)
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(dst, []byte(strings.Repeat("x", f.size)), 0o644)
}

func TestValidKey(t *testing.T) {
	for _, k := range []string{"dQw4w9WgXcQ", "a-b_C123456"} {
		if !ValidKey(k) {
			t.Errorf("%q should be valid", k)
		}
	}
	for _, k := range []string{"", "short", "../../etc/pa", "dQw4w9WgXcQ1", "dQw4w9WgXc/", "dQw4 9WgXcQ"} {
		if ValidKey(k) {
			t.Errorf("%q should be refused", k)
		}
	}
}

func TestGetFetchesOnceAndKeepsIt(t *testing.T) {
	f := &fakeFetch{size: 10, wait: 50 * time.Millisecond}
	c := &Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: f}
	var wg sync.WaitGroup
	paths := make([]string, 3)
	for i := range paths {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := c.Get(context.Background(), "dQw4w9WgXcQ")
			if err != nil {
				t.Error(err)
			}
			paths[i] = p
		}(i)
	}
	wg.Wait()
	if f.calls.Load() != 1 {
		t.Errorf("fetches = %d, want 1 for three asks at once", f.calls.Load())
	}
	if paths[0] != filepath.Join(c.Dir, "dQw4w9WgXcQ.mp4") || paths[1] != paths[0] {
		t.Errorf("paths = %v", paths)
	}
	if _, err := c.Get(context.Background(), "dQw4w9WgXcQ"); err != nil || f.calls.Load() != 1 {
		t.Errorf("kept: fetches = %d %v", f.calls.Load(), err)
	}
	dst, _ := f.seen.Load("dQw4w9WgXcQ")
	if !strings.HasPrefix(filepath.Base(dst.(string)), "dQw4w9WgXcQ.part") {
		t.Errorf("fetched into %v: a part file, renamed when whole", dst)
	}
}

func TestGetRefusesBadKeysAndReportsFailures(t *testing.T) {
	f := &fakeFetch{err: errors.New("yt-dlp: unavailable")}
	c := &Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: f}
	if _, err := c.Get(context.Background(), "../x"); !errors.Is(err, ErrBadKey) {
		t.Errorf("bad key = %v", err)
	}
	if _, err := c.Get(context.Background(), "dQw4w9WgXcQ"); err == nil {
		t.Error("a failed fetch must say so")
	}
	if left, _ := os.ReadDir(c.Dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestOldestTrailersGoPastTheCap(t *testing.T) {
	f := &fakeFetch{size: 400}
	c := &Cache{Dir: t.TempDir(), MaxBytes: 1000, Fetcher: f}
	keys := []string{"aaaaaaaaaaa", "bbbbbbbbbbb", "ccccccccccc"}
	for i, k := range keys {
		if _, err := c.Get(context.Background(), k); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(time.Duration(i-10) * time.Hour)
		os.Chtimes(filepath.Join(c.Dir, k+".mp4"), old, old)
	}
	c.Get(context.Background(), "aaaaaaaaaaa") // watched again: the newest now
	if _, err := c.Get(context.Background(), "ddddddddddd"); err != nil {
		t.Fatal(err)
	}
	var left []string
	entries, _ := os.ReadDir(c.Dir)
	for _, e := range entries {
		left = append(left, strings.TrimSuffix(e.Name(), ".mp4"))
	}
	if strings.Join(left, ",") != "aaaaaaaaaaa,ddddddddddd" {
		t.Errorf("kept %v, want the two most recently used (1000 bytes)", left)
	}
}

func TestAFailedTrailerIsNotFetchedAgainForAWhile(t *testing.T) {
	f := &fakeFetch{err: errors.New("not made available in your country")}
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	c := &Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: f, Now: func() time.Time { return now }}
	for i := 0; i < 3; i++ {
		if _, err := c.Get(context.Background(), "fxGJyYb9_po"); err == nil || !strings.Contains(err.Error(), "country") {
			t.Fatalf("try %d = %v", i, err)
		}
	}
	if f.calls.Load() != 1 {
		t.Errorf("fetches = %d, want 1 (the failure remembered)", f.calls.Load())
	}
	now = now.Add(FailFor + time.Minute)
	f.err = nil
	f.size = 5
	if _, err := c.Get(context.Background(), "fxGJyYb9_po"); err != nil || f.calls.Load() != 2 {
		t.Errorf("after %v: %v, fetches %d (tried again)", FailFor, err, f.calls.Load())
	}
}

func TestHasTellsAKeptTrailer(t *testing.T) {
	dir := t.TempDir()
	c := &Cache{Dir: dir, MaxBytes: 1 << 20}
	if c.Has("dQw4w9WgXcQ") {
		t.Error("nothing kept yet")
	}
	if err := os.WriteFile(filepath.Join(dir, "dQw4w9WgXcQ.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !c.Has("dQw4w9WgXcQ") || c.Has("../etc/pass") {
		t.Error("kept / bad key")
	}
}

// fakeYTDLP writes a yt-dlp stand-in that records its arguments (one per line) in args
// and prints out (or fails with status 1 when fail).
func fakeYTDLP(t *testing.T, out string, fail bool) (bin, args string) {
	t.Helper()
	dir := t.TempDir()
	args = filepath.Join(dir, "args")
	outFile := filepath.Join(dir, "out")
	if err := os.WriteFile(outFile, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	code := "0"
	if fail {
		code = "1"
	}
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + args + "\n" +
		"cat " + outFile + "\n" +
		// a fetch (-o dst) writes its file
		"o=''; for a in \"$@\"; do [ \"$o\" = next ] && : > \"$a\"; [ \"$a\" = -o ] && o=next || o=''; done\n" +
		"exit " + code + "\n"
	bin = filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, args
}

func readArgs(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
}

func hasArgs(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		match := true
		for j, w := range want {
			if args[i+j] != w {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func TestYTDLPFetchGoesThroughTheProxy(t *testing.T) {
	bin, argsFile := fakeYTDLP(t, "", false)
	dst := filepath.Join(t.TempDir(), "k.mp4")
	if err := (YTDLP{Path: bin, Proxy: "socks5h://warp:1080"}).Fetch(context.Background(), "dQw4w9WgXcQ", dst); err != nil {
		t.Fatal(err)
	}
	args := readArgs(t, argsFile)
	if !hasArgs(args, "--proxy", "socks5h://warp:1080") || args[len(args)-1] != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("args %q: want --proxy and the video last", args)
	}
	if err := (YTDLP{Path: bin}).Fetch(context.Background(), "dQw4w9WgXcQ", dst); err != nil {
		t.Fatal(err)
	}
	if hasArgs(readArgs(t, argsFile), "--proxy") {
		t.Error("no proxy set: none passed")
	}
}

func TestYTDLPSearchListsTheChannelsVideos(t *testing.T) {
	out := "JxTJYPApzYc\t145\tJogos Vorazes - Amanhecer na Colheita | Trailer Oficial Dublado\n" +
		"lgz4RMmbsnc\tNA\tJogos Vorazes: Amanhecer na Colheita | Teaser\n" +
		"broken line\n"
	bin, argsFile := fakeYTDLP(t, out, false)
	videos, err := (YTDLP{Path: bin, Proxy: "socks5h://warp:1080"}).Search(context.Background(), "@ingresso-com", "Jogos Vorazes: Amanhecer na Colheita")
	if err != nil {
		t.Fatal(err)
	}
	want := []Video{
		{ID: "JxTJYPApzYc", Title: "Jogos Vorazes - Amanhecer na Colheita | Trailer Oficial Dublado", Duration: 145},
		{ID: "lgz4RMmbsnc", Title: "Jogos Vorazes: Amanhecer na Colheita | Teaser"},
	}
	if len(videos) != 2 || videos[0] != want[0] || videos[1] != want[1] {
		t.Errorf("videos %+v, want %+v", videos, want)
	}
	args := readArgs(t, argsFile)
	url := "https://www.youtube.com/@ingresso-com/search?query=Jogos+Vorazes%3A+Amanhecer+na+Colheita"
	if args[len(args)-1] != url || !hasArgs(args, "--proxy", "socks5h://warp:1080") || !hasArgs(args, "--flat-playlist") ||
		!hasArgs(args, "--extractor-args", "youtube:lang=pt") {
		t.Errorf("args %q", args)
	}
}

func TestYTDLPSearchFailureIsAnError(t *testing.T) {
	bin, _ := fakeYTDLP(t, "ERROR: Sign in to confirm you're not a bot", true)
	if _, err := (YTDLP{Path: bin}).Search(context.Background(), "@ingresso-com", "x"); err == nil || !strings.Contains(err.Error(), "not a bot") {
		t.Errorf("err = %v, want yt-dlp's message", err)
	}
	if _, err := (YTDLP{Path: bin}).Search(context.Background(), "not a handle", "x"); err == nil {
		t.Error("a channel that is not a handle must be refused")
	}
}

// flakyYTDLP writes a yt-dlp stand-in that fails with msg on stderr (status 1) its first
// failures runs, then writes its -o file; runs counts the runs.
func flakyYTDLP(t *testing.T, failures int, msg string) (bin string, runs func() int) {
	t.Helper()
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	msgFile := filepath.Join(dir, "msg")
	if err := os.WriteFile(msgFile, []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho x >> " + count + "\n" +
		"n=$(wc -l < " + count + ")\n" +
		"if [ \"$n\" -le " + itoa(failures) + " ]; then cat " + msgFile + " >&2; exit 1; fi\n" +
		"o=''; for a in \"$@\"; do [ \"$o\" = next ] && : > \"$a\"; [ \"$a\" = -o ] && o=next || o=''; done\n"
	bin = filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, func() int {
		raw, _ := os.ReadFile(count)
		return strings.Count(string(raw), "\n")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

const refused403 = "ERROR: unable to download video data: HTTP Error 403: Forbidden"

func quickRetries(t *testing.T) {
	old := fetchPause
	fetchPause = 10 * time.Millisecond
	t.Cleanup(func() { fetchPause = old })
}

// 2026-12-22: Hope's trailer failed once with a 403 and was fetched fine a minute later.
func TestYTDLPFetchTriesAgainWhenYouTubeRefusesTheDataForAMoment(t *testing.T) {
	quickRetries(t)
	bin, runs := flakyYTDLP(t, 2, refused403)
	dst := filepath.Join(t.TempDir(), "k.mp4")
	if err := (YTDLP{Path: bin}).Fetch(context.Background(), "iPSykWg2sR4", dst); err != nil {
		t.Fatalf("fetch = %v, want the third run to get it", err)
	}
	if runs() != 3 {
		t.Errorf("runs = %d, want 3", runs())
	}
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("no file: %v", err)
	}
}

func TestYTDLPFetchGivesUpAfterThreeTries(t *testing.T) {
	quickRetries(t)
	bin, runs := flakyYTDLP(t, 10, refused403)
	err := (YTDLP{Path: bin}).Fetch(context.Background(), "iPSykWg2sR4", filepath.Join(t.TempDir(), "k.mp4"))
	if err == nil || !strings.Contains(err.Error(), "403") || runs() != 3 {
		t.Errorf("err = %v, runs %d; want the 403 after 3 runs", err, runs())
	}
}

func TestYTDLPFetchDoesNotRetryAVideoThatIsGone(t *testing.T) {
	quickRetries(t)
	for _, msg := range []string{"ERROR: [youtube] iPSykWg2sR4: Video unavailable. This video has been removed by the uploader",
		"ERROR: [youtube] iPSykWg2sR4: The uploader has not made this video available in your country",
		"ERROR: [youtube] iPSykWg2sR4: Private video. Sign in if you've been granted access to this video"} {
		bin, runs := flakyYTDLP(t, 10, msg)
		if err := (YTDLP{Path: bin}).Fetch(context.Background(), "iPSykWg2sR4", filepath.Join(t.TempDir(), "k.mp4")); err == nil || runs() != 1 {
			t.Errorf("%q: err = %v, runs %d; want one run", msg, err, runs())
		}
	}
}

func TestYTDLPFetchStopsWaitingToRetryWhenTheFetchIsCancelled(t *testing.T) {
	old := fetchPause
	fetchPause = time.Hour
	t.Cleanup(func() { fetchPause = old })
	bin, runs := flakyYTDLP(t, 10, refused403)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := (YTDLP{Path: bin}).Fetch(ctx, "iPSykWg2sR4", filepath.Join(t.TempDir(), "k.mp4"))
	if err == nil || time.Since(start) > 5*time.Second || runs() != 1 {
		t.Errorf("err = %v after %v, runs %d", err, time.Since(start), runs())
	}
}

func TestTransientFailures(t *testing.T) {
	for msg, want := range map[string]bool{
		"yt-dlp k: exit status 1: " + refused403: true,
		"yt-dlp k: exit status 1: ERROR: unable to download video data: HTTP Error 503: Service Unavailable": true,
		"yt-dlp k: exit status 1: ERROR: [download] Got error: The read operation timed out":                 true,
		"yt-dlp k: exit status 1: ERROR: [download] Got error: [Errno 104] Connection reset by peer":         true,
		"yt-dlp k: exit status 1: ERROR: [youtube] k: Video unavailable":                                     false,
		"yt-dlp k: exit status 1: ERROR: [youtube] k: Sign in to confirm you're not a bot":                   false,
		"yt-dlp k: exit status 1: ERROR: unable to download video data: HTTP Error 429: Too Many Requests":   false,
		"yt-dlp k: no file: missing": false,
	} {
		if got := transient(errors.New(msg)); got != want {
			t.Errorf("transient(%q) = %v, want %v", msg, got, want)
		}
	}
	if transient(nil) || transient(context.DeadlineExceeded) {
		t.Error("nil / a deadline are not worth another try")
	}
}

func TestATrailerRefusedForAMomentIsTriedAgainSoon(t *testing.T) {
	f := &fakeFetch{err: errors.New("yt-dlp iPSykWg2sR4: exit status 1: " + refused403)}
	now := time.Date(2026, 12, 22, 20, 11, 0, 0, time.UTC)
	c := &Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: f, Now: func() time.Time { return now }}
	if _, err := c.Get(context.Background(), "iPSykWg2sR4"); err == nil {
		t.Fatal("want the 403")
	}
	if _, err := c.Get(context.Background(), "iPSykWg2sR4"); err == nil || f.calls.Load() != 1 {
		t.Errorf("at once: %v, fetches %d (the failure remembered a little)", err, f.calls.Load())
	}
	now = now.Add(FailTransientFor + time.Second)
	f.err = nil
	f.size = 5
	if _, err := c.Get(context.Background(), "iPSykWg2sR4"); err != nil || f.calls.Load() != 2 {
		t.Errorf("after %v: %v, fetches %d (tried again, not after an hour)", FailTransientFor, err, f.calls.Load())
	}
}
