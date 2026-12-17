package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"
)

func (f *fakeInfo) Person(_ context.Context, id int64) (tmdb.Actor, error) {
	if f.actor.ID != id {
		return tmdb.Actor{}, tmdb.ErrNotFound
	}
	return f.actor, nil
}

type personJSON struct {
	Name, Photo, Birthday, Deathday, Place, Bio string
	Age                                         int
	Credits                                     []struct {
		Kind, Title, Character string
		Year                   int
		Play                   *struct {
			Kind string
			ID   int64
		}
	}
}

func TestTVPersonListsTheCreditsAndWhichOnesPlay(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files") // movies Terra Revolta, Duna; series Dark
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return at }
	info := &fakeInfo{tmdbOn: true, actor: tmdb.Actor{ID: 1190668, Name: "Timothée Chalamet", Birthday: "1995-12-27",
		Place: "Manhattan", Bio: "Ator.", Credits: []tmdb.Credit{
			{Kind: "series", TMDBID: 70523, Title: "Dark", Original: "Dark", Year: 2017, Character: "Jonas"},
			{Kind: "movie", TMDBID: 157336, Title: "Interestelar", Original: "Interstellar", Year: 2014},
			{Kind: "movie", TMDBID: 438631, Title: "Duna: Parte Um", Original: "Dune", Year: 2021, Character: "Paul"},
			{Kind: "movie", TMDBID: 1, Title: "Terra Revolta", Original: "Terra Revolta", Year: 2020},
		}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")
	movies, _, _ := e.s.VODCatalog("movie")
	series, _, _ := e.s.VODCatalog("series")
	terra, duna, dark := movies[0].ID, movies[1].ID, series[0].ID
	// Duna's TMDB id is known from its details (its playlist name differs from TMDB's).
	e.s.SetVODDetails(duna, true, `{"synopsis":"x","source":"tmdb-pt-BR","tmdbId":438631,"people":[]}`, at)

	if rec := e.do(http.MethodGet, "/api/tv/person?id=1190668", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/person?id=abc", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/person?id=5", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown person = %d", rec.Code)
	}
	var p personJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/person?id=1190668", nil), &p)
	if p.Name != "Timothée Chalamet" || p.Birthday != "27/12/1995" || p.Age != 30 || p.Place != "Manhattan" || p.Bio != "Ator." {
		t.Errorf("person = %+v", p)
	}
	if len(p.Credits) != 4 {
		t.Fatalf("credits = %+v (the whole filmography)", p.Credits)
	}
	plays := map[string]int64{}
	for _, c := range p.Credits {
		if c.Play != nil {
			plays[c.Title] = c.Play.ID
		}
	}
	if plays["Dark"] != dark || plays["Duna: Parte Um"] != duna || plays["Terra Revolta"] != terra || plays["Interestelar"] != 0 {
		t.Errorf("playable = %v (Dark and Terra Revolta by name, Duna by its TMDB id, Interestelar not here)", plays)
	}
	if p.Credits[0].Play == nil || p.Credits[0].Play.Kind != "series" {
		t.Errorf("Dark plays as a series: %+v", p.Credits[0].Play)
	}
	// Blocked on this TV: listed, but not offered.
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Series = map[string]bool{"Series | Netflix": true}
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	p = personJSON{}
	decodeJSON(t, e.tvGet(ana, "/api/tv/person?id=1190668", nil), &p)
	if p.Credits[0].Title != "Dark" || p.Credits[0].Play != nil {
		t.Errorf("a blocked series = %+v", p.Credits[0])
	}
}

func TestTVPersonAgeAtDeath(t *testing.T) {
	e := newEnv(t)
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, actor: tmdb.Actor{ID: 7, Name: "Heath Ledger", Birthday: "1979-04-04", Deathday: "2008-01-22"}}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var p personJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/person?id=7", nil), &p)
	if p.Age != 28 || p.Deathday != "22/01/2008" {
		t.Errorf("person = %+v (age at death)", p)
	}
	_ = store.ErrNotFound
}

func (f *fakeInfo) Collection(_ context.Context, id int64) (tmdb.Collection, error) {
	if f.collection.ID != id {
		return tmdb.Collection{}, tmdb.ErrNotFound
	}
	return f.collection, nil
}

func TestTVCollectionListsItsFilmsAndWhichOnesPlay(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files") // movies Terra Revolta, Duna
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, collection: tmdb.Collection{ID: 726871, Name: "Duna: Coleção", Overview: "A saga.",
		Poster: "http://img/c.jpg", Parts: []tmdb.Credit{
			{Kind: "movie", TMDBID: 438631, Title: "Duna", Original: "Dune", Year: 2021},
			{Kind: "movie", TMDBID: 693134, Title: "Duna: Parte Dois", Original: "Dune: Part Two", Year: 2024},
		}}}
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.do(http.MethodGet, "/api/tv/collection?id=726871", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/collection?id=x", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/collection?id=5", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown = %d", rec.Code)
	}
	var got struct {
		Name, Overview, Poster string
		Films                  []struct {
			Title string
			Year  int
			Play  *struct {
				Kind string
				ID   int64
			}
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/collection?id=726871", nil), &got)
	movies, _, _ := e.s.VODCatalog("movie")
	if got.Name != "Duna: Coleção" || got.Overview != "A saga." || got.Poster != "http://img/c.jpg" || len(got.Films) != 2 {
		t.Fatalf("collection = %+v", got)
	}
	if got.Films[0].Play == nil || got.Films[0].Play.ID != movies[1].ID || got.Films[1].Play != nil {
		t.Errorf("films = %+v (Duna plays by name; Part Two is not here)", got.Films)
	}
}

// The playlist has Dune (1984) known as TMDB 841 and Dune (2021) only by its name's year
// (2026-12-10: Duna: Parte 1 in the film series played the 1984 film).
func TestCollectionMatchesByNameOnlyTitlesThatCanBeThatFilm(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "G", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Duna [L] (2021)", Group: "G", URL: "http://f/2.mp4"},
		{Kind: "movie", Key: "3", Name: "Duna: Parte Dois", Group: "G", URL: "http://f/3.mp4"},
	})
	movies, _, _ := e.s.VODCatalog("movie")
	ids := map[string]int64{}
	for _, m := range movies {
		ids[m.Name] = m.ID
	}
	if err := e.s.SetVODDetails(ids["Duna"], true, `{"found":true,"tmdbId":841,"released":"14/12/1984"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, collection: tmdb.Collection{ID: 726871, Name: "Duna: Coleção", Parts: []tmdb.Credit{
		{Kind: "movie", TMDBID: 841, Title: "Duna", Original: "Dune", Year: 1984},
		{Kind: "movie", TMDBID: 438631, Title: "Duna", Original: "Dune", Year: 2021},
		{Kind: "movie", TMDBID: 693134, Title: "Duna: Parte Dois", Original: "Dune: Part Two", Year: 2024},
	}}}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got struct {
		Films []struct {
			Year int
			Play *struct{ ID int64 }
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/collection?id=726871", nil), &got)
	want := map[int]int64{1984: ids["Duna"], 2021: ids["Duna [L] (2021)"], 2024: ids["Duna: Parte Dois"]}
	for _, f := range got.Films {
		if f.Play == nil || f.Play.ID != want[f.Year] {
			t.Errorf("%d plays %+v, want title %d", f.Year, f.Play, want[f.Year])
		}
	}
}

func TestCreditsCarryTheirTMDBID(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, actor: tmdb.Actor{ID: 7, Name: "A", Credits: []tmdb.Credit{
		{Kind: "movie", TMDBID: 693134, Title: "Duna: Parte Dois", Year: 2024}}},
		collection: tmdb.Collection{ID: 9, Name: "C", Parts: []tmdb.Credit{{Kind: "movie", TMDBID: 693134, Title: "Duna: Parte Dois", Year: 2024}}}}
	ana := e.pairTVAs("ana@example.com", "Sala")
	for _, path := range []string{"/api/tv/person?id=7", "/api/tv/collection?id=9"} {
		rec := e.tvGet(ana, path, nil)
		if !strings.Contains(rec.Body.String(), `"tmdbId":693134`) {
			t.Errorf("%s = %s; each credit carries its TMDB id (for its info page)", path, rec.Body)
		}
	}
}
