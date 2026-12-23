package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// vodCatalog stores a playlist source with two movies and a series of three episodes
// (one a special); file URLs point at base.
func (e *env) vodCatalog(base string) store.Source {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Terra Revolta", Group: "Filmes | Drama", Logo: "http://l/1", URL: base + "/movie/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Duna", Group: "Filmes | Ação", Logo: "http://l/2", URL: base + "/movie/2.mp4"},
		{Kind: "movie", Key: "1", Name: "Terra Revolta", Group: "Filmes | Nacionais", URL: base + "/movie/1.mp4"},
		{Kind: "series", Key: "10", Name: "Dark S01E01", Group: "Series | Netflix", Logo: "http://l/10", URL: base + "/series/10.mp4", Series: "Dark", Season: 1, Episode: 1},
		{Kind: "series", Key: "11", Name: "Dark S01E02 O Fim", Group: "Series | Netflix", URL: base + "/series/11.mp4", Series: "Dark", Season: 1, Episode: 2, Title: "O Fim"},
		{Kind: "series", Key: "12", Name: "Dark S00E01", Group: "Series | Netflix", URL: base + "/series/12.mp4", Series: "Dark", Season: 0, Episode: 1},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return src
}

func (e *env) tvGet(token, path string, header map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{"Authorization": "Bearer " + token}
	for k, v := range header {
		h[k] = v
	}
	return e.do(http.MethodGet, path, "", h)
}

func (e *env) tvPost(token, path, body string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, path, body, map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"})
}

type catalogJSON struct {
	Categories []struct {
		Name string
		IDs  []int64
	}
	Titles []struct {
		ID       int64
		Name     string
		Logo     string
		Progress float64
	}
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	var r io.Reader = rec.Body
	if rec.Header().Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		r = z
	}
	if err := json.NewDecoder(r).Decode(v); err != nil {
		t.Fatalf("decode %d: %v", rec.Code, err)
	}
}

func TestVODCatalogListsCategoriesTitlesAndProgress(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	ana := e.pairTVAs("ana@example.com", "Sala")

	rec := e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("catalog = %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	var got catalogJSON
	decodeJSON(t, rec, &got)
	if len(got.Titles) != 2 || got.Titles[0].Name != "Terra Revolta" || got.Titles[0].Logo != "http://l/1" {
		t.Fatalf("titles = %+v", got.Titles)
	}
	if len(got.Categories) != 3 || got.Categories[0].Name != "Ação" || got.Categories[1].Name != "Drama" ||
		got.Categories[2].Name != "Nacionais" || got.Categories[2].IDs[0] != got.Titles[0].ID {
		t.Fatalf("categories = %+v (named without the kind's prefix, by name)", got.Categories)
	}

	movie := got.Titles[0].ID
	if rec := e.tvPost(ana, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(movie)+`,"position":1500,"duration":6000}`); rec.Code != http.StatusNoContent {
		t.Fatalf("progress = %d %s", rec.Code, rec.Body)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &got)
	if got.Titles[0].Progress != 0.25 || got.Titles[1].Progress != 0 {
		t.Errorf("progress = %v %v", got.Titles[0].Progress, got.Titles[1].Progress)
	}
	bob := e.pairTVAs("bob@example.com", "Bob")
	var bobs catalogJSON
	decodeJSON(t, e.tvGet(bob, "/api/tv/vod/catalog?kind=movie", nil), &bobs)
	if bobs.Titles[0].Progress != 0 {
		t.Error("progress belongs to the account")
	}

	var series catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &series)
	if len(series.Titles) != 1 || series.Titles[0].Name != "Dark" || len(series.Categories) != 1 || series.Categories[0].Name != "Netflix" {
		t.Errorf("series = %+v", series)
	}
	if rec := e.tvGet(ana, "/api/tv/vod/catalog?kind=other", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad kind = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/vod/catalog?kind=movie", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

type seriesJSON struct {
	ID      int64
	Name    string
	Seasons []struct {
		Season   int
		Episodes []struct {
			ID       int64
			Episode  int
			Name     string
			Progress float64
		}
	}
}

func TestVODSeriesPlayAndProgress(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	dark := cat.Titles[0].ID

	var s seriesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(dark), nil), &s)
	if s.Name != "Dark" || len(s.Seasons) != 2 || s.Seasons[0].Season != 0 || s.Seasons[1].Season != 1 ||
		len(s.Seasons[1].Episodes) != 2 || s.Seasons[1].Episodes[1].Name != "O Fim" || s.Seasons[0].Episodes[0].Name != "" {
		t.Fatalf("series = %+v (an episode's name is its own title, when it has one)", s)
	}
	ep1, ep2 := s.Seasons[1].Episodes[0].ID, s.Seasons[1].Episodes[1].ID

	var play struct {
		URL, Proxy, Name   string
		Position, Duration float64
		Next               int64
		Series             int64
		SeriesName, Title  string
		Season, Episode    int
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/play?kind=episode&id="+itoa(ep1), nil), &play)
	if play.URL != "http://files/series/10.mp4" || play.Name != "Dark S01E01" || play.Next != ep2 || play.Position != 0 ||
		!strings.HasPrefix(play.Proxy, "/api/tv/vod/stream/episode/"+itoa(ep1)+"?token=") {
		t.Fatalf("play = %+v", play)
	}
	if play.Series != dark || play.SeriesName != "Dark" || play.Season != 1 || play.Episode != 1 || play.Title != "" {
		t.Errorf("an episode's play answer names its series, season and episode: %+v", play)
	}
	e.tvPost(ana, "/api/tv/vod/progress", `{"kind":"episode","id":`+itoa(ep1)+`,"position":300,"duration":3000}`)
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/play?kind=episode&id="+itoa(ep1), nil), &play)
	if play.Position != 300 || play.Duration != 3000 {
		t.Errorf("resume = %+v", play)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(dark), nil), &s)
	if s.Seasons[1].Episodes[0].Progress != 0.1 {
		t.Errorf("episode progress = %v", s.Seasons[1].Episodes[0].Progress)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	if cat.Titles[0].Progress != 0.1 {
		t.Errorf("the series row shows its last episode's progress: %v", cat.Titles[0].Progress)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/play?kind=episode&id="+itoa(ep2), nil), &play)
	if play.Next != 0 {
		t.Errorf("the last episode has no next: %+v", play)
	}
	if play.Title != "O Fim" || play.Episode != 2 {
		t.Errorf("an episode with its own title says it: %+v", play)
	}

	for path, want := range map[string]int{
		"/api/tv/vod/series/9999":            http.StatusNotFound,
		"/api/tv/vod/series/x":               http.StatusBadRequest,
		"/api/tv/vod/play?kind=episode&id=9": http.StatusNotFound,
		"/api/tv/vod/play?kind=channel&id=1": http.StatusBadRequest,
	} {
		if rec := e.tvGet(ana, path, nil); rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
	for body, want := range map[string]int{
		`{"kind":"episode","id":9999,"position":1,"duration":2}`: http.StatusNotFound,
		`{"kind":"song","id":1,"position":1,"duration":2}`:       http.StatusBadRequest,
		`{"kind":"episode","id":"x"}`:                            http.StatusBadRequest,
	} {
		if rec := e.tvPost(ana, "/api/tv/vod/progress", body); rec.Code != want {
			t.Errorf("progress %s = %d, want %d", body, rec.Code, want)
		}
	}
}

func TestVODStreamProxiesTheFileWithRange(t *testing.T) {
	content := []byte("0123456789abcdef")
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Range"))
		http.ServeContent(w, r, "f.mp4", time.Unix(0, 0), bytes.NewReader(content))
	}))
	defer upstream.Close()
	e := newEnv(t)
	e.vodCatalog(upstream.URL)
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	movie := cat.Titles[0].ID

	rec := e.do(http.MethodGet, "/api/tv/vod/stream/movie/"+itoa(movie)+"?token="+ana, "", map[string]string{"Range": "bytes=2-5"})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "2345" || rec.Header().Get("Content-Range") != "bytes 2-5/16" {
		t.Fatalf("range = %d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Range"))
	}
	if len(seen) != 1 || seen[0] != "/movie/1.mp4 bytes=2-5" {
		t.Errorf("upstream saw %q", seen)
	}
	for path, want := range map[string]int{
		"/api/tv/vod/stream/movie/" + itoa(movie) + "?token=wrong": http.StatusUnauthorized,
		"/api/tv/vod/stream/movie/" + itoa(movie):                  http.StatusUnauthorized,
		"/api/tv/vod/stream/movie/9999?token=" + ana:               http.StatusNotFound,
		"/api/tv/vod/stream/series/1?token=" + ana:                 http.StatusNotFound,
	} {
		if rec := e.do(http.MethodGet, path, "", nil); rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestTuneAMovieTakesThePlaylistsPlace(t *testing.T) {
	e := newEnv(t)
	src := e.vodCatalog("http://files")
	src.MaxStreams = 1
	e.s.UpdateSource(src)
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "g", Name: "Globo", Kind: "stream", StreamRef: "http://iptv/g"}})
	globo := mustList(t, e.s)[0]
	e.s.UpdateChannel(globo.ID, "", false)
	ana := e.pairTVAs("ana@example.com", "Sala")
	bob := e.pairTVAs("bob@example.com", "Quarto")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)

	if rec := e.tvPost(ana, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(cat.Titles[0].ID)+`}}`); rec.Code != http.StatusOK {
		t.Fatalf("tune a movie = %d %s", rec.Code, rec.Body)
	}
	rec := e.tvPost(bob, "/api/tv/tune", `{"channelId":`+itoa(globo.ID)+`}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Terra Revolta") {
		t.Errorf("a channel while a movie uses the only place = %d %s", rec.Code, rec.Body)
	}
	if rec := e.tvPost(ana, "/api/tv/tune", `{"vod":{"kind":"movie","id":9999}}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown movie = %d", rec.Code)
	}
}

type fakeInfo struct {
	calls   []string
	urls    []string
	details vodinfo.Details
	found   bool
	err     error
	// TMDB: on, the seasons it knows (series TMDB id 70523), and how often it was asked.
	tmdbOn      bool
	seasons     map[int][]tmdb.Episode
	seasonCalls int
	actor       tmdb.Actor      // the one person TMDB knows (Person)
	collection  tmdb.Collection // the one collection TMDB knows (Collection)
	// SearchPerson: what TMDB finds for any name, its error, and the names asked.
	people      []tmdb.PersonHit
	peopleErr   error
	peopleAsked []string
}

func (f *fakeInfo) Lookup(_ context.Context, kind, name, poster, url string) (vodinfo.Details, bool, error) {
	f.calls = append(f.calls, kind+" "+name+" "+poster)
	f.urls = append(f.urls, url)
	return f.details, f.found, f.err
}

func (f *fakeInfo) TMDBOn() bool { return f.tmdbOn }

func (f *fakeInfo) Season(_ context.Context, tmdbID int64, season int) ([]tmdb.Episode, error) {
	f.seasonCalls++
	eps, ok := f.seasons[season]
	if !f.tmdbOn || tmdbID != 70523 || !ok {
		return nil, tmdb.ErrNotFound
	}
	return eps, nil
}

func TestVODDetailsAreLookedUpOnceAndKept(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	now := time.Unix(1_800_000_000, 0)
	e.srv.Now = func() time.Time { return now }
	info := &fakeInfo{details: vodinfo.Details{Synopsis: "Uma vida.", Genre: "DOCUMENTÁRIO"}, found: true}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	movie, other := cat.Titles[0].ID, cat.Titles[1].ID
	details := func(id int64) map[string]any {
		var d map[string]any
		decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil), &d)
		return d
	}
	if d := details(movie); d["found"] != true || d["synopsis"] != "Uma vida." || d["genre"] != "DOCUMENTÁRIO" {
		t.Fatalf("details = %v", d)
	}
	details(movie)
	if len(info.calls) != 1 || info.calls[0] != "movie Terra Revolta http://l/1" {
		t.Errorf("lookups = %q (kept after the first)", info.calls)
	}
	now = now.Add(31 * 24 * time.Hour)
	details(movie)
	if len(info.calls) != 2 {
		t.Errorf("after 30 days it is looked up again: %q", info.calls)
	}

	info.found, info.details = false, vodinfo.Details{}
	if d := details(other); d["found"] != false {
		t.Errorf("not on the guide = %v", d)
	}
	now = now.Add(6 * 24 * time.Hour)
	details(other)
	if len(info.calls) != 3 {
		t.Errorf("a miss is kept for 7 days: %q", info.calls)
	}
	now = now.Add(2 * 24 * time.Hour)
	info.err = errors.New("guide down")
	if d := details(other); d["found"] != false {
		t.Errorf("guide down = %v", d)
	}
	info.err = nil
	details(other)
	if len(info.calls) != 5 {
		t.Errorf("a failed lookup is not kept: %q", info.calls)
	}
	if rec := e.tvGet(ana, "/api/tv/vod/details?kind=series&id="+itoa(movie), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a movie asked as a series = %d", rec.Code)
	}
	e.srv.VODInfo = nil
	if d := details(9999); d["found"] != nil && d["found"] != false {
		t.Errorf("unknown = %v", d)
	}
}

func TestVODCatalogIsSortedByName(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Zorro", Group: "Filmes | Lançamentos", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Avatar 10", Group: "Filmes | Lançamentos", URL: "http://f/2.mp4"},
		{Kind: "movie", Key: "3", Name: "avatar 2", Group: "Filmes | Lançamentos", URL: "http://f/3.mp4"},
		{Kind: "movie", Key: "4", Name: "Óleo", Group: "Filmes | Ação", URL: "http://f/4.mp4"},
	})
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &got)
	name := map[int64]string{}
	for _, ti := range got.Titles {
		name[ti.ID] = ti.Name
	}
	if len(got.Categories) != 2 || got.Categories[0].Name != "Ação" || got.Categories[1].Name != "Lançamentos" {
		t.Fatalf("categories = %+v, want by name", got.Categories)
	}
	var order []string
	for _, id := range got.Categories[1].IDs {
		order = append(order, name[id])
	}
	if len(order) != 3 || order[0] != "avatar 2" || order[1] != "Avatar 10" || order[2] != "Zorro" {
		t.Errorf("titles = %q, want by name", order)
	}
}

type searchJSON struct {
	Movies []struct {
		ID       int64
		Name     string
		Progress float64
	}
	Series []struct {
		ID   int64
		Name string
	}
}

func TestVODSearchFindsMoviesAndSeriesByEveryWord(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Ação Mortal", Group: "Filmes | Ação", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "A Ação Final", Group: "Filmes | Ação", URL: "http://f/2.mp4"},
		{Kind: "movie", Key: "3", Name: "Duna", Group: "Filmes | Drama", URL: "http://f/3.mp4"},
		{Kind: "series", Key: "10", Name: "Ação em Dobro S01E01", Group: "Series | X", URL: "http://f/10.mp4", Series: "Ação em Dobro", Season: 1, Episode: 1},
	})
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got searchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=acao", nil), &got)
	if len(got.Movies) != 2 || got.Movies[0].Name != "A Ação Final" || got.Movies[1].Name != "Ação Mortal" {
		t.Errorf("movies = %+v (accents and case aside, by name)", got.Movies)
	}
	if len(got.Series) != 1 || got.Series[0].Name != "Ação em Dobro" {
		t.Errorf("series = %+v", got.Series)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=mortal+ACAO", nil), &got)
	if len(got.Movies) != 1 || got.Movies[0].Name != "Ação Mortal" {
		t.Errorf("every word, any order = %+v", got.Movies)
	}
	var none searchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=+", nil), &none)
	if len(none.Movies) != 0 || len(none.Series) != 0 {
		t.Errorf("an empty search finds nothing: %+v", none)
	}
	if rec := e.do(http.MethodGet, "/api/tv/vod/search?q=acao", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestVODSearchSeesANewCatalog(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{{Kind: "movie", Key: "1", Name: "Duna", Group: "G", URL: "http://f/1.mp4"}})
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got searchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=duna", nil), &got)
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "G", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Duna: Parte Dois", Group: "G", URL: "http://f/2.mp4"},
	})
	var again searchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=duna", nil), &again)
	if len(got.Movies) != 1 || len(again.Movies) != 2 {
		t.Errorf("before %d, after the refresh %d (want 1, 2)", len(got.Movies), len(again.Movies))
	}
}

func TestVODSeriesEpisodesCarryTheGuidesRunningTime(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	dark := cat.Titles[0].ID
	e.s.SetVODDetails(dark, true, `{"genre":"Drama","episodes":{"S01E01":"00:37:00"}}`, time.Now())
	var s struct {
		Seasons []struct {
			Season   int
			Episodes []struct {
				Episode  int
				Duration string
			}
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(dark), nil), &s)
	if s.Seasons[1].Episodes[0].Duration != "00:37:00" || s.Seasons[1].Episodes[1].Duration != "" {
		t.Errorf("seasons = %+v", s.Seasons)
	}
}

func TestRecentListsMoviesAndSeriesToo(t *testing.T) {
	e, clock, sala, _, globo, _, _ := clocked(t)
	e.vodCatalog("http://files")
	var movies, series catalogJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/catalog?kind=movie", nil), &movies)
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/catalog?kind=series", nil), &series)
	var dark seriesJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/series/"+itoa(series.Titles[0].ID), nil), &dark)
	ep1, ep2 := dark.Seasons[1].Episodes[0].ID, dark.Seasons[1].Episodes[1].ID
	watchVod := func(kind string, id int64) {
		e.tvPost(sala, "/api/tv/tune", `{"vod":{"kind":"`+kind+`","id":`+itoa(id)+`}}`)
		watchFor(e, clock, sala, 30*time.Second)
	}
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, 30*time.Second)
	watchVod("movie", movies.Titles[0].ID)
	watchVod("episode", ep2)
	watchVod("episode", ep1)
	tune(e, sala, 0, false)

	var plain []int64
	decodeJSON(t, e.tvGet(sala, "/api/tv/recent", nil), &plain)
	if len(plain) != 1 || plain[0] != globo {
		t.Errorf("the old list (apps before 0.33) stays channels only: %v", plain)
	}
	var full []struct {
		ID   int64
		VOD  string
		Name string
	}
	decodeJSON(t, e.tvGet(sala, "/api/tv/recent?full=1", nil), &full)
	if len(full) != 3 || full[0].VOD != "series" || full[0].ID != series.Titles[0].ID || full[0].Name != "Dark" ||
		full[1].VOD != "movie" || full[1].Name != "Terra Revolta" || full[2].VOD != "" || full[2].ID != globo {
		t.Errorf("recent = %+v (newest first; a series once)", full)
	}
}

func TestVODDetailsRepairTheLettersTheGuideLost(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{details: vodinfo.Details{Synopsis: "Uma grande trai??o.", Genre: "A??O, COM?DIA",
		Cast: "Jos? Wilker", URL: "https://guide/movie/x?id=1"}, found: true}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	for range 2 { // asked from the guide, then from what was kept
		var d map[string]any
		decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(cat.Titles[0].ID), nil), &d)
		if d["synopsis"] != "Uma grande traição." || d["genre"] != "AÇÃO, COMÉDIA" || d["cast"] != "José Wilker" ||
			d["url"] != "https://guide/movie/x?id=1" {
			t.Fatalf("details = %v", d)
		}
	}
	data, _, _, _ := e.s.VODDetails(cat.Titles[0].ID)
	if !strings.Contains(data, "trai??o") {
		t.Errorf("the guide's text is kept as it came: %s", data)
	}
}

func TestVODDetailsAskTMDBOnceForAnswersKeptFromBefore(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{details: vodinfo.Details{Synopsis: "Do guia"}, found: true}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	details := func() map[string]any {
		var d map[string]any
		decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(cat.Titles[0].ID), nil), &d)
		return d
	}
	details()
	if len(info.urls) != 1 || info.urls[0] != "http://files/movie/1.mp4" {
		t.Errorf("asked with %q, want the movie's address (the panel's TMDB id)", info.urls)
	}
	info.tmdbOn = true
	info.details = vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR", TMDBID: 438631}
	if d := details(); d["synopsis"] != "Do TMDB" || d["tmdbId"] != float64(438631) {
		t.Errorf("kept from before TMDB: asked again: %v", d)
	}
	details()
	if len(info.calls) != 2 {
		t.Errorf("lookups = %d, want 2 (then it is kept)", len(info.calls))
	}
	info.details = vodinfo.Details{Synopsis: "Do guia", Source: "guide"}
	// A title TMDB did not know (marked "guide") is kept like any other answer.
	var ser catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &ser)
	path := "/api/tv/vod/details?kind=series&id=" + itoa(ser.Titles[0].ID)
	e.tvGet(ana, path, nil)
	e.tvGet(ana, path, nil)
	if len(info.calls) != 3 || info.urls[2] != "" {
		t.Errorf("lookups = %d (urls %q): the series once, without an address", len(info.calls), info.urls)
	}
}

func TestVODSeasonFromTMDBKeptPerSeason(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Em Winden…", Source: "tmdb-pt-BR", TMDBID: 70523},
		seasons: map[int][]tmdb.Episode{1: {{Number: 1, Name: "Segredos", Overview: "Em 2019…", Still: "https://img/s1.jpg", Runtime: 51},
			{Number: 2, Name: "Mentiras"}}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var ser catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &ser)
	dark := itoa(ser.Titles[0].ID)
	season := func(n string) []map[string]any {
		var out []map[string]any
		decodeJSON(t, e.tvGet(ana, "/api/tv/vod/season?id="+dark+"&season="+n, nil), &out)
		return out
	}
	if got := season("1"); len(got) != 0 || info.seasonCalls != 0 {
		t.Errorf("before the series' details are known (no TMDB id): %v, asked %d", got, info.seasonCalls)
	}
	e.tvGet(ana, "/api/tv/vod/details?kind=series&id="+dark, nil)
	got := season("1")
	if len(got) != 2 || got[0]["episode"] != float64(1) || got[0]["name"] != "Segredos" || got[0]["overview"] != "Em 2019…" ||
		got[0]["still"] != "https://img/s1.jpg" || got[0]["runtime"] != float64(51) || got[1]["name"] != "Mentiras" {
		t.Errorf("season 1 = %v", got)
	}
	season("1")
	if info.seasonCalls != 1 {
		t.Errorf("TMDB asked %d times for season 1, want once (then kept)", info.seasonCalls)
	}
	if got := season("7"); len(got) != 0 {
		t.Errorf("a season TMDB lacks = %v, want []", got)
	}
	for path, want := range map[string]int{
		"/api/tv/vod/season?id=" + dark + "&season=x": http.StatusBadRequest,
		"/api/tv/vod/season?id=9999&season=1":         http.StatusNotFound,
	} {
		if rec := e.tvGet(ana, path, nil); rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
	if rec := e.do(http.MethodGet, "/api/tv/vod/season?id="+dark+"&season=1", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	var tvInfo map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/info", nil), &tvInfo)
	if tvInfo["tmdb"] != true {
		t.Errorf("info = %v, want tmdb: true (the TV shows TMDB's credit)", tvInfo)
	}
}

func TestVODDetailsFromTMDBWithoutPeopleAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true,
		details: vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR", People: []vodinfo.Person{{ID: 505710, Name: "Zendaya", Character: "Chani"}}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	id := cat.Titles[0].ID
	// Kept from TMDB before the cast was asked for: no "people".
	if err := e.s.SetVODDetails(id, true, `{"synopsis":"Antigo","source":"tmdb-pt-BR","tmdbId":1}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil), &d)
	people, _ := d["people"].([]any)
	if len(people) != 1 || len(info.calls) != 1 {
		t.Errorf("details = %v, lookups %d: asked again for the cast", d, len(info.calls))
	}
	e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil)
	if len(info.calls) != 1 {
		t.Errorf("lookups = %d, want 1 (then kept)", len(info.calls))
	}
}

func TestSeriesDetailsFromTMDBWithoutYearsAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR",
		People: []vodinfo.Person{}, Years: "2017–2020", SeasonYears: map[int]int{1: 2017, 2: 2019}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	id := cat.Titles[0].ID
	// Kept from TMDB before the years were: "people" but no "years".
	if err := e.s.SetVODDetails(id, true, `{"synopsis":"Antigo","source":"tmdb-pt-BR","tmdbId":1,"people":[]}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=series&id="+itoa(id), nil), &d)
	sy, _ := d["seasonYears"].(map[string]any)
	if d["years"] != "2017–2020" || sy["2"] != float64(2019) || len(info.calls) != 1 {
		t.Errorf("details = %v, lookups %d: asked again for the years", d, len(info.calls))
	}
	e.tvGet(ana, "/api/tv/vod/details?kind=series&id="+itoa(id), nil)
	if len(info.calls) != 1 {
		t.Errorf("lookups = %d, want 1 (then kept)", len(info.calls))
	}
}

func TestDetailsWithACastWithoutActorIDsAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR",
		People: []vodinfo.Person{{ID: 1190668, Name: "Timothée Chalamet", Character: "Paul"}}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	id := cat.Titles[0].ID
	if err := e.s.SetVODDetails(id, true, `{"synopsis":"Antigo","source":"tmdb-pt-BR","years":"","people":[{"name":"Timothée Chalamet"}]}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var d struct {
		People []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"people"`
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil), &d)
	if len(d.People) != 1 || d.People[0].ID != 1190668 || len(info.calls) != 1 {
		t.Errorf("details = %+v, lookups %d: asked again for the actors' ids", d, len(info.calls))
	}
	e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil)
	if len(info.calls) != 1 {
		t.Errorf("lookups = %d, want 1 (then kept)", len(info.calls))
	}
}

func TestDetailsFromTMDBWithoutTrailerAlternativesAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR",
		People: []vodinfo.Person{}, Trailer: "dublado0001", Trailers: []string{"dublado0001", "legendado01"}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	id := cat.Titles[0].ID
	// Kept with one trailer, from before the alternatives were.
	if err := e.s.SetVODDetails(id, true, `{"synopsis":"Antigo","source":"tmdb-pt-BR","years":"","people":[],"trailer":"legendado01"}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil), &d)
	list, _ := d["trailers"].([]any)
	if d["trailer"] != "dublado0001" || len(list) != 2 || len(info.calls) != 1 {
		t.Errorf("details = %v, lookups %d: asked again for the trailers", d, len(info.calls))
	}
	info.details.Trailers = []string{} // none at all: still kept
	e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil)
	if len(info.calls) != 1 {
		t.Errorf("lookups = %d, want 1 (then kept)", len(info.calls))
	}
}

func TestMovieDetailsFromTMDBWithoutTheirCollectionAreAskedAgainOnce(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Do TMDB", Source: "tmdb-pt-BR",
		People: []vodinfo.Person{}, Trailers: []string{}, Collection: &vodinfo.Collection{ID: 726871, Name: "Duna: Coleção"}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	id := cat.Titles[0].ID
	if err := e.s.SetVODDetails(id, true, `{"synopsis":"Antigo","source":"tmdb-pt-BR","years":"","people":[],"trailer":"","trailers":[]}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Collection *struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"collection"`
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil), &d)
	if d.Collection == nil || d.Collection.ID != 726871 || len(info.calls) != 1 {
		t.Errorf("collection = %+v, lookups %d: asked again for it", d.Collection, len(info.calls))
	}
	info.details.Collection = nil // in none: still kept
	e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil)
	if len(info.calls) != 1 {
		t.Errorf("lookups = %d, want 1 (then kept)", len(info.calls))
	}
}

// A title the playlist marks subtitled ("[L]": subtitles in the picture) says so in its
// play answer, so the TV does not turn its own subtitles on over them by itself.
func TestVODPlaySaysWhenTheFileIsSubtitled(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Opus [L]", Group: "Filmes | Drama", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Duna", Group: "Filmes | Ação", URL: "http://f/2.mp4"},
		{Kind: "series", Key: "10", Name: "Dreamland (2026) [L] S01E01", Group: "Series | Novas", URL: "http://f/10.mp4",
			Series: "Dreamland (2026) [L]", Season: 1, Episode: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var movies, series catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &movies)
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &series)
	var s seriesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(series.Titles[0].ID), nil), &s)
	ids := map[string]string{}
	for _, m := range movies.Titles {
		ids[m.Name] = "movie&id=" + itoa(m.ID)
	}
	ids["episode"] = "episode&id=" + itoa(s.Seasons[0].Episodes[0].ID)
	for name, want := range map[string]bool{"Opus": true, "Duna": false, "episode": true} {
		q, ok := ids[name]
		if !ok {
			t.Fatalf("no %s in %+v", name, movies.Titles)
		}
		var play struct{ Subtitled bool }
		decodeJSON(t, e.tvGet(ana, "/api/tv/vod/play?kind="+q, nil), &play)
		if play.Subtitled != want {
			t.Errorf("%s: subtitled = %v, want %v", name, play.Subtitled, want)
		}
	}
}

// A series in a dubbed and an [L] version: the lists show the dubbed one (the [L] one is
// reached from its page's Versão button), each page names the other version, Novidades
// shows the pair once.
func TestSeriesVersions(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "series", Key: "d1", Name: "Dreamland (2026) S01E01", Group: "Series | Novas", URL: "http://f/d1.mp4", Series: "Dreamland (2026)", Season: 1, Episode: 1},
		{Kind: "series", Key: "l1", Name: "Dreamland (2026) [L] S01E01", Group: "Series | Legendadas", URL: "http://f/l1.mp4", Series: "Dreamland (2026) [L]", Season: 1, Episode: 1},
		{Kind: "series", Key: "p1", Name: "Percy [L] S01E01", Group: "Series | Legendadas", URL: "http://f/p1.mp4", Series: "Percy [L]", Season: 1, Episode: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	var names []string
	ids := map[string]int64{}
	for _, ti := range cat.Titles {
		names = append(names, ti.Name)
		ids[ti.Name] = ti.ID
	}
	if strings.Join(names, ",") != "Dreamland (2026),Percy [L]" {
		t.Fatalf("series = %v (the [L] twin left out; an [L] series alone stays)", names)
	}
	for _, c := range cat.Categories {
		for _, id := range c.IDs {
			if _, ok := ids[nameOf(cat, id)]; !ok {
				t.Errorf("category %q lists a hidden series %d", c.Name, id)
			}
		}
	}
	all, _, _ := e.s.VODCatalog("series")
	var leg int64
	for _, ti := range all {
		if ti.Name == "Dreamland (2026) [L]" {
			leg = ti.ID
		}
	}
	var page struct {
		Versions []struct {
			ID        int64
			Subtitled bool
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(ids["Dreamland (2026)"]), nil), &page)
	if len(page.Versions) != 1 || page.Versions[0].ID != leg || !page.Versions[0].Subtitled {
		t.Errorf("dubbed page versions = %+v, want the [L] one %d", page.Versions, leg)
	}
	page.Versions = nil
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(leg), nil), &page)
	if len(page.Versions) != 1 || page.Versions[0].ID != ids["Dreamland (2026)"] || page.Versions[0].Subtitled {
		t.Errorf("[L] page versions = %+v", page.Versions)
	}
	page.Versions = nil
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(ids["Percy [L]"]), nil), &page)
	if len(page.Versions) != 0 {
		t.Errorf("no twin: no versions, got %+v", page.Versions)
	}
	var news struct {
		Series []struct{ Name string }
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/news", nil), &news)
	var newNames []string
	for _, n := range news.Series {
		newNames = append(newNames, n.Name)
	}
	if strings.Join(newNames, ",") != "Dreamland (2026),Percy [L]" && strings.Join(newNames, ",") != "Percy [L],Dreamland (2026)" {
		t.Errorf("news series = %v (the pair once)", newNames)
	}
}

func nameOf(cat catalogJSON, id int64) string {
	for _, t := range cat.Titles {
		if t.ID == id {
			return t.Name
		}
	}
	return ""
}

// 2026-12-21: Continuar assistindo showed "A Linha da Extinção" twice (its [L] and [4K]
// copies were both watched): a film once, on the copy watched last, by its film name.
func TestRecentListsAFilmOnceWhicheverCopiesWereWatched(t *testing.T) {
	e, clock, sala, _, _, _, _ := clocked(t)
	ids := e.oppenheimer()
	watch := func(id int64) {
		e.tvPost(sala, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(id)+`}}`)
		watchFor(e, clock, sala, 30*time.Second)
	}
	watch(ids["Oppenheimer [L]"])
	watch(ids["Alien"])
	watch(ids["Oppenheimer 4K [HDR]"])
	tune(e, sala, 0, false)
	var full []struct {
		ID   int64
		VOD  string
		Name string
	}
	decodeJSON(t, e.tvGet(sala, "/api/tv/recent?full=1", nil), &full)
	if len(full) != 2 || full[0].ID != ids["Oppenheimer 4K [HDR]"] || full[0].Name != "Oppenheimer" || full[1].Name != "Alien" {
		t.Errorf("recent = %+v, want Oppenheimer once (the 4K, watched last; its film name), then Alien", full)
	}
}
