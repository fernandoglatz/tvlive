package sources

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

const twoChannels = "#EXTM3U\n#EXTINF:-1 tvg-id=\"a\" group-title=\"G\",A\nhttp://s.test/live/a.ts\n#EXTINF:-1 tvg-id=\"b\" group-title=\"G\",B\nhttp://s.test/live/b.ts\n"

func TestRefreshSuccessClearsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(twoChannels)) }))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: srv.URL})
	src.LastError = "old failure"
	s.UpdateSource(src)

	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetSource(src.ID)
	if got.LastError != "" || got.LastRefresh.IsZero() {
		t.Errorf("source after refresh = %+v", got)
	}
	if chs, _ := s.ListChannels(false); len(chs) != 2 {
		t.Errorf("channels = %d", len(chs))
	}
}

func TestRefreshFailureKeepsChannels(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		case "empty":
		case "slow":
			time.Sleep(300 * time.Millisecond)
			w.Write([]byte(twoChannels))
		default:
			w.Write([]byte(twoChannels))
		}
	}))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: srv.URL})
	client := srv.Client()
	client.Timeout = 100 * time.Millisecond
	r := &Refresher{Store: s, HTTP: client, Now: time.Now}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"500", "empty", "slow"} {
		mode = m
		if err := r.RefreshSource(context.Background(), src.ID); err == nil {
			t.Errorf("mode %s: expected an error", m)
		}
		got, _ := s.GetSource(src.ID)
		if got.LastError == "" {
			t.Errorf("mode %s: LastError not recorded", m)
		}
		chs, _ := s.ListChannels(false)
		if len(chs) != 2 || chs[0].Missing || chs[1].Missing {
			t.Errorf("mode %s: channels changed: %+v", m, chs)
		}
	}
}

func TestRefreshGo2rtcUsesConfigCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "gw" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"cam01_sd":{}}`))
	}))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "go2rtc", Name: "cameras", URL: srv.URL})
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now, Cfg: config.Config{Go2rtcUser: "gw", Go2rtcPass: "pw"}}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	chs, _ := s.ListChannels(true)
	if len(chs) != 1 || chs[0].Kind != "camera" || chs[0].Hidden {
		t.Errorf("camera channels = %+v", chs)
	}
}

func TestDueSources(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	srcs := []store.Source{
		{ID: 1, RefreshHours: 6, LastRefresh: now.Add(-7 * time.Hour)},
		{ID: 2, RefreshHours: 6, LastRefresh: now.Add(-time.Hour)},
		{ID: 3, RefreshHours: 0},
	}
	due := dueSources(srcs, now)
	if len(due) != 2 || due[0] != 1 || due[1] != 3 {
		t.Errorf("due = %v, want [1 3]", due)
	}
}

func TestRefreshAppliesDedupeWhenEnabled(t *testing.T) {
	body := "#EXTM3U\n#EXTINF:-1 group-title=\"G\",News HD\nhttp://s.test/live/1.ts\n#EXTINF:-1 group-title=\"G\",News FHD\nhttp://s.test/live/2.ts\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: srv.URL, Dedupe: true})
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	chs, _ := s.ListChannels(false)
	if len(chs) != 2 {
		t.Fatalf("both copies should be listed, got %+v", chs)
	}
	if chs[0].StreamRef != "http://s.test/live/1.ts" || !chs[0].Duplicate || !chs[0].Hidden {
		t.Errorf("HD copy should be a hidden duplicate: %+v", chs[0])
	}
	if chs[1].StreamRef != "http://s.test/live/2.ts" || chs[1].Duplicate {
		t.Errorf("FHD copy should be the kept one: %+v", chs[1])
	}
}

func TestRefreshLogsWhatHappened(t *testing.T) {
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(twoChannels))
	}))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: srv.URL})
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now}

	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })

	r.RefreshSource(context.Background(), src.ID)
	if got := buf.String(); got != "playlist \"iptv\" refreshed: 2 channels\n" {
		t.Errorf("ok = %q", got)
	}
	buf.Reset()
	fail = true
	r.RefreshSource(context.Background(), src.ID)
	if got := buf.String(); !strings.HasPrefix(got, "error: playlist \"iptv\": ") {
		t.Errorf("failed = %q", got)
	}
}

func TestTestFetchesASourceWithoutStoringAnything(t *testing.T) {
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(twoChannels))
	}))
	defer srv.Close()
	s := newStore(t)
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now}
	entries, err := r.Test(context.Background(), store.Source{Kind: "m3u", URL: srv.URL})
	if err != nil || len(entries) != 2 || entries[0].Group != "G" {
		t.Fatalf("test = %+v, %v", entries, err)
	}
	if chs, _ := s.ListChannels(false); len(chs) != 0 {
		t.Errorf("a test stores nothing: %d channels", len(chs))
	}
	if entries, _ := r.Test(context.Background(), store.Source{Kind: "m3u", URL: srv.URL, ExcludeNames: "^A$"}); len(entries) != 1 {
		t.Errorf("filters apply: %d", len(entries))
	}
	fail = true
	if _, err := r.Test(context.Background(), store.Source{Kind: "m3u", URL: srv.URL}); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("failure = %v", err)
	}
	if _, err := r.Test(context.Background(), store.Source{Kind: "ftp", URL: "x"}); err == nil {
		t.Error("an unknown kind fails")
	}
}

func TestRefreshReportsEachResult(t *testing.T) {
	ok := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(twoChannels))
	}))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: srv.URL})
	type result struct {
		name string
		err  error
	}
	var got []result
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now,
		OnResult: func(src store.Source, err error) { got = append(got, result{src.Name, err}) }}
	r.RefreshSource(context.Background(), src.ID)
	ok = false
	r.RefreshSource(context.Background(), src.ID)
	if len(got) != 2 || got[0].name != "list" || got[0].err != nil || got[1].err == nil {
		t.Fatalf("results = %+v", got)
	}
}

func TestRefreshStoresMoviesAndSeries(t *testing.T) {
	body := twoChannels + "#EXTINF:-1 group-title=\"Filmes | Drama\",Duna\nhttp://s.test/movie/u/p/7.mp4\n" +
		"#EXTINF:-1 group-title=\"Series | Netflix\",Dark S01E01\nhttp://s.test/series/u/p/8.mp4\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: srv.URL})
	r := &Refresher{Store: s, HTTP: srv.Client(), Now: time.Now}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	if chs, _ := s.ListChannels(false); len(chs) != 2 {
		t.Errorf("channels = %d, want the 2 live ones", len(chs))
	}
	movies, _, _ := s.VODCatalog("movie")
	series, _, _ := s.VODCatalog("series")
	if len(movies) != 1 || movies[0].Name != "Duna" || len(series) != 1 || series[0].Name != "Dark" {
		t.Errorf("movies = %+v, series = %+v", movies, series)
	}
	// The Sources page's Test still reports the live channels only.
	got, err := r.Test(context.Background(), src)
	if err != nil || len(got) != 2 {
		t.Errorf("test = %d %v", len(got), err)
	}
}
