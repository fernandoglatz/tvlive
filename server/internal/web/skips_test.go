package web

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/introdb"
	"fernandoglatz/tvlive/internal/subtitles"
)

// fakeIntros is TheIntroDB: segments by movie TMDB id or "series/season/episode".
type fakeIntros struct {
	movies   map[int64]introdb.Segments
	episodes map[string]introdb.Segments
	err      error
	calls    []string
}

func (f *fakeIntros) Movie(_ context.Context, id int64) (introdb.Segments, error) {
	f.calls = append(f.calls, "movie "+itoa(id))
	if f.err != nil {
		return introdb.Segments{}, f.err
	}
	s, ok := f.movies[id]
	if !ok {
		return introdb.Segments{}, introdb.ErrNotFound
	}
	return s, nil
}

func (f *fakeIntros) Episode(_ context.Context, series int64, season, episode int) (introdb.Segments, error) {
	key := itoa(series) + "/" + itoa(int64(season)) + "/" + itoa(int64(episode))
	f.calls = append(f.calls, "episode "+key)
	if f.err != nil {
		return introdb.Segments{}, f.err
	}
	s, ok := f.episodes[key]
	if !ok {
		return introdb.Segments{}, introdb.ErrNotFound
	}
	return s, nil
}

type skipsJSON struct {
	Intro, Recap *struct{ Start, End float64 }
	Credits      *float64
	Source       string
}

func getSkips(t *testing.T, e *env, token, kind string, id int64) skipsJSON {
	t.Helper()
	rec := e.tvGet(token, "/api/tv/vod/skips?kind="+kind+"&id="+itoa(id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("skips = %d %s", rec.Code, rec.Body.String())
	}
	var s skipsJSON
	decodeJSON(t, rec, &s)
	return s
}

func TestVODSkipsFromTheIntroDBAreKept(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	intros := &fakeIntros{movies: map[int64]introdb.Segments{438631: {
		Intro: &introdb.Range{Start: 0, End: 38}, Credits: &introdb.Range{Start: 8000}}}}
	e.srv.Intros = intros
	e.s.SetVODDetails(duna, true, `{"source":"tmdb-pt-BR","tmdbId":438631,"people":[]}`, e.srv.now())

	if rec := e.do(http.MethodGet, "/api/tv/vod/skips?kind=movie&id="+itoa(duna), "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/vod/skips?kind=series&id=1", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a series = %d", rec.Code)
	}
	s := getSkips(t, e, ana, "movie", duna)
	if s.Source != "theintrodb" || s.Intro == nil || s.Intro.Start != 0 || s.Intro.End != 38 || s.Recap != nil ||
		s.Credits == nil || *s.Credits != 8000 {
		t.Fatalf("skips = %+v", s)
	}
	bia := e.pairTVAs("bia@example.com", "Quarto")
	getSkips(t, e, bia, "movie", duna)
	if len(intros.calls) != 1 || intros.calls[0] != "movie 438631" || len(subs.searches) != 0 {
		t.Errorf("asked %v, subtitles searched %d times (kept after the first; no subtitle needed)", intros.calls, len(subs.searches))
	}
}

const srtDark = `1
00:00:05,000 --> 00:00:30,000
Cena de abertura

2
00:01:20,000 --> 00:01:25,000
Depois do tema

3
00:45:00,000 --> 00:45:04,000
Última fala
`

func darkEpisode2(t *testing.T, e *env, ana string) int64 {
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	var s seriesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(cat.Titles[0].ID), nil), &s)
	e.s.SetVODDetails(cat.Titles[0].ID, true, `{"source":"tmdb-pt-BR","tmdbId":70523,"people":[]}`, e.srv.now())
	return s.Seasons[1].Episodes[1].ID
}

func TestVODSkipsFromTheSubtitleWhenTheIntroDBHasNothing(t *testing.T) {
	e, subs, ana, _ := subsEnv(t)
	intros := &fakeIntros{}
	e.srv.Intros = intros
	subs.options["Dark"] = []subtitles.Option{{Lang: "en", Release: "Dark.S01E02", URL: "/dark"}}
	subs.files["/dark"] = srtDark
	ep2 := darkEpisode2(t, e, ana)
	if err := e.s.SetVODMedia("episode", ep2, "h264", 50*60); err != nil {
		t.Fatal(err)
	}
	s := getSkips(t, e, ana, "episode", ep2)
	if len(intros.calls) != 1 || intros.calls[0] != "episode 70523/1/2" {
		t.Errorf("TheIntroDB asked %v", intros.calls)
	}
	if s.Source != "subtitles" || s.Intro == nil || s.Intro.Start != 30 || s.Intro.End != 80 || s.Credits == nil || *s.Credits != 2704 {
		t.Errorf("skips = %+v (intro 30–80 between the lines; credits after the last, at 45:04)", s)
	}
}

func TestVODSkipsWithNothingFoundAreAskedAgainADayLater(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	subs.options = map[string][]subtitles.Option{}
	intros := &fakeIntros{}
	e.srv.Intros = intros
	now := time.Unix(1_800_000_000, 0)
	e.srv.Now = func() time.Time { return now }
	s := getSkips(t, e, ana, "movie", duna)
	if s.Source != "" || s.Intro != nil || s.Recap != nil || s.Credits != nil {
		t.Errorf("nothing = %+v", s)
	}
	if len(intros.calls) != 0 {
		t.Errorf("TheIntroDB asked %v without a TMDB id", intros.calls)
	}
	searched := len(subs.searches)
	now = now.Add(12 * time.Hour)
	getSkips(t, e, ana, "movie", duna)
	if len(subs.searches) != searched {
		t.Errorf("asked again within the day")
	}
	now = now.Add(13 * time.Hour)
	e.srv.subs.searches = nil // SubDL's answer is remembered apart (6 h)
	getSkips(t, e, ana, "movie", duna)
	if len(subs.searches) != searched+1 {
		t.Errorf("searches = %d, want one more a day later", len(subs.searches))
	}
}

func TestVODSkipsAFailureIsNotKept(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	subs.searchErr = errors.New("subdl down")
	intros := &fakeIntros{err: errors.New("introdb down")}
	e.srv.Intros = intros
	e.s.SetVODDetails(duna, true, `{"source":"tmdb-pt-BR","tmdbId":438631,"people":[]}`, e.srv.now())
	s := getSkips(t, e, ana, "movie", duna)
	if s.Source != "" || s.Credits != nil {
		t.Errorf("skips = %+v", s)
	}
	intros.err = nil
	intros.movies = map[int64]introdb.Segments{438631: {Credits: &introdb.Range{Start: 9000}}}
	s = getSkips(t, e, ana, "movie", duna)
	if s.Source != "theintrodb" || s.Credits == nil || *s.Credits != 9000 {
		t.Errorf("after the failure = %+v (asked again, not the failure kept)", s)
	}
}
