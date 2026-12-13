// Package introdb asks TheIntroDB (theintrodb.org: community-marked intro, recap and
// credits of movies and episodes, by TMDB id; free, no key) where a title's segments are.
package introdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// DefaultBase is TheIntroDB's API.
const DefaultBase = "https://api.theintrodb.org"

// ErrNotFound: nobody marked the title's segments (or it has no TMDB id).
var ErrNotFound = errors.New("introdb: no segments")

// Range is a segment in seconds; End 0: to the end of the file.
type Range struct {
	Start, End float64
}

// Segments are a title's intro, recap and credits (nil: not marked).
type Segments struct {
	Intro, Recap, Credits *Range
}

// Client asks TheIntroDB.
type Client struct {
	HTTP *http.Client
	Base string // DefaultBase when ""
}

// Episode: the segments of a series' episode (the series' TMDB id).
func (c *Client) Episode(ctx context.Context, seriesTMDB int64, season, episode int) (Segments, error) {
	if seriesTMDB <= 0 || season <= 0 || episode <= 0 {
		return Segments{}, ErrNotFound
	}
	return c.media(ctx, url.Values{"tmdb_id": {strconv.FormatInt(seriesTMDB, 10)},
		"season": {strconv.Itoa(season)}, "episode": {strconv.Itoa(episode)}})
}

// Movie: the segments of a movie.
func (c *Client) Movie(ctx context.Context, tmdbID int64) (Segments, error) {
	if tmdbID <= 0 {
		return Segments{}, ErrNotFound
	}
	return c.media(ctx, url.Values{"tmdb_id": {strconv.FormatInt(tmdbID, 10)}, "type": {"movie"}})
}

type segmentJSON struct {
	Start *float64 `json:"start_ms"`
	End   *float64 `json:"end_ms"`
}

func (c *Client) media(ctx context.Context, params url.Values) (Segments, error) {
	base := c.Base
	if base == "" {
		base = DefaultBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v2/media?"+params.Encode(), nil)
	if err != nil {
		return Segments{}, err
	}
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Segments{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Segments{}, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return Segments{}, fmt.Errorf("introdb: HTTP %d", resp.StatusCode)
	}
	var j struct {
		Intro   []segmentJSON `json:"intro"`
		Recap   []segmentJSON `json:"recap"`
		Credits []segmentJSON `json:"credits"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&j); err != nil {
		return Segments{}, fmt.Errorf("introdb: %w", err)
	}
	return Segments{Intro: first(j.Intro), Recap: first(j.Recap), Credits: first(j.Credits)}, nil
}

// first: the first segment that has a length (null start: from 0; null end: to the end).
func first(list []segmentJSON) *Range {
	for _, s := range list {
		r := Range{}
		if s.Start != nil {
			r.Start = *s.Start / 1000
		}
		if s.End != nil {
			r.End = *s.End / 1000
			if r.End <= r.Start {
				continue // 0–0 and the like: nothing to skip
			}
		}
		return &r
	}
	return nil
}
