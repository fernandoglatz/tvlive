package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"

	"github.com/gin-gonic/gin"
)

// TrendingLookup asks TMDB's lists for Em alta (the details finder, when TMDB is on).
type TrendingLookup interface {
	Trending(ctx context.Context, kind string) ([]tmdb.Listed, error)
	NowPlaying(ctx context.Context) ([]tmdb.Listed, error)
	OnService(ctx context.Context, provider int64, since time.Time) ([]tmdb.Listed, error)
	Providers(ctx context.Context) ([]tmdb.Provider, error)
}

const (
	// trendingKeep: TMDB updates its lists once a day; a list is asked again after this.
	trendingKeep = 6 * time.Hour
	// serviceDays: a streaming service's group lists what was released (or aired) lately.
	serviceDays = 180
	// trendingProvidersKey: the streaming services Em alta shows, TMDB provider ids in
	// the admin's order ("8,119").
	trendingProvidersKey = "trending_providers"
)

// trendingCache keeps TMDB's answers for Em alta (lists, services, titles' details) in
// memory; a restart asks again. A kept answer is served at once, also when it is older than
// trendingKeep: it is then asked again in the background (TMDB stalled must not keep Em
// alta from answering with what it has). After a failure TMDB is asked again only after
// trendingRetry.
type trendingCache struct {
	mu      sync.Mutex
	entries map[string]*tmdbEntry
	bg      sync.WaitGroup // the background refreshes (tests wait for them)
}

type tmdbEntry struct {
	has        bool
	v          any
	at         time.Time // when v came
	failedAt   time.Time // the last failure (zero: none since v came)
	err        error
	refreshing bool
}

var (
	// trendingWait: how long a TV's request waits for TMDB (the TV gives up at 20 s).
	trendingWait = 12 * time.Second
	// trendingRefreshWait: how long a background refresh may take.
	trendingRefreshWait = time.Minute
)

// trendingRetry: after a failure, TMDB is asked again after this.
const trendingRetry = time.Minute

// cachedTMDB is key's answer: kept (asked again in the background once older than
// trendingKeep), else asked now under ctx; ok false with the error when there is none.
func (s *Server) cachedTMDB(ctx context.Context, key string, ask func(context.Context) (any, error)) (any, bool, error) {
	c := &s.trending
	now := s.now()
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*tmdbEntry{}
	}
	e := c.entries[key]
	if e != nil && e.has {
		if now.Sub(e.at) >= trendingKeep && !e.refreshing && now.Sub(e.failedAt) >= trendingRetry {
			e.refreshing = true
			c.bg.Add(1)
			go s.refreshTMDB(key, ask)
		}
		v := e.v
		c.mu.Unlock()
		return v, true, nil
	}
	if e != nil && now.Sub(e.failedAt) < trendingRetry {
		err := e.err
		c.mu.Unlock()
		return nil, false, err
	}
	c.mu.Unlock()
	v, err := ask(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil && ctx.Err() != nil {
		// The request ran out of time (2026-12-13: Em alta failed on the TV): not TMDB
		// failing. The answer keeps coming in the background for the next open.
		e := c.entries[key]
		if e == nil {
			e = &tmdbEntry{}
			c.entries[key] = e
		}
		if !e.refreshing {
			e.refreshing = true
			c.bg.Add(1)
			go s.refreshTMDB(key, ask)
		}
		return nil, false, err
	}
	if err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("Em alta: TMDB %s: %v", key, err))
		c.entries[key] = &tmdbEntry{failedAt: now, err: err}
		return nil, false, err
	}
	c.pruneDetails(now)
	c.entries[key] = &tmdbEntry{has: true, v: v, at: now}
	return v, true, nil
}

// refreshTMDB asks key again in the background; a failure keeps what was kept.
func (s *Server) refreshTMDB(key string, ask func(context.Context) (any, error)) {
	c := &s.trending
	defer c.bg.Done()
	ctx, cancel := context.WithTimeout(context.Background(), trendingRefreshWait)
	defer cancel()
	v, err := ask(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		e = &tmdbEntry{}
		c.entries[key] = e
	}
	e.refreshing = false
	if err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("Em alta: TMDB %s: %v", key, err))
		e.failedAt, e.err = s.now(), err
		return
	}
	e.has, e.v, e.at, e.failedAt, e.err = true, v, s.now(), time.Time{}, nil
}

// pruneDetails drops titles' details older than trendingKeep (one per title opened: the
// lists are few and stay, as the answer when TMDB fails). Called with c.mu held.
func (c *trendingCache) pruneDetails(now time.Time) {
	for k, e := range c.entries {
		if strings.HasPrefix(k, "details ") && !e.refreshing && now.Sub(e.at) >= trendingKeep && now.Sub(e.failedAt) >= trendingRetry {
			delete(c.entries, k)
		}
	}
}

// providerList is TMDB's streaming services in Brazil (kept like the lists); ok false when
// TMDB could not say and nothing was kept.
func (s *Server) providerList(ctx context.Context, look TrendingLookup) ([]tmdb.Provider, bool) {
	v, ok, _ := s.cachedTMDB(ctx, "providers", func(ctx context.Context) (any, error) { return look.Providers(ctx) })
	if !ok {
		return nil, false
	}
	return v.([]tmdb.Provider), true
}

// providerNames is each streaming service's name by TMDB id (none when TMDB cannot say).
func (s *Server) providerNames(ctx context.Context, look TrendingLookup) map[int64]string {
	list, _ := s.providerList(ctx, look)
	names := map[int64]string{}
	for _, p := range list {
		names[p.ID] = p.Name
	}
	return names
}

// trendingService is a streaming service on the Sources page.
type trendingService struct {
	ID      int64
	Name    string
	Checked bool
}

// trendingServices is the Sources page's Em alta section: TMDB's services with the
// picked ones checked (a picked one TMDB no longer lists stays, by its id); shown false
// without TMDB; unavailable when TMDB could not say.
func (s *Server) trendingServices(ctx context.Context) (list []trendingService, shown, unavailable bool) {
	look, ok := s.VODInfo.(TrendingLookup)
	if !ok || !s.tmdbOn() {
		return nil, false, false
	}
	picked := map[int64]bool{}
	for _, id := range s.trendingProviders() {
		picked[id] = true
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	providers, ok := s.providerList(ctx, look)
	listed := map[int64]bool{}
	for _, p := range providers {
		listed[p.ID] = true
		list = append(list, trendingService{ID: p.ID, Name: p.Name, Checked: picked[p.ID]})
	}
	for _, id := range s.trendingProviders() {
		if !listed[id] {
			list = append(list, trendingService{ID: id, Name: "TMDB " + itoa(id), Checked: true})
		}
	}
	return list, true, !ok
}

// saveTrendingProviders keeps the services checked on the Sources page, in its order
// (only when the page had the section).
func (s *Server) saveTrendingProviders(c *gin.Context) error {
	if c.PostForm("trending_form") != "1" {
		return nil
	}
	var ids []string
	for _, v := range c.PostFormArray("trending_provider") {
		if id, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && id > 0 {
			ids = append(ids, itoa(id))
		}
	}
	return s.Store.SetSetting(trendingProvidersKey, strings.Join(ids, ","))
}

// trendingProviders are the streaming services the admin picked, in its order.
func (s *Server) trendingProviders() []int64 {
	v, _ := s.Store.Setting(trendingProvidersKey)
	var out []int64
	for _, f := range strings.Split(v, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

type trendingRowJSON struct {
	Kind     string    `json:"kind"`
	TMDBID   int64     `json:"tmdbId"`
	Title    string    `json:"title"`
	Year     int       `json:"year"`
	Poster   string    `json:"poster"`
	Card     string    `json:"card"`     // the backdrop, small ("" when none)
	Backdrop string    `json:"backdrop"` // the backdrop for the whole screen
	Overview string    `json:"overview"`
	Play     *playJSON `json:"play"`
}

type trendingGroupJSON struct {
	ID   string            `json:"id"`
	Name string            `json:"name"`
	Rows []trendingRowJSON `json:"rows"`
}

// tvTrending is Em alta: TMDB's trending movies and series, Brazil's cinemas and the
// streaming services the admin picked, each with the playlist's title when it has it.
func (s *Server) tvTrending(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	look, ok := s.VODInfo.(TrendingLookup)
	if !ok || !s.tmdbOn() {
		c.JSON(http.StatusNotFound, gin.H{"error": "no TMDB"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), trendingWait)
	defer cancel()
	type source struct {
		id, name string
		key      string
		ask      func(context.Context) (any, error)
	}
	sources := []source{
		{"movies", "Filmes em alta", "trending movie", func(ctx context.Context) (any, error) { return look.Trending(ctx, "movie") }},
		{"series", "Séries em alta", "trending series", func(ctx context.Context) (any, error) { return look.Trending(ctx, "series") }},
		{"cinema", "Nos cinemas", "cinema", func(ctx context.Context) (any, error) { return look.NowPlaying(ctx) }},
	}
	picked := s.trendingProviders()
	since := s.now().AddDate(0, 0, -serviceDays)
	for _, id := range picked { // named once TMDB's services are known (below)
		sources = append(sources, source{"provider-" + itoa(id), "", "service " + itoa(id),
			func(ctx context.Context) (any, error) { return look.OnService(ctx, id, since) }})
	}
	// Every list at once, and the services' names, under one deadline (each list is a few
	// TMDB requests), while the playlist is matched (a few seconds on a big catalog).
	lists := make([][]tmdb.Listed, len(sources))
	oks := make([]bool, len(sources))
	var names map[int64]string
	var wg sync.WaitGroup
	if len(picked) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			names = s.providerNames(ctx, look)
		}()
	}
	for i, src := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, ok, _ := s.cachedTMDB(ctx, src.key, src.ask); ok {
				lists[i], oks[i] = v.([]tmdb.Listed), true
			}
		}()
	}
	match, err := s.playlistMatcher(tv)
	wg.Wait()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for i, id := range picked {
		src := &sources[len(sources)-len(picked)+i]
		if src.name = names[id]; src.name == "" {
			src.name = "TMDB " + itoa(id)
		}
	}
	groups := []trendingGroupJSON{}
	answered := false
	for i, src := range sources {
		rows := lists[i]
		if src.id == "movies" {
			rows = released(rows, s.now()) // Filmes em alta: only films already out
		}
		answered = answered || oks[i]
		if len(rows) == 0 {
			continue
		}
		g := trendingGroupJSON{ID: src.id, Name: src.name, Rows: make([]trendingRowJSON, 0, len(rows))}
		for _, l := range rows {
			g.Rows = append(g.Rows, trendingRowJSON{Kind: l.Kind, TMDBID: l.TMDBID, Title: l.Title, Year: l.Year,
				Poster: l.Poster, Card: l.Card, Backdrop: l.Backdrop, Overview: l.Overview, Play: match(l.Credit)})
		}
		groups = append(groups, g)
	}
	if !answered {
		c.JSON(http.StatusBadGateway, gin.H{"error": "TMDB did not answer"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"groups": groups})
}

// TitleLookup finds a title's details by its TMDB id (the details finder, when TMDB is on).
type TitleLookup interface {
	ByTMDB(ctx context.Context, kind string, id int64) (vodinfo.Details, error)
}

// tvTMDBDetails is a title's details by its TMDB id (?kind=movie|series&id=…, and the
// title and year the TV listed it with, to find it in the playlist by name), in the
// shape /vod/details answers, plus play: the playlist's title when it has it.
func (s *Server) tvTMDBDetails(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	kind := c.Query("kind")
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if (kind != "movie" && kind != "series") || err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?kind=movie|series&id=<tmdb id>"})
		return
	}
	look, ok := s.VODInfo.(TitleLookup)
	if !ok || !s.tmdbOn() {
		c.JSON(http.StatusNotFound, gin.H{"error": "no TMDB"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), trendingWait)
	defer cancel()
	v, ok, err := s.cachedTMDB(ctx, "details "+kind+" "+itoa(id), func(ctx context.Context) (any, error) { return look.ByTMDB(ctx, kind, id) })
	if !ok {
		if errors.Is(err, tmdb.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "no such title"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "TMDB did not answer"})
		return
	}
	d := v.(vodinfo.Details)
	match, err := s.playlistMatcher(tv)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	year, _ := strconv.Atoi(c.Query("year"))
	raw, _ := json.Marshal(d)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	vodinfo.RepairMap(out)
	out["found"] = true
	out["play"] = match(tmdb.Credit{Kind: kind, TMDBID: id, Title: c.Query("title"), Year: year})
	s.withChannelTrailers(c.Request.Context(), kind, out, c.Query("title"), year)
	c.JSON(http.StatusOK, out)
}

// released keeps the titles whose release date is today or before (dates "2026-12-19";
// none: not out yet).
func released(rows []tmdb.Listed, now time.Time) []tmdb.Listed {
	today := now.Format("2006-01-02")
	out := make([]tmdb.Listed, 0, len(rows))
	for _, l := range rows {
		if l.Released != "" && l.Released <= today {
			out = append(out, l)
		}
	}
	return out
}
