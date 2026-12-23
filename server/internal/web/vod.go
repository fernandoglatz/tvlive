package web

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/details"
	"fernandoglatz/tvlive/internal/films"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// Movies and series of the playlists, for the TVs: the catalog, a series' episodes,
// what to play (and where the account stopped), progress reports and, for the web
// player (an https page that cannot load the provider's http files), the files through
// the server.

// vodFiles fetches movie and episode files for the web player: it follows the
// provider's redirects; no overall timeout (a movie streams for hours).
var vodFiles = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	ResponseHeaderTimeout: 20 * time.Second,
	IdleConnTimeout:       30 * time.Second,
}}

// vodKind reads the catalog kind of a request: "movie" or "series".
func vodKind(c *gin.Context) (string, bool) {
	k := c.Query("kind")
	return k, k == "movie" || k == "series"
}

// categoryLabel names a playlist group for its list: "Filmes | Drama" → "Drama".
func categoryLabel(group string) string {
	if i := strings.LastIndex(group, "|"); i >= 0 {
		if l := strings.TrimSpace(group[i+1:]); l != "" {
			return l
		}
	}
	return strings.TrimSpace(group)
}

// fraction is how much of a file was watched, 0..1 (0 without a duration).
func fraction(p store.VODProgress) float64 {
	if p.Duration <= 0 || p.Position <= 0 {
		return 0
	}
	f := p.Position / p.Duration
	if f > 1 {
		f = 1
	}
	return float64(int(f*1000+0.5)) / 1000
}

// writeJSON answers JSON, gzipped when the client takes it (the catalog is megabytes).
func writeJSON(c *gin.Context, v any) {
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "application/json; charset=utf-8")
	if !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
		c.Status(http.StatusOK)
		_ = json.NewEncoder(c.Writer).Encode(v)
		return
	}
	c.Header("Content-Encoding", "gzip")
	c.Header("Vary", "Accept-Encoding")
	c.Status(http.StatusOK)
	z := gzip.NewWriter(c.Writer)
	_ = json.NewEncoder(z).Encode(v)
	_ = z.Close()
}

type vodTitleJSON struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Logo     string  `json:"logo,omitempty"`
	Progress float64 `json:"progress,omitempty"`
}

type vodCategoryJSON struct {
	Name string  `json:"name"`
	IDs  []int64 `json:"ids"`
}

// tvVODCatalog lists a kind's titles and categories, with the account's progress (a
// series: its last watched episode's).
func (s *Server) tvVODCatalog(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	kind, ok := vodKind(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "kind: movie or series"})
		return
	}
	titles, cats, err := s.Store.VODCatalog(kind)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	blocked, _, err := s.blockedTitles(tv, kind)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	titles, cats = withoutBlockedTitles(titles, cats, blocked)
	if kind == "series" { // an [L] version with its dubbed twin listed: reached from the twin's page
		twins, err := s.seriesTwins()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		listed := make(map[int64]bool, len(titles))
		for _, t := range titles {
			listed[t.ID] = true
		}
		hidden := map[int64]bool{}
		for _, t := range titles {
			if hiddenTwin(twins, t, func(id int64) bool { return listed[id] }) {
				hidden[t.ID] = true
			}
		}
		titles, cats = withoutBlockedTitles(titles, cats, hidden)
	}
	var progress map[int64]store.VODProgress
	if kind == "movie" {
		progress, err = s.Store.VODProgressOf(tv.Owner, "movie")
	} else {
		progress, err = s.Store.LastEpisodes(tv.Owner)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := struct {
		Categories []vodCategoryJSON `json:"categories"`
		Titles     []vodTitleJSON    `json:"titles"`
	}{Categories: []vodCategoryJSON{}, Titles: make([]vodTitleJSON, 0, len(titles))}
	for _, t := range titles {
		out.Titles = append(out.Titles, vodTitleJSON{ID: t.ID, Name: t.Name, Logo: t.Logo, Progress: fraction(progress[t.ID])})
	}
	var films filmView
	if kind == "movie" { // one row per film, on its best copy
		allowed := make(map[int64]bool, len(titles))
		for _, t := range titles {
			allowed[t.ID] = true
		}
		if films, err = s.filmView(func(id int64) bool { return allowed[id] }, progress); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		out.Titles = filmRows(films, out.Titles)
		for i := range cats {
			cats[i].IDs = filmCategoryIDs(films, cats[i].IDs)
		}
	}
	// By name: the categories, and the titles inside each. Names are folded once (folding
	// in every comparison made a 46 k-title catalog take seconds).
	folded := make(map[int64]string, len(out.Titles))
	for _, t := range out.Titles {
		folded[t.ID] = channels.Fold(t.Name)
	}
	for _, cat := range cats {
		ids := append([]int64(nil), cat.IDs...)
		sort.SliceStable(ids, func(i, j int) bool { return channels.FoldedLess(folded[ids[i]], folded[ids[j]]) })
		out.Categories = append(out.Categories, vodCategoryJSON{Name: categoryLabel(cat.Name), IDs: ids})
	}
	labels := make([]string, len(out.Categories))
	for i, c := range out.Categories {
		labels[i] = channels.Fold(c.Name)
	}
	order := make([]int, len(out.Categories))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return channels.FoldedLess(labels[order[i]], labels[order[j]]) })
	sorted := make([]vodCategoryJSON, len(order))
	for i, at := range order {
		sorted[i] = out.Categories[at]
	}
	out.Categories = sorted
	writeJSON(c, out)
}

type vodEpisodeJSON struct {
	ID       int64   `json:"id"`
	Episode  int     `json:"episode"`
	Name     string  `json:"name,omitempty"` // its own title, when it has one
	Logo     string  `json:"logo,omitempty"`
	Progress float64 `json:"progress,omitempty"`
	Duration string  `json:"duration,omitempty"` // "00:37:00", from the content guide when it lists it
}

type vodSeasonJSON struct {
	Season   int              `json:"season"`
	Episodes []vodEpisodeJSON `json:"episodes"`
}

// pathID reads the :id of a route (false when it is not a number).
func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	return id, err == nil && id > 0
}

// tvVODSeries lists a series' episodes by season, with the account's progress.
func (s *Server) tvVODSeries(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, ok := pathID(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad id"})
		return
	}
	t, err := s.Store.VODTitle(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.Kind != "series" || s.titleRefused(tv, "series", id))) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such series"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	eps, err := s.Store.VODEpisodes(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	progress, err := s.Store.VODProgressOf(tv.Owner, "episode")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// Running times from the guide's details, when they were looked up already.
	var guide struct {
		Episodes map[string]string `json:"episodes"`
	}
	if data, _, kept, err := s.Store.VODDetails(id); err == nil && kept && data != "" {
		_ = json.Unmarshal([]byte(data), &guide)
	}
	seasons := []vodSeasonJSON{}
	for _, e := range eps {
		if len(seasons) == 0 || seasons[len(seasons)-1].Season != e.Season {
			seasons = append(seasons, vodSeasonJSON{Season: e.Season})
		}
		last := &seasons[len(seasons)-1]
		last.Episodes = append(last.Episodes, vodEpisodeJSON{ID: e.ID, Episode: e.Episode, Name: e.Title, Logo: e.Logo,
			Progress: fraction(progress[e.ID]), Duration: guide.Episodes[fmt.Sprintf("S%02dE%02d", e.Season, e.Episode)]})
	}
	// Its other version (dubbed ↔ [L]), for the page's Versão button.
	versions := []gin.H{}
	if twins, err := s.seriesTwins(); err == nil {
		if twin := twins[t.ID]; twin != 0 && !s.titleRefused(tv, "series", twin) {
			if o, err := s.Store.VODTitle(twin); err == nil {
				versions = append(versions, gin.H{"id": o.ID, "subtitled": films.Parse(o.Name).Subtitled})
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"id": t.ID, "name": t.Name, "logo": t.Logo, "seasons": seasons, "versions": versions})
}

// vodItem is a playable file: a movie or an episode.
type vodItem struct {
	Kind     string // "movie" | "episode"
	ID       int64
	SourceID int64
	Name     string
	URL      string
	TitleID  int64 // the episode's series (0 for a movie)
	Codec    string
	Length   float64
	// An episode's series name, season, number and own title ("" when it has none).
	SeriesName      string
	Season, Episode int
	Title           string
}

// vodItemOf finds a movie or an episode by kind and id (ErrNotFound when none).
func (s *Server) vodItemOf(kind string, id int64) (vodItem, error) {
	switch kind {
	case "movie":
		t, err := s.Store.VODTitle(id)
		if err != nil {
			return vodItem{}, err
		}
		if t.Kind != "movie" {
			return vodItem{}, store.ErrNotFound
		}
		return vodItem{Kind: "movie", ID: t.ID, SourceID: t.SourceID, Name: t.Name, URL: t.URL, Codec: t.Codec, Length: t.Length}, nil
	case "episode":
		e, err := s.Store.VODEpisode(id)
		if err != nil {
			return vodItem{}, err
		}
		t, err := s.Store.VODTitle(e.TitleID)
		if err != nil {
			return vodItem{}, err
		}
		return vodItem{Kind: "episode", ID: e.ID, SourceID: t.SourceID, Name: e.Name, URL: e.URL, TitleID: t.ID,
			Codec: e.Codec, Length: e.Length, SeriesName: t.Name, Season: e.Season, Episode: e.Episode, Title: e.Title}, nil
	}
	return vodItem{}, store.ErrNotFound
}

// vodPlaying is what presence records for a TV playing a file: negative ids keep it
// apart from the channels (movies -id, episodes -(1e9+id)).
func vodPlaying(it vodItem) presence.Playing {
	id := -it.ID
	if it.Kind == "episode" {
		id = -(1_000_000_000 + it.ID)
	}
	return presence.Playing{ChannelID: id, SourceID: it.SourceID, Kind: "stream", Name: it.Name, VODKind: it.Kind, VODID: it.ID}
}

// vodOfPresence reads back a vodPlaying id: ("movie" | "episode", its id); false for a
// channel.
func vodOfPresence(id int64) (string, int64, bool) {
	if id >= 0 {
		return "", 0, false
	}
	if n := -id; n > 1_000_000_000 {
		return "episode", n - 1_000_000_000, true
	}
	return "movie", -id, true
}

// tvVODPlay tells a TV how to play a movie or an episode: the file, the same through
// the server (the web player), where the account stopped, and the next episode.
func (s *Server) tvVODPlay(c *gin.Context) {
	tv, token, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	kind := c.Query("kind")
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if (kind != "movie" && kind != "episode") || err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?kind=movie|episode&id=n"})
		return
	}
	it, err := s.vodItemFor(tv, kind, id)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	progress, err := s.Store.VODProgressOf(tv.Owner, kind)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var next int64
	if it.Kind == "episode" {
		eps, err := s.Store.VODEpisodes(it.TitleID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		for i, e := range eps {
			if e.ID == it.ID && i+1 < len(eps) {
				next = eps[i+1].ID
			}
		}
	}
	p := progress[it.ID]
	answer := gin.H{
		"url": it.URL, "name": it.Name, "position": p.Position, "duration": p.Duration, "next": next,
		"proxy": "/api/tv/vod/stream/" + kind + "/" + itoa(it.ID) + "?token=" + url.QueryEscape(token),
		// "[L]": its subtitles are in the picture; the TV keeps its own off unless asked.
		"subtitled": films.Parse(it.Name).Subtitled || (it.Kind == "episode" && films.Parse(it.SeriesName).Subtitled),
	}
	if it.Kind == "episode" {
		// The TV shows the series' details over a paused episode, however it started.
		answer["series"], answer["seriesName"] = it.TitleID, it.SeriesName
		answer["season"], answer["episode"], answer["title"] = it.Season, it.Episode, it.Title
	}
	c.JSON(http.StatusOK, answer)
}

// Details are kept this long before the guide is asked again.
const (
	detailsKeep = 30 * 24 * time.Hour // found
	missKeep    = 7 * 24 * time.Hour  // the guide had nothing
)

// tvVODDetails answers what the content guide says about a movie or series ({found,
// synopsis, genre, …}), asking it only when nothing fresh is kept. A guide that fails
// answers found false and is asked again next time.
func (s *Server) tvVODDetails(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	kind, ok := vodKind(c)
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if !ok || err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?kind=movie|series&id=n"})
		return
	}
	t, err := s.Store.VODTitle(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.Kind != kind || s.titleRefused(tv, kind, id))) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	answer := func(data string) {
		d := map[string]any{}
		if data != "" {
			_ = json.Unmarshal([]byte(data), &d)
		}
		d["found"] = data != ""
		vodinfo.RepairMap(d) // the guide lost the accents of some titles: kept as it came, served repaired
		if kind == "movie" {
			name, year := details.CleanName(t.Name)
			s.withChannelTrailers(c.Request.Context(), kind, d, name, year)
		}
		c.JSON(http.StatusOK, d)
	}
	data, err := s.titleDetails(c.Request.Context(), kind, t, true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	answer(data)
}

// titleDetails is a title's details as kept (JSON; "" when nobody knows it), asked again
// (lookup) when there are none yet or they are from before what tvlive keeps now; a
// lookup that fails answers what was kept.
func (s *Server) titleDetails(ctx context.Context, kind string, t store.VODTitle, lookup bool) (string, error) {
	data, fetched, kept, err := s.Store.VODDetails(t.ID)
	if err != nil {
		return "", err
	}
	age := s.now().Sub(fetched)
	// Kept from before TMDB (no "source"), from TMDB before the cast was kept (no
	// "people"), a series' from before its years were (no "years"), or a cast from before
	// the actors' ids were kept: TMDB is asked once, now that it is on.
	fromTMDB := strings.Contains(data, `"source":"tmdb`)
	beforeTMDB := s.tmdbOn() && (data == "" || !strings.Contains(data, `"source":`) ||
		(fromTMDB && !strings.Contains(data, `"people":`)) ||
		(fromTMDB && kind == "series" && !strings.Contains(data, `"years":`)) ||
		(fromTMDB && strings.Contains(data, `"people":[{"name"`)) || // a cast without the actors' ids
		(fromTMDB && !strings.Contains(data, `"trailers":`)) || // from before the trailers (and their alternatives)
		(fromTMDB && !strings.Contains(data, `"collection":`))) // from before the film series
	if (kept && !beforeTMDB && ((data != "" && age < detailsKeep) || (data == "" && age < missKeep))) || !lookup || s.VODInfo == nil {
		return data, nil
	}
	d, found, err := s.VODInfo.Lookup(ctx, kind, t.Name, t.Logo, t.URL)
	if err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("content guide: %q: %v", t.Name, err))
		return data, nil // what was kept, if anything
	}
	data = ""
	if found {
		raw, _ := json.Marshal(d)
		data = string(raw)
	}
	if err := s.Store.SetVODDetails(t.ID, found, data, s.now()); err != nil {
		return "", err
	}
	return data, nil
}

// searchLimit is how many movies (and series) a search answers at most.
const searchLimit = 60

// searchTitle is a movie or series of the search index, its name folded once.
type searchTitle struct {
	id               int64
	name, logo, fold string
}

// vodSearchIndex holds the catalog's titles for searching, rebuilt when the catalog
// changes (a playlist refresh), so a search never folds 40 k names again.
type vodSearchIndex struct {
	mu      sync.Mutex
	version uint64
	built   bool
	kinds   map[string][]searchTitle // "movie" | "series" → titles by folded name
}

func (s *Server) searchIndex() (map[string][]searchTitle, error) {
	idx := &s.vodSearch
	idx.mu.Lock()
	defer idx.mu.Unlock()
	v := s.Store.VODVersion()
	if idx.built && idx.version == v {
		return idx.kinds, nil
	}
	kinds := map[string][]searchTitle{}
	for _, kind := range []string{"movie", "series"} {
		titles, _, err := s.Store.VODCatalog(kind)
		if err != nil {
			return nil, err
		}
		list := make([]searchTitle, 0, len(titles))
		for _, t := range titles {
			list = append(list, searchTitle{id: t.ID, name: t.Name, logo: t.Logo, fold: channels.Fold(t.Name)})
		}
		sort.SliceStable(list, func(i, j int) bool { return channels.FoldedLess(list[i].fold, list[j].fold) })
		kinds[kind] = list
	}
	idx.kinds, idx.version, idx.built = kinds, v, true
	return kinds, nil
}

// tvVODSearch finds movies and series whose name has every word of ?q= (case and
// accents aside), by name, at most searchLimit of each, with the account's progress.
func (s *Server) tvVODSearch(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	words := strings.Fields(channels.Fold(c.Query("q")))
	out := gin.H{"movies": []vodTitleJSON{}, "series": []vodTitleJSON{}}
	if len(words) == 0 {
		c.JSON(http.StatusOK, out)
		return
	}
	kinds, err := s.searchIndex()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, kind := range []string{"movie", "series"} {
		var progress map[int64]store.VODProgress
		if kind == "movie" {
			progress, err = s.Store.VODProgressOf(tv.Owner, "movie")
		} else {
			progress, err = s.Store.LastEpisodes(tv.Owner)
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		blocked, _, err := s.blockedTitles(tv, kind)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		found := []vodTitleJSON{}
		var films filmView
		if kind == "movie" {
			if films, err = s.filmView(func(id int64) bool { return !blocked[id] }, progress); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		seenFilm := map[int64]bool{}
		for _, t := range kinds[kind] { // already by name: the first matches are the answer
			if blocked[t.id] {
				continue
			}
			if kind == "movie" { // a film once, whichever copy matched first
				if r := films.row(t.id); seenFilm[r] {
					continue
				} else {
					seenFilm[r] = true
				}
			}
			all := true
			for _, w := range words {
				if !strings.Contains(t.fold, w) {
					all = false
					break
				}
			}
			if all {
				found = append(found, vodTitleJSON{ID: t.id, Name: t.name, Logo: t.logo, Progress: fraction(progress[t.id])})
				if len(found) == searchLimit {
					break
				}
			}
		}
		if kind == "movie" {
			found = filmRows(films, found)
		}
		if kind == "movie" {
			out["movies"] = found
		} else {
			out["series"] = found
		}
	}
	c.JSON(http.StatusOK, out)
}

// tvVODProgress records where the account stopped: {kind, id, position, duration}.
func (s *Server) tvVODProgress(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		Kind     string  `json:"kind"`
		ID       int64   `json:"id"`
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.Kind != "movie" && body.Kind != "episode") ||
		body.Position < 0 || body.Duration < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {kind: movie|episode, id, position, duration}"})
		return
	}
	s.sawItem(tv, body.Kind, body.ID, false)
	if _, err := s.vodItemFor(tv, body.Kind, body.ID); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	err := s.Store.SetVODProgress(tv.Owner, store.VODProgress{Kind: body.Kind, ItemID: body.ID,
		Position: body.Position, Duration: body.Duration, Updated: s.now()})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// tvVODStream passes a movie or episode file through the server, for the web player
// (?token= as a <video> cannot send headers). Only catalog files: never an open proxy.
// Range passes through, so the player can seek; the browser's cookies never leave.
func (s *Server) tvVODStream(c *gin.Context) {
	tv, err := s.Store.FindTVByTokenHash(hashQueryToken(c))
	if err != nil || tv.Revoked {
		c.Status(http.StatusUnauthorized)
		return
	}
	id, ok := pathID(c)
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	it, err := s.vodItemFor(tv, c.Param("kind"), id)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, it.URL, nil)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return
	}
	for _, h := range []string{"Range", "If-Range", "User-Agent"} {
		if v := c.GetHeader(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	resp, err := vodFiles.Do(req)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(h); v != "" {
			c.Header(h, v)
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Status(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body) // ends when the player goes away (the request's context)
}

// hashQueryToken is the hash of the ?token= of a request ("" when absent).
func hashQueryToken(c *gin.Context) string {
	t := c.Query("token")
	if t == "" {
		return ""
	}
	return auth.HashToken(t)
}
