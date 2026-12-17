package images

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// upstream is a fake image.tmdb.org: it answers /t/p/<size>/<file> with answer().
type upstream struct {
	hits   atomic.Int32
	answer func(w http.ResponseWriter, r *http.Request)
}

func newUpstream(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) (*upstream, *Cache) {
	t.Helper()
	u := &upstream{answer: answer}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.hits.Add(1)
		u.answer(w, r)
	}))
	t.Cleanup(srv.Close)
	return u, &Cache{Dir: t.TempDir(), Base: srv.URL + "/t/p/", HTTP: srv.Client()}
}

func jpeg(body string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte(body + r.URL.Path))
	}
}

func TestGetFetchesOnceThenServesTheCopy(t *testing.T) {
	u, c := newUpstream(t, jpeg("JPEG:"))
	for i := range 2 {
		path, err := c.Get(context.Background(), "w185", "abc.jpg")
		if err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "JPEG:/t/p/w185/abc.jpg" {
			t.Fatalf("kept file = %q %v", b, err)
		}
		if path != filepath.Join(c.Dir, "w185", "abc.jpg") {
			t.Errorf("path = %q", path)
		}
	}
	if n := u.hits.Load(); n != 1 {
		t.Errorf("upstream hits = %d, want 1 (then the copy)", n)
	}
}

func TestConcurrentGetsShareOneFetch(t *testing.T) {
	release := make(chan struct{})
	u, c := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		<-release
		jpeg("JPEG:")(w, r)
	})
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for range 10 {
		wg.Go(func() {
			_, err := c.Get(context.Background(), "w300", "same.jpg")
			errs <- err
		})
	}
	for u.hits.Load() == 0 { // the first fetch has reached the upstream
		runtime.Gosched()
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("get: %v", err)
		}
	}
	if n := u.hits.Load(); n != 1 {
		t.Errorf("upstream hits = %d, want 1 shared fetch", n)
	}
}

func TestUpstreamFailuresAreNotKept(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"404": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"html": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>"))
		},
		"too big": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
		},
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			u, c := newUpstream(t, bad)
			c.MaxBytes = 1024
			if _, err := c.Get(context.Background(), "w185", "abc.jpg"); err == nil {
				t.Fatal("want an error")
			}
			entries, _ := os.ReadDir(filepath.Join(c.Dir, "w185"))
			if len(entries) != 0 {
				t.Errorf("kept %d files after a failure", len(entries))
			}
			u.answer = jpeg("OK:")
			if _, err := c.Get(context.Background(), "w185", "abc.jpg"); err != nil {
				t.Errorf("a later good answer: %v", err)
			}
			if n := u.hits.Load(); n != 2 {
				t.Errorf("upstream hits = %d, want 2 (the failure is asked again)", n)
			}
		})
	}
}

func TestGetRefusesWhatIsNotATMDBPicture(t *testing.T) {
	u, c := newUpstream(t, jpeg("JPEG:"))
	for _, k := range [][2]string{{"w92", "a.jpg"}, {"w185", "../a.jpg"}, {"w185", "a.gif"}} {
		if _, err := c.Get(context.Background(), k[0], k[1]); err == nil {
			t.Errorf("Get(%q, %q) succeeded", k[0], k[1])
		}
	}
	if u.hits.Load() != 0 {
		t.Error("asked the upstream for a refused name")
	}
}

func TestValidSizeAndFile(t *testing.T) {
	for _, s := range []string{"w185", "w300", "w500", "w1280"} {
		if !ValidSize(s) {
			t.Errorf("ValidSize(%q) = false", s)
		}
	}
	for _, s := range []string{"w92", "original", "", "../w185"} {
		if ValidSize(s) {
			t.Errorf("ValidSize(%q) = true", s)
		}
	}
	for _, f := range []string{"abc.jpg", "kU3B75TyRiCgE270EyZnHjfivoq.png", "a_b-c.jpg"} {
		if !ValidFile(f) {
			t.Errorf("ValidFile(%q) = false", f)
		}
	}
	for _, f := range []string{"", "a/b.jpg", "x.gif", ".jpg", "../a.jpg", "a.jpg?x=1"} {
		if ValidFile(f) {
			t.Errorf("ValidFile(%q) = true", f)
		}
	}
}

func TestAStalledFetchGivesUpAndIsAskedAgain(t *testing.T) {
	var stalling atomic.Bool
	stalling.Store(true)
	stall := make(chan struct{})
	t.Cleanup(func() { close(stall) })
	ok := jpeg("OK:")
	_, c := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if !stalling.Load() {
			ok(w, r)
			return
		}
		select {
		case <-stall:
		case <-r.Context().Done():
		}
	})
	c.HTTP = &http.Client{} // no timeout of its own: the cache's deadline must end it
	c.Timeout = 50 * time.Millisecond
	if _, err := c.Get(context.Background(), "w185", "abc.jpg"); err == nil {
		t.Fatal("a stalled fetch must fail")
	}
	stalling.Store(false)
	if _, err := c.Get(context.Background(), "w185", "abc.jpg"); err != nil {
		t.Errorf("asked again after the stall: %v", err)
	}
}

// Every picture size the TMDB client asks for must be one tvlive serves: TVs that cannot fetch
// image.tmdb.org themselves (LG webOS 4.7) load them all through /api/tv/img (2026-12-13: Em
// alta's w342 posters were 404 there).
func TestEverySizeTheTMDBClientAsksForIsServed(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "tmdb", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("tmdb sources: %v %v", files, err)
	}
	re := regexp.MustCompile(`c\.image\("(w\d+)"`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen++
			if !ValidSize(m[1]) {
				t.Errorf("%s asks TMDB for %s, which /api/tv/img refuses", filepath.Base(f), m[1])
			}
		}
	}
	if seen == 0 {
		t.Fatal("no c.image sizes found: the pattern no longer matches the client")
	}
}
