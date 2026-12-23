// Package details finds what a movie or series is about: TMDB first (by the IPTV panel's
// TMDB id, else by name and year), the content guide as the fallback. The synopsis comes
// in this order: TMDB pt-BR, TMDB pt-PT, the guide (accents repaired), TMDB en-US.
package details

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// Guide is the content guide (vodinfo.Client).
type Guide interface {
	Lookup(ctx context.Context, kind, name, poster string) (vodinfo.Details, bool, error)
}

// Finder looks titles up. TMDB nil: the guide only; Guide nil: TMDB only. MovieID (may be
// nil) is a movie's TMDB id from the IPTV panel, by the movie's address (0: none).
type Finder struct {
	TMDB    *tmdb.Client
	Guide   Guide
	MovieID func(ctx context.Context, url string) int64
}

// TMDBOn tells whether TMDB is asked.
func (f *Finder) TMDBOn() bool { return f != nil && f.TMDB != nil }

var (
	tagRe   = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	yearRe  = regexp.MustCompile(`\(\s*((?:19|20)\d{2})\s*\)|\s-\s*((?:19|20)\d{2})\s*$`)
	extraRe = regexp.MustCompile(`(?i)\b(4k|uhd|fhd|hd|sd|hdr|hdr10|dv|dual|dublado|legendado|leg|dub|nacional)\b`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// CleanName is a playlist name without its tags ("[L]", "4K", "[DV][HDR]"…) and the year
// it carries ("(2026)", "- 2021"; 0 when none).
func CleanName(name string) (string, int) {
	year := 0
	s := tagRe.ReplaceAllString(name, " ")
	if m := yearRe.FindStringSubmatch(s); m != nil {
		y := m[1]
		if y == "" {
			y = m[2]
		}
		year, _ = strconv.Atoi(y)
		s = strings.Replace(s, m[0], " ", 1)
	}
	s = extraRe.ReplaceAllString(s, " ")
	s = strings.Trim(spaceRe.ReplaceAllString(s, " "), " -–:")
	if s == "" {
		return strings.TrimSpace(name), year
	}
	return s, year
}

// fold is a name for comparing: lowercase, no accents nor punctuation.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// pick chooses the search result that is the title: the same name (and year, when known),
// else the only one of that year; 0 when none fits. Among same-named results, one whose
// Brazilian name matches beats one matching only by its original name, and a Brazilian
// production beats the rest (2026-12-10: "Pesadelo na Cozinha" took Portugal's show,
// listed first as "Pesadelo na Cozinha (Portugal)"); then TMDB's order.
func pick(hits []tmdb.Hit, name string, year int) int64 {
	want := fold(name)
	var best int64
	bestScore := -1
	for _, h := range hits {
		byName := fold(h.Name) == want
		if !(byName || fold(h.OriginalName) == want) || (year != 0 && h.Year != year) {
			continue
		}
		score := 0
		if byName {
			score += 2
		}
		for _, c := range h.Countries {
			if c == "BR" {
				score++
				break
			}
		}
		if score > bestScore {
			best, bestScore = h.ID, score
		}
	}
	if best != 0 {
		return best
	}
	if year > 0 {
		var id int64
		for _, h := range hits {
			if h.Year == year {
				if id != 0 {
					return 0 // more than one: not sure
				}
				id = h.ID
			}
		}
		return id
	}
	return 0
}

// tmdbTitle finds the title on TMDB (pt-BR); found false when TMDB has none.
func (f *Finder) tmdbTitle(ctx context.Context, kind, name, url string) (tmdb.Title, bool, error) {
	clean, year := CleanName(name)
	if kind == "movie" {
		if f.MovieID != nil && url != "" {
			if id := f.MovieID(ctx, url); id > 0 {
				t, err := f.TMDB.Movie(ctx, id, "pt-BR")
				if err == nil {
					return t, true, nil
				}
				if !errors.Is(err, tmdb.ErrNotFound) {
					return tmdb.Title{}, false, err
				}
			}
		}
		hits, err := f.TMDB.SearchMovie(ctx, clean, year, "pt-BR")
		if err != nil {
			return tmdb.Title{}, false, err
		}
		if id := pick(hits, clean, year); id > 0 {
			t, err := f.TMDB.Movie(ctx, id, "pt-BR")
			return t, err == nil, err
		}
		return tmdb.Title{}, false, nil
	}
	hits, err := f.TMDB.SearchTV(ctx, clean, year, "pt-BR")
	if err != nil {
		return tmdb.Title{}, false, err
	}
	if id := pick(hits, clean, year); id > 0 {
		t, err := f.TMDB.TV(ctx, id, "pt-BR")
		return t, err == nil, err
	}
	return tmdb.Title{}, false, nil
}

// overview asks TMDB for a title's synopsis in another language ("" when none).
func (f *Finder) overview(ctx context.Context, kind string, id int64, lang string) string {
	var t tmdb.Title
	var err error
	if kind == "movie" {
		t, err = f.TMDB.Movie(ctx, id, lang)
	} else {
		t, err = f.TMDB.TV(ctx, id, lang)
	}
	if err != nil {
		return ""
	}
	return t.Overview
}

// Lookup finds a title's details (url: the movie's address, for the panel's TMDB id).
// found false (no error): nobody knows it; an error: it could not be asked (not kept).
func (f *Finder) Lookup(ctx context.Context, kind, name, poster, url string) (vodinfo.Details, bool, error) {
	if !f.TMDBOn() {
		return f.guide(ctx, kind, name, poster, "")
	}
	t, ok, err := f.tmdbTitle(ctx, kind, name, url)
	if err != nil {
		return f.guide(ctx, kind, name, poster, "") // TMDB failing: unmarked, so it is asked again next time
	}
	if !ok {
		return f.guide(ctx, kind, name, poster, "guide") // TMDB does not know it
	}
	return f.fromTitle(ctx, kind, t, name, poster), true, nil
}

// fromTitle turns TMDB's title into details: the synopsis pt-BR, else pt-PT, else the
// guide's (only with a playlist name), else English.
func (f *Finder) fromTitle(ctx context.Context, kind string, t tmdb.Title, name, poster string) vodinfo.Details {
	path := "movie/"
	if kind != "movie" {
		path = "tv/"
	}
	d := vodinfo.Details{Synopsis: t.Overview, Genre: t.Genres, Released: t.Released, Duration: t.Runtime, Cast: t.Cast,
		Director: t.Director, Image: t.Poster, Backdrop: t.Backdrop, Rating: t.Rating, TMDBID: t.ID, Source: "tmdb-pt-BR",
		URL: "https://www.themoviedb.org/" + path + strconv.FormatInt(t.ID, 10), People: []vodinfo.Person{},
		Years: t.Years, SeasonYears: t.SeasonYears, Trailer: t.Trailer, Trailers: t.Trailers}
	if d.Trailers == nil {
		d.Trailers = []string{}
	}
	if t.Collection.ID > 0 {
		d.Collection = &vodinfo.Collection{ID: t.Collection.ID, Name: t.Collection.Name}
	}
	for _, p := range t.People {
		if len(d.People) < 8 {
			d.People = append(d.People, vodinfo.Person{ID: p.ID, Name: p.Name, Character: p.Character, Photo: p.Photo})
		}
	}
	if d.Synopsis == "" {
		d.Synopsis, d.Source = f.overview(ctx, kind, t.ID, "pt-PT"), "tmdb-pt-PT"
	}
	if d.Synopsis == "" && f.Guide != nil && name != "" {
		if g, found, err := f.Guide.Lookup(ctx, kind, name, poster); err == nil && found && g.Synopsis != "" {
			d.Synopsis, d.Source = vodinfo.Repair(g.Synopsis), "guide"
			d.Episodes = g.Episodes
		}
	}
	if d.Synopsis == "" {
		d.Synopsis, d.Source = f.overview(ctx, kind, t.ID, "en-US"), "tmdb-en"
	}
	return d
}

// ByTMDB finds a title's details by its TMDB id (kind "movie" | "series"), in the shape
// Lookup gives; tmdb.ErrNotFound when TMDB is off or has no such title.
func (f *Finder) ByTMDB(ctx context.Context, kind string, id int64) (vodinfo.Details, error) {
	if !f.TMDBOn() {
		return vodinfo.Details{}, tmdb.ErrNotFound
	}
	var t tmdb.Title
	var err error
	switch kind {
	case "movie":
		t, err = f.TMDB.Movie(ctx, id, "pt-BR")
	case "series":
		t, err = f.TMDB.TV(ctx, id, "pt-BR")
	default:
		return vodinfo.Details{}, fmt.Errorf("details: unknown kind %q", kind)
	}
	if err != nil {
		return vodinfo.Details{}, err
	}
	d := f.fromTitle(ctx, kind, t, "", "")
	d.Where = whereOf(t.Watch)
	return d, nil
}

// whereOf is TMDB's services in the details' shape.
func whereOf(w tmdb.Watch) *vodinfo.Where {
	services := func(list []tmdb.Service) []vodinfo.Service {
		out := make([]vodinfo.Service, 0, len(list))
		for _, s := range list {
			out = append(out, vodinfo.Service{Name: s.Name, Logo: s.Logo})
		}
		return out
	}
	return &vodinfo.Where{Link: w.Link, Stream: services(w.Stream), Free: services(w.Free), Rent: services(w.Rent), Buy: services(w.Buy)}
}

// Trending: the week's most talked-about titles on TMDB (ErrNotFound when TMDB is off).
func (f *Finder) Trending(ctx context.Context, kind string) ([]tmdb.Listed, error) {
	if !f.TMDBOn() {
		return nil, tmdb.ErrNotFound
	}
	return f.TMDB.Trending(ctx, kind)
}

// NowPlaying: Brazil's cinemas on TMDB (ErrNotFound when TMDB is off).
func (f *Finder) NowPlaying(ctx context.Context) ([]tmdb.Listed, error) {
	if !f.TMDBOn() {
		return nil, tmdb.ErrNotFound
	}
	return f.TMDB.NowPlaying(ctx)
}

// OnService: what is popular on a streaming service lately (ErrNotFound when TMDB is off).
func (f *Finder) OnService(ctx context.Context, provider int64, since time.Time) ([]tmdb.Listed, error) {
	if !f.TMDBOn() {
		return nil, tmdb.ErrNotFound
	}
	return f.TMDB.OnService(ctx, provider, since)
}

// SearchTitles: movies or series on TMDB by name (ErrNotFound when TMDB is off).
func (f *Finder) SearchTitles(ctx context.Context, kind, query string) ([]tmdb.Listed, error) {
	if !f.TMDBOn() {
		return nil, tmdb.ErrNotFound
	}
	return f.TMDB.SearchTitles(ctx, kind, query)
}

// Providers: the streaming services in Brazil (ErrNotFound when TMDB is off).
func (f *Finder) Providers(ctx context.Context) ([]tmdb.Provider, error) {
	if !f.TMDBOn() {
		return nil, tmdb.ErrNotFound
	}
	return f.TMDB.Providers(ctx)
}

// guide is the guide's answer, marked source ("guide" once TMDB was asked and did not know
// the title; "" when TMDB was off or failing, so it is asked again).
func (f *Finder) guide(ctx context.Context, kind, name, poster, source string) (vodinfo.Details, bool, error) {
	if f.Guide == nil {
		return vodinfo.Details{}, false, nil
	}
	d, found, err := f.Guide.Lookup(ctx, kind, name, poster)
	if err != nil || !found {
		return d, found, err
	}
	d.Source = source
	return d, true, nil
}

// Season lists a series season's episodes from TMDB (pt-BR names), each synopsis in the
// same order as the titles' (pt-BR, pt-PT, en-US); tmdb.ErrNotFound when TMDB is off or
// has no such season.
// Collection is a film series from TMDB (ErrNotFound when TMDB is off).
func (f *Finder) Collection(ctx context.Context, id int64) (tmdb.Collection, error) {
	if !f.TMDBOn() {
		return tmdb.Collection{}, tmdb.ErrNotFound
	}
	return f.TMDB.Collection(ctx, id)
}

// SearchPerson finds actors by name on TMDB (none when TMDB is off).
func (f *Finder) SearchPerson(ctx context.Context, query string) ([]tmdb.PersonHit, error) {
	if !f.TMDBOn() {
		return nil, nil
	}
	return f.TMDB.SearchPerson(ctx, query)
}

// Person is an actor's page from TMDB (ErrNotFound when TMDB is off).
func (f *Finder) Person(ctx context.Context, id int64) (tmdb.Actor, error) {
	if !f.TMDBOn() {
		return tmdb.Actor{}, tmdb.ErrNotFound
	}
	return f.TMDB.Person(ctx, id)
}

func (f *Finder) Season(ctx context.Context, tmdbID int64, season int) ([]tmdb.Episode, error) {
	if !f.TMDBOn() || tmdbID <= 0 {
		return nil, tmdb.ErrNotFound
	}
	eps, err := f.TMDB.Season(ctx, tmdbID, season, "pt-BR")
	if err != nil {
		return nil, err
	}
	for _, lang := range []string{"pt-PT", "en-US"} {
		missing := false
		for _, e := range eps {
			missing = missing || e.Overview == ""
		}
		if !missing {
			break
		}
		other, err := f.TMDB.Season(ctx, tmdbID, season, lang)
		if err != nil {
			break
		}
		byNumber := map[int]string{}
		for _, e := range other {
			byNumber[e.Number] = e.Overview
		}
		for i := range eps {
			if eps[i].Overview == "" {
				eps[i].Overview = byNumber[eps[i].Number]
			}
		}
	}
	return eps, nil
}
