package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"fernandoglatz/tvlive/internal/images"
	"fernandoglatz/tvlive/internal/logs"

	"github.com/gin-gonic/gin"
)

// imageWait: how long a TV waits for a picture being fetched from TMDB.
const imageWait = 20 * time.Second

// tvImage serves a TMDB picture (/api/tv/img/<size>/<file>, the TV token in the header or
// ?token=, since an <img> cannot send one), fetched from image.tmdb.org the first time
// and kept: TVs that cannot reach TMDB themselves (webOS 4.7) load it from tvlive. Only
// TMDB's sizes and file names: never an open proxy.
func (s *Server) tvImage(c *gin.Context) {
	if _, ok := s.tvFromRequestOrQuery(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	size, file := c.Param("size"), c.Param("file")
	if s.Images == nil || !images.ValidSize(size) || !images.ValidFile(file) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such picture"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), imageWait)
	defer cancel()
	path, err := s.Images.Get(ctx, size, file)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.Logs.Add(logs.Warn, "", "picture "+size+"/"+file+": "+err.Error())
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "picture unavailable"})
		return
	}
	c.Header("Cache-Control", "public, max-age=2592000") // TMDB's files never change
	http.ServeFile(c.Writer, c.Request, path)
}
