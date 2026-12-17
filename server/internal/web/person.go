package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/details"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"

	"github.com/gin-gonic/gin"
)

// PersonLookup finds an actor on TMDB (the details finder, when TMDB is on).
type PersonLookup interface {
	Person(ctx context.Context, id int64) (tmdb.Actor, error)
}

type playJSON struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	// Locked: blocked for this TV; it plays after the account's PIN (see unlock.go).
	Locked bool `json:"locked,omitempty"`
}

type creditJSON struct {
	Kind      string    `json:"kind"`
	TMDBID    int64     `json:"tmdbId,omitempty"`
	Title     string    `json:"title"`
	Year      int       `json:"year"`
	Character string    `json:"character,omitempty"`
	Poster    string    `json:"poster,omitempty"`
	Play      *playJSON `json:"play"` // the playlist's title (null: not in it, or blocked here)
}

// tvPerson is an actor's page (?id= their TMDB id): who they are and every film and series
// they appeared in, newest first, with the playlist's title when it has it.
func (s *Server) tvPerson(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?id=<tmdb person id>"})
		return
	}
	look, ok := s.VODInfo.(PersonLookup)
	if !ok || !s.tmdbOn() {
		c.JSON(http.StatusNotFound, gin.H{"error": "no TMDB"})
		return
	}
	a, err := look.Person(c.Request.Context(), id)
	if errors.Is(err, tmdb.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such person"})
		return
	}
	fail := func(err error) { c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()}) }
	if err != nil {
		fail(err)
		return
	}
	match, err := s.playlistMatcher(tv)
	if err != nil {
		fail(err)
		return
	}
	credits := make([]creditJSON, 0, len(a.Credits))
	for _, cr := range a.Credits {
		credits = append(credits, creditJSON{Kind: cr.Kind, TMDBID: cr.TMDBID, Title: cr.Title, Year: cr.Year, Character: cr.Character,
			Poster: cr.Poster, Play: match(cr)})
	}
	c.JSON(http.StatusOK, gin.H{"name": a.Name, "photo": a.Photo, "place": a.Place, "bio": a.Bio,
		"birthday": dayMonthYear(a.Birthday), "deathday": dayMonthYear(a.Deathday), "age": age(a.Birthday, a.Deathday, s.now()),
		"credits": credits})
}

// dayMonthYear: "1995-12-27" → "27/12/1995" ("" when not a date).
func dayMonthYear(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return ""
	}
	return t.Format("02/01/2006")
}

// age in whole years on now, or on the day of death; 0 without a birthday.
func age(birthday, deathday string, now time.Time) int {
	b, err := time.Parse("2006-01-02", birthday)
	if err != nil {
		return 0
	}
	if d, err := time.Parse("2006-01-02", deathday); err == nil {
		now = d
	}
	y := now.Year() - b.Year()
	if now.Month() < b.Month() || (now.Month() == b.Month() && now.Day() < b.Day()) {
		y--
	}
	return y
}

// playlistMatcher tells which playlist title (if any) a TMDB film or series is, for a TV:
// by the TMDB id kept in its details, else by the cleaned, folded name (pt-BR or original);
// titles blocked for the TV are never offered.
func (s *Server) playlistMatcher(tv store.TV) (func(tmdb.Credit) *playJSON, error) {
	byTMDB, err := s.Store.VODTMDBIDs()
	if err != nil {
		return nil, err
	}
	kinds, err := s.searchIndex()
	if err != nil {
		return nil, err
	}
	// The playlist's titles by name, with the year their name carries (0: none), in list
	// order; titles whose TMDB id is known, by it (to rule them out for other films).
	type named struct {
		id   int64
		year int
	}
	pin := s.hasPin(tv.Owner) // a blocked title is offered locked (it plays after the PIN)
	byName := map[string]map[string][]named{}
	tmdbOf := map[string]map[int64]int64{}
	blocked := map[string]map[int64]bool{}
	for _, kind := range []string{"movie", "series"} {
		byName[kind] = map[string][]named{}
		tmdbOf[kind] = map[int64]int64{}
		for tmdbID, tid := range byTMDB[kind] {
			tmdbOf[kind][tid] = tmdbID
		}
		for _, t := range kinds[kind] {
			name, year := details.CleanName(t.name)
			if key := channels.Fold(name); key != "" {
				byName[kind][key] = append(byName[kind][key], named{t.id, year})
			}
		}
		if blocked[kind], _, err = s.blockedTitles(tv, kind); err != nil {
			return nil, err
		}
	}
	// byTitle: a title of that name that can be the film: not one known as another TMDB
	// title, nor one whose name says another year; the one whose name says its year first
	// (2026-12-10: Dune 2021 took the playlist's "Duna" known as the 1984 film).
	byTitle := func(cr tmdb.Credit, title string) int64 {
		var first int64
		for _, n := range byName[cr.Kind][channels.Fold(title)] {
			if known := tmdbOf[cr.Kind][n.id]; known != 0 && cr.TMDBID != 0 && known != cr.TMDBID {
				continue
			}
			if n.year != 0 && cr.Year != 0 && n.year != cr.Year {
				continue
			}
			if n.year != 0 && n.year == cr.Year {
				return n.id
			}
			if first == 0 {
				first = n.id
			}
		}
		return first
	}
	return func(cr tmdb.Credit) *playJSON {
		tid := byTMDB[cr.Kind][cr.TMDBID]
		if tid == 0 {
			tid = byTitle(cr, cr.Title)
		}
		if tid == 0 && cr.Original != "" {
			tid = byTitle(cr, cr.Original)
		}
		if tid == 0 {
			return nil
		}
		if blocked[cr.Kind][tid] && !s.unlocked(tv, cr.Kind, tid) {
			if !pin {
				return nil
			}
			return &playJSON{Kind: cr.Kind, ID: tid, Locked: true}
		}
		return &playJSON{Kind: cr.Kind, ID: tid}
	}, nil
}

// CollectionLookup finds a film series on TMDB (the details finder, when TMDB is on).
type CollectionLookup interface {
	Collection(ctx context.Context, id int64) (tmdb.Collection, error)
}

// tvCollection is a film series (?id= its TMDB id): its name, overview, poster and films in
// newest first, with the playlist's title when it has it.
func (s *Server) tvCollection(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?id=<tmdb collection id>"})
		return
	}
	look, ok := s.VODInfo.(CollectionLookup)
	if !ok || !s.tmdbOn() {
		c.JSON(http.StatusNotFound, gin.H{"error": "no TMDB"})
		return
	}
	col, err := look.Collection(c.Request.Context(), id)
	if errors.Is(err, tmdb.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such collection"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	match, err := s.playlistMatcher(tv)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	films := make([]creditJSON, 0, len(col.Parts))
	for _, p := range col.Parts {
		films = append(films, creditJSON{Kind: p.Kind, TMDBID: p.TMDBID, Title: p.Title, Year: p.Year, Poster: p.Poster, Play: match(p)})
	}
	c.JSON(http.StatusOK, gin.H{"name": col.Name, "overview": col.Overview, "poster": col.Poster, "films": films})
}
