package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Listed is a title in one of TMDB's lists (trending, in cinemas, on a service): what an
// actor's credit has, plus its synopsis, how popular it is and its backdrop, as a card
// (w300) and for the whole screen (w1280) ("" when none).
type Listed struct {
	Credit
	Overview       string
	Popularity     float64
	Card, Backdrop string
	Released       string // release date (a series: first air date), "2026-12-19"; "" when TMDB has none
}

// Provider is a streaming service as TMDB names it.
type Provider struct {
	ID   int64
	Name string
}

// listPages is how many pages of each list are asked (20 titles a page).
const listPages = 2

type listedJSON struct {
	ID            int64   `json:"id"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	Overview      string  `json:"overview"`
	Popularity    float64 `json:"popularity"`
	// GenreIDs: an empty list marks an event TMDB lists beside the films (a premiere's
	// broadcast), not a title; nil (no field) is not known.
	GenreIDs *[]int `json:"genre_ids"`
}

// list asks the first listPages pages of a TMDB list (kind "movie" | "series") in pt-BR,
// each title once, in TMDB's order, without the events listed as titles (no genres).
func (c *Client) list(ctx context.Context, path, kind string, params url.Values) ([]Listed, error) {
	return c.pages(ctx, path, kind, params, listPages)
}

// SearchTitles finds movies or series (kind "movie" | "series") by name in pt-BR: the first
// page of TMDB's search, most relevant first, without adult titles, events (no genres) and
// titles without a poster (obscure entries a TV card cannot show).
func (c *Client) SearchTitles(ctx context.Context, kind, query string) ([]Listed, error) {
	k, err := tmdbKind(kind)
	if err != nil {
		return nil, err
	}
	all, err := c.pages(ctx, "/search/"+k, kind, url.Values{"query": {query}, "include_adult": {"false"}}, 1)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, l := range all {
		if l.Poster != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// pages asks the first n pages of a TMDB list, as list tells.
func (c *Client) pages(ctx context.Context, path, kind string, params url.Values, n int) ([]Listed, error) {
	var out []Listed
	seen := map[int64]bool{}
	for page := 1; page <= n; page++ {
		p := url.Values{"language": {"pt-BR"}, "page": {strconv.Itoa(page)}}
		for k, v := range params {
			p[k] = v
		}
		var j struct {
			Results []listedJSON `json:"results"`
		}
		if err := c.get(ctx, path, p, &j); err != nil {
			return nil, err
		}
		for _, r := range j.Results {
			if seen[r.ID] || (r.GenreIDs != nil && len(*r.GenreIDs) == 0) {
				continue // twice, or an event (2026-12-21: "Avengers: Doomsday World Premiere" trended with the film)
			}
			seen[r.ID] = true
			l := Listed{Credit: Credit{Kind: kind, TMDBID: r.ID, Title: r.Title, Original: r.OriginalTitle,
				Poster: c.image("w185", r.PosterPath)}, Overview: r.Overview, Popularity: r.Popularity,
				Card: c.image("w300", r.BackdropPath), Backdrop: c.image("w1280", r.BackdropPath)}
			d := r.ReleaseDate
			if kind == "series" {
				l.Title, l.Original, d = r.Name, r.OriginalName, r.FirstAirDate
			}
			l.Year, l.Released = yearOf(d), d
			out = append(out, l)
		}
	}
	return out, nil
}

// tmdbKind is TMDB's word for a kind ("movie" → movie, "series" → tv).
func tmdbKind(kind string) (string, error) {
	switch kind {
	case "movie":
		return "movie", nil
	case "series":
		return "tv", nil
	}
	return "", fmt.Errorf("tmdb: unknown kind %q", kind)
}

// Trending is the week's most talked-about movies or series (kind "movie" | "series").
func (c *Client) Trending(ctx context.Context, kind string) ([]Listed, error) {
	k, err := tmdbKind(kind)
	if err != nil {
		return nil, err
	}
	return c.list(ctx, "/trending/"+k+"/week", kind, nil)
}

// NowPlaying is what plays in Brazil's cinemas.
func (c *Client) NowPlaying(ctx context.Context) ([]Listed, error) {
	return c.list(ctx, "/movie/now_playing", "movie", url.Values{"region": {"BR"}})
}

// OnService is what is popular on a streaming service in Brazil among the movies
// released and the series aired since then, movies and series merged by popularity.
func (c *Client) OnService(ctx context.Context, provider int64, since time.Time) ([]Listed, error) {
	base := func() url.Values {
		return url.Values{"watch_region": {"BR"}, "with_watch_providers": {strconv.FormatInt(provider, 10)},
			"with_watch_monetization_types": {"flatrate"}, "sort_by": {"popularity.desc"}}
	}
	day := since.Format("2006-01-02")
	mp := base()
	mp.Set("primary_release_date.gte", day)
	movies, err := c.list(ctx, "/discover/movie", "movie", mp)
	if err != nil {
		return nil, err
	}
	tp := base()
	tp.Set("air_date.gte", day)
	series, err := c.list(ctx, "/discover/tv", "series", tp)
	if err != nil {
		return nil, err
	}
	out := append(movies, series...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Popularity > out[j].Popularity })
	return out, nil
}

// Providers are the streaming services TMDB knows in Brazil, the most used first.
func (c *Client) Providers(ctx context.Context) ([]Provider, error) {
	var j struct {
		Results []struct {
			ID         int64          `json:"provider_id"`
			Name       string         `json:"provider_name"`
			Priorities map[string]int `json:"display_priorities"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/watch/providers/movie", url.Values{"watch_region": {"BR"}, "language": {"pt-BR"}}, &j); err != nil {
		return nil, err
	}
	type ranked struct {
		Provider
		rank int
	}
	var list []ranked
	for _, r := range j.Results {
		rank, ok := r.Priorities["BR"]
		if !ok {
			continue
		}
		list = append(list, ranked{Provider{ID: r.ID, Name: r.Name}, rank})
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].rank < list[b].rank })
	out := make([]Provider, 0, len(list))
	for _, r := range list {
		out = append(out, r.Provider)
	}
	return out, nil
}
