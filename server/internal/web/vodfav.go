package web

import (
	"errors"
	"net/http"

	"fernandoglatz/tvlive/internal/store"

	"github.com/gin-gonic/gin"
)

// tvVODFavorite stars or unstars a movie or series for the TV's account:
// {"kind": "movie"|"series", "id": n, "favorite": bool}. 404 for a title the TV cannot see.
func (s *Server) tvVODFavorite(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		Kind     string `json:"kind"`
		ID       int64  `json:"id"`
		Favorite bool   `json:"favorite"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.Kind != "movie" && body.Kind != "series") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {kind: movie|series, id, favorite}"})
		return
	}
	if s.titleBlocked(tv, body.Kind, body.ID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if err := s.Store.SetVODFavorite(tv.Owner, body.Kind, body.ID, body.Favorite); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// tvVODFavorites lists the account's favorite movies and series, by name, with how far
// they were watched; titles blocked for this TV are left out.
func (s *Server) tvVODFavorites(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	out := gin.H{}
	for _, kind := range []string{"movie", "series"} {
		favs, err := s.Store.VODFavorites(tv.Owner, kind)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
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
		blocked, _, err := s.blockedTitles(tv, kind)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		list := []vodTitleJSON{}
		for _, f := range favs {
			if !blocked[f.ID] {
				list = append(list, vodTitleJSON{ID: f.ID, Name: f.Name, Logo: f.Logo, Progress: fraction(progress[f.ID])})
			}
		}
		if kind == "movie" {
			out["movies"] = list
		} else {
			out["series"] = list
		}
	}
	c.JSON(http.StatusOK, out)
}
