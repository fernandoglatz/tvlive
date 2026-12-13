package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/subtitles"
)

// SubtitleFinder finds and downloads subtitles (subtitles.Client on SubDL).
type SubtitleFinder interface {
	Search(ctx context.Context, q subtitles.Query) ([]subtitles.Option, error)
	Download(ctx context.Context, link string) (string, error)
}

// subsSearchKeep: how long a search is remembered (SubDL's catalog changes slowly).
const subsSearchKeep = 6 * time.Hour

// subsTries: how many subtitles of a language are downloaded at most for one answer
// (a broken zip, a RAR) before giving up.
const subsTries = 3

// subtitleCache remembers SubDL's answers and lets one download run at a time, so TVs
// asking together download a subtitle once.
type subtitleCache struct {
	mu       sync.Mutex
	searches map[string]subsSearch
	fetch    sync.Mutex
}

type subsSearch struct {
	options []subtitles.Option
	at      time.Time
}

// subtitleItem reads ?kind=movie|episode&id=n for a paired TV, the item as that TV may
// see it; false when it has answered an error.
func (s *Server) subtitleItem(c *gin.Context) (vodItem, bool) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return vodItem{}, false
	}
	kind := c.Query("kind")
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if (kind != "movie" && kind != "episode") || err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?kind=movie|episode&id=n"})
		return vodItem{}, false
	}
	it, err := s.vodItemFor(tv, kind, id)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return vodItem{}, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return vodItem{}, false
	}
	return it, true
}

// subtitleQuery is what SubDL is asked for an item: a movie's name and year (from the
// name or the guide's release date), an episode's series, season and number; false
// when it cannot be searched (an episode without season or number).
func (s *Server) subtitleQuery(it vodItem) (subtitles.Query, bool) {
	if it.Kind == "episode" {
		title, _ := subtitles.TitleYear(it.SeriesName, "")
		_, tmdbID, _ := s.keptDetails(it.TitleID, 0)
		return subtitles.Query{Title: title, Season: it.Season, Episode: it.Episode, TMDBID: tmdbID},
			title != "" && it.Season > 0 && it.Episode > 0
	}
	released, tmdbID, _ := s.keptDetails(it.ID, 0)
	title, year := subtitles.TitleYear(it.Name, released)
	return subtitles.Query{Title: title, Year: year, TMDBID: tmdbID}, title != ""
}

// keptDetails: a title's release date, TMDB id and running time from its kept details
// ("", 0, "": none). The title is titleID, else id (a movie: its own id).
func (s *Server) keptDetails(titleID, id int64) (string, int64, string) {
	if titleID == 0 {
		titleID = id
	}
	data, _, ok, err := s.Store.VODDetails(titleID)
	if err != nil || !ok || data == "" {
		return "", 0, ""
	}
	var d struct {
		Released string `json:"released"`
		TMDBID   int64  `json:"tmdbId"`
		Duration string `json:"duration"`
	}
	if json.Unmarshal([]byte(data), &d) != nil {
		return "", 0, ""
	}
	return d.Released, d.TMDBID, d.Duration
}

// subtitleOptions: what SubDL has for an item, remembered for subsSearchKeep.
func (s *Server) subtitleOptions(ctx context.Context, it vodItem) ([]subtitles.Option, error) {
	key := it.Kind + " " + itoa(it.ID) + " " + it.Name
	s.subs.mu.Lock()
	kept, ok := s.subs.searches[key]
	s.subs.mu.Unlock()
	if ok && s.now().Sub(kept.at) < subsSearchKeep {
		return kept.options, nil
	}
	q, ok := s.subtitleQuery(it)
	if !ok {
		return nil, nil
	}
	options, err := s.Subtitles.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	s.subs.mu.Lock()
	if s.subs.searches == nil {
		s.subs.searches = map[string]subsSearch{}
	}
	s.subs.searches[key] = subsSearch{options: options, at: s.now()}
	s.subs.mu.Unlock()
	return options, nil
}

// tvVODSubtitles answers the languages a movie or episode has subtitles in:
// {enabled, langs: ["pt", "en"]} (enabled false: no SubDL key on this server).
func (s *Server) tvVODSubtitles(c *gin.Context) {
	it, ok := s.subtitleItem(c)
	if !ok {
		return
	}
	if s.Subtitles == nil {
		c.JSON(http.StatusOK, gin.H{"enabled": false, "langs": []string{}})
		return
	}
	options, err := s.subtitleOptions(c.Request.Context(), it)
	if err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("subtitles: %q: %v", it.Name, err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "subtitles unavailable"})
		return
	}
	langs := []string{}
	seen := map[string]bool{}
	for _, o := range options {
		if !seen[o.Lang] {
			seen[o.Lang] = true
			langs = append(langs, o.Lang)
		}
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "langs": langs})
}

type subtitleJSON struct {
	Lang    string          `json:"lang"`
	Release string          `json:"release"`
	Cues    json.RawMessage `json:"cues"`
}

// errSubsUnavailable: SubDL could not be asked (logged).
var errSubsUnavailable = errors.New("subtitles unavailable")

// subtitleFor is an item's subtitle in lang: the one kept, else the first of that language
// SubDL serves readable, kept from then on. ok false: none (or no SubDL key);
// errSubsUnavailable when SubDL failed.
func (s *Server) subtitleFor(ctx context.Context, it vodItem, lang string) (store.VODSubtitle, bool, error) {
	s.subs.fetch.Lock()
	defer s.subs.fetch.Unlock()
	kept, ok, err := s.Store.VODSubtitle(it.Kind, it.ID, lang, it.Name)
	if err != nil || ok {
		return kept, ok, err
	}
	if s.Subtitles == nil {
		return store.VODSubtitle{}, false, nil
	}
	options, err := s.subtitleOptions(ctx, it)
	if err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("subtitles: %q: %v", it.Name, err))
		return store.VODSubtitle{}, false, errSubsUnavailable
	}
	// The subtitle of the file's cut first (an extended file: an extended subtitle).
	_, _, runtime := s.keptDetails(it.TitleID, it.ID)
	options = subtitles.Rank(options, it.Length, subtitles.RuntimeMinutes(runtime))
	tries := 0
	for _, o := range options {
		if o.Lang != lang || tries == subsTries {
			continue
		}
		tries++
		text, err := s.Subtitles.Download(ctx, o.URL)
		if err != nil {
			s.Logs.Add(logs.Warn, "", fmt.Sprintf("subtitles: %q (%s): %v", it.Name, o.Release, err))
			continue
		}
		cues := subtitles.ParseCues(text)
		if len(cues) == 0 {
			continue
		}
		raw, _ := json.Marshal(cues)
		v := store.VODSubtitle{Name: it.Name, Release: o.Release, Cues: string(raw), Fetched: s.now()}
		if err := s.Store.SetVODSubtitle(it.Kind, it.ID, lang, v); err != nil {
			return store.VODSubtitle{}, false, err
		}
		return v, true, nil
	}
	return store.VODSubtitle{}, false, nil
}

// tvVODSubtitle answers an item's subtitle in ?lang= ({lang, release, cues: [{s, e,
// t}]}), see subtitleFor. 404 when there is none.
func (s *Server) tvVODSubtitle(c *gin.Context) {
	it, ok := s.subtitleItem(c)
	if !ok {
		return
	}
	lang := c.Query("lang")
	sub, ok, err := s.subtitleFor(c.Request.Context(), it, lang)
	switch {
	case errors.Is(err, errSubsUnavailable):
		c.JSON(http.StatusBadGateway, gin.H{"error": "subtitles unavailable"})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	case !ok:
		c.JSON(http.StatusNotFound, gin.H{"error": "no subtitles"})
	default:
		writeJSON(c, subtitleJSON{Lang: lang, Release: sub.Release, Cues: json.RawMessage(sub.Cues)})
	}
}
