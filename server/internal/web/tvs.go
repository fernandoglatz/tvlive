package web

import (
	"errors"
	"fmt"
	"net/http"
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
	list := channels.BuildTVList(chs, "", "", names)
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
	ID     int64  `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Logo   string `json:"logo,omitempty"`
	Group  string `json:"group,omitempty"`
	Camera bool   `json:"camera,omitempty"`
}

// tvsChannels is the visible channels, numbered as on the TVs, for the channel picker.
func (s *Server) tvsChannels(c *gin.Context) {
	_, list, err := s.visibleChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := make([]pickerChannel, 0, len(list))
	for _, ch := range list {
		out = append(out, pickerChannel{ID: ch.ID, Number: ch.Number, Name: ch.Name, Logo: ch.Logo, Group: ch.Group, Camera: ch.Kind == "camera"})
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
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
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var ch *store.Channel
	for i := range chs {
		if chs[i].ID == body.ChannelID && !chs[i].Missing {
			ch = &chs[i]
			break
		}
	}
	if ch == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such channel"})
		return
	}
	p := presence.Playing{ChannelID: ch.ID, SourceID: ch.SourceID, Kind: ch.Kind, Name: ch.Name}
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
	ids, err := s.Store.RecentChannels(tv.ID, 3*recentMax)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	byID, _, err := s.visibleChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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
