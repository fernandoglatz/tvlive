package sources

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// fakePanel plays an Xtream panel's player_api.php for user "u" / password "secretpw".
type fakePanel struct {
	mu    sync.Mutex
	infos []string // series ids asked with get_series_info
	html  bool     // answer HTML instead of JSON
}

func (p *fakePanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.URL.Path != "/player_api.php" || q.Get("username") != "u" || q.Get("password") != "secretpw" {
		http.NotFound(w, r)
		return
	}
	if p.html {
		w.Write([]byte("<html>blocked</html>"))
		return
	}
	switch q.Get("action") {
	case "get_live_streams":
		w.Write([]byte(`[{"stream_id":433151,"added":"1700000000"},{"stream_id":"5","added":null}]`))
	case "get_vod_streams":
		w.Write([]byte(`[{"stream_id":"449740","added":1700000100,"tmdb":"438631"},{"stream_id":449741,"added":1700000101,"tmdb_id":438631},` +
			`{"stream_id":449742,"added":1700000102,"tmdb":""}]`))
	case "get_series":
		w.Write([]byte(`[{"series_id":77,"last_modified":"1700000500"},{"series_id":"88","last_modified":"1500000000"}]`))
	case "get_vod_info":
		switch q.Get("vod_id") {
		case "449740":
			w.Write([]byte(`{"info":{"tmdb_id":"438631","name":"Duna"},"movie_data":{"stream_id":449740}}`))
		case "1":
			w.Write([]byte(`{"info":{"tmdb_id":12},"movie_data":{}}`))
		default:
			w.Write([]byte(`{"info":[],"movie_data":[]}`))
		}
	case "get_series_info":
		p.mu.Lock()
		p.infos = append(p.infos, q.Get("series_id"))
		p.mu.Unlock()
		w.Write([]byte(`{"info":{},"episodes":{"1":[{"id":"9001","added":"1700000200"}],"2":[{"id":9002,"added":1700000300}]}}`))
	default:
		http.NotFound(w, r)
	}
}

func TestXtreamAccountOf(t *testing.T) {
	a, ok := XtreamAccountOf("http://h.test:8080/movie/u/secretpw/449740.mp4")
	if !ok || a != (XtreamAccount{Base: "http://h.test:8080", User: "u", Pass: "secretpw"}) {
		t.Errorf("account = %+v %v", a, ok)
	}
	for _, u := range []string{"", "http://h.test/files/movie.mp4", "http://h.test/movie/u/p/abc.mp4", "not a url"} {
		if _, ok := XtreamAccountOf(u); ok {
			t.Errorf("%q is not an Xtream movie address", u)
		}
	}
}

func TestFetchProviderDatesReadsEveryKind(t *testing.T) {
	p := &fakePanel{}
	srv := httptest.NewServer(p)
	defer srv.Close()
	a := XtreamAccount{Base: srv.URL, User: "u", Pass: "secretpw"}
	d, err := FetchProviderDates(context.Background(), srv.Client(), a, time.Unix(1600000000, 0), 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Live["433151"] != 1700000000 || len(d.Live) != 1 || d.Movies["449740"] != 1700000100 ||
		d.Episodes["9001"] != 1700000200 || d.Episodes["9002"] != 1700000300 {
		t.Errorf("dates = %+v", d)
	}
	if len(d.MovieTMDB) != 2 || d.MovieTMDB["449740"] != 438631 || d.MovieTMDB["449741"] != 438631 {
		t.Errorf("movie TMDB ids = %v (\"tmdb\" as text, \"tmdb_id\" as a number; none when empty)", d.MovieTMDB)
	}
	if len(p.infos) != 1 || p.infos[0] != "77" {
		t.Errorf("series asked for their episodes = %v, want only the one modified since", p.infos)
	}
}

func TestFetchProviderDatesErrorsHideTheCredentials(t *testing.T) {
	p := &fakePanel{html: true}
	srv := httptest.NewServer(p)
	a := XtreamAccount{Base: srv.URL, User: "u", Pass: "secretpw"}
	if _, err := FetchProviderDates(context.Background(), srv.Client(), a, time.Unix(0, 0), 0); err == nil {
		t.Error("an HTML answer is an error")
	} else if strings.Contains(err.Error(), "secretpw") {
		t.Errorf("error shows the password: %v", err)
	}
	srv.Close()
	_, err := FetchProviderDates(context.Background(), &http.Client{Timeout: time.Second}, a, time.Unix(0, 0), 0)
	if err == nil || strings.Contains(err.Error(), "secretpw") || strings.Contains(err.Error(), "username=u") {
		t.Errorf("a closed panel: %v (an error, without the credentials)", err)
	}
}

func TestRefreshStoresProviderDatesAfterTheRefresh(t *testing.T) {
	p := &fakePanel{}
	panel := httptest.NewServer(p)
	defer panel.Close()
	body := "#EXTM3U\n#EXTINF:-1 tvg-id=\"a\" group-title=\"G\",A\n" + panel.URL + "/u/secretpw/433151\n" +
		"#EXTINF:-1 group-title=\"Filmes | Drama\",Duna\n" + panel.URL + "/movie/u/secretpw/449740.mp4\n" +
		"#EXTINF:-1 group-title=\"Series | Netflix\",Dark S01E01\n" + panel.URL + "/series/u/secretpw/9001.mp4\n"
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer list.Close()
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: list.URL})
	r := &Refresher{Store: s, HTTP: list.Client(), Now: func() time.Time { return time.Unix(1700001000, 0) },
		Background: func(fn func()) { fn() }}
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	movies, err := s.NewMovies(1700000000)
	if err != nil || len(movies) != 1 || movies[0].Added != 1700000100 {
		t.Errorf("the movie's provider date: %+v %v", movies, err)
	}
	chs, _ := s.NewChannels(1700000000)
	if len(chs) != 1 || chs[0].Added != 1700000000 {
		t.Errorf("the channel's provider date: %+v", chs)
	}

	// The panel failing leaves the refresh fine and says so without the password.
	p.html = true
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	if err := r.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("refresh failed because of the panel: %v", err)
	}
	got, _ := s.GetSource(src.ID)
	if got.LastError != "" {
		t.Errorf("source error = %q", got.LastError)
	}
	if !strings.Contains(buf.String(), "provider dates") || strings.Contains(buf.String(), "secretpw") {
		t.Errorf("log = %q (a warning, without the password)", buf.String())
	}
}

func TestMovieTMDBIDFromThePanel(t *testing.T) {
	p := &fakePanel{}
	srv := httptest.NewServer(p)
	defer srv.Close()
	a := XtreamAccount{Base: srv.URL, User: "u", Pass: "secretpw"}
	for id, want := range map[string]int64{"449740": 438631, "1": 12, "77": 0, "": 0} {
		if got := MovieTMDBID(context.Background(), srv.Client(), a, id); got != want {
			t.Errorf("MovieTMDBID(%q) = %d, want %d", id, got, want)
		}
	}
	p.html = true
	if got := MovieTMDBID(context.Background(), srv.Client(), a, "449740"); got != 0 {
		t.Errorf("a panel answering HTML: %d, want 0", got)
	}
}
