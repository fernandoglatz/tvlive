package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"fernandoglatz/tvlive/internal/introdb"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/subtitles"

	"github.com/gin-gonic/gin"
)

// IntroLookup finds a movie's or an episode's segments by TMDB id (introdb.Client).
type IntroLookup interface {
	Movie(ctx context.Context, tmdbID int64) (introdb.Segments, error)
	Episode(ctx context.Context, seriesTMDB int64, season, episode int) (introdb.Segments, error)
}

const (
	skipsKeep     = 7 * 24 * time.Hour // segments found: TheIntroDB's community may still correct them
	skipsMissKeep = 24 * time.Hour     // nothing found: asked again a day later
)

// The subtitle languages read for the segments, in order.
var skipLangs = []string{"pt", "en"}

type skipRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"` // 0: to the end
}

type skipsAnswer struct {
	Intro   *skipRange `json:"intro"`
	Recap   *skipRange `json:"recap"`
	Credits *float64   `json:"credits"` // where they start
	Source  string     `json:"source"`  // "theintrodb" | "subtitles" | "": nothing found
}

// tvVODSkips answers where a movie's or episode's intro, recap and credits are (seconds),
// for the TV's skip buttons: TheIntroDB's (by the title's TMDB id), else read from its
// subtitle. Kept skipsKeep (skipsMissKeep when nothing was found); a lookup that failed
// is answered but not kept.
func (s *Server) tvVODSkips(c *gin.Context) {
	it, ok := s.subtitleItem(c)
	if !ok {
		return
	}
	if data, at, ok, err := s.Store.VODSkips(it.Kind, it.ID, it.Name); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	} else if ok {
		var kept skipsAnswer
		age := s.now().Sub(at)
		if json.Unmarshal([]byte(data), &kept) == nil && ((kept.Source != "" && age < skipsKeep) || age < skipsMissKeep) {
			c.JSON(http.StatusOK, kept)
			return
		}
	}
	a, final := s.findSkips(c.Request.Context(), it)
	if final {
		raw, _ := json.Marshal(a)
		if err := s.Store.SetVODSkips(it.Kind, it.ID, it.Name, string(raw), s.now()); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, a)
}

// findSkips works an item's segments out; final false when a source failed (or the
// file's length is not known yet), so the answer is not kept.
func (s *Server) findSkips(ctx context.Context, it vodItem) (skipsAnswer, bool) {
	final := true
	if s.Intros != nil {
		if tmdbID := s.itemTMDBID(it); tmdbID > 0 {
			var seg introdb.Segments
			var err error
			if it.Kind == "episode" {
				seg, err = s.Intros.Episode(ctx, tmdbID, it.Season, it.Episode)
			} else {
				seg, err = s.Intros.Movie(ctx, tmdbID)
			}
			switch {
			case err == nil && (seg.Intro != nil || seg.Recap != nil || seg.Credits != nil):
				a := skipsAnswer{Intro: toSkip(seg.Intro), Recap: toSkip(seg.Recap), Source: "theintrodb"}
				if seg.Credits != nil {
					start := seg.Credits.Start
					a.Credits = &start
				}
				return a, true
			case err != nil && !errors.Is(err, introdb.ErrNotFound):
				s.Logs.Add(logs.Warn, "", fmt.Sprintf("skips: TheIntroDB: %q: %v", it.Name, err))
				final = false
			}
		}
	}
	for _, lang := range skipLangs {
		sub, ok, err := s.subtitleFor(ctx, it, lang)
		if err != nil {
			return skipsAnswer{}, false
		}
		if !ok {
			continue
		}
		var cues []subtitles.Cue
		if json.Unmarshal([]byte(sub.Cues), &cues) != nil {
			continue
		}
		if it.Length <= 0 {
			final = false // the credits need the file's length: asked again once it is known
		}
		intro, credits := subtitles.Markers(cues, it.Length, it.Kind == "episode")
		a := skipsAnswer{}
		if intro != nil {
			a.Intro = &skipRange{Start: intro.Start, End: intro.End}
		}
		if credits > 0 {
			a.Credits = &credits
		}
		if a.Intro != nil || a.Credits != nil {
			a.Source = "subtitles"
		}
		return a, final
	}
	return skipsAnswer{}, final
}

// itemTMDBID: a movie's TMDB id (its details', else the Xtream panel's), an episode's
// series' (its details'); 0 when not known yet.
func (s *Server) itemTMDBID(it vodItem) int64 {
	if it.Kind == "episode" {
		_, id, _ := s.keptDetails(it.TitleID, 0)
		return id
	}
	if _, id, _ := s.keptDetails(0, it.ID); id > 0 {
		return id
	}
	ids, err := s.Store.MovieTMDBIDs()
	if err != nil {
		return 0
	}
	return ids[it.ID]
}

func toSkip(r *introdb.Range) *skipRange {
	if r == nil {
		return nil
	}
	return &skipRange{Start: r.Start, End: r.End}
}
