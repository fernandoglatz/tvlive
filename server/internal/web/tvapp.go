package web

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/store"
)

// The TV interface from the server: the installed app is a loader (tv/index.html,
// src/loader.js) that runs the interface served here (the image's /watch: app.html and
// src/), else the copy packaged inside it. Every call needs the TV's token.

// appShell is the loader version the interface served here needs (tv/src/loader.js SHELL).
const appShell = 1

var (
	appVersionRe = regexp.MustCompile(`<widget[^>]*\sversion="([^"]+)"`)
	appCSSRe     = regexp.MustCompile(`<link[^>]*rel="stylesheet"[^>]*href="([^"]+)"`)
	appJSRe      = regexp.MustCompile(`<script[^>]*src="([^"]+)"`)
)

// tvFromRequestOrQuery is tvFromRequest, also taking the token from ?token= (a <link> or
// <script> cannot send a header).
func (s *Server) tvFromRequestOrQuery(c *gin.Context) (store.TV, bool) {
	if tv, _, ok := s.tvFromRequest(c); ok {
		return tv, true
	}
	token := c.Query("token")
	if token == "" {
		return store.TV{}, false
	}
	tv, err := s.Store.FindTVByTokenHash(auth.HashToken(token))
	if err != nil || tv.Revoked {
		return store.TV{}, false
	}
	return tv, true
}

// appInterface reads the interface's version (config.xml) and page (app.html).
func (s *Server) appInterface() (version, page string, ok bool) {
	if s.Cfg.WatchDir == "" {
		return "", "", false
	}
	cfg, err1 := os.ReadFile(filepath.Join(s.Cfg.WatchDir, "config.xml"))
	raw, err2 := os.ReadFile(filepath.Join(s.Cfg.WatchDir, "app.html"))
	m := appVersionRe.FindSubmatch(cfg)
	if err1 != nil || err2 != nil || m == nil {
		return "", "", false
	}
	return string(m[1]), string(raw), true
}

// appFiles: the interface's styles and scripts in the page's order, without the platform's
// script and config.js (the loader's, with the built-in server address, stays).
func appFiles(page string) (css, js []string) {
	css, js = []string{}, []string{}
	for _, m := range appCSSRe.FindAllStringSubmatch(page, -1) {
		css = append(css, m[1])
	}
	for _, m := range appJSRe.FindAllStringSubmatch(page, -1) {
		if strings.HasPrefix(m[1], "src/") && m[1] != "src/config.js" {
			js = append(js, m[1])
		}
	}
	return css, js
}

// tvAppManifest answers the interface the server serves: {version, shell, files: {css, js}}.
func (s *Server) tvAppManifest(c *gin.Context) {
	if _, ok := s.tvFromRequestOrQuery(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	version, page, ok := s.appInterface()
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "no interface"})
		return
	}
	css, js := appFiles(page)
	c.Header("Cache-Control", "no-cache")
	c.JSON(http.StatusOK, gin.H{"version": version, "shell": appShell, "files": gin.H{"css": css, "js": js}})
}

// appVersioned checks the token and that :version is the one served; false: answered.
func (s *Server) appVersioned(c *gin.Context) (page string, ok bool) {
	if _, ok := s.tvFromRequestOrQuery(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return "", false
	}
	version, page, ok := s.appInterface()
	if !ok || c.Param("version") != version {
		c.Status(http.StatusNotFound) // another version: the loader falls back to its own
		return "", false
	}
	c.Header("Cache-Control", "private, max-age=86400")
	return page, true
}

// tvAppBody answers the interface's markup: between <body> and its first script.
func (s *Server) tvAppBody(c *gin.Context) {
	page, ok := s.appVersioned(c)
	if !ok {
		return
	}
	body := page
	if i := strings.Index(body, "<body>"); i >= 0 {
		body = body[i+len("<body>"):]
	}
	if i := strings.Index(body, "<script"); i >= 0 {
		body = body[:i]
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}

// tvAppFile answers one of the interface's files (src/…).
func (s *Server) tvAppFile(c *gin.Context) {
	if _, ok := s.appVersioned(c); !ok {
		return
	}
	p := c.Param("path")
	if strings.Contains(p, "..") || strings.Contains(p, "\\") {
		c.Status(http.StatusNotFound)
		return
	}
	rel := strings.TrimPrefix(path.Clean("/"+p), "/")
	full := filepath.Join(s.Cfg.WatchDir, "src", filepath.FromSlash(rel))
	if st, err := os.Stat(full); rel == "" || err != nil || !st.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	c.File(full)
}
