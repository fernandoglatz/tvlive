package details

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// fakeTMDB serves a few titles; overviews per language come from the maps (missing: "").
type fakeTMDB struct {
	movieOverview map[string]string // language → overview of movie 438631
	tvOverview    map[string]string // language → overview of series 70523
	fail          int               // answer this HTTP status to everything (0: no)
	asked         []string
}

func (f *fakeTMDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("language")
	f.asked = append(f.asked, r.URL.Path+" "+lang+" "+r.URL.Query().Get("query"))
	if f.fail != 0 {
		w.WriteHeader(f.fail)
		return
	}
	switch r.URL.Path {
	case "/movie/438631":
		w.Write([]byte(`{"id":438631,"title":"Duna","original_title":"Dune","overview":"` + f.movieOverview[lang] +
			`","genres":[{"name":"Ficção científica"}],"release_date":"2021-10-21","runtime":155,"poster_path":"/p.jpg",
			"backdrop_path":"/b.jpg","vote_average":7.8,"credits":{"cast":[{"name":"Zendaya","character":"Chani","profile_path":"/z.jpg"},
			{"name":"A"},{"name":"B"},{"name":"C"},{"name":"D"},{"name":"E"},{"name":"F"},{"name":"G"},{"name":"H"}],
			"crew":[{"job":"Director","name":"Denis Villeneuve"}]},
			"watch/providers":{"results":{"BR":{"link":"https://www.themoviedb.org/movie/438631/watch?locale=BR",
				"flatrate":[{"provider_id":8,"provider_name":"Netflix","logo_path":"/n.jpg","display_priority":0}],
				"rent":[{"provider_id":2,"provider_name":"Apple TV","logo_path":"/a.jpg","display_priority":4}]}}}}`))
	case "/search/movie":
		w.Write([]byte(`{"results":[{"id":999,"title":"Duna Antiga","original_title":"Dune","release_date":"1984-12-14"},
			{"id":438631,"title":"Duna","original_title":"Dune","release_date":"2021-10-21"}]}`))
	case "/search/tv":
		if strings.Contains(r.URL.Query().Get("query"), "Nada") {
			w.Write([]byte(`{"results":[]}`))
			return
		}
		w.Write([]byte(`{"results":[{"id":70523,"name":"Dark","original_name":"Dark","first_air_date":"2017-12-01"}]}`))
	case "/tv/70523/season/1":
		ov := map[string][2]string{"pt-BR": {"Em 2019…", ""}, "pt-PT": {"", ""}, "en-US": {"", "In 2019, two…"}}[lang]
		w.Write([]byte(`{"episodes":[{"episode_number":1,"name":"Segredos","overview":"` + ov[0] + `","still_path":"/s1.jpg","runtime":51},
			{"episode_number":2,"name":"Mentiras","overview":"` + ov[1] + `","runtime":44}]}`))
	case "/tv/70523":
		w.Write([]byte(`{"id":70523,"name":"Dark","overview":"` + f.tvOverview[lang] + `","genres":[{"name":"Drama"}],
			"first_air_date":"2017-12-01","episode_run_time":[53],"poster_path":"/d.jpg","vote_average":8.4,"created_by":[{"name":"Baran bo Odar"}]}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type fakeGuide struct {
	d     vodinfo.Details
	found bool
	err   error
	calls int
}

func (g *fakeGuide) Lookup(_ context.Context, kind, name, poster string) (vodinfo.Details, bool, error) {
	g.calls++
	return g.d, g.found, g.err
}

func finder(t *testing.T, f *fakeTMDB, g *fakeGuide, panelID int64) *Finder {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Finder{TMDB: &tmdb.Client{HTTP: srv.Client(), Key: "k", Base: srv.URL}, Guide: g,
		MovieID: func(context.Context, string) int64 { return panelID }}
}

func TestMovieByThePanelsIDInBrazilianPortuguese(t *testing.T) {
	f := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul Atreides…", "en-US": "Paul…"}}
	g := &fakeGuide{}
	d, ok, err := finder(t, f, g, 438631).Lookup(context.Background(), "movie", "Duna (2021) [L]", "http://l/p", "http://h/movie/u/p/1.mp4")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if d.Synopsis != "Paul Atreides…" || d.Genre != "Ficção científica" || d.Released != "21/10/2021" || d.Duration != "2h 35min" ||
		d.Cast != "Zendaya, A, B, C, D, E" || d.Director != "Denis Villeneuve" || d.Image != "https://image.tmdb.org/t/p/w500/p.jpg" ||
		d.Backdrop != "https://image.tmdb.org/t/p/w1280/b.jpg" || d.Rating != 7.8 || d.TMDBID != 438631 || d.Source != "tmdb-pt-BR" ||
		d.URL != "https://www.themoviedb.org/movie/438631" {
		t.Errorf("details = %+v", d)
	}
	if g.calls != 0 || len(f.asked) != 1 {
		t.Errorf("asked tmdb %v and the guide %d times: one TMDB request is enough", f.asked, g.calls)
	}
}

func TestSynopsisFallsBackPortugalThenTheGuideThenEnglish(t *testing.T) {
	pt := &fakeTMDB{movieOverview: map[string]string{"pt-PT": "Em Portugal…"}}
	d, _, _ := finder(t, pt, &fakeGuide{}, 438631).Lookup(context.Background(), "movie", "Duna", "", "")
	if d.Synopsis != "Em Portugal…" || d.Source != "tmdb-pt-PT" {
		t.Errorf("pt-PT: %q %q", d.Synopsis, d.Source)
	}
	g := &fakeGuide{d: vodinfo.Details{Synopsis: "Uma grande trai??o.", Genre: "A??O"}, found: true}
	d, _, _ = finder(t, &fakeTMDB{movieOverview: map[string]string{"en-US": "In English"}}, g, 438631).
		Lookup(context.Background(), "movie", "Duna", "", "")
	if d.Synopsis != "Uma grande traição." || d.Source != "guide" || d.Genre != "Ficção científica" || d.TMDBID != 438631 {
		t.Errorf("guide's synopsis (repaired), TMDB's other fields: %+v", d)
	}
	d, _, _ = finder(t, &fakeTMDB{movieOverview: map[string]string{"en-US": "In English"}}, &fakeGuide{}, 438631).
		Lookup(context.Background(), "movie", "Duna", "", "")
	if d.Synopsis != "In English" || d.Source != "tmdb-en" {
		t.Errorf("last: English: %q %q", d.Synopsis, d.Source)
	}
}

func TestAMovieWithoutPanelIDIsSearchedByNameAndYear(t *testing.T) {
	f := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul…"}}
	d, ok, _ := finder(t, f, &fakeGuide{}, 0).Lookup(context.Background(), "movie", "Duna (2021) [L]", "", "")
	if !ok || d.TMDBID != 438631 {
		t.Errorf("found %+v by search; asked %v", d, f.asked)
	}
	if !strings.HasPrefix(f.asked[0], "/search/movie pt-BR Duna") {
		t.Errorf("searched %q, want the name without its tags", f.asked[0])
	}
	// A wrong panel id (TMDB 404) is searched too.
	f2 := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul…"}}
	if d, _, _ := finder(t, f2, &fakeGuide{}, 12345).Lookup(context.Background(), "movie", "Duna (2021)", "", ""); d.TMDBID != 438631 {
		t.Errorf("after a 404: %+v", d)
	}
}

func TestSeriesBySearch(t *testing.T) {
	f := &fakeTMDB{tvOverview: map[string]string{"pt-BR": "Em Winden…"}}
	d, ok, _ := finder(t, f, &fakeGuide{}, 0).Lookup(context.Background(), "series", "Dark (2017)", "", "")
	if !ok || d.Synopsis != "Em Winden…" || d.TMDBID != 70523 || d.Director != "Baran bo Odar" || d.Duration != "53 min" ||
		d.URL != "https://www.themoviedb.org/tv/70523" {
		t.Errorf("series = %+v", d)
	}
	g := &fakeGuide{d: vodinfo.Details{Synopsis: "Do guia"}, found: true}
	d, ok, _ = finder(t, f, g, 0).Lookup(context.Background(), "series", "Nada Assim", "", "")
	if !ok || d.Synopsis != "Do guia" || d.Source != "guide" || d.TMDBID != 0 {
		t.Errorf("not on TMDB: the guide's answer: %+v", d)
	}
}

func TestTMDBDownOrOffLeavesTheGuide(t *testing.T) {
	g := &fakeGuide{d: vodinfo.Details{Synopsis: "Do guia"}, found: true}
	d, ok, err := finder(t, &fakeTMDB{fail: http.StatusUnauthorized}, g, 438631).Lookup(context.Background(), "movie", "Duna", "", "")
	if err != nil || !ok || d.Synopsis != "Do guia" || d.Source != "" {
		t.Errorf("TMDB refusing: the guide's answer, unmarked (TMDB is asked again next time): %+v %v %v", d, ok, err)
	}
	off := &Finder{Guide: g}
	if off.TMDBOn() {
		t.Error("no client: TMDB is off")
	}
	if d, ok, _ := off.Lookup(context.Background(), "movie", "Duna", "", ""); !ok || d.Source != "" {
		t.Errorf("TMDB off: the guide's answer as before, unmarked: %+v", d)
	}
	failing := &fakeGuide{err: errors.New("guide down")}
	if _, _, err := (&Finder{Guide: failing}).Lookup(context.Background(), "movie", "Duna", "", ""); err == nil {
		t.Error("nothing could be asked: an error, so the answer is not kept")
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]struct {
		name string
		year int
	}{
		"Homem-Aranha: Um Novo Dia (2026)": {"Homem-Aranha: Um Novo Dia", 2026},
		"Kill Boksoon 4K [DV][HDR]":        {"Kill Boksoon", 0},
		"Infiltrado (2023) [L]":            {"Infiltrado", 2023},
		"Greys Anatomy":                    {"Greys Anatomy", 0},
		"Duna - 2021":                      {"Duna", 2021},
		"1917":                             {"1917", 0},
	} {
		name, year := CleanName(in)
		if name != want.name || year != want.year {
			t.Errorf("CleanName(%q) = %q, %d; want %q, %d", in, name, year, want.name, want.year)
		}
	}
}

func TestSeasonEpisodesFallBackPerEpisode(t *testing.T) {
	f := &fakeTMDB{}
	eps, err := finder(t, f, &fakeGuide{}, 0).Season(context.Background(), 70523, 1)
	if err != nil || len(eps) != 2 {
		t.Fatalf("season = %+v %v", eps, err)
	}
	if eps[0].Overview != "Em 2019…" || eps[0].Name != "Segredos" || eps[1].Overview != "In 2019, two…" || eps[1].Runtime != 44 {
		t.Errorf("episodes = %+v", eps)
	}
	if len(f.asked) != 3 {
		t.Errorf("asked %v: pt-BR, then pt-PT and en-US for what was missing", f.asked)
	}
	if _, err := finder(t, f, &fakeGuide{}, 0).Season(context.Background(), 70523, 9); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("a season TMDB lacks: %v", err)
	}
	if _, err := (&Finder{}).Season(context.Background(), 70523, 1); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("TMDB off: %v, want ErrNotFound", err)
	}
}

func TestPeopleComeWithTMDBsAnswer(t *testing.T) {
	f := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul…"}}
	d, _, _ := finder(t, f, &fakeGuide{}, 438631).Lookup(context.Background(), "movie", "Duna", "", "")
	if len(d.People) != 8 || d.People[0] != (vodinfo.Person{Name: "Zendaya", Character: "Chani", Photo: "https://image.tmdb.org/t/p/w185/z.jpg"}) {
		t.Errorf("people = %+v (the first 8)", d.People)
	}
	raw, _ := json.Marshal(vodinfo.Details{Source: "tmdb-pt-BR", People: []vodinfo.Person{}})
	if !strings.Contains(string(raw), `"people":[]`) {
		t.Errorf("a TMDB answer always carries people (even none): %s", raw)
	}
}

func TestSearchPersonWithTMDBOffFindsNobody(t *testing.T) {
	hits, err := (&Finder{Guide: &fakeGuide{}}).SearchPerson(context.Background(), "Zendaya")
	if err != nil || len(hits) != 0 {
		t.Errorf("hits = %v, %v; want none and no error", hits, err)
	}
}

func TestByTMDBMovieHasTheSameShapeAsLookup(t *testing.T) {
	f := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul Atreides…"}}
	fd := finder(t, f, &fakeGuide{}, 438631)
	want, _, err := fd.Lookup(context.Background(), "movie", "Duna", "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := fd.ByTMDB(context.Background(), "movie", 438631)
	if err != nil {
		t.Fatal(err)
	}
	if want.Where != nil {
		t.Errorf("lookup where = %+v: a playlist title's details are kept, the services would go stale", want.Where)
	}
	if got.Where == nil {
		t.Fatal("by id: no where")
	}
	got.Where = nil // the rest is the same as a lookup's
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if string(a) != string(b) {
		t.Errorf("by id:\n%s\nby lookup:\n%s", b, a)
	}
}

func TestByTMDBSaysWhereToWatchIt(t *testing.T) {
	f := &fakeTMDB{movieOverview: map[string]string{"pt-BR": "Paul Atreides…"}, tvOverview: map[string]string{"pt-BR": "Em Winden…"}}
	fd := finder(t, f, &fakeGuide{}, 0)
	d, err := fd.ByTMDB(context.Background(), "movie", 438631)
	if err != nil {
		t.Fatal(err)
	}
	w := d.Where
	if w == nil || w.Link != "https://www.themoviedb.org/movie/438631/watch?locale=BR" || len(w.Stream) != 1 ||
		w.Stream[0] != (vodinfo.Service{Name: "Netflix", Logo: "https://image.tmdb.org/t/p/w185/n.jpg"}) ||
		len(w.Rent) != 1 || w.Rent[0].Name != "Apple TV" || len(w.Free) != 0 || len(w.Buy) != 0 {
		t.Errorf("where = %+v", w)
	}
	s, err := fd.ByTMDB(context.Background(), "series", 70523)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s.Where)
	if string(raw) != `{"stream":[],"free":[],"rent":[],"buy":[]}` {
		t.Errorf("nowhere = %s, want empty lists (known: on no service)", raw)
	}
}

func TestByTMDBSeriesFallsBackToEnglishWithoutTheGuide(t *testing.T) {
	f := &fakeTMDB{tvOverview: map[string]string{"en-US": "In Winden…"}}
	g := &fakeGuide{d: vodinfo.Details{Synopsis: "Guia"}, found: true}
	d, err := finder(t, f, g, 0).ByTMDB(context.Background(), "series", 70523)
	if err != nil || d.Synopsis != "In Winden…" || d.Source != "tmdb-en" || d.TMDBID != 70523 || d.URL != "https://www.themoviedb.org/tv/70523" {
		t.Errorf("d = %+v, %v", d, err)
	}
	if g.calls != 0 {
		t.Errorf("the guide was asked %d times: a title by TMDB id has no playlist name", g.calls)
	}
}

func TestByTMDBOffOrUnknownIsNotFound(t *testing.T) {
	if _, err := (&Finder{Guide: &fakeGuide{}}).ByTMDB(context.Background(), "movie", 1); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("off: %v", err)
	}
	if _, err := finder(t, &fakeTMDB{}, &fakeGuide{}, 0).ByTMDB(context.Background(), "movie", 5); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := finder(t, &fakeTMDB{}, &fakeGuide{}, 0).ByTMDB(context.Background(), "episode", 5); err == nil {
		t.Error("an unknown kind must fail")
	}
}

func TestListsWithTMDBOffAreNotFound(t *testing.T) {
	fd := &Finder{Guide: &fakeGuide{}}
	ctx := context.Background()
	if _, err := fd.Trending(ctx, "movie"); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("trending: %v", err)
	}
	if _, err := fd.NowPlaying(ctx); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("now playing: %v", err)
	}
	if _, err := fd.OnService(ctx, 8, time.Now()); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("on service: %v", err)
	}
	if _, err := fd.Providers(ctx); !errors.Is(err, tmdb.ErrNotFound) {
		t.Errorf("providers: %v", err)
	}
}
