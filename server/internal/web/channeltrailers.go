package web

import (
	"context"
	"strconv"
	"strings"
	"time"

	"fernandoglatz/tvlive/internal/trailers"
)

// ChannelTrailerFinder finds a YouTube channel's trailers of a movie (trailers.Channel).
type ChannelTrailerFinder interface {
	Trailers(ctx context.Context, name string, year int, wait time.Duration) []string
}

// channelWait: how long a movie's details wait for the channel's first search of it
// (a few seconds through the proxy); later asks answer at once from what it kept.
const channelWait = 6 * time.Second

// withChannelTrailers puts the trailer channel's trailers of a movie before TMDB's in its
// details answer d (name and year: the title as the playlist or the TV names it; the
// details' release year wins). Series and a server without a channel keep TMDB's.
func (s *Server) withChannelTrailers(ctx context.Context, kind string, d map[string]any, name string, year int) {
	if s.ChannelTrailers == nil || kind != "movie" {
		return
	}
	if y := releasedYear(d); y > 0 {
		year = y
	}
	keys := s.ChannelTrailers.Trailers(ctx, name, year, channelWait)
	if len(keys) == 0 {
		return
	}
	var tmdbKeys []string
	if list, ok := d["trailers"].([]any); ok {
		for _, k := range list {
			if key, ok := k.(string); ok {
				tmdbKeys = append(tmdbKeys, key)
			}
		}
	} else if key, ok := d["trailer"].(string); ok {
		tmdbKeys = []string{key}
	}
	merged := trailers.MergeTrailers(keys, tmdbKeys)
	d["trailers"], d["trailer"] = merged, merged[0]
}

// releasedYear is the year of a details answer's release date ("22/10/2021"; 0 when
// none).
func releasedYear(d map[string]any) int {
	r, _ := d["released"].(string)
	parts := strings.Split(r, "/")
	if len(parts) != 3 {
		return 0
	}
	y, err := strconv.Atoi(parts[2])
	if err != nil || y < 1900 {
		return 0
	}
	return y
}
