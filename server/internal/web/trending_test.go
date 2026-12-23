package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// trendingInfo is fakeInfo with TMDB's lists: each list by key ("trending movie",
// "trending series", "cinema", "service 8"), how often each was asked, and a switch that
// makes every list fail.
type trendingInfo struct {
	*fakeInfo
	lists     map[string][]tmdb.Listed
	providers []tmdb.Provider
	byID      map[string]vodinfo.Details // "movie 438631" → details
	fail      bool
	hang      bool          // every answer waits until the request gives up (TMDB stalled)
	gate      chan struct{} // non-nil: every answer waits until it is closed
	mu        sync.Mutex
	asked     map[string]int
	since     time.Time // the last OnService's since
	inflight  int
	most      int // the most answers in progress at once
}

// wait is what each answer does first: count it, and hang or wait at the gate.
func (f *trendingInfo) wait(ctx context.Context, key string) error {
	f.mu.Lock()
	f.asked[key]++
	f.inflight++
	if f.inflight > f.most {
		f.most = f.inflight
	}
	gate, hang, fail := f.gate, f.hang, f.fail
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inflight--
		f.mu.Unlock()
	}()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if fail {
		return errors.New("tmdb down")
	}
	return nil
}

func (f *trendingInfo) askedOf(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[key]
}

func newTrendingInfo() *trendingInfo {
	return &trendingInfo{fakeInfo: &fakeInfo{tmdbOn: true}, lists: map[string][]tmdb.Listed{}, asked: map[string]int{},
		byID: map[string]vodinfo.Details{}}
}

func (f *trendingInfo) answer(ctx context.Context, key string) ([]tmdb.Listed, error) {
	if err := f.wait(ctx, key); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists[key], nil
}

func (f *trendingInfo) Trending(ctx context.Context, kind string) ([]tmdb.Listed, error) {
	return f.answer(ctx, "trending "+kind)
}

func (f *trendingInfo) NowPlaying(ctx context.Context) ([]tmdb.Listed, error) {
	return f.answer(ctx, "cinema")
}

func (f *trendingInfo) OnService(ctx context.Context, provider int64, since time.Time) ([]tmdb.Listed, error) {
	f.mu.Lock()
	f.since = since
	f.mu.Unlock()
	return f.answer(ctx, "service "+itoa(provider))
}

func (f *trendingInfo) Providers(ctx context.Context) ([]tmdb.Provider, error) {
	if err := f.wait(ctx, "providers"); err != nil {
		return nil, err
	}
	return f.providers, nil
}

func (f *trendingInfo) ByTMDB(ctx context.Context, kind string, id int64) (vodinfo.Details, error) {
	if err := f.wait(ctx, "details "+kind+" "+itoa(id)); err != nil {
		return vodinfo.Details{}, err
	}
	d, ok := f.byID[kind+" "+itoa(id)]
	if !ok {
		return vodinfo.Details{}, tmdb.ErrNotFound
	}
	return d, nil
}

func (f *trendingInfo) SearchTitles(ctx context.Context, kind, query string) ([]tmdb.Listed, error) {
	return f.answer(ctx, "search "+kind+" "+query)
}

func listed(kind string, id int64, title string, year int) tmdb.Listed {
	return tmdb.Listed{Credit: tmdb.Credit{Kind: kind, TMDBID: id, Title: title, Original: title, Year: year,
		Poster: "http://img/" + itoa(id) + ".jpg"}, Overview: "Sobre " + title, Released: itoa(int64(year)) + "-01-01",
		Card: "http://img/w300/b" + itoa(id) + ".jpg", Backdrop: "http://img/w1280/b" + itoa(id) + ".jpg"}
}

type trendingJSON struct {
	Groups []struct {
		ID, Name string
		Rows     []struct {
			Kind     string
			TMDBID   int64 `json:"tmdbId"`
			Title    string
			Year     int
			Poster   string
			Card     string
			Backdrop string
			Overview string
			Play     *struct {
				Kind   string
				ID     int64
				Locked bool
			}
		}
	}
}

func trendingEnv(t *testing.T) (*env, *trendingInfo, string) {
	e := newEnv(t)
	e.vodCatalog("http://files") // movies Terra Revolta, Duna; series Dark
	f := newTrendingInfo()
	f.lists["trending movie"] = []tmdb.Listed{listed("movie", 438631, "Duna", 2021), listed("movie", 1, "Outro", 2026)}
	f.lists["trending series"] = []tmdb.Listed{listed("series", 70523, "Dark", 2017)}
	f.lists["cinema"] = []tmdb.Listed{listed("movie", 9, "No Cinema", 2026)}
	f.lists["service 8"] = []tmdb.Listed{listed("series", 30, "Série Netflix", 2026)}
	f.lists["service 119"] = []tmdb.Listed{listed("movie", 20, "Filme Prime", 2026)}
	f.providers = []tmdb.Provider{{ID: 8, Name: "Netflix"}, {ID: 119, Name: "Amazon Prime Video"}}
	e.srv.VODInfo = f
	if err := e.s.SetSetting("trending_providers", "119,8"); err != nil {
		t.Fatal(err)
	}
	return e, f, e.pairTVAs("ana@example.com", "Sala")
}

func TestTrendingGroupsInOrderWithWhatPlays(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	var ids []string
	for _, g := range got.Groups {
		ids = append(ids, g.ID+"="+g.Name)
	}
	if strings.Join(ids, ",") != "movies=Filmes em alta,series=Séries em alta,cinema=Nos cinemas,provider-119=Amazon Prime Video,provider-8=Netflix" {
		t.Fatalf("groups = %v", ids)
	}
	movies, _, _ := e.s.VODCatalog("movie")
	duna := got.Groups[0].Rows[0]
	if duna.Kind != "movie" || duna.TMDBID != 438631 || duna.Title != "Duna" || duna.Year != 2021 || duna.Poster != "http://img/438631.jpg" ||
		duna.Overview != "Sobre Duna" || duna.Play == nil || duna.Play.ID != movies[1].ID || duna.Play.Locked ||
		duna.Card != "http://img/w300/b438631.jpg" || duna.Backdrop != "http://img/w1280/b438631.jpg" {
		t.Errorf("Duna = %+v (in the playlist)", duna)
	}
	if got.Groups[0].Rows[1].Play != nil {
		t.Errorf("Outro = %+v (not in the playlist)", got.Groups[0].Rows[1])
	}
	if dark := got.Groups[1].Rows[0]; dark.Play == nil || dark.Play.Kind != "series" {
		t.Errorf("Dark = %+v", dark)
	}
	if want := now.AddDate(0, 0, -180); !f.since.Equal(want) {
		t.Errorf("services since %v, want %v", f.since, want)
	}
}

func TestTrendingKeepsListsSixHours(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusOK {
			t.Fatalf("trending = %d %s", rec.Code, rec.Body)
		}
	}
	if f.asked["trending movie"] != 1 || f.asked["service 8"] != 1 || f.asked["providers"] != 1 {
		t.Fatalf("asked %v; once within 6 h", f.asked)
	}
	now = now.Add(6*time.Hour + time.Minute)
	e.tvGet(ana, "/api/tv/trending", nil)
	e.srv.trending.bg.Wait() // kept lists answer at once; they are asked again in the background
	if f.askedOf("trending movie") != 2 || f.askedOf("cinema") != 2 {
		t.Errorf("asked %v; again after 6 h", f.asked)
	}
}

func TestTrendingKeepsTheLastGoodListWhenTMDBFails(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	e.tvGet(ana, "/api/tv/trending", nil)
	f.fail = true
	now = now.Add(7 * time.Hour)
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	if len(got.Groups) != 5 || got.Groups[4].Name != "Netflix" {
		t.Errorf("groups = %+v; the last good lists", got.Groups)
	}
}

func TestTrendingFailingWithNothingKeptIsAnError(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.fail = true
	if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("trending = %d %s", rec.Code, rec.Body)
	}
}

func TestTrendingWithoutTMDBIs404(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.tmdbOn = false
	if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "no TMDB") {
		t.Errorf("trending = %d %s", rec.Code, rec.Body)
	}
}

func TestTrendingLeavesEmptyGroupsOut(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.lists["cinema"] = nil
	if err := e.s.SetSetting("trending_providers", ""); err != nil {
		t.Fatal(err)
	}
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	if len(got.Groups) != 2 || got.Groups[0].ID != "movies" || got.Groups[1].ID != "series" {
		t.Errorf("groups = %+v", got.Groups)
	}
	if f.asked["providers"] != 0 {
		t.Errorf("providers asked %d times with no service picked", f.asked["providers"])
	}
}

func TestTrendingNeedsTheTVToken(t *testing.T) {
	e, _, _ := trendingEnv(t)
	if rec := e.do(http.MethodGet, "/api/tv/trending", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

type tmdbDetailsJSON struct {
	Found    bool
	Synopsis string
	TMDBID   int64 `json:"tmdbId"`
	Trailers []string
	People   []struct {
		ID   int64
		Name string
	}
	Play *struct {
		Kind   string
		ID     int64
		Locked bool
	}
}

func TestTMDBDetailsAnswersLikeVODDetailsWithPlay(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.byID["movie 438631"] = vodinfo.Details{Synopsis: "Paul…", TMDBID: 438631, Trailers: []string{"abc"},
		People: []vodinfo.Person{{ID: 1190668, Name: "Timothée Chalamet"}}, Source: "tmdb-pt-BR"}
	f.byID["movie 693134"] = vodinfo.Details{Synopsis: "Parte dois", TMDBID: 693134, Source: "tmdb-pt-BR"}
	movies, _, _ := e.s.VODCatalog("movie")
	var got tmdbDetailsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=438631&title=Duna&year=2021", nil), &got)
	if !got.Found || got.Synopsis != "Paul…" || got.TMDBID != 438631 || len(got.Trailers) != 1 || len(got.People) != 1 ||
		got.People[0].ID != 1190668 {
		t.Errorf("details = %+v", got)
	}
	if got.Play == nil || got.Play.Kind != "movie" || got.Play.ID != movies[1].ID {
		t.Errorf("play = %+v; Duna is in the playlist", got.Play)
	}
	var two tmdbDetailsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=693134&title=Duna:+Parte+Dois&year=2024", nil), &two)
	if two.Play != nil || two.Synopsis != "Parte dois" {
		t.Errorf("part two = %+v; not in the playlist", two)
	}
}

func TestTMDBDetailsBadRequest(t *testing.T) {
	e, _, ana := trendingEnv(t)
	for _, q := range []string{"kind=episode&id=1", "kind=movie&id=x", "kind=movie&id=0", "kind=series"} {
		if rec := e.tvGet(ana, "/api/tv/tmdb/details?"+q, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", q, rec.Code)
		}
	}
	if rec := e.do(http.MethodGet, "/api/tv/tmdb/details?kind=movie&id=1", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestTMDBDetailsUnknownIs404(t *testing.T) {
	e, f, ana := trendingEnv(t)
	if rec := e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=5", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown = %d", rec.Code)
	}
	f.tmdbOn = false
	if rec := e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=5", nil); rec.Code != http.StatusNotFound ||
		!strings.Contains(rec.Body.String(), "no TMDB") {
		t.Errorf("off = %d %s", rec.Code, rec.Body)
	}
	f.tmdbOn = true
	f.fail = true
	if rec := e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=6", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("failing = %d", rec.Code)
	}
}

func TestTMDBDetailsKeptSixHours(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	f.byID["series 70523"] = vodinfo.Details{Synopsis: "Winden", TMDBID: 70523}
	e.tvGet(ana, "/api/tv/tmdb/details?kind=series&id=70523", nil)
	e.tvGet(ana, "/api/tv/tmdb/details?kind=series&id=70523", nil)
	if f.asked["details series 70523"] != 1 {
		t.Fatalf("asked %d times within 6 h", f.asked["details series 70523"])
	}
	now = now.Add(6*time.Hour + time.Second)
	e.tvGet(ana, "/api/tv/tmdb/details?kind=series&id=70523", nil)
	e.srv.trending.bg.Wait()
	if f.askedOf("details series 70523") != 2 {
		t.Errorf("asked %d times; again after 6 h", f.asked["details series 70523"])
	}
}

// 2026-12-13 review: TMDB stalled (each request waiting out its timeout) must not keep Em
// alta from answering with what it has, nor make every open wait again.
func TestTrendingAnswersKeptListsAtOnceAndAsksAgainInTheBackground(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	e.tvGet(ana, "/api/tv/trending", nil)
	now = now.Add(7 * time.Hour)
	f.mu.Lock()
	f.gate = make(chan struct{})
	f.lists["trending movie"] = []tmdb.Listed{listed("movie", 77, "Novo", 2026)}
	f.mu.Unlock()
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got) // the gate is shut: kept lists only
	if len(got.Groups) != 5 || got.Groups[0].Rows[0].Title != "Duna" {
		t.Fatalf("groups = %+v; the kept lists at once", got.Groups)
	}
	e.tvGet(ana, "/api/tv/trending", nil)
	close(f.gate)
	e.srv.trending.bg.Wait()
	if n := f.askedOf("trending movie"); n != 2 {
		t.Errorf("trending movie asked %d times; once at first, once in the background", n)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	if got.Groups[0].Rows[0].Title != "Novo" {
		t.Errorf("after the background refresh: %+v", got.Groups[0].Rows)
	}
}

func TestTrendingAsksTheListsAtOnceWithinADeadline(t *testing.T) {
	e, f, ana := trendingEnv(t)
	old := trendingWait
	trendingWait = 300 * time.Millisecond
	t.Cleanup(func() { trendingWait = old })
	f.hang = true
	start := time.Now()
	if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("stalled = %d", rec.Code)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v; the lists are asked at once, under one deadline", took)
	}
	if f.most < 3 {
		t.Errorf("at most %d lists asked at once", f.most)
	}
}

func TestTrendingWaitsBeforeAskingAgainAfterAFailure(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	f.fail = true
	e.tvGet(ana, "/api/tv/trending", nil)
	e.tvGet(ana, "/api/tv/trending", nil)
	if n := f.askedOf("trending movie"); n != 1 {
		t.Fatalf("asked %d times within a minute of a failure", n)
	}
	f.mu.Lock()
	f.fail = false
	f.mu.Unlock()
	now = now.Add(trendingRetry + time.Second)
	if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusOK {
		t.Errorf("after the wait = %d", rec.Code)
	}
}

func TestTMDBDetailsKeepOnlyFreshEntries(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	f.byID["movie 1"] = vodinfo.Details{Synopsis: "um"}
	f.byID["movie 2"] = vodinfo.Details{Synopsis: "dois"}
	e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=1", nil)
	now = now.Add(7 * time.Hour)
	e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=2", nil)
	e.srv.trending.mu.Lock()
	_, kept := e.srv.trending.entries["details movie 1"]
	e.srv.trending.mu.Unlock()
	if kept {
		t.Error("an entry 7 h old is dropped when another is kept")
	}
}

// 2026-12-13 (on the TV: "Não foi possível carregar Em alta"): a request that ran out of
// time is not TMDB failing: it must not keep the next opens from getting the lists, and the
// lists keep coming in the background for them.
func TestTrendingARequestOutOfTimeIsNotRememberedAsAFailure(t *testing.T) {
	e, f, ana := trendingEnv(t)
	old := trendingWait
	trendingWait = 200 * time.Millisecond
	t.Cleanup(func() { trendingWait = old })
	f.mu.Lock()
	f.gate = make(chan struct{})
	f.mu.Unlock()
	if rec := e.tvGet(ana, "/api/tv/trending", nil); rec.Code != http.StatusBadGateway {
		t.Fatalf("out of time = %d", rec.Code)
	}
	close(f.gate) // TMDB answers now: the fetch the request started goes on in the background
	e.srv.trending.bg.Wait()
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	if len(got.Groups) != 5 {
		t.Errorf("next open = %+v; the lists fetched meanwhile", got.Groups)
	}
}

func TestTrendingFailuresAreLogged(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.fail = true
	e.tvGet(ana, "/api/tv/trending", nil)
	var lines []string
	for _, l := range e.srv.Logs.List(logs.Filter{}) {
		lines = append(lines, l.Message)
	}
	if all := strings.Join(lines, "\n"); !strings.Contains(all, "Em alta") || !strings.Contains(all, "tmdb down") {
		t.Errorf("logs = %s", all)
	}
}

// Filmes em alta shows only films already released (TMDB's release date today or before);
// films announced for later, or with no date, are left out. The other lists are as TMDB has them.
func TestTrendingMoviesOnlyReleased(t *testing.T) {
	e, f, ana := trendingEnv(t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	soon := listed("movie", 500, "Avatar 3", 2026)
	soon.Released = "2026-12-19"
	today := listed("movie", 501, "Hoje", 2026)
	today.Released = "2026-12-13"
	undated := listed("movie", 502, "Sem Data", 0)
	undated.Released = ""
	f.mu.Lock()
	f.lists["trending movie"] = []tmdb.Listed{listed("movie", 438631, "Duna", 2021), soon, today, undated}
	f.lists["trending series"] = []tmdb.Listed{undated}
	f.mu.Unlock()
	var got trendingJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/trending", nil), &got)
	var titles []string
	for _, r := range got.Groups[0].Rows {
		titles = append(titles, r.Title)
	}
	if got.Groups[0].ID != "movies" || strings.Join(titles, ",") != "Duna,Hoje" {
		t.Errorf("Filmes em alta = %v, want Duna,Hoje", titles)
	}
	if got.Groups[1].ID != "series" || len(got.Groups[1].Rows) != 1 {
		t.Errorf("series untouched: %+v", got.Groups[1])
	}
}
