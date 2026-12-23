// Package trailers keeps YouTube trailers as MP4 files the TVs' own players can play, for
// when YouTube's embedded player does not work on a TV: fetched once (yt-dlp), kept on
// disk, the least recently watched dropped past a size cap.
package trailers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrBadKey: not a YouTube video id.
var ErrBadKey = errors.New("not a YouTube video id")

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ValidKey tells whether key is a YouTube video id (11 of A-Z a-z 0-9 _ -).
func ValidKey(key string) bool { return keyRe.MatchString(key) }

// Fetcher downloads a YouTube video as an MP4 file at dst.
type Fetcher interface {
	Fetch(ctx context.Context, key, dst string) error
}

// FailFor: a trailer that could not be fetched (a region block, a removed video) is not
// tried again for this long; the TV moves on to the next one.
const FailFor = time.Hour

// FailTransientFor: a trailer YouTube refused for a moment (transient: a 403 on its data,
// a dropped connection) is tried again after this instead (2026-12-22: Hope's trailer was
// kept off for an hour after one 403, and fetched fine a minute later).
const FailTransientFor = 2 * time.Minute

// fetchTries: yt-dlp runs per fetch while the failure is transient, fetchPause apart (each
// run asks YouTube anew, which then mostly lets the data through).
const fetchTries = 3

var fetchPause = 2 * time.Second

// transientRe: yt-dlp's words for a failure worth another try soon: the video's data
// refused (HTTP 403) or YouTube's servers failing (5xx), the connection dropped or stalled.
// Not a removed, private or blocked video, the bot check (the proxy's address) or 429
// (asking again soon makes it worse).
var transientRe = regexp.MustCompile(`HTTP Error (403|5\d\d)|timed out|Connection reset|Connection aborted|Remote end closed|IncompleteRead`)

// transient tells whether err is worth another try soon.
func transient(err error) bool {
	return err != nil && transientRe.MatchString(err.Error())
}

// Cache is the trailers kept in Dir, at most MaxBytes of them.
type Cache struct {
	Dir      string
	MaxBytes int64
	Fetcher  Fetcher
	Now      func() time.Time // the clock (time.Now when nil)

	mu       sync.Mutex
	inflight map[string]*fetch
	failed   map[string]failure
}

type failure struct {
	err  error
	at   time.Time
	keep time.Duration // FailFor, or FailTransientFor
}

func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

type fetch struct {
	done chan struct{}
	err  error
}

// Has tells whether a trailer is kept (no fetch).
func (c *Cache) Has(key string) bool {
	if !ValidKey(key) {
		return false
	}
	_, err := os.Stat(filepath.Join(c.Dir, key+".mp4"))
	return err == nil
}

// Get returns the path of a trailer's MP4, fetching it first when it is not kept (once,
// however many ask at the same time).
func (c *Cache) Get(ctx context.Context, key string) (string, error) {
	if !ValidKey(key) {
		return "", ErrBadKey
	}
	path := filepath.Join(c.Dir, key+".mp4")
	c.mu.Lock()
	if _, err := os.Stat(path); err == nil {
		c.mu.Unlock()
		now := time.Now()
		_ = os.Chtimes(path, now, now) // recently watched: kept longer
		return path, nil
	}
	if f, ok := c.failed[key]; ok && c.now().Sub(f.at) < f.keep {
		c.mu.Unlock()
		return "", f.err
	}
	if c.inflight == nil {
		c.inflight = map[string]*fetch{}
	}
	f := c.inflight[key]
	if f == nil {
		f = &fetch{done: make(chan struct{})}
		c.inflight[key] = f
		go c.run(key, path, f)
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return path, f.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// run fetches into a part file, renamed when whole, then trims the cache. It is not tied
// to the asking request: a TV that gives up still leaves the trailer for the next time.
func (c *Cache) run(key, path string, f *fetch) {
	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(f.done)
	}()
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		f.err = err
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	part := filepath.Join(c.Dir, key+".part.mp4")
	err := c.Fetcher.Fetch(ctx, key, part)
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		c.removeParts(key)
		f.err = err
		c.mu.Lock()
		if c.failed == nil {
			c.failed = map[string]failure{}
		}
		keep := FailFor
		if transient(err) {
			keep = FailTransientFor
		}
		c.failed[key] = failure{err: err, at: c.now(), keep: keep}
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	delete(c.failed, key)
	c.mu.Unlock()
	c.trim()
}

func (c *Cache) removeParts(key string) {
	matches, _ := filepath.Glob(filepath.Join(c.Dir, key+".part*"))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

// trim drops the least recently watched trailers until the rest fit MaxBytes.
func (c *Cache) trim() {
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".mp4") || strings.Contains(e.Name(), ".part") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, file{filepath.Join(c.Dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for i := 0; total > c.MaxBytes && i < len(files)-1; i++ { // the newest always stays
		if os.Remove(files[i].path) == nil {
			total -= files[i].size
		}
	}
}

// YTDLP runs the yt-dlp program (Path; "yt-dlp" when empty), through Proxy when set
// ("socks5h://warp:1080": YouTube refuses the home address as a bot).
type YTDLP struct {
	Path  string
	Proxy string
}

// run runs yt-dlp with args (the proxy first), its output on success; on failure the
// end of what it said.
func (y YTDLP) run(ctx context.Context, what string, args ...string) ([]byte, error) {
	bin := y.Path
	if bin == "" {
		bin = "yt-dlp"
	}
	if y.Proxy != "" {
		args = append([]string{"--proxy", y.Proxy}, args...)
	}
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String() + "\n" + string(out))
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		return nil, fmt.Errorf("yt-dlp %s: %v: %s", what, err, msg)
	}
	return out, nil
}

// Fetch fetches key into dst: H.264 up to 1080p with AAC audio, merged into one MP4
// (ffmpeg), which every TV plays. A transient failure is tried again, up to fetchTries
// runs in all.
func (y YTDLP) Fetch(ctx context.Context, key, dst string) error {
	var err error
	for try := 1; try <= fetchTries; try++ {
		if err = y.fetchOnce(ctx, key, dst); err == nil || !transient(err) || try == fetchTries {
			return err
		}
		select {
		case <-time.After(fetchPause):
		case <-ctx.Done():
			return err
		}
	}
	return err
}

func (y YTDLP) fetchOnce(ctx context.Context, key, dst string) error {
	_, err := y.run(ctx, key, "--no-playlist", "--no-progress", "--quiet", "--no-warnings",
		"-f", "bv*[vcodec^=avc1][height<=1080]+ba[ext=m4a]/b[ext=mp4][vcodec^=avc1]/b[ext=mp4]",
		"--merge-output-format", "mp4", "-o", dst, "https://www.youtube.com/watch?v="+key)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dst); err != nil {
		return fmt.Errorf("yt-dlp %s: no file: %w", key, err)
	}
	return nil
}

var handleRe = regexp.MustCompile(`^@[A-Za-z0-9._-]{1,100}$`)

// ValidHandle tells whether channel is a YouTube channel handle ("@ingresso-com").
func ValidHandle(channel string) bool { return handleRe.MatchString(channel) }

// Search lists a channel's videos for query (its first 20, YouTube's order), titles in
// Portuguese (YouTube would translate them for the proxy's country).
func (y YTDLP) Search(ctx context.Context, channel, query string) ([]Video, error) {
	if !ValidHandle(channel) {
		return nil, fmt.Errorf("yt-dlp: %q is not a channel handle", channel)
	}
	out, err := y.run(ctx, channel+" search", "--flat-playlist", "--playlist-end", "20", "--no-warnings",
		"--extractor-args", "youtube:lang=pt", "--print", "%(id)s\t%(duration)s\t%(title)s",
		"https://www.youtube.com/"+channel+"/search?query="+url.QueryEscape(query))
	if err != nil {
		return nil, err
	}
	var videos []Video
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || !ValidKey(f[0]) {
			continue
		}
		d, _ := strconv.ParseFloat(f[1], 64) // "NA": not known
		videos = append(videos, Video{ID: f[0], Title: strings.TrimSpace(f[2]), Duration: d})
	}
	return videos, nil
}
