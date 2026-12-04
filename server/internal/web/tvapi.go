package web

import (
	"context"
	"encoding/base64"
	"errors"
	"fernandoglatz/tvlive/internal/logs"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/version"
)

func (s *Server) pairStart(c *gin.Context) {
	var body struct {
		Label string `json:"label"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON {label}"})
		return
	}
	label := strings.TrimSpace(body.Label)
	if label == "" {
		label = "TV"
	}
	if len(label) > 80 {
		label = label[:80]
	}
	code, err := s.Pairings.Start(label)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	out := gin.H{"code": code}
	// A QR of the admin's TVs page with the code filled in: scanned with a phone, the
	// sign-in there links the TV to that account.
	approve := s.adminBase(c.Request) + "tvs?code=" + code
	out["approveUrl"] = approve
	if png, err := qrcode.Encode(approve, qrcode.Medium, 360); err == nil {
		out["approveQr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) pairPoll(c *gin.Context) {
	token, status, err := s.Pairings.Poll(c.Param("code"))
	switch {
	case errors.Is(err, auth.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown or expired code"})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	case status == "pending":
		c.JSON(http.StatusAccepted, gin.H{"status": "pending"})
	default:
		c.JSON(http.StatusOK, gin.H{"token": token})
	}
}

// tvFromRequest resolves the Bearer token to a live TV.
func (s *Server) tvFromRequest(c *gin.Context) (store.TV, string, bool) {
	h := c.GetHeader("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return store.TV{}, "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	tv, err := s.Store.FindTVByTokenHash(auth.HashToken(token))
	if err != nil || tv.Revoked {
		return store.TV{}, "", false
	}
	return tv, token, true
}

func (s *Server) tvChannels(c *gin.Context) {
	tv, token, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	srcs, err := s.Store.ListSources()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	names := make(map[int64]string, len(srcs))
	for _, src := range srcs {
		names[src.ID] = src.Name
	}
	favs, err := s.Store.Favorites(tv.Owner)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.TouchTV(tv.ID, time.Now())
	base := s.streamBase(c.Request, tv)
	list := channels.BuildTVList(chs, base, token, names)
	byID := make(map[int64]store.Channel, len(chs))
	for _, ch := range chs {
		byID[ch.ID] = ch
	}
	guide, now := s.EPG.Guide(), s.now()
	lan := base
	for i := range list {
		list[i].Favorite = favs[list[i].ID]
		if ch, ok := byID[list[i].ID]; ok && ch.Kind == "stream" {
			list[i].EPG = guide.Covers(ch.Key, ch.Name, now)
			// Through go2rtc (rewind on the TV) when it can take this channel.
			if s.Authz.Channels != nil && channels.ChannelStreamSource(ch.StreamRef, s.Authz.Input) != "" {
				list[i].MSE = channels.CameraURL(lan, channels.ChannelStreamName(ch.ID), token)
			}
		}
	}
	c.JSON(http.StatusOK, list)
}

// tvChanges long-polls the channel list version: it answers as soon as the version
// differs from ?since (at once after a server restart), or after ChangesWait with the
// same version. A TV reloads its list whenever the answer differs from what it had.
// The answer also carries a notice when another TV took this one's channel place; the
// wait ends at once for it.
func (s *Server) tvChanges(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	s.Presence.PollStart(tv.ID, tv.Name) // online while this poll is open
	defer s.Presence.PollEnd(tv.ID)
	// Each poll confirms that the TV still plays what it played (its history), and a
	// playlist channel playing tells the alerts that IPTV works.
	if err := s.Store.TouchPlay(tv.ID, s.now()); err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("TV %q: history: %v", tv.Name, err))
	}
	if p := s.Presence.NowPlaying(tv.ID); p.Kind == "stream" && !p.Since.IsZero() {
		s.Alerts.Playing(tv.Name, p.Name, p.Since)
	}
	since, _ := strconv.ParseUint(c.Query("since"), 10, 64)
	wait := s.ChangesWait
	if wait <= 0 {
		// Short holds keep "online" close to real time: a vanished TV is noticed when
		// its hold ends and it does not come back.
		wait = 10 * time.Second
	}
	out := gin.H{}
	if n := s.Presence.TakeNotice(tv.ID); n != nil {
		out["notice"] = n
		out["version"] = strconv.FormatUint(s.Store.Version(), 10)
		c.JSON(http.StatusOK, out)
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	wake := s.Presence.Wake(tv.ID)
	go func() {
		select {
		case <-wake:
			cancel()
		case <-ctx.Done():
		}
	}()
	v := s.Store.WaitChange(ctx, since, wait)
	s.Presence.Seen(tv.ID, tv.Name)
	out["version"] = strconv.FormatUint(v, 10)
	if n := s.Presence.TakeNotice(tv.ID); n != nil {
		out["notice"] = n
	}
	c.JSON(http.StatusOK, out)
}

// tvTune records what a TV is about to play: {"channelId": n, "force": bool}; 0 =
// nothing. A channel of a playlist whose limit of channels at once is used by other TVs
// answers 409 with them ({"conflict": [{tv, channelId, channel}]}); force takes the
// place: those TVs are told to stop and the answer waits (a few seconds at most) until
// they did, so the provider's connection is free.
func (s *Server) tvTune(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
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
	if body.ChannelID == 0 {
		s.played(tv, presence.Playing{}) // stopped: closes its history session too
		c.Status(http.StatusNoContent)
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var ch *store.Channel
	for i := range chs {
		if chs[i].ID == body.ChannelID {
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
	if conflict := s.Presence.Conflict(tv.ID, p, limit); conflict != nil {
		// TVs sharing this TV's channel change with it (they are told why), rather
		// than this TV being asked to take the place from them.
		if followers := s.Presence.Followers(tv.ID, p, limit); followers != nil {
			s.played(tv, p) // so the followers join this channel
			ctx, cancel := context.WithTimeout(c.Request.Context(), s.takeOverWait())
			s.Presence.Follow(ctx, tv.Name, p, followers)
			cancel()
			s.Logs.Add(logs.Info, "", fmt.Sprintf("%q changed to %s; %s followed", tv.Name, p.Name, tvNames(followers)))
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}
		if !body.Force {
			c.JSON(http.StatusConflict, gin.H{"conflict": conflict})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), s.takeOverWait())
		s.Presence.TakeOver(ctx, tv.Name, p, conflict)
		cancel()
		s.Logs.Add(logs.Info, "", fmt.Sprintf("%q took the playlist's place from %s to play %s", tv.Name, tvNames(conflict), p.Name))
	}
	s.played(tv, p)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// played records what a TV plays now, keeps it as its last channel (for Outras TVs
// while it is off) and in its history.
func (s *Server) played(tv store.TV, p presence.Playing) {
	s.Presence.Play(tv.ID, tv.Name, p)
	if err := s.Store.SetTVLastChannel(tv.ID, p.ChannelID); err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("TV %q: keep last channel: %v", tv.Name, err))
	}
	if err := s.Store.RecordPlay(tv.ID, p.ChannelID, p.Name, s.now()); err != nil {
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("TV %q: history: %v", tv.Name, err))
	}
}

// tvNames is "Sala, Cozinha" for a list of TVs (each named once).
func tvNames(ws []presence.Watch) string {
	var names []string
	seen := map[string]bool{}
	for _, w := range ws {
		if !seen[w.TV] {
			seen[w.TV] = true
			names = append(names, w.TV)
		}
	}
	return strings.Join(names, ", ")
}

// otherTV is one entry of /api/tv/others.
type otherTV struct {
	TV        string `json:"tv"`
	Online    bool   `json:"online"`
	Playing   bool   `json:"playing"`   // online and playing ChannelID now
	ChannelID int64  `json:"channelId"` // what it plays, else what it played last (0: none)
	Channel   string `json:"channel"`
}

// tvOthers lists every other active TV, on or off, with what it plays now or played
// last: those playing first, then those on, then by name.
func (s *Server) tvOthers(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	s.Presence.Seen(tv.ID, tv.Name)
	tvs, err := s.Store.ListTVs()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	names := make(map[int64]string, len(chs))
	for _, ch := range chs {
		names[ch.ID] = ch.Name
	}
	states := s.Presence.States()
	out := []otherTV{}
	for _, o := range tvs {
		if o.ID == tv.ID || o.Revoked {
			continue
		}
		st := states[o.ID]
		x := otherTV{TV: o.Name, Online: st.Online, ChannelID: o.LastChannelID}
		if st.Online && st.Playing.ChannelID != 0 {
			x.Playing, x.ChannelID = true, st.Playing.ChannelID
		}
		if x.Channel = names[x.ChannelID]; x.Channel == "" {
			x.ChannelID = 0 // nothing yet, or a channel no longer listed
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Playing != out[j].Playing {
			return out[i].Playing
		}
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].TV < out[j].TV
	})
	c.JSON(http.StatusOK, out)
}

func (s *Server) takeOverWait() time.Duration {
	if s.TakeOverWait > 0 {
		return s.TakeOverWait
	}
	return 6 * time.Second
}

// tvWatching lists what the other online TVs play ([{tv, channelId, channel}]).
func (s *Server) tvWatching(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	s.Presence.Seen(tv.ID, tv.Name)
	out := s.Presence.Watching(tv.ID)
	if out == nil {
		out = []presence.Watch{}
	}
	c.JSON(http.StatusOK, out)
}

// tvInfo tells a TV the server's version and where the admin pages are, with a QR
// code of that address the TV shows so a phone can open it.
func (s *Server) tvInfo(c *gin.Context) {
	if _, _, ok := s.tvFromRequest(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	_, token, _ := s.tvFromRequest(c)
	// The TV's clock shows the server's time: now (unix ms) and its zone's UTC offset (s).
	now := s.now()
	_, offset := now.In(time.Local).Zone()
	info := gin.H{"serverVersion": version.Version, "time": now.UnixMilli(), "utcOffset": offset}
	if len(s.Cfg.ProbeTiles) > 0 {
		tiles := make([]string, len(s.Cfg.ProbeTiles))
		for i, src := range s.Cfg.ProbeTiles {
			tiles[i] = channels.CameraURL(s.lanBase(c.Request), src, token)
		}
		info["probeTiles"] = tiles
	}
	admin := s.adminBase(c.Request)
	info["adminUrl"] = admin
	png, err := qrcode.Encode(admin, qrcode.Medium, 320)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	info["adminQr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	c.JSON(http.StatusOK, info)
}

// tvDevice takes what a TV reports about itself when the app starts (app version, model,
// network) for the TVs page. Each field is cut to deviceFieldMax characters.
func (s *Server) tvDevice(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	var d store.Device
	if err := c.ShouldBindJSON(&d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON {app, model, ip, mac, ...}"})
		return
	}
	for _, f := range []*string{&d.App, &d.Model, &d.ModelCode, &d.Firmware, &d.Platform, &d.DUID, &d.IP,
		&d.MAC, &d.Network, &d.SSID, &d.Gateway, &d.DNS, &d.Panel, &d.Language} {
		*f = clip(strings.TrimSpace(*f), deviceFieldMax)
	}
	if err := s.Store.SetTVDevice(tv.ID, d, s.now()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

const deviceFieldMax = 100

// clip cuts s to at most n bytes without splitting a character.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// deviceRow is one line of a TV's details dialog: an i18n label key and its value.
type deviceRow struct{ Key, Value string }

// systemName is what a TV runs, as the dialog shows it: Samsung's app sends Tizen's
// version alone ("8.0"), LG's and the web player name themselves ("webOS 4.7.0",
// "Browser").
func systemName(platform string) string {
	if platform != "" && platform[0] >= '0' && platform[0] <= '9' {
		return "Tizen " + platform
	}
	return platform
}

// deviceRows lists what a TV reported, in the dialog's order, leaving out what it did not.
func deviceRows(d store.Device) []deviceRow {
	all := []deviceRow{
		{"tvs.dev.app", d.App}, {"tvs.dev.model", d.Model}, {"tvs.dev.modelCode", d.ModelCode},
		{"tvs.dev.firmware", d.Firmware}, {"tvs.dev.platform", systemName(d.Platform)}, {"tvs.dev.panel", d.Panel},
		{"tvs.dev.ip", d.IP}, {"tvs.dev.mac", d.MAC}, {"tvs.dev.network", d.Network}, {"tvs.dev.ssid", d.SSID},
		{"tvs.dev.gateway", d.Gateway}, {"tvs.dev.dns", d.DNS}, {"tvs.dev.language", d.Language},
		{"tvs.dev.duid", d.DUID},
	}
	var out []deviceRow
	for _, r := range all {
		if r.Value != "" {
			out = append(out, r)
		}
	}
	return out
}

// tvLog takes a short plain-text line from a TV (?level=info|warn|error, default info)
// for the server log and the Logs page.
func (s *Server) tvLog(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	body, _ := io.ReadAll(io.LimitReader(c.Request.Body, 4096))
	s.Logs.Add(c.Query("level"), tv.Name, string(body))
	if c.Query("level") == logs.Error {
		s.playerFailure(tv, string(body))
	}
	c.Status(http.StatusNoContent)
}

// playerFailure tells the alerts about a TV's "player error on <number> <name>: <what>"
// line when it is a playlist channel (cameras are not IPTV) that failed for a reason
// other than this browser lacking the codec.
func (s *Server) playerFailure(tv store.TV, line string) {
	if s.Alerts == nil {
		return
	}
	rest, ok := strings.CutPrefix(line, "player error on ")
	if !ok {
		return
	}
	what, reason, ok := strings.Cut(rest, ": ")
	if !ok || strings.HasPrefix(reason, "unsupported") {
		return
	}
	num, _, _ := strings.Cut(what, " ")
	n, err := strconv.Atoi(num)
	if err != nil {
		return
	}
	_, list, err := s.visibleChannels()
	if err != nil {
		return
	}
	for _, ch := range list {
		if ch.Number == n && ch.Kind == "stream" {
			s.Alerts.Failure(tv.Name, what, reason)
			return
		}
	}
}

// tvFavorite stars or unstars a channel for the TV's account: every TV of that account
// sees it on its next reload (the change wakes their long-polls).
func (s *Server) tvFavorite(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		ID       int64 `json:"id"`
		Favorite bool  `json:"favorite"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {id, favorite}"})
		return
	}
	if err := s.Store.SetFavorite(tv.Owner, body.ID, body.Favorite); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// tvEPG lists what is on a channel now and next, from the program guide (an empty
// list when the guide does not cover it, cameras included).
func (s *Server) tvEPG(c *gin.Context) {
	if _, _, ok := s.tvFromRequest(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad id"})
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	type programme struct {
		Start int64  `json:"start"`
		Stop  int64  `json:"stop"`
		Title string `json:"title"`
		Desc  string `json:"desc,omitempty"`
	}
	for _, ch := range chs {
		if ch.ID != id {
			continue
		}
		out := []programme{}
		g := s.EPG.Guide()
		if gid := g.Match(ch.Key, ch.Name); gid != "" {
			for _, p := range g.Upcoming(gid, s.now(), 12) {
				out = append(out, programme{Start: p.Start.Unix(), Stop: p.Stop.Unix(), Title: p.Title, Desc: p.Desc})
			}
		}
		c.JSON(http.StatusOK, gin.H{"programmes": out})
		return
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "no such channel"})
}
