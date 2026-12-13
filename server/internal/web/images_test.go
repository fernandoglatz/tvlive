package web

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"fernandoglatz/tvlive/internal/images"
)

// tmdbImages is a fake image.tmdb.org answering every picture with its path (or fail).
func tmdbImages(t *testing.T, fail bool) (*atomic.Int32, *images.Cache) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEG" + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	return &hits, &images.Cache{Dir: t.TempDir(), Base: srv.URL + "/t/p/", HTTP: srv.Client()}
}

func TestTVImageServesTMDBPictures(t *testing.T) {
	e := newEnv(t)
	hits, cache := tmdbImages(t, false)
	e.srv.Images = cache
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.do(http.MethodGet, "/api/tv/img/w185/abc.jpg", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	for i := range 2 {
		rec := e.do(http.MethodGet, "/api/tv/img/w185/abc.jpg?token="+ana, "", nil) // an <img>: the token in the address
		if rec.Code != http.StatusOK || rec.Body.String() != "JPEG/t/p/w185/abc.jpg" {
			t.Fatalf("ask %d = %d %q", i, rec.Code, rec.Body.String())
		}
		if ct, cc := rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"); ct != "image/jpeg" || cc != "public, max-age=2592000" {
			t.Errorf("headers = %q %q", ct, cc)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("TMDB asked %d times, want 1 (then the kept copy)", n)
	}
}

func TestTVImageRejectsOtherSizesAndNames(t *testing.T) {
	e := newEnv(t)
	hits, cache := tmdbImages(t, false)
	e.srv.Images = cache
	ana := e.pairTVAs("ana@example.com", "Sala")
	for _, p := range []string{"/api/tv/img/w92/a.jpg", "/api/tv/img/w185/a.gif", "/api/tv/img/original/a.jpg"} {
		if rec := e.tvGet(ana, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, rec.Code)
		}
	}
	if hits.Load() != 0 {
		t.Error("TMDB was asked for a refused picture")
	}
}

func TestTVImageUpstreamFailureAndNoCache(t *testing.T) {
	e := newEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.tvGet(ana, "/api/tv/img/w185/abc.jpg", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no image cache = %d, want 404", rec.Code)
	}
	_, cache := tmdbImages(t, true)
	e.srv.Images = cache
	if rec := e.tvGet(ana, "/api/tv/img/w185/abc.jpg", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("TMDB down = %d, want 502", rec.Code)
	}
}
