package web

import (
	"context"
	"errors"
	"fernandoglatz/tvlive/internal/logs"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/store"
)

const (
	defaultPerPage = 100
	maxPerPage     = 500
)

// paging is the page of rows the Channels page shows.
type paging struct {
	Page, Per, Pages int
	From, To         int // 1-based range shown; From is 0 when nothing matches
}

// pageRange is the "101–200" part of the paginator ("" when nothing matches).
func pageRange(p paging) string {
	if p.From == 0 {
		return ""
	}
	return strconv.Itoa(p.From) + "–" + strconv.Itoa(p.To)
}

func pageOf(page, per, matched int) paging {
	if per <= 0 {
		per = defaultPerPage
	}
	per = min(per, maxPerPage)
	pages := max((matched+per-1)/per, 1)
	page = min(max(page, 1), pages)
	p := paging{Page: page, Per: per, Pages: pages}
	if matched > 0 {
		p.From = (page-1)*per + 1
		p.To = min(page*per, matched)
	}
	return p
}

type channelRow struct {
	store.Channel
	Source   string
	TVGroup  string // the group the TVs show it under
	Favorite bool   // starred by the logged-in account
	Guide    *guideCell
}

// guideCell is a channel's "on now / next" from the program guide, or, with neither,
// why there is nothing: Missing (no guide channel matches its name) or Empty (the guide
// lists the channel but has no programmes for it).
type guideCell struct {
	Now, Next      *guideShow
	Progress       int // percent of Now already shown
	Missing, Empty bool
}

type guideShow struct {
	Title string `json:"title"`
	Desc  string `json:"desc,omitempty"`
	Start string `json:"start"` // 15:04 in the server's time zone
	Stop  string `json:"stop"`
}

func showOf(p epg.Programme) *guideShow {
	return &guideShow{Title: p.Title, Desc: p.Desc, Start: p.Start.Local().Format("15:04"), Stop: p.Stop.Local().Format("15:04")}
}

// guideFor: what is on a stream channel now and next, or why nothing; nil for cameras
// and while no guide is loaded.
func guideFor(g *epg.Guide, ch store.Channel, now time.Time) *guideCell {
	if ch.Kind != "stream" {
		return nil
	}
	if g == nil {
		return nil
	}
	gid := g.Match(ch.Key, ch.Name)
	if gid == "" {
		return &guideCell{Missing: true}
	}
	up := g.Upcoming(gid, now, 2)
	if len(up) == 0 {
		return &guideCell{Empty: true}
	}
	cell := &guideCell{}
	if !up[0].Start.After(now) {
		cell.Now = showOf(up[0])
		if d := up[0].Stop.Sub(up[0].Start); d > 0 {
			cell.Progress = int(now.Sub(up[0].Start) * 100 / d)
		}
		up = up[1:]
	}
	if len(up) > 0 {
		cell.Next = showOf(up[0])
	}
	return cell
}

// channelFilter is the source + group + text filter shared by the page and the
// filter-wide bulk action.
type channelFilter struct {
	sourceID int64
	group    string // exact TV group
	q        string // lower-cased search
}

func readFilter(get func(string) string) channelFilter {
	id, _ := strconv.ParseInt(get("source"), 10, 64)
	return channelFilter{sourceID: id, group: get("group"), q: strings.ToLower(strings.TrimSpace(get("q")))}
}

func (f channelFilter) empty() bool { return f.sourceID == 0 && f.group == "" && f.q == "" }

func (f channelFilter) matches(ch store.Channel, tvGroup string) bool {
	if f.sourceID != 0 && ch.SourceID != f.sourceID {
		return false
	}
	if f.group != "" && tvGroup != f.group {
		return false
	}
	return f.q == "" || strings.Contains(strings.ToLower(ch.Name+" "+tvGroup+" "+ch.OriginalGroup+" "+ch.Key), f.q)
}

func (s *Server) sourceNames() ([]store.Source, map[int64]string) {
	srcs, _ := s.Store.ListSources()
	names := map[int64]string{}
	for _, src := range srcs {
		names[src.ID] = src.Name
	}
	return srcs, names
}

func (s *Server) channelsPage(c *gin.Context) {
	chs, err := s.Store.ListChannels(false)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	srcs, names := s.sourceNames()
	f := readFilter(c.Query)
	show := c.DefaultQuery("show", "all")
	favs, err := s.Store.Favorites(userOf(c))
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}

	var matches []channelRow
	var groups []string // every TV group, in list order, for the filter and the group picker
	seenGroup := map[string]bool{}
	for _, ch := range chs {
		tvGroup := channels.GroupOf(ch, names)
		if !seenGroup[tvGroup] {
			seenGroup[tvGroup] = true
			groups = append(groups, tvGroup)
		}
		if show == "visible" && (ch.Hidden || ch.Missing) || show == "hidden" && !ch.Hidden || show == "favorites" && !favs[ch.ID] {
			continue
		}
		if !f.matches(ch, tvGroup) {
			continue
		}
		matches = append(matches, channelRow{Channel: ch, Source: names[ch.SourceID], TVGroup: tvGroup, Favorite: favs[ch.ID]})
	}
	pageNum, _ := strconv.Atoi(c.Query("page"))
	perPage, _ := strconv.Atoi(c.Query("per"))
	pg := pageOf(pageNum, perPage, len(matches))
	var rows []channelRow
	if pg.From > 0 {
		rows = matches[pg.From-1 : pg.To]
	}
	guide, now := s.EPG.Guide(), s.now()
	for i := range rows { // only the page's rows: cheap on big lists
		rows[i].Guide = guideFor(guide, rows[i].Channel, now)
	}

	// pageURL is this page's address with another page number (0 keeps the current one).
	filters := url.Values{"show": {show}}
	for k, v := range map[string]string{"q": c.Query("q"), "group": f.group, "source": c.Query("source")} {
		if v != "" {
			filters.Set(k, v)
		}
	}
	pageURL := func(n int) string {
		v := url.Values{}
		for k, vs := range filters {
			v[k] = vs
		}
		v.Set("page", strconv.Itoa(n))
		v.Set("per", strconv.Itoa(pg.Per))
		return "/?" + v.Encode()
	}
	render(c, "channels.html", "channels", gin.H{
		"Rows": rows, "Matched": len(matches), "Total": len(chs), "Paging": pg, "Range": pageRange(pg),
		"First": pageURL(1), "Prev": pageURL(max(pg.Page-1, 1)), "Next": pageURL(min(pg.Page+1, pg.Pages)), "Last": pageURL(pg.Pages),
		"PerOptions": []int{50, 100, 200, 500},
		"Q":          c.Query("q"), "Show": show, "SourceID": f.sourceID, "Group": f.group, "Sources": srcs,
		"Groups": groups, "Filtered": !f.empty(), "Return": pageURL(pg.Page),
	})
}

// channelsBulk shows or hides every channel matching the current filter (not just the
// page's first rows), so a whole group can be switched on at once. Showing skips the
// lower-quality duplicates: those are shown one by one.
func (s *Server) channelsBulk(c *gin.Context) {
	action := c.PostForm("action")
	if action != "show" && action != "hide" {
		c.String(http.StatusBadRequest, "action must be show or hide")
		return
	}
	f := readFilter(c.PostForm)
	if f.empty() {
		c.String(http.StatusBadRequest, "refusing to change every channel: pick a source, a group or a search")
		return
	}
	chs, err := s.Store.ListChannels(false)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	_, names := s.sourceNames()
	var ids []int64
	for _, ch := range chs {
		if f.matches(ch, channels.GroupOf(ch, names)) && !(action == "show" && ch.Duplicate) {
			ids = append(ids, ch.ID)
		}
	}
	if _, err := s.Store.SetChannelsHidden(ids, action == "hide"); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	redirect(c, back(c, "/"))
}

// channelsSelected applies one action to the channels ticked on the page.
func (s *Server) channelsSelected(c *gin.Context) {
	var ids []int64
	for _, v := range c.PostFormArray("id") {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			c.String(http.StatusBadRequest, "bad id")
			return
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		c.String(http.StatusBadRequest, "select at least one channel")
		return
	}
	var err error
	switch action := c.PostForm("action"); action {
	case "show", "hide":
		_, err = s.Store.SetChannelsHidden(ids, action == "hide")
	case "unlink", "relink": // not the same channel as the same-named ones (no quality link), or again
		_, err = s.Store.SetChannelsNoLink(ids, action == "unlink")
	case "group":
		_, err = s.Store.SetChannelsGroup(ids, strings.TrimSpace(c.PostForm("group")))
	case "move":
		pos, perr := strconv.Atoi(strings.TrimSpace(c.PostForm("position")))
		if perr != nil {
			c.String(http.StatusBadRequest, "bad position")
			return
		}
		err = s.Store.MoveChannels(ids, pos)
	default:
		c.String(http.StatusBadRequest, "action must be show, hide, unlink, relink, group or move")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	redirect(c, back(c, "/"))
}

func (s *Server) channelUpdate(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := s.Store.UpdateChannel(id, strings.TrimSpace(c.PostForm("name")), c.PostForm("hidden") == "1"); err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	redirect(c, back(c, "/"))
}

// channelFavorite stars (favorite=1) or unstars a channel for the logged-in account.
func (s *Server) channelFavorite(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := s.Store.SetFavorite(userOf(c), id, c.PostForm("favorite") == "1"); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		c.String(status, err.Error())
		return
	}
	redirect(c, back(c, "/"))
}

func (s *Server) channelMove(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	pos, err := strconv.Atoi(c.PostForm("position"))
	if err != nil {
		c.String(http.StatusBadRequest, "bad position")
		return
	}
	if err := s.Store.MoveChannel(id, pos); err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	redirect(c, back(c, "/"))
}

// back returns to the page the form came from (keeps filters), staying on this site.
func back(c *gin.Context, fallback string) string {
	if ret := c.PostForm("return"); strings.HasPrefix(ret, "/") && !strings.HasPrefix(ret, "//") {
		return ret
	}
	return fallback
}

func (s *Server) sourcesPage(c *gin.Context) {
	srcs, err := s.Store.ListSources()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	epgURL, _ := s.Store.Setting("epg_url")
	matched, visible := s.epgCoverage()
	services, servicesShown, servicesOff := s.trendingServices(c.Request.Context())
	render(c, "sources.html", "sources", gin.H{"Services": services, "ServicesShown": servicesShown, "ServicesOff": servicesOff, "Sources": srcs, "Go2rtcURL": s.Cfg.Go2rtcURL,
		"EPGURL": epgURL, "EPG": s.EPG.Status(), "EPGMatched": matched, "EPGVisible": visible, "EPGHours": epgHours(s.Store),
		"NewsDays": s.Store.NewsDays(), "Saved": c.Query("saved") == "1"})
}

func sourceFromForm(c *gin.Context) (store.Source, bool) {
	src, msg := sourceFrom(c.PostForm)
	if msg != "" {
		c.String(http.StatusBadRequest, msg)
		return src, false
	}
	return src, true
}

// sourceFrom reads a source's fields through get (a form, or one source's prefixed
// fields of the Sources page form); the message says what is wrong ("" when fine).
func sourceFrom(get func(string) string) (store.Source, string) {
	src := store.Source{
		Kind:          get("kind"),
		Name:          strings.TrimSpace(get("name")),
		URL:           strings.TrimSpace(get("url")),
		IncludeGroups: strings.TrimSpace(get("include_groups")),
		ExcludeNames:  strings.TrimSpace(get("exclude_names")),
		Dedupe:        get("dedupe") == "1",
		SmartGroups:   get("smart_groups") == "1",
	}
	src.RefreshHours, _ = strconv.Atoi(get("refresh_hours"))
	src.MaxStreams, _ = strconv.Atoi(get("max_streams"))
	if (src.Kind != "go2rtc" && src.Kind != "m3u") || src.Name == "" || src.URL == "" {
		return src, "kind must be go2rtc or m3u; name and url are required"
	}
	return src, ""
}

func (s *Server) sourceCreate(c *gin.Context) {
	src, ok := sourceFromForm(c)
	if !ok {
		return
	}
	if _, err := s.Store.CreateSource(src); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	redirect(c, "/sources")
}

func (s *Server) sourceUpdate(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	existing, err := s.Store.GetSource(id)
	if err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	src, ok := sourceFromForm(c)
	if !ok {
		return
	}
	src.ID, src.LastRefresh, src.LastError = id, existing.LastRefresh, existing.LastError
	if err := s.Store.UpdateSource(src); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	redirect(c, "/sources")
}

func (s *Server) sourceRefresh(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	// Big playlists take longer than a proxy or CDN in front may wait for a response, and a refresh tied
	// to the request would be cancelled with it: run it detached; the Sources page shows
	// the outcome as the source's last refresh / last error.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = s.Refresher.RefreshSource(ctx, id)
	}()
	redirect(c, "/sources")
}

func (s *Server) sourceDelete(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := s.Store.DeleteSource(id); err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	redirect(c, "/sources")
}

func (s *Server) tvsPage(c *gin.Context) {
	tvs, err := s.Store.ListTVs()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	pending, _ := s.Store.ListPendingPairings(time.Now())
	render(c, "tvs.html", "tvs", gin.H{"TVs": tvs, "Pending": pending, "User": userOf(c), "HasPin": s.hasPin(userOf(c)), "Status": s.tvStatus(),
		"Code": pairCode(c.Query("code")), "BadCode": c.Query("err") == "code"})
}

// pairCode keeps the digits of a typed or scanned pairing code ("123 456" → "123456").
func pairCode(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' && b.Len() < 6 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// tvApprove pairs the TV showing the code and links it to the approving account (the
// signed-in e-mail). A wrong or expired code goes back to the form, kept.
// channelGuide is a channel's upcoming programmes for the admin (the full schedule
// under the Guide column): {"name", "programmes": [{title, desc, start, stop}]}.
func (s *Server) channelGuide(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	chs, err := s.Store.ListChannels(false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, ch := range chs {
		if ch.ID != id {
			continue
		}
		out := []guideShow{}
		if ch.Kind == "stream" {
			g := s.EPG.Guide()
			if gid := g.Match(ch.Key, ch.Name); gid != "" {
				for _, p := range g.Upcoming(gid, s.now(), 12) {
					out = append(out, *showOf(p))
				}
			}
		}
		c.JSON(http.StatusOK, gin.H{"name": ch.Name, "programmes": out})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "no such channel"})
}

// tvLive is what the TVs page shows live about one TV.
type tvLive struct {
	ID        int64  `json:"id"`
	Online    bool   `json:"online"`
	ChannelID int64  `json:"channelId,omitempty"`
	Number    int    `json:"number,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Logo      string `json:"logo,omitempty"`
	Camera    bool   `json:"camera,omitempty"`
	Since     int64  `json:"since,omitempty"`     // unix seconds
	Programme string `json:"programme,omitempty"` // on now, from the guide
}

// programmeAt is the title of what the guide says a stream channel had on at `at` ("" when
// it does not know: no guide for the channel, a camera, a time it no longer covers).
func programmeAt(guide *epg.Guide, ch store.Channel, at time.Time) string {
	if ch.Kind != "stream" {
		return ""
	}
	gid := guide.Match(ch.Key, ch.Name)
	if gid == "" {
		return ""
	}
	if on := guide.Upcoming(gid, at, 1); len(on) == 1 && !on[0].Start.After(at) {
		return on[0].Title
	}
	return ""
}

// tvStatus: every paired TV's live state, by TV id.
func (s *Server) tvStatus() map[int64]tvLive {
	states := s.Presence.States()
	chs, _ := s.Store.ListChannels(true)
	srcs, _ := s.Store.ListSources()
	names := make(map[int64]string, len(srcs))
	for _, src := range srcs {
		names[src.ID] = src.Name
	}
	list := s.tvList(chs, "", "", names)
	byID := make(map[int64]channels.TVChannel, len(list))
	for _, ch := range list {
		byID[ch.ID] = ch
	}
	keys := make(map[int64]store.Channel, len(chs))
	for _, ch := range chs {
		keys[ch.ID] = ch
	}
	guide, now := s.EPG.Guide(), s.now()
	out := make(map[int64]tvLive, len(states))
	for id, st := range states {
		l := tvLive{ID: id, Online: st.Online}
		if p := st.Playing; p.ChannelID != 0 {
			l.ChannelID, l.Channel, l.Camera = p.ChannelID, p.Name, p.Kind == "camera"
			if !p.Since.IsZero() {
				l.Since = p.Since.Unix()
			}
			if ch, ok := byID[p.ChannelID]; ok {
				l.Number, l.Logo = ch.Number, ch.Logo
			}
			if ch, ok := keys[p.ChannelID]; ok {
				l.Programme = programmeAt(guide, ch, now)
			}
		}
		out[id] = l
	}
	return out
}

// tvsStatus is the TVs page's live refresh: [{id, online, number, channel, ...}].
func (s *Server) tvsStatus(c *gin.Context) {
	tvs, err := s.Store.ListTVs()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	status := s.tvStatus()
	out := make([]tvLive, 0, len(tvs))
	for _, tv := range tvs {
		l, ok := status[tv.ID]
		if !ok {
			l = tvLive{ID: tv.ID}
		}
		out = append(out, l)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
}

func (s *Server) tvApprove(c *gin.Context) {
	code := pairCode(c.PostForm("code"))
	tv, err := s.Pairings.Approve(code, strings.TrimSpace(c.PostForm("name")))
	if err != nil {
		redirect(c, "/tvs?err=code&code="+url.QueryEscape(code))
		return
	}
	if u := userOf(c); u != "" {
		if err := s.Store.SetTVOwner(tv.ID, u); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("TV %q paired", tv.Name))
	redirect(c, "/tvs")
}

func (s *Server) tvRevoke(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if err := s.Store.RevokeTV(id); err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	redirect(c, "/tvs")
}

// epgSave stores the program guide address and loads it in the background.
func (s *Server) epgSave(c *gin.Context) {
	if err := s.Store.SetSetting("epg_url", strings.TrimSpace(c.PostForm("url"))); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if h, err := strconv.Atoi(strings.TrimSpace(c.PostForm("refresh_hours"))); err == nil && h > 0 {
		if err := s.Store.SetSetting(epgHoursKey, strconv.Itoa(h)); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.epgRefresh(c)
}

// epgHoursKey holds how often the program guide reloads, in hours.
const epgHoursKey = "epg_refresh_hours"

// epgHours is the guide's reload interval in hours (12 when not set).
func epgHours(st *store.Store) int {
	v, _ := st.Setting(epgHoursKey)
	if h, err := strconv.Atoi(v); err == nil && h > 0 {
		return h
	}
	return int(epg.RefreshEvery / time.Hour)
}

// EPGEvery is the guide's reload interval, for the epg service.
func EPGEvery(st *store.Store) time.Duration { return time.Duration(epgHours(st)) * time.Hour }

// epgRefresh reloads the guide in the background (big files take longer than the
// admin request may wait); the Sources page shows the outcome.
func (s *Server) epgRefresh(c *gin.Context) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = s.EPG.Refresh(ctx)
	}()
	redirect(c, "/sources")
}

// epgCoverage counts the visible streams the guide has something on or coming up for
// (cameras have no guide).
func (s *Server) epgCoverage() (covered, visible int) {
	g, now := s.EPG.Guide(), s.now()
	chs, _ := s.Store.ListChannels(true)
	for _, ch := range chs {
		if ch.Kind == "stream" && g.Covers(ch.Key, ch.Name, now) {
			covered++
		}
	}
	return covered, len(chs)
}
