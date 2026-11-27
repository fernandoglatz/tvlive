package web

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/logs"
)

// logsShown caps how many entries the Logs page gets at once (newest first).
const logsShown = 500

// logsPage is the Logs page: the server's and the TVs' latest lines, live.
func (s *Server) logsPage(c *gin.Context) {
	render(c, "logs.html", "logs", gin.H{"Sources": s.Logs.Sources()})
}

// logsData is the Logs page's entries as JSON: {entries, sources}; filters: level (the
// least severe shown), source (a TV's name, or "-" for the server), q (text).
func (s *Server) logsData(c *gin.Context) {
	f := logs.Filter{Level: c.Query("level"), Source: c.Query("source"), Query: c.Query("q"), Limit: logsShown}
	c.JSON(http.StatusOK, gin.H{"entries": s.Logs.List(f), "sources": s.Logs.Sources()})
}
