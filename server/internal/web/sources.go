package web

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
)

// testTimeout caps a Test button's fetch: a proxy or CDN in front of the admin (e.g. CloudFront) may give up
// on an origin after about 30 s.
const testTimeout = 25 * time.Second

// sourcesSave saves the whole Sources page at once: every source (fields prefixed
// "src-<id>-", ids in "id") and the guide's address and interval. Nothing is saved when a
// source is invalid; the guide reloads only when its address changed.
func (s *Server) sourcesSave(c *gin.Context) {
	var updates []store.Source
	for _, raw := range c.PostFormArray("id") {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			c.String(http.StatusBadRequest, "bad source id %q", raw)
			return
		}
		existing, err := s.Store.GetSource(id)
		if err != nil {
			c.String(http.StatusBadRequest, "source %d no longer exists: reload the page", id)
			return
		}
		prefix := "src-" + raw + "-"
		src, msg := sourceFrom(func(k string) string { return c.PostForm(prefix + k) })
		if msg != "" {
			c.String(http.StatusBadRequest, "source %q: %s", existing.Name, msg)
			return
		}
		src.ID, src.LastRefresh, src.LastError = id, existing.LastRefresh, existing.LastError
		updates = append(updates, src)
	}
	for _, src := range updates {
		if err := s.Store.UpdateSource(src); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}
	guideURL := strings.TrimSpace(c.PostForm("epg_url"))
	before, _ := s.Store.Setting("epg_url")
	if err := s.Store.SetSetting("epg_url", guideURL); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if h, err := strconv.Atoi(strings.TrimSpace(c.PostForm("epg_refresh_hours"))); err == nil && h > 0 {
		if err := s.Store.SetSetting(epgHoursKey, strconv.Itoa(h)); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(c.PostForm("news_days"))); err == nil && n >= 1 && n <= 90 {
		if err := s.Store.SetSetting("news_days", strconv.Itoa(n)); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.saveTrendingProviders(c); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if guideURL != before {
		s.reloadGuide()
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("sources saved (%d)", len(updates)))
	redirect(c, "/sources?saved=1")
}

// reloadGuide reloads the program guide in the background (big files take longer than
// an admin request may wait).
func (s *Server) reloadGuide() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = s.EPG.Refresh(ctx)
	}()
}

// sourceTest is a source's Test button: what its fields as typed (saved or not) bring:
// {ok, channels, duplicates, groups, sample} or {ok: false, error}.
func (s *Server) sourceTest(c *gin.Context) {
	get := c.PostForm
	src, msg := sourceFrom(func(k string) string {
		if k == "name" {
			return "test" // the name plays no part in a test
		}
		return get(k)
	})
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": msg})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), testTimeout)
	defer cancel()
	entries, err := s.Refresher.Test(ctx, src)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": logs.Redact(err.Error())})
		return
	}
	groups := map[string]bool{}
	sample := []string{}
	channels, duplicates := 0, 0
	for _, e := range entries {
		if e.Duplicate {
			duplicates++
			continue
		}
		channels++
		groups[e.Group] = true
		if len(sample) < 5 {
			sample = append(sample, e.Name)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "channels": channels, "duplicates": duplicates, "groups": len(groups), "sample": sample})
}

// guideTest is the guide's Test button: each address as typed, loaded on its own:
// {results: [{url, channels, error}]} (addresses shown without credentials).
func (s *Server) epgTest(c *gin.Context) {
	urls := epg.URLs(c.PostForm("url"))
	type result struct {
		URL      string `json:"url"`
		Channels int    `json:"channels"`
		Error    string `json:"error,omitempty"`
	}
	results := make([]result, len(urls))
	client := http.DefaultClient
	if s.EPG != nil && s.EPG.HTTP != nil {
		client = s.EPG.HTTP
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), testTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			results[i].URL = logs.Redact(u)
			g, err := epg.Fetch(ctx, client, u)
			if err != nil {
				results[i].Error = logs.Redact(err.Error())
				return
			}
			results[i].Channels = g.Channels()
		}(i, u)
	}
	wg.Wait()
	c.JSON(http.StatusOK, gin.H{"results": results})
}
