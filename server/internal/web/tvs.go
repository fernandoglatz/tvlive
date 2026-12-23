package web

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
)

// maxTVName: longer names are cut (in characters).
const maxTVName = 40

// recentMax: how many channels a TV's Recents list holds.
const recentMax = 10

// continueMax: how many items the home's Continuar assistindo holds (?full=1).
const continueMax = 40

// historyMax: the most sessions the TVs page's history shows.
const historyMax = 200

// tvByID is the TV with that id (revoked ones too).
func (s *Server) tvByID(id int64) (store.TV, error) {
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

// visibleChannels is the channel list as the TVs number it, by channel id.
func (s *Server) visibleChannels() (map[int64]channels.TVChannel, []channels.TVChannel, error) {
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		return nil, nil, err
	}
	srcs, err := s.Store.ListSources()
	if err != nil {
		return nil, nil, err
	}
	names := make(map[int64]string, len(srcs))
	for _, src := range srcs {
		names[src.ID] = src.Name
	}
	list := s.tvList(chs, "", "", names)
	byID := make(map[int64]channels.TVChannel, len(list))
	for _, ch := range list {
		byID[ch.ID] = ch
	}
	return byID, list, nil
}

// tvRename sets a TV's name (form field name; cut to maxTVName characters).
func (s *Server) tvRename(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	name := strings.TrimSpace(c.PostForm("name"))
	if r := []rune(name); len(r) > maxTVName {
		name = strings.TrimSpace(string(r[:maxTVName]))
	}
	if name == "" {
		c.String(http.StatusBadRequest, "name required")
		return
	}
	old, err := s.tvByID(id)
	if err == nil {
		err = s.Store.RenameTV(id, name)
	}
	if errors.Is(err, store.ErrNotFound) {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("TV %q renamed to %q", old.Name, name))
	redirect(c, "/tvs")
}

// tvDelete removes a revoked TV, with its history (the TVs page's Remove).
func (s *Server) tvDelete(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	tv, err := s.tvByID(id)
	if err == nil {
		err = s.Store.DeleteTV(id)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
		return
	case errors.Is(err, store.ErrNotRevoked):
		c.String(http.StatusConflict, "revoke the TV first")
		return
	case err != nil:
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	s.Presence.Forget(id)
	s.Logs.Add(logs.Info, "", fmt.Sprintf("TV %q removed", tv.Name))
	redirect(c, "/tvs")
}

// historySession is one line of a TV's history for the TVs page.
type historySession struct {
	ChannelID int64  `json:"channelId"`
	Channel   string `json:"channel"`
	Number    int    `json:"number,omitempty"` // 0: no longer in the list
	Logo      string `json:"logo,omitempty"`
	Start     int64  `json:"start"` // unix seconds
	End       int64  `json:"end"`
	When      string `json:"when"` // the start, in the server's time zone (TZ)
	Seconds   int64  `json:"seconds"`
	Now       bool   `json:"now,omitempty"` // playing now
	// Programme: what the guide had on at the start (playing now: what is on now).
	Programme string `json:"programme,omitempty"`
}

// historyTotal is the time a TV spent on one channel in the period.
type historyTotal struct {
	ChannelID int64  `json:"channelId"`
	Channel   string `json:"channel"`
	Number    int    `json:"number,omitempty"`
	Logo      string `json:"logo,omitempty"`
	Seconds   int64  `json:"seconds"`
	Sessions  int    `json:"sessions"`
}

// historyDays: the periods the history offers (?days=); anything else is a week.
func historyDays(q string) int {
	switch d, _ := strconv.Atoi(q); d {
	case 1, 7, 30, 90:
		return d
	}
	return 7
}

// tvHistory is what a TV played in the last ?days (1, 7, 30 or 90; default 7):
// {"days", "sessions": newest first, "totals": time per channel, most watched first}.
func (s *Server) tvHistory(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, err := s.tvByID(id); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			code = http.StatusNotFound
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	days := historyDays(c.Query("days"))
	now := s.now()
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	entries, err := s.Store.History(id, since, historyMax)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	totals, err := s.Store.WatchTotals(id, since)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	byID, _, err := s.visibleChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	playing := s.Presence.NowPlaying(id)
	all, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	keys := make(map[int64]store.Channel, len(all))
	for _, ch := range all {
		keys[ch.ID] = ch
	}
	guide := s.EPG.Guide()
	sessions := make([]historySession, 0, len(entries))
	for _, e := range entries {
		h := historySession{ChannelID: e.ChannelID, Channel: e.Channel, Start: e.Start.Unix(), End: e.End.Unix(),
			When: e.Start.Format("2006-01-02 15:04"), Now: e.Open && playing.ChannelID == e.ChannelID}
		if h.Now && now.Unix() > h.End {
			h.End = now.Unix()
		}
		h.Seconds = h.End - h.Start
		if ch, ok := byID[e.ChannelID]; ok {
			h.Number, h.Logo = ch.Number, ch.Logo
		}
		if ch, ok := keys[e.ChannelID]; ok {
			at := e.Start
			if h.Now {
				at = now
			}
			h.Programme = programmeAt(guide, ch, at)
		}
		sessions = append(sessions, h)
	}
	tots := make([]historyTotal, 0, len(totals))
	for _, t := range totals {
		h := historyTotal{ChannelID: t.ChannelID, Channel: t.Channel, Seconds: int64(t.Total / time.Second), Sessions: t.Sessions}
		if ch, ok := byID[t.ChannelID]; ok {
			h.Number, h.Logo = ch.Number, ch.Logo
		}
		tots = append(tots, h)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"days": days, "sessions": sessions, "totals": tots})
}

// pickerChannel is one channel of the TVs page's channel picker.
type pickerChannel struct {
	ID       int64  `json:"id"`
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Logo     string `json:"logo,omitempty"`
	Group    string `json:"group,omitempty"`
	Camera   bool   `json:"camera,omitempty"`
	Radio    bool   `json:"radio,omitempty"`
	Favorite bool   `json:"favorite,omitempty"`
}

// tvPickerChannels is what the channel picker shows for one TV, as its menu does: the
// channels it shows (numbered as on the TVs, its blocked ones left out), its account's
// favorites, its recent and the new channels (ids, newest first), and what the other TVs
// play.
func (s *Server) tvPickerChannels(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	tv, err := s.tvByID(id)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such TV"})
		return
	}
	fail := func(err error) { c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()}) }
	if err != nil {
		fail(err)
		return
	}
	byID, err := s.channelsForTV(tv)
	if err != nil {
		fail(err)
		return
	}
	favs, err := s.Store.Favorites(tv.Owner)
	if err != nil {
		fail(err)
		return
	}
	out := make([]pickerChannel, 0, len(byID))
	for _, ch := range byID {
		out = append(out, pickerChannel{ID: ch.ID, Number: ch.Number, Name: ch.Name, Logo: ch.Logo, Group: ch.Group,
			Camera: ch.Kind == "camera", Radio: ch.Radio, Favorite: favs[ch.ID]})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Number < out[b].Number })
	ids, err := s.Store.RecentChannels(tv.ID, 3*recentMax)
	if err != nil {
		fail(err)
		return
	}
	recent := []int64{}
	for _, cid := range ids {
		if _, ok := byID[cid]; ok && len(recent) < recentMax {
			recent = append(recent, cid)
		}
	}
	since := s.now().Add(-time.Duration(s.Store.NewsDays()) * 24 * time.Hour).Unix()
	newChs, err := s.Store.NewChannels(since)
	if err != nil {
		fail(err)
		return
	}
	news := []int64{}
	for _, n := range newChs {
		if _, ok := byID[n.ID]; ok {
			news = append(news, n.ID)
		}
	}
	type other struct {
		TV        string `json:"tv"`
		ChannelID int64  `json:"channelId"`
	}
	others := []other{}
	for _, w := range s.Presence.Watching(tv.ID) {
		if _, ok := byID[w.ChannelID]; ok && w.Playing.ChannelID != 0 {
			others = append(others, other{TV: w.TV, ChannelID: w.ChannelID})
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"channels": out, "recent": recent, "news": news, "others": others})
}

// tvRemoteTune changes an online TV's channel from the admin: {"channelId", "force"}.
// The TV is told through its long-poll and tunes the channel itself (202). A channel
// of a playlist whose places other TVs use answers 409 {"conflict": [...]} unless
// force: the TV then takes the place, as when someone on it confirms. An offline TV
// answers 409 {"error": "offline"}.
func (s *Server) tvRemoteTune(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var body struct {
		ChannelID int64 `json:"channelId"`
		Force     bool  `json:"force"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON {channelId, force}"})
		return
	}
	tv, err := s.tvByID(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && tv.Revoked) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such TV"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !s.Presence.States()[id].Online {
		c.JSON(http.StatusConflict, gin.H{"error": "offline"})
		return
	}
	chs, err := s.Store.ListPlayable() // the channel's copies are hidden
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var ch *store.Channel
	for i := range chs {
		if chs[i].ID == body.ChannelID && !chs[i].Hidden && !chs[i].Missing {
			ch = &chs[i]
			break
		}
	}
	if ch == nil || s.channelBlockedFor(tv, *ch) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such channel"})
		return
	}
	p := presence.Playing{ChannelID: ch.ID, SourceID: ch.SourceID, Kind: ch.Kind, Name: ch.Name}
	if ch.Kind == "stream" {
		p.StreamID = s.playingCopy(tv.Owner, *ch, chs) // the copy the TV's account plays
	}
	limit := 0
	if ch.Kind == "stream" {
		if src, err := s.Store.GetSource(ch.SourceID); err == nil {
			limit = src.MaxStreams
		}
	}
	// TVs sharing this TV's channel would follow it (the TV's own tune sorts that out).
	if conflict := s.Presence.Conflict(id, p, limit); conflict != nil && !body.Force && s.Presence.Followers(id, p, limit) == nil {
		c.JSON(http.StatusConflict, gin.H{"conflict": conflict})
		return
	}
	by := userOf(c)
	if by == "" {
		by = "admin"
	}
	s.Presence.Send(id, presence.Notice{By: by, ChannelID: ch.ID, Channel: ch.Name, Remote: true, Force: body.Force})
	s.Logs.Add(logs.Info, "", fmt.Sprintf("%s changed TV %q to %s", by, tv.Name, ch.Name))
	c.JSON(http.StatusAccepted, gin.H{"ok": true})
}

// tvRecent is the channels this TV played last, newest first ([id, ...], at most
// recentMax), leaving out those no longer in the list.
func (s *Server) tvRecent(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	asked := 3 * recentMax
	if c.Query("full") != "" {
		asked = 4 * continueMax // series count once for all their episodes: ask more
	}
	ids, err := s.Store.RecentChannels(tv.ID, asked)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	byID, err := s.channelsForTV(tv)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if c.Query("full") != "" {
		s.tvRecentFull(c, tv, ids, byID)
		return
	}
	out := make([]int64, 0, recentMax)
	for _, id := range ids {
		if _, ok := byID[id]; ok && len(out) < recentMax {
			out = append(out, id)
		}
	}
	c.JSON(http.StatusOK, out)
}

// channelsForTV are the channels a TV shows: the visible ones minus what it may not see.
func (s *Server) channelsForTV(tv store.TV) (map[int64]channels.TVChannel, error) {
	byID, _, err := s.visibleChannels()
	if err != nil {
		return nil, err
	}
	if blocks, err := s.Store.TVBlocks(tv.ID); err == nil {
		for id, ch := range byID {
			if blocks.Channels[id] || blocks.Groups[ch.Group] {
				delete(byID, id) // not on this TV
			}
		}
	}
	return byID, nil
}

// recentJSON is one entry of the full Recentes: a channel ({id}) or a movie or series
// ({id, vod, name, logo, progress}).
type recentJSON struct {
	ID       int64   `json:"id"`
	VOD      string  `json:"vod,omitempty"` // "movie" | "series"
	Name     string  `json:"name,omitempty"`
	Logo     string  `json:"logo,omitempty"`
	Progress float64 `json:"progress,omitempty"`
}

// tvRecentFull answers ?full=1 (apps that list movies and series): the channels, movies
// and series (a series once, for its latest episode) played last, newest first.
func (s *Server) tvRecentFull(c *gin.Context, tv store.TV, ids []int64, byID map[int64]channels.TVChannel) {
	movies, err := s.Store.VODProgressOf(tv.Owner, "movie")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	series, err := s.Store.LastEpisodes(tv.Owner)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	keyOf, _, err := s.films() // a film once, whichever of its copies were watched (2026-12-21)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := []recentJSON{}
	seen := map[string]bool{}
	for _, id := range ids {
		if len(out) == continueMax {
			break
		}
		if _, ok := byID[id]; ok {
			out = append(out, recentJSON{ID: id})
			continue
		}
		kind, item, ok := vodOfPresence(id)
		if !ok {
			continue
		}
		it, err := s.vodItemFor(tv, kind, item)
		if err != nil {
			continue // no longer in the catalog
		}
		entry := recentJSON{ID: it.ID, VOD: "movie", Name: it.Name, Progress: fraction(movies[it.ID])}
		if kind == "episode" {
			t, err := s.Store.VODTitle(it.TitleID)
			if err != nil {
				continue
			}
			entry = recentJSON{ID: t.ID, VOD: "series", Name: t.Name, Logo: t.Logo, Progress: fraction(series[t.ID])}
		} else if t, err := s.Store.VODTitle(it.ID); err == nil {
			entry.Logo = t.Logo
			entry.Name = filmName(t.Name)
		}
		ref := entry.VOD + itoa(entry.ID)
		if k, ok := keyOf[entry.ID]; ok && entry.VOD == "movie" {
			ref = "film " + k // the copy watched last stands for its film
		}
		if !seen[ref] {
			seen[ref] = true
			out = append(out, entry)
		}
	}
	c.JSON(http.StatusOK, out)
}
