package web

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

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
