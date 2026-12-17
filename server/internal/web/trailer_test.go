package web

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/trailers"
)

type fakeTrailerFetch struct {
	calls int
	err   error
}

func (f *fakeTrailerFetch) Fetch(_ context.Context, key, dst string) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(dst, []byte("MP4:"+key+strings.Repeat(".", 90)), 0o644)
}

func TestTVTrailerServesTheFetchedFileWithRanges(t *testing.T) {
	e := newEnv(t)
	f := &fakeTrailerFetch{}
	e.srv.Trailers = &trailers.Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: f}
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.do(http.MethodGet, "/api/tv/trailer/dQw4w9WgXcQ.mp4", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/trailer/bad.mp4", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad key = %d", rec.Code)
	}
	rec := e.do(http.MethodGet, "/api/tv/trailer/dQw4w9WgXcQ.mp4?token="+ana, "", nil) // a player: the token in the address
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "MP4:dQw4w9WgXcQ") || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("trailer = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String()[:20])
	}
	part := e.tvGet(ana, "/api/tv/trailer/dQw4w9WgXcQ.mp4", map[string]string{"Range": "bytes=0-3"})
	if part.Code != http.StatusPartialContent || part.Body.String() != "MP4:" {
		t.Errorf("range = %d %q", part.Code, part.Body.String())
	}
	if f.calls != 1 {
		t.Errorf("fetches = %d, want 1 (then kept)", f.calls)
	}
}

func TestTVTrailerFailuresAndNoCache(t *testing.T) {
	e := newEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.tvGet(ana, "/api/tv/trailer/dQw4w9WgXcQ.mp4", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no trailer cache = %d", rec.Code)
	}
	e.srv.Trailers = &trailers.Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: &fakeTrailerFetch{err: errors.New("unavailable")}}
	if rec := e.tvGet(ana, "/api/tv/trailer/dQw4w9WgXcQ.mp4", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("a failed fetch = %d", rec.Code)
	}
}

// gatedFetch blocks each fetch until released (a fetch in progress).
type gatedFetch struct {
	entered chan string
	release chan struct{}
}

func (g *gatedFetch) Fetch(_ context.Context, key, dst string) error {
	g.entered <- key
	<-g.release
	return os.WriteFile(dst, []byte("MP4:"+key), 0o644)
}

// trailer-ready (the home's background trailers): kept → ready at once; else fetched and
// ready when done, one such fetch at a time (another key meanwhile: 429).
func TestTVTrailerReady(t *testing.T) {
	e := newEnv(t)
	g := &gatedFetch{entered: make(chan string, 4), release: make(chan struct{})}
	e.srv.Trailers = &trailers.Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: g}
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.do(http.MethodGet, "/api/tv/trailer-ready/dQw4w9WgXcQ", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/trailer-ready/bad", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad key = %d", rec.Code)
	}
	first := make(chan int, 1)
	go func() { first <- e.tvGet(ana, "/api/tv/trailer-ready/dQw4w9WgXcQ", nil).Code }()
	select {
	case key := <-g.entered:
		if key != "dQw4w9WgXcQ" {
			t.Fatalf("fetching %q", key)
		}
	case code := <-first:
		t.Fatalf("answered %d without fetching", code)
	case <-time.After(5 * time.Second):
		t.Fatal("no fetch started")
	}
	if rec := e.tvGet(ana, "/api/tv/trailer-ready/aaaaaaaaaaa", nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("another preview while one is fetched = %d, want 429", rec.Code)
	}
	close(g.release)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("ready = %d", code)
	}
	rec := e.tvGet(ana, "/api/tv/trailer-ready/dQw4w9WgXcQ", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ready":true`) {
		t.Errorf("kept = %d %s", rec.Code, rec.Body)
	}
	if len(g.entered) != 0 {
		t.Error("a kept trailer is not fetched again")
	}
	if rec := e.tvGet(ana, "/api/tv/trailer-ready/aaaaaaaaaaa", nil); rec.Code != http.StatusOK {
		t.Errorf("after the first, the next one may be fetched: %d", rec.Code)
	}
}

func TestTVTrailerReadyFailsAndNoCache(t *testing.T) {
	e := newEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.tvGet(ana, "/api/tv/trailer-ready/dQw4w9WgXcQ", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no trailers here = %d", rec.Code)
	}
	e.srv.Trailers = &trailers.Cache{Dir: t.TempDir(), MaxBytes: 1 << 20, Fetcher: &fakeTrailerFetch{err: errors.New("blocked")}}
	if rec := e.tvGet(ana, "/api/tv/trailer-ready/dQw4w9WgXcQ", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("a fetch that fails = %d", rec.Code)
	}
}
