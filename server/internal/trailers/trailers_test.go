package trailers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
