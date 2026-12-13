package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/tmdb"
)

func (f *fakeInfo) SearchPerson(_ context.Context, q string) ([]tmdb.PersonHit, error) {
	f.peopleAsked = append(f.peopleAsked, q)
	if !f.tmdbOn {
		return nil, nil
	}
	return f.people, f.peopleErr
}

type actorsJSON struct {
	Actors []struct {
		ID     int64
		Name   string
		Photo  string
		Titles int
	}
}

// castCatalog: the test catalog (movies Terra Revolta, Duna; series Dark) with casts kept:
// Bruno Garcia in both movies (his photo only in Duna's), Álvaro Ortiz in Terra Revolta
// next to an actor without a TMDB id, Louis Hofmann in Dark.
func castCatalog(t *testing.T, e *env) {
	e.vodCatalog("http://files")
	movies, _, _ := e.s.VODCatalog("movie")
	series, _, _ := e.s.VODCatalog("series")
	at := time.Now()
	for id, data := range map[int64]string{
		movies[0].ID: `{"source":"tmdb-pt-BR","people":[{"id":10,"name":"Bruno Garcia"},{"id":11,"name":"Álvaro Ortiz","photo":"a.jpg"},{"name":"Sem Id"}]}`,
		movies[1].ID: `{"source":"tmdb-pt-BR","people":[{"id":10,"name":"Bruno Garcia","photo":"b.jpg"}]}`,
		series[0].ID: `{"source":"tmdb-pt-BR","people":[{"id":20,"name":"Louis Hofmann","character":"Jonas"}]}`,
	} {
		if err := e.s.SetVODDetails(id, true, data, at); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTVActorsListsTheKeptCastOnce(t *testing.T) {
	e := newEnv(t)
	castCatalog(t, e)
	e.srv.VODInfo = &fakeInfo{tmdbOn: true}
	ana := e.pairTVAs("ana@example.com", "Sala")

	if rec := e.do(http.MethodGet, "/api/tv/actors", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	var a actorsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/actors", nil), &a)
	got := ""
	for _, x := range a.Actors {
		got += strconv.FormatInt(x.ID, 10) + " " + x.Name + " " + x.Photo + " " + strconv.Itoa(x.Titles) + "|"
	}
	if want := "11 Álvaro Ortiz a.jpg 1|10 Bruno Garcia b.jpg 2|20 Louis Hofmann  1|"; got != want {
		t.Errorf("actors = %q, want %q (by name ignoring accents; once each, with a photo from any title; no id: left out)", got, want)
	}

	// Dark blocked on this TV: its actors are not listed there.
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Series = map[string]bool{"Series | Netflix": true}
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	a = actorsJSON{}
	decodeJSON(t, e.tvGet(ana, "/api/tv/actors", nil), &a)
	if len(a.Actors) != 2 || a.Actors[1].Name != "Bruno Garcia" {
		t.Errorf("actors with Dark blocked = %+v", a.Actors)
	}
}

func TestTVActorsWithoutTMDB(t *testing.T) {
	e := newEnv(t)
	castCatalog(t, e)
	e.srv.VODInfo = &fakeInfo{}
	ana := e.pairTVAs("ana@example.com", "Sala")
	if rec := e.tvGet(ana, "/api/tv/actors", nil); rec.Code != http.StatusNotFound {
		t.Errorf("TMDB off = %d (no actor page to open)", rec.Code)
	}
}

func TestTVActorsWithNothingKept(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{tmdbOn: true}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var a actorsJSON
	rec := e.tvGet(ana, "/api/tv/actors", nil)
	decodeJSON(t, rec, &a)
	if rec.Code != http.StatusOK || a.Actors == nil || len(a.Actors) != 0 {
		t.Errorf("nothing kept = %d %s", rec.Code, rec.Body.String())
	}
}

func TestTVActorsSearchPutsKnownActorsFirst(t *testing.T) {
	e := newEnv(t)
	castCatalog(t, e)
	info := &fakeInfo{tmdbOn: true, people: []tmdb.PersonHit{{ID: 30, Name: "Bruna Ninguém"}, {ID: 10, Name: "Bruno Garcia", Photo: "t.jpg"}}}
	e.srv.VODInfo = info
	ana := e.pairTVAs("ana@example.com", "Sala")

	if rec := e.do(http.MethodGet, "/api/tv/actors/search?q=brun", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	var a actorsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/actors/search?q=brun", nil), &a)
	if len(a.Actors) != 2 || a.Actors[0].ID != 10 || a.Actors[0].Titles != 2 || a.Actors[0].Photo != "t.jpg" ||
		a.Actors[1].ID != 30 || a.Actors[1].Titles != 0 {
		t.Errorf("found = %+v (in the playlist first, with their count)", a.Actors)
	}
	if len(info.peopleAsked) != 1 || info.peopleAsked[0] != "brun" {
		t.Errorf("asked TMDB %q", info.peopleAsked)
	}

	a = actorsJSON{}
	decodeJSON(t, e.tvGet(ana, "/api/tv/actors/search?q=+", nil), &a)
	if a.Actors == nil || len(a.Actors) != 0 || len(info.peopleAsked) != 1 {
		t.Errorf("blank query = %+v, asked %q (TMDB not asked)", a.Actors, info.peopleAsked)
	}

	many := []tmdb.PersonHit{}
	for i := 1; i <= 25; i++ {
		many = append(many, tmdb.PersonHit{ID: int64(100 + i), Name: "Ator " + strconv.Itoa(i)})
	}
	info.people = many
	a = actorsJSON{}
	decodeJSON(t, e.tvGet(ana, "/api/tv/actors/search?q=ator", nil), &a)
	if len(a.Actors) != 20 || a.Actors[0].ID != 101 {
		t.Errorf("found %d (at most 20, in TMDB's order)", len(a.Actors))
	}

	info.peopleErr = errors.New("tmdb down")
	if rec := e.tvGet(ana, "/api/tv/actors/search?q=ator", nil); rec.Code != http.StatusInternalServerError {
		t.Errorf("TMDB failing = %d", rec.Code)
	}
}

func TestTVActorsSearchWithoutTMDBFindsNobody(t *testing.T) {
	e := newEnv(t)
	castCatalog(t, e)
	e.srv.VODInfo = &fakeInfo{}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var a actorsJSON
	rec := e.tvGet(ana, "/api/tv/actors/search?q=bruno", nil)
	decodeJSON(t, rec, &a)
	if rec.Code != http.StatusOK || a.Actors == nil || len(a.Actors) != 0 {
		t.Errorf("TMDB off = %d %s (Buscar keeps working)", rec.Code, rec.Body.String())
	}
}
