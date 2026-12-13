package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/vodinfo"

	"github.com/gin-gonic/gin"
)

// PersonSearch finds actors by name on TMDB (the details finder, when TMDB is on).
type PersonSearch interface {
	SearchPerson(ctx context.Context, query string) ([]tmdb.PersonHit, error)
}

// actorSearchMax: the most actors Buscar shows.
const actorSearchMax = 20

type actorJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Photo  string `json:"photo"`
	Titles int    `json:"titles"` // titles of the playlist (this TV may see) whose kept cast has them
}

// keptActors: the actors in the kept casts of the titles a TV may see, once each (name and
// photo from the first title that has them), sorted by name ignoring case and accents.
// Actors without a TMDB id (no page to open) are left out.
func (s *Server) keptActors(tv store.TV) ([]actorJSON, error) {
	casts, err := s.Store.VODCasts()
	if err != nil {
		return nil, err
	}
	blocked := map[string]map[int64]bool{}
	for _, kind := range []string{"movie", "series"} {
		if blocked[kind], _, err = s.blockedTitles(tv, kind); err != nil {
			return nil, err
		}
	}
	byID := map[int64]*actorJSON{}
	out := []*actorJSON{}
	for _, c := range casts {
		if blocked[c.Kind][c.TitleID] {
			continue
		}
		var people []vodinfo.Person
		if json.Unmarshal([]byte(c.People), &people) != nil {
			continue // not a cast: skipped, the rest still listed
		}
		seen := map[int64]bool{} // an actor twice in one cast counts once
		for _, p := range people {
			if p.ID <= 0 || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			a := byID[p.ID]
			if a == nil {
				a = &actorJSON{ID: p.ID, Name: p.Name}
				byID[p.ID] = a
				out = append(out, a)
			}
			if a.Photo == "" {
				a.Photo = p.Photo
			}
			a.Titles++
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return channels.Fold(out[i].Name) < channels.Fold(out[j].Name)
	})
	list := make([]actorJSON, 0, len(out))
	for _, a := range out {
		list = append(list, *a)
	}
	return list, nil
}

// tvActors (Atores) lists the actors of the casts kept so far: a title's cast is kept the
// first time its page is opened. 404 when TMDB is off (no actor page to open).
func (s *Server) tvActors(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	if !s.tmdbOn() {
		c.JSON(http.StatusNotFound, gin.H{"error": "no TMDB"})
		return
	}
	list, err := s.keptActors(tv)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"actors": list})
}

// tvActorSearch (Buscar) finds actors by name on TMDB (?q=), at most actorSearchMax: the
// ones in the kept casts first (with how many titles they are in), then the rest in TMDB's
// order. None when the query is blank or TMDB is off, so Buscar keeps working.
func (s *Server) tvActorSearch(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	q := strings.TrimSpace(c.Query("q"))
	look, ok := s.VODInfo.(PersonSearch)
	if q == "" || !ok || !s.tmdbOn() {
		c.JSON(http.StatusOK, gin.H{"actors": []actorJSON{}})
		return
	}
	hits, err := look.SearchPerson(c.Request.Context(), q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	kept, err := s.keptActors(tv)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	titles := map[int64]int{}
	for _, a := range kept {
		titles[a.ID] = a.Titles
	}
	known, rest := []actorJSON{}, []actorJSON{}
	for _, h := range hits {
		a := actorJSON{ID: h.ID, Name: h.Name, Photo: h.Photo, Titles: titles[h.ID]}
		if a.Titles > 0 {
			known = append(known, a)
		} else {
			rest = append(rest, a)
		}
	}
	found := append(known, rest...)
	if len(found) > actorSearchMax {
		found = found[:actorSearchMax]
	}
	c.JSON(http.StatusOK, gin.H{"actors": found})
}
