package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// fakeTMDB answers like api.themoviedb.org/3 for the paths the client uses; it checks the
// key (v3 "api_key" or v4 Bearer) and records each request.
type fakeTMDB struct {
	key      string
	seen     []string
	appended []string // each request's append_to_response
}

func (f *fakeTMDB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.seen = append(f.seen, r.URL.Path+"?"+q.Get("language"))
	f.appended = append(f.appended, q.Get("append_to_response"))
	if q.Get("api_key") != f.key && r.Header.Get("Authorization") != "Bearer "+f.key {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"status_code":7,"status_message":"Invalid API key"}`))
		return
	}
	lang := q.Get("language")
	switch r.URL.Path {
	case "/movie/438631":
		overview := map[string]string{"pt-BR": "Paul Atreides, um jovem brilhante…", "pt-PT": "PT", "en-US": "Paul Atreides, a brilliant…"}[lang]
		w.Write([]byte(`{"id":438631,"title":"Duna","original_title":"Dune","overview":"` + overview + `",
			"genres":[{"id":878,"name":"Ficção científica"},{"id":12,"name":"Aventura"}],"release_date":"2021-10-21","runtime":155,
			"poster_path":"/p.jpg","backdrop_path":"/b.jpg","vote_average":7.794,
			"belongs_to_collection":{"id":726871,"name":"Duna: Coleção","poster_path":"/c.jpg"},
			"credits":{"cast":[{"id":1190668,"name":"Timothée Chalamet","character":"Paul Atreides","profile_path":"/tc.jpg"},{"name":"Rebecca Ferguson","character":"Lady Jessica"},{"name":"Oscar Isaac"},{"name":"Josh Brolin"},
				{"name":"Stellan Skarsgård"},{"name":"Dave Bautista"},{"name":"Zendaya"}],
			"crew":[{"job":"Producer","name":"Mary Parent"},{"job":"Director","name":"Denis Villeneuve"}]},
			"videos":{"results":[
				{"site":"YouTube","type":"Featurette","key":"featurette1","iso_639_1":"pt","official":true},
				{"site":"YouTube","type":"Trailer","key":"enTrailer01","iso_639_1":"en","official":true},
				{"site":"Vimeo","type":"Trailer","key":"vimeo","iso_639_1":"pt","official":true},
				{"site":"YouTube","type":"Teaser","key":"ptTeaser001","iso_639_1":"pt","official":true},
				{"site":"YouTube","type":"Trailer","key":"ptFanMade01","iso_639_1":"pt","official":false},
				{"site":"YouTube","type":"Trailer","key":"ptTrailer01","iso_639_1":"pt","official":true}]},
			"watch/providers":{"results":{
				"US":{"link":"https://www.themoviedb.org/movie/438631/watch?locale=US","flatrate":[{"provider_id":15,"provider_name":"Hulu","logo_path":"/h.jpg","display_priority":1}]},
				"BR":{"link":"https://www.themoviedb.org/movie/438631/watch?locale=BR",
					"flatrate":[{"provider_id":1899,"provider_name":"HBO Max","logo_path":"/m.jpg","display_priority":7},
						{"provider_id":8,"provider_name":"Netflix","logo_path":"/n.jpg","display_priority":0},
						{"provider_id":1796,"provider_name":"Netflix Standard with Ads","logo_path":"/na.jpg","display_priority":1}],
					"ads":[{"provider_id":300,"provider_name":"Pluto TV","logo_path":"/pl.jpg","display_priority":2},
						{"provider_id":8,"provider_name":"Netflix","logo_path":"/n.jpg","display_priority":0}],
					"rent":[{"provider_id":2,"provider_name":"Apple TV","logo_path":"/a.jpg","display_priority":4},
						{"provider_id":3,"provider_name":"Google Play Movies","logo_path":"/g.jpg","display_priority":3}],
					"buy":[{"provider_id":2,"provider_name":"Apple TV","logo_path":"/a.jpg","display_priority":4}]}}}}`))
	case "/tv/70523":
		w.Write([]byte(`{"id":70523,"name":"Dark","original_name":"Dark","overview":"Na cidade de Winden…","genres":[{"name":"Drama"}],
			"first_air_date":"2017-12-01","last_air_date":"2020-06-27","episode_run_time":[53],"poster_path":"/d.jpg","backdrop_path":null,"vote_average":8.4,
			"seasons":[{"season_number":0,"air_date":null},{"season_number":1,"air_date":"2017-12-01"},{"season_number":2,"air_date":"2019-06-21"},{"season_number":3,"air_date":"2020-06-27"}],
			"created_by":[{"name":"Baran bo Odar"},{"name":"Jantje Friese"}],"credits":{"cast":[{"name":"Louis Hofmann"}]}}`))
	case "/tv/70523/season/1":
		w.Write([]byte(`{"episodes":[{"episode_number":1,"name":"Segredos","overview":"Em 2019…","still_path":"/s1.jpg","runtime":51},
			{"episode_number":2,"name":"Mentiras","overview":"","still_path":null,"runtime":null}]}`))
	case "/search/movie":
		w.Write([]byte(`{"results":[{"id":438631,"title":"Duna","original_title":"Dune","release_date":"2021-10-21"},
			{"id":841,"title":"Duna","original_title":"Dune","release_date":"1984-12-14"}]}`))
	case "/search/tv":
		w.Write([]byte(`{"results":[{"id":70523,"name":"Dark","original_name":"Dark","first_air_date":"2017-12-01","origin_country":["DE"]}]}`))
	case "/search/person":
		f.seen[len(f.seen)-1] += " q=" + q.Get("query") + " adult=" + q.Get("include_adult")
		w.Write([]byte(`{"results":[
			{"id":1190668,"name":"Timothée Chalamet","profile_path":"/tc.jpg","known_for_department":"Acting"},
			{"id":137427,"name":"Denis Villeneuve","profile_path":"/dv.jpg","known_for_department":"Directing"},
			{"id":3,"name":"Timothy Unknown","profile_path":null,"known_for_department":"Acting"}]}`))
	case "/person/1190668":
		bio := map[string]string{"pt-BR": "", "en-US": "Timothée Chalamet is an American actor."}[lang]
		w.Write([]byte(`{"id":1190668,"name":"Timothée Chalamet","birthday":"1995-12-27","deathday":null,
			"place_of_birth":"Manhattan, New York, USA","profile_path":"/tc.jpg","biography":"` + bio + `",
			"combined_credits":{"cast":[
				{"id":438631,"media_type":"movie","title":"Duna","original_title":"Dune","release_date":"2021-09-15","character":"Paul Atreides","poster_path":"/d.jpg"},
				{"id":157336,"media_type":"movie","title":"Interestelar","original_title":"Interstellar","release_date":"2014-11-05","character":"Young Tom","poster_path":null},
				{"id":1396,"media_type":"tv","name":"Homeland","original_name":"Homeland","first_air_date":"2011-10-02","character":"Finn Walden","episode_count":8},
				{"id":555,"media_type":"tv","name":"The Late Show","original_name":"The Late Show","first_air_date":"2015-09-08","character":"Self"},
				{"id":999,"media_type":"movie","title":"Sem data","original_title":"Undated","release_date":"","character":"X"},
				{"id":438631,"media_type":"movie","title":"Duna","original_title":"Dune","release_date":"2021-09-15","character":"Paul"}
			]}}`))
	case "/collection/726871":
		w.Write([]byte(`{"id":726871,"name":"Duna: Coleção","overview":"A saga de Paul Atreides.","poster_path":"/c.jpg",
			"parts":[{"id":693134,"title":"Duna: Parte Dois","original_title":"Dune: Part Two","release_date":"2024-02-27","poster_path":"/d2.jpg"},
				{"id":438631,"title":"Duna","original_title":"Dune","release_date":"2021-09-15","poster_path":"/d.jpg"},
				{"id":1170608,"title":"Duna: Parte Três","original_title":"Dune: Part Three","release_date":""}]}`))
	default:
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"success":false,"status_code":34,"status_message":"The resource you requested could not be found."}`))
	}
}

func newClient(t *testing.T, key string) (*Client, *fakeTMDB) {
	f := &fakeTMDB{key: "k3y-secret"}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), Key: key, Base: srv.URL}, f
}

func TestMovieInPortugueseWithCreditsAndImages(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != 438631 || m.Name != "Duna" || m.OriginalName != "Dune" || m.Overview != "Paul Atreides, um jovem brilhante…" ||
		m.Genres != "Ficção científica, Aventura" || m.Released != "21/10/2021" || m.Runtime != "2h 35min" || m.Rating != 7.8 {
		t.Errorf("movie = %+v", m)
	}
	if m.Poster != "https://image.tmdb.org/t/p/w500/p.jpg" || m.Backdrop != "https://image.tmdb.org/t/p/w1280/b.jpg" {
		t.Errorf("images = %q %q", m.Poster, m.Backdrop)
	}
	if m.Cast != "Timothée Chalamet, Rebecca Ferguson, Oscar Isaac, Josh Brolin, Stellan Skarsgård, Dave Bautista" ||
		m.Director != "Denis Villeneuve" {
		t.Errorf("credits = %q / %q", m.Cast, m.Director)
	}
}

func TestTVAndSeason(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	s, err := c.TV(context.Background(), 70523, "pt-BR")
	if err != nil || s.Name != "Dark" || s.Released != "01/12/2017" || s.Runtime != "53 min" || s.Director != "Baran bo Odar, Jantje Friese" ||
		s.Backdrop != "" || s.Cast != "Louis Hofmann" {
		t.Errorf("series = %+v %v", s, err)
	}
	eps, err := c.Season(context.Background(), 70523, 1, "pt-BR")
	if err != nil || len(eps) != 2 {
		t.Fatalf("season = %+v %v", eps, err)
	}
	if eps[0] != (Episode{Number: 1, Name: "Segredos", Overview: "Em 2019…", Still: "https://image.tmdb.org/t/p/w300/s1.jpg", Runtime: 51}) ||
		eps[1] != (Episode{Number: 2, Name: "Mentiras"}) {
		t.Errorf("episodes = %+v", eps)
	}
}

func TestSearches(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	hits, err := c.SearchMovie(context.Background(), "Duna", 2021, "pt-BR")
	if err != nil || len(hits) != 2 || hits[0].ID != 438631 || hits[0].Name != "Duna" || hits[0].OriginalName != "Dune" ||
		hits[0].Year != 2021 || hits[1].Year != 1984 {
		t.Errorf("movie hits = %+v %v", hits, err)
	}
	tv, err := c.SearchTV(context.Background(), "Dark", 0, "pt-BR")
	if err != nil || len(tv) != 1 || tv[0].ID != 70523 || tv[0].Year != 2017 || len(tv[0].Countries) != 1 || tv[0].Countries[0] != "DE" {
		t.Errorf("tv hits = %+v %v", tv, err)
	}
	if f.seen[0] != "/search/movie?pt-BR" {
		t.Errorf("asked %v", f.seen)
	}
}

func TestSearchPersonFindsActorsOnly(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	hits, err := c.SearchPerson(context.Background(), "timothee")
	if err != nil {
		t.Fatal(err)
	}
	want := []PersonHit{{ID: 1190668, Name: "Timothée Chalamet", Photo: "https://image.tmdb.org/t/p/w185/tc.jpg"},
		{ID: 3, Name: "Timothy Unknown"}}
	if len(hits) != len(want) || hits[0] != want[0] || hits[1] != want[1] {
		t.Errorf("hits = %+v, want %+v (the director left out; no photo: \"\")", hits, want)
	}
	if len(f.seen) != 1 || f.seen[0] != "/search/person?pt-BR q=timothee adult=false" {
		t.Errorf("asked %v", f.seen)
	}
}

func TestSearchPersonError(t *testing.T) {
	c, _ := newClient(t, "wrong")
	if _, err := c.SearchPerson(context.Background(), "x"); err == nil {
		t.Error("a refused key gives no error")
	}
}

func TestReadTokenGoesAsBearer(t *testing.T) {
	f := &fakeTMDB{key: "eyJhbGciOiJIUzI1NiJ9.token"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), Key: "eyJhbGciOiJIUzI1NiJ9.token", Base: srv.URL}
	if _, err := c.Movie(context.Background(), 438631, "pt-BR"); err != nil {
		t.Errorf("a v4 read token: %v", err)
	}
}

func TestErrorsNeverCarryTheKey(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	if _, err := c.Movie(context.Background(), 1, "pt-BR"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown movie: %v, want ErrNotFound", err)
	}
	bad, _ := newClient(t, "wrong-key")
	_, err := bad.Movie(context.Background(), 438631, "pt-BR")
	if err == nil || strings.Contains(err.Error(), "wrong-key") {
		t.Errorf("bad key: %v (an error, without the key)", err)
	}
	down := &Client{HTTP: &http.Client{}, Key: "k3y-secret", Base: "http://127.0.0.1:1"}
	_, err = down.Movie(context.Background(), 438631, "pt-BR")
	if err == nil || strings.Contains(err.Error(), "k3y-secret") {
		t.Errorf("down: %v (an error, without the key)", err)
	}
}

func TestMovieCastWithCharactersAndPhotos(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.People) != 7 {
		t.Fatalf("people = %+v", m.People)
	}
	if m.People[0] != (Person{ID: 1190668, Name: "Timothée Chalamet", Character: "Paul Atreides", Photo: "https://image.tmdb.org/t/p/w185/tc.jpg"}) ||
		m.People[1] != (Person{Name: "Rebecca Ferguson", Character: "Lady Jessica"}) {
		t.Errorf("first people = %+v", m.People[:2])
	}
}

func TestTVYearsAndEachSeasonsYear(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	s, err := c.TV(context.Background(), 70523, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if s.Years != "2017–2020" {
		t.Errorf("years = %q, want 2017–2020 (first episode to last)", s.Years)
	}
	if len(s.SeasonYears) != 3 || s.SeasonYears[1] != 2017 || s.SeasonYears[2] != 2019 || s.SeasonYears[3] != 2020 {
		t.Errorf("season years = %v (season 0 has no date: left out)", s.SeasonYears)
	}
	if y := years("2021-03-01", "2021-05-01"); y != "2021" {
		t.Errorf("one year = %q", y)
	}
	if y := years("2021-03-01", ""); y != "2021" {
		t.Errorf("no last date = %q", y)
	}
	if y := years("", ""); y != "" {
		t.Errorf("no dates = %q", y)
	}
}

func TestPersonWithCreditsNewestFirst(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	p, err := c.Person(context.Background(), 1190668)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Timothée Chalamet" || p.Birthday != "1995-12-27" || p.Deathday != "" || p.Place != "Manhattan, New York, USA" ||
		p.Photo != "https://image.tmdb.org/t/p/w300/tc.jpg" {
		t.Errorf("person = %+v", p)
	}
	if p.Bio != "Timothée Chalamet is an American actor." {
		t.Errorf("bio = %q (no Portuguese one: the English)", p.Bio)
	}
	got := []string{}
	for _, cr := range p.Credits {
		got = append(got, cr.Kind+" "+cr.Title+" "+strconv.Itoa(cr.Year)+" "+cr.Character)
	}
	want := []string{"movie Duna 2021 Paul Atreides", "movie Interestelar 2014 Young Tom", "series Homeland 2011 Finn Walden"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("credits = %v, want %v (newest first; himself, undated and repeated left out)", got, want)
	}
	if p.Credits[0].TMDBID != 438631 || p.Credits[0].Original != "Dune" || p.Credits[0].Poster != "https://image.tmdb.org/t/p/w185/d.jpg" {
		t.Errorf("duna = %+v", p.Credits[0])
	}
	if len(f.seen) != 2 || !strings.HasSuffix(f.seen[0], "?pt-BR") || !strings.HasSuffix(f.seen[1], "?en-US") {
		t.Errorf("asked %v (pt-BR, then en-US only for the bio)", f.seen)
	}
}

func TestMovieCastCarriesEachActorsTMDBID(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil || len(m.People) == 0 || m.People[0].ID != 1190668 {
		t.Errorf("people = %+v %v", m.People, err)
	}
}

func TestTrailerPicksAPortugueseOfficialYouTubeTrailer(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil || m.Trailer != "ptTrailer01" {
		t.Errorf("trailer = %q %v (Portuguese, official, a trailer, on YouTube)", m.Trailer, err)
	}
	if !strings.Contains(strings.Join(f.seen, " "), "/movie/438631") {
		t.Errorf("seen = %v", f.seen)
	}
	pick := func(vs []video) string {
		if l := trailersOf(vs); len(l) > 0 {
			return l[0]
		}
		return ""
	}
	if k := pick([]video{{Site: "YouTube", Type: "Teaser", Key: "t", Lang: "en"}, {Site: "YouTube", Type: "Trailer", Key: "x", Lang: "en"}}); k != "x" {
		t.Errorf("a trailer before a teaser: %q", k)
	}
	if k := pick([]video{{Site: "YouTube", Type: "Teaser", Key: "pt", Lang: "pt"}, {Site: "YouTube", Type: "Trailer", Key: "en", Lang: "en"}}); k != "pt" {
		t.Errorf("Portuguese first, even a teaser: %q", k)
	}
	if k := pick([]video{{Site: "YouTube", Type: "Clip", Key: "c", Lang: "pt"}}); k != "" {
		t.Errorf("a clip is no trailer: %q", k)
	}
}

func TestTrailersPreferBrazilianPortugueseThenEnglishNeverPortugal(t *testing.T) {
	vs := []video{
		{Site: "YouTube", Type: "Trailer", Key: "legendado01", Lang: "pt", Country: "BR", Name: "Trailer Oficial Legendado", Official: true},
		{Site: "YouTube", Type: "Trailer", Key: "english0001", Lang: "en", Country: "US", Name: "Official Trailer", Official: true},
		{Site: "YouTube", Type: "Trailer", Key: "dublado0001", Lang: "pt", Country: "BR", Name: "Trailer Oficial Dublado", Official: true},
		{Site: "YouTube", Type: "Trailer", Key: "portugal001", Lang: "pt", Country: "PT", Name: "Trailer", Official: true},
		{Site: "YouTube", Type: "Clip", Key: "clip0000001", Lang: "pt", Country: "BR", Name: "Cena dublada"},
	}
	got := trailersOf(vs)
	if strings.Join(got, ",") != "dublado0001,legendado01,english0001" {
		t.Errorf("trailers = %v (Brazil's dubbed first, then subtitled, then English; never Portugal's)", got)
	}
	onlyPortugal := []video{
		{Site: "YouTube", Type: "Trailer", Key: "portugal001", Lang: "pt", Country: "PT", Name: "Trailer", Official: true},
		{Site: "YouTube", Type: "Trailer", Key: "english0001", Lang: "en", Country: "US", Name: "Official Trailer"},
	}
	if got := trailersOf(onlyPortugal); strings.Join(got, ",") != "english0001" {
		t.Errorf("only Portugal's Portuguese = %v, want the English one", got)
	}
	noCountry := []video{
		{Site: "YouTube", Type: "Trailer", Key: "english0001", Lang: "en", Country: "US", Name: "Official Trailer", Official: true},
		{Site: "YouTube", Type: "Trailer", Key: "semPais0001", Lang: "pt", Name: "Trailer Dublado"},
	}
	if got := trailersOf(noCountry); strings.Join(got, ",") != "semPais0001,english0001" {
		t.Errorf("Portuguese without a country = %v, want it first (TMDB's Portuguese is almost always Brazil's)", got)
	}
	if trailersOf(nil) == nil {
		t.Error("none: an empty list, not nil")
	}
}

func TestMovieKnowsItsCollectionAndTheCollectionItsFilms(t *testing.T) {
	c, _ := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil || m.Collection.ID != 726871 || m.Collection.Name != "Duna: Coleção" {
		t.Errorf("collection = %+v %v", m.Collection, err)
	}
	col, err := c.Collection(context.Background(), 726871)
	if err != nil || col.Name != "Duna: Coleção" || col.Overview != "A saga de Paul Atreides." || col.Poster != "https://image.tmdb.org/t/p/w300/c.jpg" {
		t.Fatalf("collection = %+v %v", col, err)
	}
	got := []string{}
	for _, p := range col.Parts {
		got = append(got, p.Title+" "+strconv.Itoa(p.Year))
	}
	if strings.Join(got, "|") != "Duna: Parte Três 0|Duna: Parte Dois 2024|Duna 2021" {
		t.Errorf("parts = %v (newest first; one not out yet on top)", got)
	}
	if col.Parts[2].Kind != "movie" || col.Parts[2].TMDBID != 438631 || col.Parts[2].Original != "Dune" {
		t.Errorf("duna = %+v", col.Parts[2])
	}
	if _, err := c.Collection(context.Background(), 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown = %v", err)
	}
}

func TestMovieSaysWhereToWatchItInBrazil(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	m, err := c.Movie(context.Background(), 438631, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if f.appended[0] != "credits,videos,watch/providers" {
		t.Errorf("append_to_response = %q: the services come in the same request", f.appended[0])
	}
	w := m.Watch
	if w.Link != "https://www.themoviedb.org/movie/438631/watch?locale=BR" {
		t.Errorf("link = %q, want Brazil's", w.Link)
	}
	names := func(list []Service) string {
		var out []string
		for _, s := range list {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}
	// TMDB's order; the plan with ads is the same service; a service by subscription is
	// not listed again as free.
	if got := names(w.Stream); got != "Netflix,HBO Max" {
		t.Errorf("stream = %q", got)
	}
	if got := names(w.Free); got != "Pluto TV" {
		t.Errorf("free = %q", got)
	}
	if got := names(w.Rent); got != "Google Play Movies,Apple TV" {
		t.Errorf("rent = %q", got)
	}
	if got := names(w.Buy); got != "Apple TV" {
		t.Errorf("buy = %q", got)
	}
	if w.Stream[0] != (Service{ID: 8, Name: "Netflix", Logo: "https://image.tmdb.org/t/p/w185/n.jpg"}) {
		t.Errorf("netflix = %+v", w.Stream[0])
	}
}

func TestSeriesWithoutServicesInBrazilSaysNone(t *testing.T) {
	c, f := newClient(t, "k3y-secret")
	s, err := c.TV(context.Background(), 70523, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if f.appended[0] != "credits,videos,watch/providers" {
		t.Errorf("append_to_response = %q", f.appended[0])
	}
	if s.Watch.Link != "" || len(s.Watch.Stream)+len(s.Watch.Free)+len(s.Watch.Rent)+len(s.Watch.Buy) != 0 {
		t.Errorf("watch = %+v, want none", s.Watch)
	}
}
