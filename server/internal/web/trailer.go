package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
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

// previewFetch is the one trailer fetched for the home's background trailers at a time
// (YouTube sees little traffic from cards the viewer only rests on).
type previewFetch struct {
	mu   sync.Mutex
	key  string        // the trailer being fetched ("" when none)
	done chan struct{} // closed when it is
	err  error         // its outcome, once done
}

// tvTrailerReady (/api/tv/trailer-ready/<id>, the TV token) says when a trailer can play
// for the home's background: at once when kept; else it is fetched (one such fetch at a
// time: another one meanwhile is 429) and the answer comes when it is done. A fetch goes
// on when the TV stops waiting: it is kept for the next time.
func (s *Server) tvTrailerReady(c *gin.Context) {
	if _, _, ok := s.tvFromRequest(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	key := c.Param("key")
	if !trailers.ValidKey(key) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "not a YouTube video id"})
		return
	}
	if s.Trailers == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "no trailers here"})
		return
	}
	if s.Trailers.Has(key) {
		c.JSON(http.StatusOK, gin.H{"ready": true})
		return
	}
	p := &s.preview
	p.mu.Lock()
	if p.key != "" && p.key != key {
		p.mu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "another trailer is being fetched"})
		return
	}
	if p.key == "" {
		p.key, p.done = key, make(chan struct{})
		done := p.done
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), trailerWait)
			defer cancel()
			_, err := s.Trailers.Get(ctx, key)
			p.mu.Lock()
			p.key, p.err = "", err
			p.mu.Unlock()
			close(done)
		}()
	}
	done := p.done
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.Request.Context(), trailerWait)
	defer cancel()
	select {
	case <-done:
	case <-ctx.Done():
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "still fetching"})
		return
	}
	if !s.Trailers.Has(key) {
		s.Logs.Add(logs.Warn, "", "trailer "+key+": not fetched for the home")
		c.JSON(http.StatusBadGateway, gin.H{"error": "trailer unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ready": true})
}
