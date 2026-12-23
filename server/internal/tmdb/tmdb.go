// Package tmdb asks The Movie Database (api.themoviedb.org) about movies, series and
// their episodes. This product uses the TMDB API but is not endorsed or certified by TMDB.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DefaultBase and DefaultImageBase are TMDB's API and image addresses.
const (
	DefaultBase      = "https://api.themoviedb.org/3"
	DefaultImageBase = "https://image.tmdb.org/t/p/"
)

// ErrNotFound: TMDB has no such movie, series or season.
var ErrNotFound = errors.New("tmdb: not found")

// Client asks TMDB with an API key: a v3 key (sent as api_key) or a v4 read token
// (starts with "eyJ", sent as a Bearer token).
type Client struct {
	HTTP      *http.Client
	Key       string
	Base      string // DefaultBase when empty
	ImageBase string // DefaultImageBase when empty
}

// Title is a movie or series as TMDB tells it, in the language asked.
type Title struct {
	ID                 int64
	Name, OriginalName string
	Overview, Genres   string   // genres joined with ", "
	Released, Runtime  string   // "21/10/2021"; "2h 35min" / "53 min"
	Cast, Director     string   // the first 6 actors; director(s) (a series: its creators)
	Poster, Backdrop   string   // full image addresses ("" when none)
	Rating             float64  // 0–10, one decimal
	People             []Person // the cast in billing order
	// A series: "2017–2020" (first episode's year to the last's; one year when the same),
	// and each season's year (seasons without a date left out).
	Years       string
	SeasonYears map[int]int
	// Trailers: the YouTube ids of its trailers, best first (trailersOf); Trailer the first
	// ("" when none).
	Trailer  string
	Trailers []string
	// Collection: the film series a movie belongs to (ID 0 when none).
	Collection CollectionRef
	// Watch: where it can be watched in Brazil (empty when nowhere).
	Watch Watch
}

// Watch is where a title can be watched in Brazil, as TMDB tells it (its data comes from
// JustWatch): by subscription, free (also with ads), to rent or to buy. Each list in TMDB's
// order, each service once.
type Watch struct {
	Link                    string // TMDB's page of the title's services in Brazil
	Stream, Free, Rent, Buy []Service
}

// Service is a streaming service or store; Logo is its w185 picture ("" when none).
type Service struct {
	ID         int64
	Name, Logo string
}

// watchRegion: the country whose services are told.
const watchRegion = "BR"

type serviceJSON struct {
	ID       int64  `json:"provider_id"`
	Name     string `json:"provider_name"`
	Logo     string `json:"logo_path"`
	Priority int    `json:"display_priority"`
}

type watchJSON struct {
	Link     string        `json:"link"`
	Flatrate []serviceJSON `json:"flatrate"`
	Free     []serviceJSON `json:"free"`
	Ads      []serviceJSON `json:"ads"`
	Rent     []serviceJSON `json:"rent"`
	Buy      []serviceJSON `json:"buy"`
}

// adsPlanRe: a service's plan with ads ("Netflix Standard with Ads"), the same service.
var adsPlanRe = regexp.MustCompile(`(?i)\s+(standard\s+|basic\s+)?with\s+ads$`)

// watchOf is Brazil's services from TMDB's answer.
func (c *Client) watchOf(regions map[string]watchJSON) Watch {
	r, ok := regions[watchRegion]
	if !ok {
		return Watch{}
	}
	services := func(skip map[string]bool, lists ...[]serviceJSON) []Service {
		var all []serviceJSON
		for _, l := range lists {
			all = append(all, l...)
		}
		sort.SliceStable(all, func(a, b int) bool { return all[a].Priority < all[b].Priority })
		var out []Service
		seen := map[string]bool{}
		for _, j := range all {
			name := strings.TrimSpace(adsPlanRe.ReplaceAllString(j.Name, ""))
			if name == "" || seen[name] || skip[name] {
				continue
			}
			seen[name] = true
			out = append(out, Service{ID: j.ID, Name: name, Logo: c.image("w185", j.Logo)})
		}
		return out
	}
	w := Watch{Link: r.Link, Stream: services(nil, r.Flatrate)}
	streamed := map[string]bool{}
	for _, s := range w.Stream {
		streamed[s.Name] = true
	}
	w.Free = services(streamed, r.Free, r.Ads)
	w.Rent = services(nil, r.Rent)
	w.Buy = services(nil, r.Buy)
	return w
}

// CollectionRef names a film series (a TMDB collection).
type CollectionRef struct {
	ID   int64
	Name string
}

// video is one of a title's videos on TMDB.
type video struct {
	Site     string `json:"site"`
	Type     string `json:"type"`
	Key      string `json:"key"`
	Name     string `json:"name"`
	Lang     string `json:"iso_639_1"`
	Country  string `json:"iso_3166_1"`
	Official bool   `json:"official"`
}

// trailersOf ranks a title's trailers (at most 3, best first; empty when none): on
// YouTube, a trailer or teaser; Brazilian Portuguese (or Portuguese without a country:
// almost always Brazil's on TMDB) before English before the rest, never Portugal's;
// dubbed ("Dublado") before the rest and subtitled ("Legendado") after (the user prefers
// dubbed); a trailer before a teaser; official before not. The rest are
// for when one cannot be fetched (a region block).
func trailersOf(vs []video) []string {
	type ranked struct {
		key   string
		score int
	}
	var list []ranked
	for _, v := range vs {
		if v.Site != "YouTube" || v.Key == "" || (v.Type != "Trailer" && v.Type != "Teaser") {
			continue
		}
		if v.Lang == "pt" && v.Country == "PT" {
			continue // Portugal's Portuguese: the user wants Brazil's, else English
		}
		sc := 0
		switch v.Lang {
		case "pt":
			sc += 100
		case "en":
			sc += 50
		}
		name := strings.ToLower(v.Name)
		if strings.Contains(name, "dublad") {
			sc += 30
		}
		if strings.Contains(name, "legendad") {
			sc -= 20
		}
		if v.Country == "BR" {
			sc += 3
		}
		if v.Type == "Trailer" {
			sc += 10
		}
		if v.Official {
			sc += 5
		}
		list = append(list, ranked{v.Key, sc})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	out := []string{}
	for _, r := range list {
		if len(out) == 3 {
			break
		}
		out = append(out, r.key)
	}
	return out
}

// Person is an actor with the character played, a photo (w185; "" when none) and the
// actor's TMDB id (for their own page).
type Person struct {
	ID                     int64
	Name, Character, Photo string
}

// Episode is one episode of a season.
type Episode struct {
	Number         int
	Name, Overview string
	Still          string // full image address ("" when none)
	Runtime        int    // minutes (0 when unknown)
}

// Hit is a search result.
type Hit struct {
	ID                 int64
	Name, OriginalName string
	Year               int
	Countries          []string // where it was made (series: origin_country; "BR", "PT", "US"…)
}

type named struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Job       string `json:"job"`
	Character string `json:"character"`
	Profile   string `json:"profile_path"`
}

type titleJSON struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	Name          string   `json:"name"`
	OriginalTitle string   `json:"original_title"`
	OriginalName  string   `json:"original_name"`
	Overview      string   `json:"overview"`
	Genres        []named  `json:"genres"`
	ReleaseDate   string   `json:"release_date"`
	FirstAirDate  string   `json:"first_air_date"`
	OriginCountry []string `json:"origin_country"`
	LastAirDate   string   `json:"last_air_date"`
	Seasons       []struct {
		Number  int    `json:"season_number"`
		AirDate string `json:"air_date"`
	} `json:"seasons"`
	Runtime      int     `json:"runtime"`
	EpisodeRun   []int   `json:"episode_run_time"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	VoteAverage  float64 `json:"vote_average"`
	CreatedBy    []named `json:"created_by"`
	Credits      struct {
		Cast []named `json:"cast"`
		Crew []named `json:"crew"`
	} `json:"credits"`
	Videos struct {
		Results []video `json:"results"`
	} `json:"videos"`
	BelongsTo *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"belongs_to_collection"`
	WatchProviders struct {
		Results map[string]watchJSON `json:"results"`
	} `json:"watch/providers"`
}

// get asks TMDB path with params into v. Its errors never carry the address (it may hold
// the key).
func (c *Client) get(ctx context.Context, path string, params url.Values, v any) error {
	base := c.Base
	if base == "" {
		base = DefaultBase
	}
	if params == nil {
		params = url.Values{}
	}
	bearer := strings.HasPrefix(c.Key, "eyJ")
	if !bearer {
		params.Set("api_key", c.Key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path+"?"+params.Encode(), nil)
	if err != nil {
		return fmt.Errorf("tmdb %s: bad address", path)
	}
	if bearer {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("tmdb %s: %v", path, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("tmdb %s: HTTP %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v); err != nil {
		return fmt.Errorf("tmdb %s: %v", path, err)
	}
	return nil
}

func (c *Client) image(size, path string) string {
	if path == "" {
		return ""
	}
	base := c.ImageBase
	if base == "" {
		base = DefaultImageBase
	}
	return base + size + path
}

// date turns "2021-10-21" into "21/10/2021" ("" when not a date).
func date(s string) string {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return ""
	}
	return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
}

func runtime(min int) string {
	switch {
	case min <= 0:
		return ""
	case min < 60:
		return strconv.Itoa(min) + " min"
	case min%60 == 0:
		return strconv.Itoa(min/60) + "h"
	}
	return fmt.Sprintf("%dh %02dmin", min/60, min%60)
}

func names(list []named, max int) string {
	var out []string
	for _, n := range list {
		if n.Name != "" && len(out) < max {
			out = append(out, n.Name)
		}
	}
	return strings.Join(out, ", ")
}

func (c *Client) title(j titleJSON) Title {
	t := Title{ID: j.ID, Name: j.Title, OriginalName: j.OriginalTitle, Overview: strings.TrimSpace(j.Overview),
		Genres: names(j.Genres, 10), Released: date(j.ReleaseDate), Runtime: runtime(j.Runtime),
		Cast: names(j.Credits.Cast, 6), Poster: c.image("w500", j.PosterPath), Backdrop: c.image("w1280", j.BackdropPath),
		Rating: math.Round(j.VoteAverage*10) / 10}
	if j.BelongsTo != nil && j.BelongsTo.ID > 0 {
		t.Collection = CollectionRef{ID: j.BelongsTo.ID, Name: j.BelongsTo.Name}
	}
	t.Watch = c.watchOf(j.WatchProviders.Results)
	t.Trailers = trailersOf(j.Videos.Results)
	if len(t.Trailers) > 0 {
		t.Trailer = t.Trailers[0]
	}
	t.People = []Person{}
	for _, p := range j.Credits.Cast {
		if p.Name != "" {
			t.People = append(t.People, Person{ID: p.ID, Name: p.Name, Character: p.Character, Photo: c.image("w185", p.Profile)})
		}
	}
	if t.Name == "" { // a series
		t.Name, t.OriginalName, t.Released = j.Name, j.OriginalName, date(j.FirstAirDate)
		if len(j.EpisodeRun) > 0 {
			t.Runtime = runtime(j.EpisodeRun[0])
		}
		t.Director = names(j.CreatedBy, 3)
		t.Years = years(j.FirstAirDate, j.LastAirDate)
		t.SeasonYears = map[int]int{}
		for _, se := range j.Seasons {
			if y := yearOf(se.AirDate); y > 0 {
				t.SeasonYears[se.Number] = y
			}
		}
	}
	var directors []named
	for _, p := range j.Credits.Crew {
		if p.Job == "Director" {
			directors = append(directors, p)
		}
	}
	if d := names(directors, 3); d != "" {
		t.Director = d
	}
	return t
}

// Movie is a movie's details in lang ("pt-BR"…).
func (c *Client) Movie(ctx context.Context, id int64, lang string) (Title, error) {
	var j titleJSON
	err := c.get(ctx, "/movie/"+strconv.FormatInt(id, 10), url.Values{"language": {lang}, "append_to_response": {"credits,videos,watch/providers"},
		"include_video_language": {"pt,en,null"}}, &j)
	if err != nil {
		return Title{}, err
	}
	return c.title(j), nil
}

// TV is a series' details in lang.
func (c *Client) TV(ctx context.Context, id int64, lang string) (Title, error) {
	var j titleJSON
	err := c.get(ctx, "/tv/"+strconv.FormatInt(id, 10), url.Values{"language": {lang}, "append_to_response": {"credits,videos,watch/providers"},
		"include_video_language": {"pt,en,null"}}, &j)
	if err != nil {
		return Title{}, err
	}
	return c.title(j), nil
}

// Season lists a series season's episodes in lang.
func (c *Client) Season(ctx context.Context, id int64, season int, lang string) ([]Episode, error) {
	var j struct {
		Episodes []struct {
			Number   int    `json:"episode_number"`
			Name     string `json:"name"`
			Overview string `json:"overview"`
			Still    string `json:"still_path"`
			Runtime  int    `json:"runtime"`
		} `json:"episodes"`
	}
	path := "/tv/" + strconv.FormatInt(id, 10) + "/season/" + strconv.Itoa(season)
	if err := c.get(ctx, path, url.Values{"language": {lang}}, &j); err != nil {
		return nil, err
	}
	out := make([]Episode, 0, len(j.Episodes))
	for _, e := range j.Episodes {
		out = append(out, Episode{Number: e.Number, Name: e.Name, Overview: strings.TrimSpace(e.Overview),
			Still: c.image("w300", e.Still), Runtime: e.Runtime})
	}
	return out, nil
}

func (c *Client) search(ctx context.Context, kind, query string, year int, lang string) ([]Hit, error) {
	params := url.Values{"query": {query}, "language": {lang}, "include_adult": {"false"}}
	if year > 0 {
		if kind == "movie" {
			params.Set("year", strconv.Itoa(year))
		} else {
			params.Set("first_air_date_year", strconv.Itoa(year))
		}
	}
	var j struct {
		Results []titleJSON `json:"results"`
	}
	if err := c.get(ctx, "/search/"+kind, params, &j); err != nil {
		return nil, err
	}
	out := make([]Hit, 0, len(j.Results))
	for _, r := range j.Results {
		h := Hit{ID: r.ID, Name: r.Title, OriginalName: r.OriginalTitle, Countries: r.OriginCountry}
		d := r.ReleaseDate
		if h.Name == "" {
			h.Name, h.OriginalName, d = r.Name, r.OriginalName, r.FirstAirDate
		}
		if len(d) >= 4 {
			h.Year, _ = strconv.Atoi(d[:4])
		}
		out = append(out, h)
	}
	return out, nil
}

// SearchMovie finds movies by name (year 0: any).
func (c *Client) SearchMovie(ctx context.Context, query string, year int, lang string) ([]Hit, error) {
	return c.search(ctx, "movie", query, year, lang)
}

// SearchTV finds series by name (year 0: any).
func (c *Client) SearchTV(ctx context.Context, query string, year int, lang string) ([]Hit, error) {
	return c.search(ctx, "tv", query, year, lang)
}

// PersonHit is an actor found by name: TMDB id, name and photo (w185; "" when none).
type PersonHit struct {
	ID          int64
	Name, Photo string
}

// SearchPerson finds actors by name in pt-BR (people known for other work, such as
// directors, are left out: their page lists what they acted in).
func (c *Client) SearchPerson(ctx context.Context, query string) ([]PersonHit, error) {
	params := url.Values{"query": {query}, "language": {"pt-BR"}, "include_adult": {"false"}}
	var j struct {
		Results []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Profile    string `json:"profile_path"`
			Department string `json:"known_for_department"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/search/person", params, &j); err != nil {
		return nil, err
	}
	out := make([]PersonHit, 0, len(j.Results))
	for _, r := range j.Results {
		if r.Department != "Acting" {
			continue
		}
		out = append(out, PersonHit{ID: r.ID, Name: r.Name, Photo: c.image("w185", r.Profile)})
	}
	return out, nil
}

// yearOf: the year of a TMDB date ("2017-12-01" → 2017; 0 when none).
func yearOf(d string) int {
	if len(d) < 4 {
		return 0
	}
	y, err := strconv.Atoi(d[:4])
	if err != nil {
		return 0
	}
	return y
}

// years: "2017–2020" from a series' first and last air dates; one year when they are
// the same or the last is unknown; "" without a first.
func years(first, last string) string {
	a, b := yearOf(first), yearOf(last)
	switch {
	case a == 0:
		return ""
	case b <= a:
		return strconv.Itoa(a)
	default:
		return strconv.Itoa(a) + "–" + strconv.Itoa(b)
	}
}

// Actor is a person's page: who they are and what they appeared in.
type Actor struct {
	ID                 int64
	Name, Photo, Place string
	Birthday, Deathday string // "1995-12-27" ("" when unknown / alive)
	Bio                string // pt-BR, else English
	Credits            []Credit
}

// Credit is a film or series an actor appeared in.
type Credit struct {
	Kind            string // "movie" | "series"
	TMDBID          int64
	Title, Original string
	Year            int
	Character       string
	Poster          string // w185 ("" when none)
}

// Person is an actor's page in pt-BR (the biography in English when TMDB has none in
// Portuguese), with their films and series newest first. Appearances as themselves, rows
// without a date and the same title twice are left out.
func (c *Client) Person(ctx context.Context, id int64) (Actor, error) {
	var j struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Birthday string `json:"birthday"`
		Deathday string `json:"deathday"`
		Place    string `json:"place_of_birth"`
		Profile  string `json:"profile_path"`
		Bio      string `json:"biography"`
		Combined struct {
			Cast []struct {
				ID            int64  `json:"id"`
				Media         string `json:"media_type"`
				Title         string `json:"title"`
				Name          string `json:"name"`
				OriginalTitle string `json:"original_title"`
				OriginalName  string `json:"original_name"`
				ReleaseDate   string `json:"release_date"`
				FirstAirDate  string `json:"first_air_date"`
				Character     string `json:"character"`
				Poster        string `json:"poster_path"`
			} `json:"cast"`
		} `json:"combined_credits"`
	}
	path := "/person/" + strconv.FormatInt(id, 10)
	if err := c.get(ctx, path, url.Values{"language": {"pt-BR"}, "append_to_response": {"combined_credits"}}, &j); err != nil {
		return Actor{}, err
	}
	a := Actor{ID: j.ID, Name: j.Name, Photo: c.image("w300", j.Profile), Place: j.Place, Birthday: j.Birthday,
		Deathday: j.Deathday, Bio: strings.TrimSpace(j.Bio), Credits: []Credit{}}
	if a.Bio == "" {
		var en struct {
			Bio string `json:"biography"`
		}
		if err := c.get(ctx, path, url.Values{"language": {"en-US"}}, &en); err == nil {
			a.Bio = strings.TrimSpace(en.Bio)
		}
	}
	seen := map[string]bool{}
	for _, x := range j.Combined.Cast {
		kind, title, orig, day := "movie", x.Title, x.OriginalTitle, x.ReleaseDate
		if x.Media == "tv" {
			kind, title, orig, day = "series", x.Name, x.OriginalName, x.FirstAirDate
		} else if x.Media != "movie" {
			continue
		}
		key := kind + strconv.FormatInt(x.ID, 10)
		ch := strings.ToLower(strings.TrimSpace(x.Character))
		if yearOf(day) == 0 || seen[key] || ch == "self" || ch == "himself" || ch == "herself" || strings.HasPrefix(ch, "self ") {
			continue
		}
		seen[key] = true
		a.Credits = append(a.Credits, Credit{Kind: kind, TMDBID: x.ID, Title: title, Original: orig, Year: yearOf(day),
			Character: x.Character, Poster: c.image("w185", x.Poster)})
	}
	sort.SliceStable(a.Credits, func(i, k int) bool { return a.Credits[i].Year > a.Credits[k].Year })
	return a, nil
}

// Collection is a film series: its name, overview, poster and films, newest first.
type Collection struct {
	ID             int64
	Name, Overview string
	Poster         string // w300
	Parts          []Credit
}

// Collection is a film series in pt-BR, its films newest first (one with no date yet, the
// one coming, on top).
func (c *Client) Collection(ctx context.Context, id int64) (Collection, error) {
	var j struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Overview string `json:"overview"`
		Poster   string `json:"poster_path"`
		Parts    []struct {
			ID            int64  `json:"id"`
			Title         string `json:"title"`
			OriginalTitle string `json:"original_title"`
			ReleaseDate   string `json:"release_date"`
			Poster        string `json:"poster_path"`
		} `json:"parts"`
	}
	if err := c.get(ctx, "/collection/"+strconv.FormatInt(id, 10), url.Values{"language": {"pt-BR"}}, &j); err != nil {
		return Collection{}, err
	}
	col := Collection{ID: j.ID, Name: j.Name, Overview: strings.TrimSpace(j.Overview), Poster: c.image("w300", j.Poster), Parts: []Credit{}}
	for _, p := range j.Parts {
		col.Parts = append(col.Parts, Credit{Kind: "movie", TMDBID: p.ID, Title: p.Title, Original: p.OriginalTitle,
			Year: yearOf(p.ReleaseDate), Poster: c.image("w185", p.Poster)})
	}
	sort.SliceStable(col.Parts, func(a, b int) bool { // newest first; one with no date yet (coming) on top
		ya, yb := col.Parts[a].Year, col.Parts[b].Year
		if ya == 0 || yb == 0 {
			return ya == 0 && yb != 0
		}
		return ya > yb
	})
	return col, nil
}
