package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/trailers"

	"github.com/gin-gonic/gin"
)

// trailerWait: how long a TV waits for a trailer being fetched.
const trailerWait = 3 * time.Minute

// tvTrailer serves a YouTube trailer as an MP4 (/api/tv/trailer/<id>.mp4, the TV token in
// the header or ?token=, since a player cannot send one), fetched the first time; ranges
// work, so the TV's player can seek.
func (s *Server) tvTrailer(c *gin.Context) {
	if _, ok := s.tvFromRequestOrQuery(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	key := strings.TrimSuffix(c.Param("file"), ".mp4")
	if !trailers.ValidKey(key) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "not a YouTube video id"})
		return
	}
	if s.Trailers == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "no trailers here"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), trailerWait)
	defer cancel()
	path, err := s.Trailers.Get(ctx, key)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.Logs.Add(logs.Warn, "", "trailer "+key+": "+err.Error())
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "trailer unavailable"})
		return
	}
	c.Header("Content-Type", "video/mp4")
	c.Header("Cache-Control", "private, max-age=86400")
	http.ServeFile(c.Writer, c.Request, path)
}
