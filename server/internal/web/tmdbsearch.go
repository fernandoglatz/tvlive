package web

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"fernandoglatz/tvlive/internal/tmdb"

	"github.com/gin-gonic/gin"
)

// TitleSearch finds movies and series on TMDB by name (the details finder, when TMDB is on).
type TitleSearch interface {
	SearchTitles(ctx context.Context, kind, query string) ([]tmdb.Listed, error)
}

// tmdbSearchMax: the most titles of each kind the search lists from TMDB.
const tmdbSearchMax = 10

// tvTMDBSearch is Buscar's titles the playlist lacks (?q=): TMDB's movies and series by
// name, without those the playlist plays here (its own search lists them), each with play
// when the playlist has it blocked here (it plays after the PIN). Their page says where
// to watch them (/tmdb/details). A query shorter than two letters, or no TMDB, finds
// nothing; one kind failing leaves it empty; both failing is 502.
func (s *Server) tvTMDBSearch(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	q := strings.TrimSpace(c.Query("q"))
	look, ok := s.VODInfo.(TitleSearch)
	if utf8.RuneCountInString(q) < 2 || !ok || !s.tmdbOn() {
		c.JSON(http.StatusOK, gin.H{"movies": []trendingRowJSON{}, "series": []trendingRowJSON{}})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), trendingWait)
	defer cancel()
	kinds := []string{"movie", "series"}
	lists := make([][]tmdb.Listed, len(kinds))
	errs := make([]error, len(kinds))
	var wg sync.WaitGroup
	for i, kind := range kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lists[i], errs[i] = look.SearchTitles(ctx, kind, q)
		}()
	}
	match, err := s.playlistMatcher(tv) // while TMDB answers
	wg.Wait()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if errs[0] != nil && errs[1] != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "TMDB did not answer"})
		return
	}
	out := make([][]trendingRowJSON, len(kinds))
	for i := range kinds {
		out[i] = []trendingRowJSON{}
		for _, l := range lists[i] {
			if len(out[i]) == tmdbSearchMax {
				break
			}
			play := match(l.Credit)
			if play != nil && !play.Locked {
				continue // the playlist's own search lists it
			}
			out[i] = append(out[i], trendingRowJSON{Kind: l.Kind, TMDBID: l.TMDBID, Title: l.Title, Year: l.Year,
				Poster: l.Poster, Card: l.Card, Backdrop: l.Backdrop, Overview: l.Overview, Play: play})
		}
	}
	c.JSON(http.StatusOK, gin.H{"movies": out[0], "series": out[1]})
}
