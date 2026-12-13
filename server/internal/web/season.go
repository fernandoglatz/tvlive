package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"
)

// SeasonLookup lists a series season's episodes as TMDB tells them (details.Finder).
type SeasonLookup interface {
	Season(ctx context.Context, tmdbID int64, season int) ([]tmdb.Episode, error)
}

// seasonKeep: a season's episodes are asked again after this long.
const seasonKeep = 30 * 24 * time.Hour

// tmdbOn tells whether the details come from TMDB.
func (s *Server) tmdbOn() bool {
	on, ok := s.VODInfo.(interface{ TMDBOn() bool })
	return ok && on.TMDBOn()
}

type seasonEpisodeJSON struct {
	Episode  int    `json:"episode"`
	Name     string `json:"name"`
	Overview string `json:"overview,omitempty"`
	Still    string `json:"still,omitempty"`
	Runtime  int    `json:"runtime,omitempty"`
}

// tvVODSeason answers a series season's episodes from TMDB ({episode, name, overview,
// still, runtime}), kept 30 days; [] when TMDB is off, does not know the series (its
// details have no TMDB id yet) or has no such season.
func (s *Server) tvVODSeason(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err1 := strconv.ParseInt(c.Query("id"), 10, 64)
	season, err2 := strconv.Atoi(c.Query("season"))
	if err1 != nil || err2 != nil || season < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?id=<series>&season=<n>"})
		return
	}
	t, err := s.Store.VODTitle(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.Kind != "series" || s.titleBlocked(tv, "series", id))) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	look, ok := s.VODInfo.(SeasonLookup)
	if !ok || !s.tmdbOn() {
		c.JSON(http.StatusOK, []seasonEpisodeJSON{})
		return
	}
	if data, fetched, kept, err := s.Store.VODSeason(id, season); err == nil && kept && s.now().Sub(fetched) < seasonKeep {
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(data))
		return
	}
	var tmdbID int64
	if data, _, kept, err := s.Store.VODDetails(id); err == nil && kept && data != "" {
		var d struct {
			TMDBID int64 `json:"tmdbId"`
		}
		_ = json.Unmarshal([]byte(data), &d)
		tmdbID = d.TMDBID
	}
	if tmdbID == 0 {
		c.JSON(http.StatusOK, []seasonEpisodeJSON{}) // the series' details come first
		return
	}
	eps, err := look.Season(c.Request.Context(), tmdbID, season)
	if err != nil && !errors.Is(err, tmdb.ErrNotFound) {
		c.JSON(http.StatusOK, []seasonEpisodeJSON{}) // TMDB failing: not kept, asked again next time
		return
	}
	out := make([]seasonEpisodeJSON, 0, len(eps))
	for _, e := range eps {
		out = append(out, seasonEpisodeJSON{Episode: e.Number, Name: e.Name, Overview: e.Overview, Still: e.Still, Runtime: e.Runtime})
	}
	raw, _ := json.Marshal(out)
	if err := s.Store.SetVODSeason(id, season, string(raw), s.now()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", raw)
}
