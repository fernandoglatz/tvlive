package web

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/films"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
)

// What a TV may not see (set per TV on the TVs page): blocked channel groups, channels,
// cameras and movie or series categories are not there for it at all: not in its list
// or numbers, not playable, not found by search.

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k, on := range m {
		if on {
			out = append(out, k)
		}
	}
	return out
}

// channelBlocked tells whether c is blocked for the TV: itself or its group (as the TVs
// name it).
func channelBlocked(b store.Blocks, c store.Channel, names map[int64]string) bool {
	return b.Channels[c.ID] || b.Groups[channels.GroupOf(c, names)]
}

// withoutBlocked drops the channels a TV may not see.
func withoutBlocked(b store.Blocks, chs []store.Channel, names map[int64]string) []store.Channel {
	if len(b.Groups) == 0 && len(b.Channels) == 0 {
		return chs
	}
	out := make([]store.Channel, 0, len(chs))
	for _, c := range chs {
		if !channelBlocked(b, c, names) {
			out = append(out, c)
		}
	}
	return out
}

func vodCategoriesOf(b store.Blocks, kind string) []string {
	if kind == "movie" {
		return keys(b.Movies)
	}
	return keys(b.Series)
}

// blockedTitles is the titles of a kind ("movie" | "series") a TV may not see.
func (s *Server) blockedTitles(tv store.TV, kind string) (map[int64]bool, store.Blocks, error) {
	b, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		return nil, b, err
	}
	ids, err := s.Store.VODTitlesIn(kind, vodCategoriesOf(b, kind))
	return ids, b, err
}

// titleBlocked tells whether a TV may not see a movie or series (kind "movie" | "series").
func (s *Server) titleBlocked(tv store.TV, kind string, titleID int64) bool {
	b, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		return true
	}
	in, err := s.Store.VODTitleIn(titleID, vodCategoriesOf(b, kind))
	return err != nil || in
}

// vodItemFor is vodItemOf for a TV: a blocked title is not found.
func (s *Server) vodItemFor(tv store.TV, kind string, id int64) (vodItem, error) {
	it, err := s.vodItemOf(kind, id)
	if err != nil {
		return it, err
	}
	title, titleKind := it.ID, "movie"
	if it.Kind == "episode" {
		title, titleKind = it.TitleID, "series"
	}
	if s.titleRefused(tv, titleKind, title) {
		return vodItem{}, store.ErrNotFound
	}
	return it, nil
}

// withoutBlockedTitles drops blocked titles from a catalog, and the categories left empty.
func withoutBlockedTitles(titles []store.VODTitle, cats []store.VODCategory, blocked map[int64]bool) ([]store.VODTitle, []store.VODCategory) {
	if len(blocked) == 0 {
		return titles, cats
	}
	keep := titles[:0:0]
	for _, t := range titles {
		if !blocked[t.ID] {
			keep = append(keep, t)
		}
	}
	var keepCats []store.VODCategory
	for _, c := range cats {
		var ids []int64
		for _, id := range c.IDs {
			if !blocked[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			keepCats = append(keepCats, store.VODCategory{Name: c.Name, IDs: ids})
		}
	}
	return keep, keepCats
}

// channelBlockedFor tells whether a TV may not see a channel (its blocks, read now).
func (s *Server) channelBlockedFor(tv store.TV, c store.Channel) bool {
	b, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		return true
	}
	_, names := s.sourceNames()
	return channelBlocked(b, c, names)
}

type blockChannel struct {
	ID      int64
	Number  int
	Name    string
	Camera  bool
	Blocked bool
}

type blockGroup struct {
	Name     string
	Blocked  bool
	Channels []blockChannel
}

type blockCategory struct {
	Name    string
	Blocked bool
}

// findTV finds a TV by id (ErrNotFound).
func (s *Server) findTV(id int64) (store.TV, error) {
	tvs, err := s.Store.ListTVs()
	if err != nil {
		return store.TV{}, err
	}
	for _, tv := range tvs {
		if tv.ID == id {
			return tv, nil
		}
	}
	return store.TV{}, store.ErrNotFound
}

// tvBlocksPage shows what a TV may not see: channel groups (expandable to their
// channels and cameras) and movie and series categories, as checkboxes.
func (s *Server) tvBlocksPage(c *gin.Context) {
	id, ok := pathID(c)
	tv, err := s.findTV(id)
	if !ok || err != nil {
		c.String(http.StatusNotFound, "no such TV")
		return
	}
	b, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	_, names := s.sourceNames()
	var groups []*blockGroup
	at := map[string]*blockGroup{}
	for _, tc := range s.tvList(chs, "", "", names) {
		g := at[tc.Group]
		if g == nil {
			g = &blockGroup{Name: tc.Group, Blocked: b.Groups[tc.Group]}
			at[tc.Group] = g
			groups = append(groups, g)
		}
		g.Channels = append(g.Channels, blockChannel{ID: tc.ID, Number: tc.Number, Name: tc.Name, Camera: tc.Kind == "camera",
			Blocked: b.Channels[tc.ID]})
	}
	categories := func(kind string, blocked map[string]bool) []blockCategory {
		list, _ := s.Store.VODCategoryNames(kind)
		out := make([]blockCategory, 0, len(list))
		for _, n := range list {
			out = append(out, blockCategory{Name: n, Blocked: blocked[n]})
		}
		return out
	}
	render(c, "blocks.html", "tvs", gin.H{"TV": tv, "Groups": groups,
		"Movies": categories("movie", b.Movies), "Series": categories("series", b.Series)})
}

// tvBlocksSave replaces what a TV may not see with the form's checked boxes (group,
// channel, movies, series); the TV reloads its list.
func (s *Server) tvBlocksSave(c *gin.Context) {
	id, ok := pathID(c)
	tv, err := s.findTV(id)
	if !ok || err != nil {
		c.String(http.StatusNotFound, "no such TV")
		return
	}
	b := store.Blocks{Groups: map[string]bool{}, Channels: map[int64]bool{}, Movies: map[string]bool{}, Series: map[string]bool{}}
	for _, g := range c.PostFormArray("group") {
		b.Groups[g] = true
	}
	for _, v := range c.PostFormArray("channel") {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			b.Channels[n] = true
		}
	}
	for _, g := range c.PostFormArray("movies") {
		b.Movies[g] = true
	}
	for _, g := range c.PostFormArray("series") {
		b.Series[g] = true
	}
	if err := s.Store.SetTVBlocks(tv.ID, b); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("%s changed what %q may see", userOf(c), tv.Name))
	redirect(c, "/tvs")
}

// tvInfoCounts answers what this TV has (its restrictions aside): {channels, radios,
// cameras, movies, series, episodes}, for the TV's Info menu.
func (s *Server) tvInfoCounts(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	b, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_, names := s.sourceNames()
	out := gin.H{}
	var tvs, radios, cameras int
	// A channel in several groups (its qualities linked by name) counts once.
	linked := map[int64]bool{} // the other qualities of channels already counted
	playable, err := s.Store.ListPlayable()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	qualities := channels.QualitiesByChannel(playable)
	for _, ch := range withoutBlocked(b, chs, names) {
		if linked[ch.ID] {
			continue
		}
		for _, q := range qualities[ch.ID] {
			if q.ID != ch.ID {
				linked[q.ID] = true
			}
		}
		switch {
		case ch.Kind == "camera":
			cameras++
		case channels.IsRadio(ch):
			radios++
		default:
			tvs++
		}
	}
	out["channels"], out["radios"], out["cameras"] = tvs, radios, cameras
	for _, kind := range []string{"movie", "series"} {
		titles, _, err := s.Store.VODCatalog(kind)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		blocked, err := s.Store.VODTitlesIn(kind, vodCategoriesOf(b, kind))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		n := 0
		filmsSeen := map[string]bool{} // a film (or series) listed in several copies counts once
		var keyOf map[int64]string
		if kind == "movie" {
			if keyOf, _, err = s.films(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		var episodes int
		var perSeries map[int64]int
		if kind == "series" {
			if perSeries, err = s.Store.VODEpisodeCounts(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		for _, t := range titles {
			if blocked[t.ID] {
				continue
			}
			episodes += perSeries[t.ID]
			key := keyOf[t.ID]
			if key == "" {
				key = films.Key(t.Name, 0)
			}
			if !filmsSeen[key] {
				filmsSeen[key] = true
				n++
			}
		}
		if kind == "movie" {
			out["movies"] = n
		} else {
			out["series"], out["episodes"] = n, episodes
		}
	}
	c.JSON(http.StatusOK, out)
}
