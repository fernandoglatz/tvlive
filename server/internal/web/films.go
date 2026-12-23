package web

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/details"
	"fernandoglatz/tvlive/internal/films"
	"fernandoglatz/tvlive/internal/store"

	"github.com/gin-gonic/gin"
)

// A film listed in several copies ("Oppenheimer", "Oppenheimer 4K [HDR]", "Oppenheimer [L]")
// is one row in the lists, on its best copy (internal/films: 4K dubbed, HD dubbed, 4K
// subtitled, HD subtitled); its page asks /api/tv/vod/copies which one plays.

// filmIndex is the movies grouped by film, rebuilt when the catalog changes and every
// filmIndexMaxAge (the panel's TMDB ids arrive after a refresh, in the background).
type filmIndex struct {
	mu      sync.Mutex
	built   bool
	version uint64
	at      time.Time
	keyOf   map[int64]string
	copies  map[string][]store.VODTitle
}

const filmIndexMaxAge = 10 * time.Minute

func (s *Server) films() (map[int64]string, map[string][]store.VODTitle, error) {
	idx := &s.filmIdx
	idx.mu.Lock()
	defer idx.mu.Unlock()
	v := s.Store.VODVersion()
	if idx.built && idx.version == v && s.now().Sub(idx.at) < filmIndexMaxAge {
		return idx.keyOf, idx.copies, nil
	}
	titles, _, err := s.Store.VODCatalog("movie")
	if err != nil {
		return nil, nil, err
	}
	tmdb, err := s.Store.MovieTMDBIDs()
	if err != nil {
		return nil, nil, err
	}
	dates, err := s.Store.MovieDates()
	if err != nil {
		return nil, nil, err
	}
	idx.keyOf, idx.copies = films.Group(titles, tmdb, dates)
	idx.version, idx.at, idx.built = v, s.now(), true
	return idx.keyOf, idx.copies, nil
}

// twinIndex is the series listed in a dubbed and an [L] version (films.SeriesTwins), built
// again when the catalog changes.
type twinIndex struct {
	mu      sync.Mutex
	built   bool
	version uint64
	twins   map[int64]int64
}

// seriesTwins is each series' other version (dubbed ↔ [L]; series id → twin id).
func (s *Server) seriesTwins() (map[int64]int64, error) {
	idx := &s.twinIdx
	idx.mu.Lock()
	defer idx.mu.Unlock()
	v := s.Store.VODVersion()
	if idx.built && idx.version == v {
		return idx.twins, nil
	}
	titles, _, err := s.Store.VODCatalog("series")
	if err != nil {
		return nil, err
	}
	idx.twins, idx.version, idx.built = films.SeriesTwins(titles), v, true
	return idx.twins, nil
}

// hiddenTwin tells a series the lists leave out: an [L] version whose dubbed twin is
// listed too (shown says which are).
func hiddenTwin(twins map[int64]int64, t store.VODTitle, shown func(int64) bool) bool {
	twin := twins[t.ID]
	return twin != 0 && films.Parse(t.Name).Subtitled && shown(twin)
}

// filmView answers, for one answer's allowed movies, a movie's film: its row (the best
// allowed copy), the film's progress (the copy updated last) and its allowed copies.
type filmView struct {
	keyOf    map[int64]string
	copies   map[string][]store.VODTitle
	allowed  func(id int64) bool
	progress map[int64]store.VODProgress
}

func (s *Server) filmView(allowed func(int64) bool, progress map[int64]store.VODProgress) (filmView, error) {
	keyOf, copies, err := s.films()
	return filmView{keyOf: keyOf, copies: copies, allowed: allowed, progress: progress}, err
}

// of is the allowed copies of id's film, best first (id alone when it is in none).
func (f filmView) of(id int64) []store.VODTitle {
	var out []store.VODTitle
	for _, c := range f.copies[f.keyOf[id]] {
		if f.allowed(c.ID) {
			out = append(out, c)
		}
	}
	return out
}

// row is the id the film shows under (its best allowed copy).
func (f filmView) row(id int64) int64 {
	for _, c := range f.copies[f.keyOf[id]] { // no list built: called for every row
		if f.allowed(c.ID) {
			return c.ID
		}
	}
	return id
}

// progress is the film's: the copy watched last.
func (f filmView) filmProgress(id int64) float64 {
	var last store.VODProgress
	for _, c := range f.of(id) {
		if p, ok := f.progress[c.ID]; ok && p.Updated.After(last.Updated) {
			last = p
		}
	}
	return fraction(last)
}

// filmName is a film's name without its copy's tags ("Oppenheimer 4K [HDR]" →
// "Oppenheimer"), the year kept when its name has one ("Duna (2021)"), and its edition
// ("Godzilla Minus One (Preto e Branco)": another version, never shown as the film).
func filmName(name string) string {
	if n, ok := filmNames.Load(name); ok {
		return n.(string)
	}
	clean, year := details.CleanName(name)
	n := clean
	if clean == "" {
		n = name
	} else {
		if ed := films.Edition(name); ed != "" {
			n += " (" + ed + ")"
		}
		if year > 0 {
			n += " (" + strconv.Itoa(year) + ")"
		}
	}
	filmNames.Store(name, n)
	return n
}

// filmNames remembers each name's filmName (the catalog names ~35 k rows per answer).
var filmNames sync.Map

type copyJSON struct {
	ID        int64   `json:"id"`
	UHD       bool    `json:"uhd,omitempty"`
	HDR       bool    `json:"hdr,omitempty"`
	Subtitled bool    `json:"subtitled,omitempty"`
	Progress  float64 `json:"progress,omitempty"`
	// Older: an earlier upload of a kind already listed (a film uploaded again, or a remake
	// sharing its name): the TV says "outra versão".
	Older bool `json:"older,omitempty"`
}

// tvVODCopies answers a movie's film: its copies best first ({id, uhd, hdr, subtitled,
// progress}) and copy, the one that plays: the account's pick, else the one being
// watched (unfinished, watched last), else the best.
func (s *Server) tvVODCopies(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?id=<movie id>"})
		return
	}
	f, key, cs, ok := s.copiesFor(c, tv, id)
	if !ok {
		return
	}
	picks, err := s.Store.VODCopyPicks(tv.Owner)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := struct {
		Copies []copyJSON `json:"copies"`
		Copy   int64      `json:"copy"`
	}{Copies: []copyJSON{}, Copy: cs[0].ID}
	var watching store.VODProgress
	listed := map[films.Copy]bool{}
	for _, t := range cs {
		p := films.Parse(t.Name)
		frac := fraction(f.progress[t.ID])
		kind := films.Copy{UHD: p.UHD, Subtitled: p.Subtitled}
		out.Copies = append(out.Copies, copyJSON{ID: t.ID, UHD: p.UHD, HDR: p.HDR, Subtitled: p.Subtitled, Progress: frac, Older: listed[kind]})
		listed[kind] = true
		if pr, ok := f.progress[t.ID]; ok && frac > 0 && frac < 0.95 && pr.Updated.After(watching.Updated) {
			watching = pr
			out.Copy = t.ID
		}
	}
	for _, t := range cs {
		if t.ID == picks[key] {
			out.Copy = t.ID
		}
	}
	c.JSON(http.StatusOK, out)
}

// tvVODCopy saves the copy of a film the account plays ({id: any copy, copyId}).
func (s *Server) tvVODCopy(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		ID     int64 `json:"id"`
		CopyID int64 `json:"copyId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {id, copyId}"})
		return
	}
	_, key, cs, ok := s.copiesFor(c, tv, body.ID)
	if !ok {
		return
	}
	for _, t := range cs {
		if t.ID == body.CopyID {
			if err := s.Store.SetVODCopyPick(tv.Owner, key, t.ID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "not a copy of that film"})
}

// copiesFor is a movie's film for this TV (its view, key and allowed copies); false
// once it answered an error.
func (s *Server) copiesFor(c *gin.Context, tv store.TV, id int64) (filmView, string, []store.VODTitle, bool) {
	blocked, _, err := s.blockedTitles(tv, "movie")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return filmView{}, "", nil, false
	}
	progress, err := s.Store.VODProgressOf(tv.Owner, "movie")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return filmView{}, "", nil, false
	}
	f, err := s.filmView(func(id int64) bool { return !blocked[id] || s.unlocked(tv, "movie", id) }, progress)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return filmView{}, "", nil, false
	}
	cs := f.of(id)
	if len(cs) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such movie"})
		return filmView{}, "", nil, false
	}
	return f, f.keyOf[id], cs, true
}

// filmRows collapses a list of movie rows to one per film (its best allowed copy, named
// without tags, with the film's progress), keeping the first place each film had.
func filmRows(f filmView, rows []vodTitleJSON) []vodTitleJSON {
	out := make([]vodTitleJSON, 0, len(rows))
	seen := map[int64]bool{}
	for _, r := range rows {
		id := f.row(r.ID)
		if seen[id] {
			continue
		}
		seen[id] = true
		name, logo := r.Name, r.Logo
		if cs := f.of(r.ID); len(cs) > 0 {
			name = cs[0].Name
			if cs[0].Logo != "" {
				logo = cs[0].Logo
			}
		}
		out = append(out, vodTitleJSON{ID: id, Name: filmName(name), Logo: logo, Progress: f.filmProgress(r.ID)})
	}
	return out
}

// filmCategoryIDs maps a category's movie ids to their films' rows, each once, in order.
func filmCategoryIDs(f filmView, ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		r := f.row(id)
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}
