package web

import (
	"net/http"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"
)

type tmdbSearchJSON struct {
	Movies, Series []struct {
		Kind   string
		TMDBID int64 `json:"tmdbId"`
		Title  string
		Year   int
		Poster string
		Card   string
		Play   *struct {
			Kind   string
			ID     int64
			Locked bool
		}
	}
}

func titlesOf(rows []struct {
	Kind   string
	TMDBID int64 `json:"tmdbId"`
	Title  string
	Year   int
	Poster string
	Card   string
	Play   *struct {
		Kind   string
		ID     int64
		Locked bool
	}
}) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return strings.Join(out, ",")
}

func TestTMDBSearchFindsWhatThePlaylistLacks(t *testing.T) {
	e, f, ana := trendingEnv(t) // the playlist has Duna (2021) and the series Dark
	f.lists["search movie duna"] = []tmdb.Listed{listed("movie", 438631, "Duna", 2021), listed("movie", 693134, "Duna: Parte Dois", 2024),
		listed("movie", 841, "Dunas Errantes", 1984)}
	f.lists["search series duna"] = []tmdb.Listed{listed("series", 90228, "Duna: A Profecia", 2024)}
	var got tmdbSearchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/search?q=+duna+", nil), &got)
	if titlesOf(got.Movies) != "Duna: Parte Dois,Dunas Errantes" || got.Movies[1].Year != 1984 {
		t.Errorf("movies = %+v; the playlist's Duna (2021) is in its own results", got.Movies)
	}
	two := got.Movies[0]
	if two.Kind != "movie" || two.TMDBID != 693134 || two.Poster != "http://img/693134.jpg" || two.Card != "http://img/w300/b693134.jpg" ||
		two.Play != nil {
		t.Errorf("part two = %+v", two)
	}
	if titlesOf(got.Series) != "Duna: A Profecia" || got.Series[0].Kind != "series" {
		t.Errorf("series = %+v", got.Series)
	}
}

func TestTMDBSearchKeepsTitlesBlockedHereLocked(t *testing.T) {
	l := newLockedEnv(t) // Duna is blocked on Sala
	f := newTrendingInfo()
	f.lists["search movie duna"] = []tmdb.Listed{listed("movie", 438631, "Duna", 2021)}
	l.srv.VODInfo = f
	var got tmdbSearchJSON
	decodeJSON(t, l.tvGet(l.sala, "/api/tv/tmdb/search?q=duna", nil), &got)
	if len(got.Movies) != 1 || got.Movies[0].Play == nil || !got.Movies[0].Play.Locked || got.Movies[0].Play.ID != l.duna {
		t.Errorf("movies = %+v; blocked here, the playlist's search leaves it out: offered after the PIN", got.Movies)
	}
}

func TestTMDBSearchListsTenOfEachKind(t *testing.T) {
	e, f, ana := trendingEnv(t)
	var many []tmdb.Listed
	for i := int64(1); i <= 15; i++ {
		many = append(many, listed("movie", 1000+i, "Filme "+itoa(i), 2020))
	}
	f.lists["search movie filme"] = many
	var got tmdbSearchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/search?q=filme", nil), &got)
	if len(got.Movies) != 10 || got.Movies[0].Title != "Filme 1" || got.Series == nil {
		t.Errorf("movies = %d, first %+v; series %v", len(got.Movies), got.Movies, got.Series)
	}
}

func TestTMDBSearchWithOneKindFailingAnswersTheOther(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.lists["search movie dark"] = []tmdb.Listed{listed("movie", 7, "Dark Night", 2016)}
	var got tmdbSearchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/search?q=dark", nil), &got)
	if titlesOf(got.Movies) != "Dark Night" || len(got.Series) != 0 {
		t.Errorf("got %+v", got)
	}
	f.fail = true
	if rec := e.tvGet(ana, "/api/tv/tmdb/search?q=outra", nil); rec.Code != http.StatusBadGateway {
		t.Errorf("TMDB down = %d, want 502", rec.Code)
	}
}

func TestTMDBSearchShortQueryOrNoTMDBFindsNothing(t *testing.T) {
	e, f, ana := trendingEnv(t)
	var got tmdbSearchJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/search?q=+d+", nil), &got)
	if got.Movies == nil || got.Series == nil || len(got.Movies)+len(got.Series) != 0 || f.askedOf("search movie d") != 0 {
		t.Errorf("one letter = %+v (asked %d)", got, f.askedOf("search movie d"))
	}
	f.tmdbOn = false
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/search?q=duna", nil), &got)
	if len(got.Movies)+len(got.Series) != 0 || f.askedOf("search movie duna") != 0 {
		t.Errorf("TMDB off = %+v", got)
	}
	if rec := e.do(http.MethodGet, "/api/tv/tmdb/search?q=duna", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestTMDBDetailsSayWhereToWatch(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.byID["movie 693134"] = vodinfo.Details{Synopsis: "Parte dois", TMDBID: 693134,
		Where: &vodinfo.Where{Stream: []vodinfo.Service{{Name: "HBO Max", Logo: "http://img/m.png"}}, Free: []vodinfo.Service{},
			Rent: []vodinfo.Service{{Name: "Apple TV"}}, Buy: []vodinfo.Service{}}}
	var got struct {
		Where *struct {
			Stream, Rent []struct{ Name, Logo string }
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=693134&title=Duna:+Parte+Dois&year=2024", nil), &got)
	if got.Where == nil || len(got.Where.Stream) != 1 || got.Where.Stream[0].Name != "HBO Max" || got.Where.Stream[0].Logo != "http://img/m.png" ||
		len(got.Where.Rent) != 1 {
		t.Errorf("where = %+v", got.Where)
	}
}
