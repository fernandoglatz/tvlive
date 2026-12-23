package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// listsTMDB answers the list paths (trending, now playing, discover, providers) and
// records every query.
type listsTMDB struct {
	queries []url.Values
	paths   []string
	fail    bool
}

func (f *listsTMDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.queries = append(f.queries, q)
	f.paths = append(f.paths, r.URL.Path)
	if f.fail {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	page := q.Get("page")
	switch r.URL.Path {
	case "/trending/movie/week":
		if page == "1" {
			w.Write([]byte(`{"results":[{"id":1,"title":"Um","original_title":"One","release_date":"2026-11-01","poster_path":"/1.jpg","backdrop_path":"/b1.jpg","overview":"O um.","popularity":50},
				{"id":2,"title":"Dois","original_title":"Two","release_date":"2025-01-01","poster_path":null,"popularity":40}]}`))
			return
		}
		w.Write([]byte(`{"results":[{"id":3,"title":"Três","original_title":"Three","release_date":"","popularity":30},
			{"id":1,"title":"Um","original_title":"One","release_date":"2026-11-01","popularity":50}]}`))
	case "/trending/tv/week":
		w.Write([]byte(`{"results":[{"id":70523,"name":"Dark","original_name":"Dark","first_air_date":"2017-12-01","popularity":10}]}`))
	case "/movie/now_playing":
		w.Write([]byte(`{"results":[{"id":9,"title":"Cinema","original_title":"Cinema","release_date":"2026-12-01","popularity":5,"genre_ids":[28]}]}`))
	case "/trending/movie/day": // a week's list with an event entry (2026-12-21: the premiere's broadcast)
		w.Write([]byte(`{"results":[{"id":1003596,"title":"Vingadores: Doutor Destino","original_title":"Avengers: Doomsday","release_date":"2026-12-15","popularity":1800,"genre_ids":[878,28,12]},
			{"id":1870711,"title":"Avengers: Doomsday World Premiere","original_title":"Avengers: Doomsday World Premiere","release_date":"2026-12-14","popularity":35,"genre_ids":[]}]}`))
	case "/discover/movie":
		w.Write([]byte(`{"results":[{"id":20,"title":"Filme A","release_date":"2026-10-01","popularity":20},
			{"id":21,"title":"Filme B","release_date":"2026-09-01","popularity":5}]}`))
	case "/discover/tv":
		w.Write([]byte(`{"results":[{"id":30,"name":"Série A","first_air_date":"2026-08-01","popularity":10}]}`))
	case "/search/movie":
		w.Write([]byte(`{"results":[{"id":1003596,"title":"Vingadores: Doutor Destino","original_title":"Avengers: Doomsday","release_date":"2026-12-15","poster_path":"/vd.jpg","backdrop_path":"/bvd.jpg","overview":"Os Vingadores…","popularity":1800,"genre_ids":[878]},
			{"id":1870711,"title":"Avengers: Doomsday World Premiere","release_date":"2026-12-14","popularity":35,"genre_ids":[]},
			{"id":5,"title":"Vingadores Sem Capa","release_date":"","poster_path":null,"popularity":1,"genre_ids":[18]}]}`))
	case "/search/tv":
		w.Write([]byte(`{"results":[{"id":70523,"name":"Dark","original_name":"Dark","first_air_date":"2017-12-01","poster_path":"/d.jpg","popularity":10,"genre_ids":[18]}]}`))
	case "/watch/providers/movie":
		w.Write([]byte(`{"results":[
			{"provider_id":119,"provider_name":"Amazon Prime Video","logo_path":"/p.jpg","display_priorities":{"BR":3,"US":1}},
			{"provider_id":8,"provider_name":"Netflix","logo_path":"/n.jpg","display_priorities":{"BR":1}},
			{"provider_id":99,"provider_name":"Only US","logo_path":"/u.jpg","display_priorities":{"US":2}}]}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newListsClient(t *testing.T) (*Client, *listsTMDB) {
	f := &listsTMDB{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), Key: "k3y-secret", Base: srv.URL, ImageBase: "https://img/"}, f
}

func TestTrendingAsksTwoPagesInPortuguese(t *testing.T) {
	c, f := newListsClient(t)
	got, err := c.Trending(context.Background(), "movie")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 2 || f.queries[0].Get("page") != "1" || f.queries[1].Get("page") != "2" {
		t.Fatalf("pages asked: %v", f.queries)
	}
	for _, q := range f.queries {
		if q.Get("language") != "pt-BR" {
			t.Fatalf("language %q", q.Get("language"))
		}
	}
	// w185: a size tvlive's image proxy serves (2026-12-13: w342 posters were 404 on the LG,
	// which loads TMDB's pictures through tvlive).
	if len(got) != 3 { // "Um" twice: once
		t.Fatalf("got %d: %+v", len(got), got)
	}
	um := got[0]
	if um.Kind != "movie" || um.TMDBID != 1 || um.Title != "Um" || um.Original != "One" || um.Year != 2026 ||
		um.Poster != "https://img/w185/1.jpg" || um.Overview != "O um." || um.Popularity != 50 {
		t.Fatalf("first: %+v", um)
	}
	// The backdrop too: a card (w300) and the whole screen behind the highlighted title (w1280).
	if um.Card != "https://img/w300/b1.jpg" || um.Backdrop != "https://img/w1280/b1.jpg" {
		t.Errorf("backdrop: card %q, screen %q", um.Card, um.Backdrop)
	}
	if got[1].Poster != "" || got[1].Card != "" || got[1].Backdrop != "" || got[2].Year != 0 {
		t.Fatalf("no poster / no date: %+v %+v", got[1], got[2])
	}
	series, err := c.Trending(context.Background(), "series")
	if err != nil || len(series) != 1 || series[0].Kind != "series" || series[0].Title != "Dark" || series[0].Year != 2017 {
		t.Fatalf("series: %+v %v", series, err)
	}
	if f.paths[len(f.paths)-1] != "/trending/tv/week" {
		t.Fatalf("series path %q", f.paths[len(f.paths)-1])
	}
	if _, err := c.Trending(context.Background(), "episode"); err == nil {
		t.Fatal("an unknown kind must fail")
	}
}

func TestNowPlayingIsBrazilian(t *testing.T) {
	c, f := newListsClient(t)
	got, err := c.NowPlaying(context.Background())
	if err != nil || len(got) != 1 || got[0].Title != "Cinema" || got[0].Kind != "movie" {
		t.Fatalf("got %+v %v", got, err)
	}
	if f.paths[0] != "/movie/now_playing" || f.queries[0].Get("region") != "BR" || f.queries[0].Get("language") != "pt-BR" {
		t.Fatalf("asked %s %v", f.paths[0], f.queries[0])
	}
}

func TestOnServiceMergesMoviesAndSeriesByPopularity(t *testing.T) {
	c, f := newListsClient(t)
	since := time.Date(2026, 6, 16, 15, 0, 0, 0, time.UTC)
	got, err := c.OnService(context.Background(), 8, since)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range got {
		names = append(names, l.Kind+":"+l.Title)
	}
	if strings.Join(names, ",") != "movie:Filme A,series:Série A,movie:Filme B" {
		t.Fatalf("order: %v", names)
	}
	sawMovie, sawTV := false, false
	for i, q := range f.queries {
		if q.Get("watch_region") != "BR" || q.Get("with_watch_providers") != "8" ||
			q.Get("with_watch_monetization_types") != "flatrate" || q.Get("sort_by") != "popularity.desc" {
			t.Fatalf("query %d: %v", i, q)
		}
		switch f.paths[i] {
		case "/discover/movie":
			sawMovie = q.Get("primary_release_date.gte") == "2026-06-16"
		case "/discover/tv":
			sawTV = q.Get("air_date.gte") == "2026-06-16"
		}
	}
	if !sawMovie || !sawTV {
		t.Fatalf("dates not asked: %v %v", f.paths, f.queries)
	}
}

func TestProvidersByBrazilianPriority(t *testing.T) {
	c, f := newListsClient(t)
	got, err := c.Providers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != 8 || got[0].Name != "Netflix" || got[1].ID != 119 {
		t.Fatalf("got %+v", got)
	}
	if f.queries[0].Get("watch_region") != "BR" {
		t.Fatalf("query %v", f.queries[0])
	}
}

func TestListErrorKeepsTheKeyOut(t *testing.T) {
	c, f := newListsClient(t)
	f.fail = true
	for _, err := range []error{
		func() error { _, err := c.Trending(context.Background(), "movie"); return err }(),
		func() error { _, err := c.NowPlaying(context.Background()); return err }(),
		func() error { _, err := c.OnService(context.Background(), 8, time.Now()); return err }(),
		func() error { _, err := c.Providers(context.Background()); return err }(),
	} {
		if err == nil || strings.Contains(err.Error(), "k3y-secret") {
			t.Fatalf("error %v", err)
		}
	}
}

// Each listed title keeps its release date (a series: its first air date).
func TestListedKeepsTheReleaseDate(t *testing.T) {
	c, _ := newListsClient(t)
	got, err := c.Trending(context.Background(), "movie")
	if err != nil {
		t.Fatal(err)
	}
	dates := map[int64]string{}
	for _, l := range got {
		dates[l.TMDBID] = l.Released
	}
	if dates[1] != "2026-11-01" || dates[2] != "2025-01-01" {
		t.Errorf("release dates = %v", dates)
	}
}

// TMDB lists events beside the films (2026-12-21: "Avengers: Doomsday World Premiere", the
// premiere's broadcast, trended with the film): they come without genres, and no playlist
// has them, so they are left out. A title without the field at all is kept.
func TestListsLeaveOutTitlesWithoutGenres(t *testing.T) {
	c, _ := newListsClient(t)
	got, err := c.list(context.Background(), "/trending/movie/day", "movie", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TMDBID != 1003596 {
		t.Errorf("got %+v, want the film only", got)
	}
	cinema, err := c.NowPlaying(context.Background())
	if err != nil || len(cinema) != 1 {
		t.Errorf("a film with genres stays: %+v %v", cinema, err)
	}
	trending, err := c.Trending(context.Background(), "movie")
	if err != nil || len(trending) != 3 {
		t.Errorf("titles without the genres field stay: %d %v", len(trending), err)
	}
}

func TestSearchTitlesAsksOnePageWithoutAdultTitles(t *testing.T) {
	c, f := newListsClient(t)
	got, err := c.SearchTitles(context.Background(), "movie", "vingadores")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.queries) != 1 || f.paths[0] != "/search/movie" {
		t.Fatalf("asked %v, want one page of /search/movie", f.paths)
	}
	q := f.queries[0]
	if q.Get("query") != "vingadores" || q.Get("include_adult") != "false" || q.Get("language") != "pt-BR" || q.Get("page") != "1" {
		t.Errorf("query = %v", q)
	}
	// the event (no genres) and the title without a poster are left out
	if len(got) != 1 || got[0].TMDBID != 1003596 || got[0].Kind != "movie" || got[0].Title != "Vingadores: Doutor Destino" ||
		got[0].Year != 2026 || got[0].Poster != "https://img/w185/vd.jpg" || got[0].Card != "https://img/w300/bvd.jpg" {
		t.Errorf("got %+v", got)
	}
	tv, err := c.SearchTitles(context.Background(), "series", "dark")
	if err != nil || len(tv) != 1 || tv[0].Kind != "series" || tv[0].Title != "Dark" || tv[0].Year != 2017 || f.paths[1] != "/search/tv" {
		t.Errorf("series = %+v %v (%v)", tv, err, f.paths)
	}
	if _, err := c.SearchTitles(context.Background(), "episode", "x"); err == nil {
		t.Error("an unknown kind must fail")
	}
}

func TestSearchTitlesError(t *testing.T) {
	c, f := newListsClient(t)
	f.fail = true
	if _, err := c.SearchTitles(context.Background(), "movie", "x"); err == nil || strings.Contains(err.Error(), "k3y-secret") {
		t.Errorf("err = %v", err)
	}
}
