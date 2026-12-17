package web

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/store"
)

// Novidades: what reached the playlists in the admin's window (14 days unless set).

type newsTitleJSON struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Logo     string  `json:"logo,omitempty"`
	Added    int64   `json:"added"`
	Progress float64 `json:"progress,omitempty"`
}

type newsSeriesJSON struct {
	newsTitleJSON
	NewEpisodes int `json:"newEpisodes"`
	Latest      struct {
		Season  int `json:"season"`
		Episode int `json:"episode"`
	} `json:"latest"`
}

// tvNews answers what is new for this TV, newest first: {days, channels: [id],
// channelAdded: {id: unix}, movies, series} — only what it may see.
func (s *Server) tvNews(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	days := s.Store.NewsDays()
	since := s.now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	fail := func(err error) { c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()}) }
	byID, err := s.channelsForTV(tv)
	if err != nil {
		fail(err)
		return
	}
	newChs, err := s.Store.NewChannels(since)
	if err != nil {
		fail(err)
		return
	}
	chs := []int64{}
	chAdded := map[int64]int64{} // each listed channel's date, for the TV's timeline by day
	for _, n := range newChs {
		if _, ok := byID[n.ID]; ok {
			chs = append(chs, n.ID)
			chAdded[n.ID] = n.Added
		}
	}
	newMovies, err := s.Store.NewMovies(since)
	if err != nil {
		fail(err)
		return
	}
	progress, err := s.Store.VODProgressOf(tv.Owner, "movie")
	if err != nil {
		fail(err)
		return
	}
	movies := []newsTitleJSON{}
	films, err := s.filmView(func(id int64) bool { return !s.titleBlocked(tv, "movie", id) }, progress)
	if err != nil {
		fail(err)
		return
	}
	seenFilm := map[int64]bool{} // a film arriving in several copies is new once, on its best copy
	for _, m := range newMovies {
		if s.titleBlocked(tv, "movie", m.ID) {
			continue
		}
		row := films.row(m.ID)
		if seenFilm[row] {
			continue
		}
		seenFilm[row] = true
		j := newsTitle(m, films.filmProgress(m.ID))
		j.ID = row
		if cs := films.of(m.ID); len(cs) > 0 {
			j.Name = filmName(cs[0].Name)
			if cs[0].Logo != "" {
				j.Logo = cs[0].Logo
			}
		}
		movies = append(movies, j)
	}
	newSeries, err := s.Store.NewSeries(since)
	if err != nil {
		fail(err)
		return
	}
	watched, err := s.Store.LastEpisodes(tv.Owner)
	if err != nil {
		fail(err)
		return
	}
	twins, err := s.seriesTwins()
	if err != nil {
		fail(err)
		return
	}
	isNew := make(map[int64]bool, len(newSeries))
	for _, n := range newSeries {
		isNew[n.ID] = !s.titleBlocked(tv, "series", n.ID)
	}
	series := []newsSeriesJSON{}
	for _, n := range newSeries {
		if s.titleBlocked(tv, "series", n.ID) {
			continue
		}
		if hiddenTwin(twins, store.VODTitle{ID: n.ID, Name: n.Name}, func(id int64) bool { return isNew[id] }) {
			continue // its dubbed twin is new too: the pair once
		}
		j := newsSeriesJSON{newsTitleJSON: newsTitle(n.NewTitle, fraction(watched[n.ID])), NewEpisodes: n.NewEpisodes}
		j.Latest.Season, j.Latest.Episode = n.Season, n.Episode
		series = append(series, j)
	}
	c.JSON(http.StatusOK, gin.H{"days": days, "channels": chs, "channelAdded": chAdded, "movies": movies, "series": series})
}

func newsTitle(t store.NewTitle, progress float64) newsTitleJSON {
	return newsTitleJSON{ID: t.ID, Name: t.Name, Logo: t.Logo, Added: t.Added, Progress: progress}
}
