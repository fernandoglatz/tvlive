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
	if !s.pairs.allowStart(s.now()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many pairing codes, try again in a minute"})
		return
	}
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
	if s.pairs.pollsBlocked(s.now()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many unknown codes, try again in a minute"})
		return
	}
	token, status, err := s.Pairings.Poll(c.Param("code"))
	switch {
	case errors.Is(err, auth.ErrNotFound):
		s.pairs.miss(s.now())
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
	chs, err := s.Store.ListPlayable() // BuildTVList keeps the visible ones; copies are hidden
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
	smart := map[int64]bool{} // playlists whose channels the TVs see by category
	for _, src := range srcs {
		names[src.ID] = src.Name
		smart[src.ID] = src.SmartGroups
	}
	favs, err := s.Store.Favorites(tv.Owner)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	picks, err := s.Store.Copies(tv.Owner)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	copies := channels.QualitiesByChannel(chs) // its own copies and same-named channels of other groups
	_ = s.Store.TouchTV(tv.ID, time.Now())
	base := s.streamBase(c.Request, tv)
	blocks, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	guide, now := s.EPG.Guide(), s.now()
	// Restrictions name the playlist's groups: they apply first, then the categories.
	shown := channels.SmartGroups(withoutBlocked(blocks, chs, names), func(c store.Channel) bool { return smart[c.SourceID] },
		func(c store.Channel) map[string]int { return guide.Categories(c.Key, c.Name) },
		func(c store.Channel) bool { return guide.Knows(c.Key, c.Name) })
	list := s.tvList(shown, base, token, names)
	byID := make(map[int64]store.Channel, len(chs))
	for _, ch := range chs {
		byID[ch.ID] = ch
	}
	lan := base
	for i := range list {
		list[i].Favorite = favs[list[i].ID]
		if ch, ok := byID[list[i].ID]; ok && ch.Kind == "stream" {
			list[i].EPG = guide.Covers(ch.Key, ch.Name, now)
			play := ch // the copy the account picked, else the channel itself
			list[i].Quality = channels.QualityText(ch)
			if cs := copies[ch.ID]; len(cs) > 1 {
				labels := channels.CopyLabels(cs)
				for j, cp := range cs {
					// Each quality with its own streams: the TV falls back to the next one down
					// by itself when the one playing is out.
					list[i].Copies = append(list[i].Copies, channels.Copy{ID: cp.ID, Label: labels[j],
						URL: cp.StreamRef, MSE: s.channelMSE(lan, token, cp, channels.IsRadio(ch))})
					if cp.ID == ch.ID {
						list[i].Quality = labels[j] // the channel itself, unless the account picked another
					}
				}
				for j, cp := range cs {
					if cp.ID == picks[ch.ID] {
						play = cp
						list[i].Quality = labels[j]
					}
				}
				list[i].Copy = play.ID
				list[i].URL = play.StreamRef
			}
			list[i].MSE = s.channelMSE(lan, token, play, channels.IsRadio(ch))
		}
	}
	c.JSON(http.StatusOK, list)
}

// channelMSE is ch's stream through go2rtc (rewind on the TV), "" when go2rtc cannot take it.
func (s *Server) channelMSE(lan, token string, ch store.Channel, radio bool) string {
	if s.Authz.Channels == nil || channels.ChannelStreamSource(ch.StreamRef, s.Authz.Input, radio) == "" {
		return ""
	}
	return channels.CameraURL(lan, channels.ChannelStreamName(ch.ID), token)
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
// they did, so the provider's connection is free. With "preview": a channel playing
// behind the TV's home (see tunePreview); {"channelId": 0, "preview": true} ends it.
func (s *Server) tvTune(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		ChannelID int64 `json:"channelId"`
		Force     bool  `json:"force"`
		// CopyID (optional): the quality of the channel the TV plays when it is not the
		// account's pick (it fell back to a lower one while that is out).
		CopyID int64 `json:"copyId"`
		// VOD: a movie or an episode instead of a channel ({kind: movie|episode, id}).
		VOD *struct {
			Kind string `json:"kind"`
			ID   int64  `json:"id"`
		} `json:"vod"`
		Preview bool `json:"preview"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON {channelId, force} or {vod: {kind, id}, force}"})
		return
	}
	if body.Preview && body.VOD != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only channels preview"})
		return
	}
	if body.Preview && body.ChannelID == 0 {
		s.Presence.EndPreview(tv.ID) // a stop that comes after real viewing leaves it alone
		c.Status(http.StatusNoContent)
		return
	}
	if body.VOD != nil {
		s.sawItem(tv, body.VOD.Kind, body.VOD.ID, true)
		it, err := s.vodItemFor(tv, body.VOD.Kind, body.VOD.ID)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, store.ErrNotFound) {
				status = http.StatusNotFound
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}
		s.tunePlaying(c, tv, s.vodPresence(tv, it), body.Force)
		return
	}
	if !body.Preview {
		s.sawPlaying(tv, "", 0, true) // a channel, or nothing: an unlocked title stopped
	}
	if body.ChannelID == 0 {
		s.played(tv, presence.Playing{}) // stopped: closes its history session too
		c.Status(http.StatusNoContent)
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
	p := presence.Playing{ChannelID: ch.ID, SourceID: ch.SourceID, Kind: ch.Kind, Name: ch.Name, Preview: body.Preview}
	if ch.Kind == "stream" {
		p.StreamID = s.playingCopy(tv.Owner, *ch, chs)
		if body.CopyID != 0 && !body.Preview {
			if body.CopyID != ch.ID && !isQuality(chs, ch.ID, body.CopyID) {
				c.JSON(http.StatusNotFound, gin.H{"error": "no such quality of the channel"})
				return
			}
			p.StreamID = body.CopyID
		}
	}
	if body.Preview {
		s.tunePreview(c, tv, p)
		return
	}
	s.tunePlaying(c, tv, p, body.Force)
}

// sourceLimit is how many streams of p's playlist may play at once (0: no limit).
func (s *Server) sourceLimit(p presence.Playing) int {
	if p.Kind != "stream" {
		return 0
	}
	if src, err := s.Store.GetSource(p.SourceID); err == nil {
		return src.MaxStreams
	}
	return 0
}

// tunePreview records that a TV plays p behind its home (p.Preview) when its playlist
// has a free place, counting the other previews (or another TV already plays that
// stream): 200; else 409 {"busy": true}. Nothing is asked of other TVs, nothing goes to
// the history or the TV's last channel.
func (s *Server) tunePreview(c *gin.Context, tv store.TV, p presence.Playing) {
	// Real viewing turned into a preview (Back to the home: the channel goes on behind
	// it): the viewing ends here, its history session closed, as a stop would.
	if s.Presence.NowPlaying(tv.ID).ChannelID != 0 {
		s.played(tv, presence.Playing{})
	}
	if s.Presence.Conflict(tv.ID, p, s.sourceLimit(p)) != nil {
		c.JSON(http.StatusConflict, gin.H{"busy": true})
		return
	}
	s.Presence.Play(tv.ID, tv.Name, p)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// makeRoom stops the previews that would put p's playlist over its limit once TV tv
// plays p (previews never keep anyone from watching), waiting a few seconds at most
// for them to stop.
func (s *Server) makeRoom(c *gin.Context, tv store.TV, p presence.Playing, limit int) {
	crowd := s.Presence.Crowding(tv.ID, p, limit)
	if crowd == nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), s.takeOverWait())
	s.Presence.EndPreviews(ctx, crowd)
	cancel()
	s.Logs.Add(logs.Info, "", fmt.Sprintf("%q plays %s: the preview on %s stopped", tv.Name, p.Name, tvNames(crowd)))
}

// tunePlaying records that a TV is about to play p (a channel or a file), unless the
// playlist's places are used by other TVs: then 409 with them, or, with force, take a
// place (see tvTune).
func (s *Server) tunePlaying(c *gin.Context, tv store.TV, p presence.Playing, force bool) {
	limit := s.sourceLimit(p)
	if conflict := s.Presence.Conflict(tv.ID, p, limit); conflict != nil {
		// TVs sharing this TV's channel change with it (they are told why), rather
		// than this TV being asked to take the place from them.
		if followers := s.Presence.Followers(tv.ID, p, limit); followers != nil {
			s.makeRoom(c, tv, p, limit)
			s.played(tv, p) // so the followers join this channel
			ctx, cancel := context.WithTimeout(c.Request.Context(), s.takeOverWait())
			s.Presence.Follow(ctx, tv.Name, p, followers)
			cancel()
			s.Logs.Add(logs.Info, "", fmt.Sprintf("%q changed to %s; %s followed", tv.Name, p.Name, tvNames(followers)))
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}
		if !force {
			c.JSON(http.StatusConflict, gin.H{"conflict": conflict})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), s.takeOverWait())
		s.Presence.TakeOver(ctx, tv.Name, p, conflict)
		cancel()
		s.Logs.Add(logs.Info, "", fmt.Sprintf("%q took the playlist's place from %s to play %s", tv.Name, tvNames(conflict), p.Name))
	}
	s.makeRoom(c, tv, p, limit)
	s.played(tv, p)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// playingCopy is the copy of ch the account's TVs play (the list points them at it):
// its pick while that is a present copy of ch, else ch itself.
func (s *Server) playingCopy(owner string, ch store.Channel, chs []store.Channel) int64 {
	picks, err := s.Store.Copies(owner)
	if err != nil || picks[ch.ID] == 0 {
		return ch.ID
	}
	if isQuality(chs, ch.ID, picks[ch.ID]) {
		return picks[ch.ID]
	}
	return ch.ID
}

// isQuality tells whether id is one of channelID's qualities (its copies or a same-named
// channel of another group).
func isQuality(chs []store.Channel, channelID, id int64) bool {
	for _, q := range channels.QualitiesOf(chs, channelID) {
		if q.ID == id {
			return true
		}
	}
	return false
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
	ChannelID int64  `json:"channelId"` // what it plays, else what it played last (0: none, or not a channel)
	Channel   string `json:"channel"`
	// VOD: the movie or series (a movie or an episode playing) instead of a channel, for the
	// TV to open; Channel is then its name (an episode's own).
	VOD *otherVOD `json:"vod,omitempty"`
	// Since: when it began what it plays (unix seconds; 0 when it plays nothing now);
	// LastSeen: its last request the server kept (unix seconds; 0: never).
	Since    int64 `json:"since"`
	LastSeen int64 `json:"lastSeen"`
}

type otherVOD struct {
	Kind string `json:"kind"` // "movie" | "series"
	ID   int64  `json:"id"`   // the movie's, or the episode's series'
	Name string `json:"name"`
	Logo string `json:"logo"`
}

// otherVODOf: the title a presence id names (a movie or an episode playing), as tv may
// see it; nil for a channel, a title gone, or one blocked for tv.
func (s *Server) otherVODOf(tv store.TV, presenceID int64) (*otherVOD, string) {
	kind, id, ok := vodOfPresence(presenceID)
	if !ok {
		return nil, ""
	}
	it, err := s.vodItemFor(tv, kind, id)
	if err != nil {
		return nil, ""
	}
	titleID := it.ID
	if it.Kind == "episode" {
		titleID = it.TitleID
	}
	t, err := s.Store.VODTitle(titleID)
	if err != nil {
		return nil, ""
	}
	v := &otherVOD{Kind: "movie", ID: t.ID, Name: t.Name, Logo: t.Logo}
	if it.Kind == "episode" {
		v.Kind = "series"
	}
	return v, it.Name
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
		if seen := latest(o.LastSeen, st.LastSeen); !seen.IsZero() {
			x.LastSeen = seen.Unix() // the server's memory, else what was stored before a restart
		}
		if st.Online && st.Playing.ChannelID != 0 {
			x.Playing, x.ChannelID = true, st.Playing.ChannelID
			if !st.Playing.Since.IsZero() {
				x.Since = st.Playing.Since.Unix()
			}
		}
		if x.ChannelID < 0 { // a movie or an episode
			x.VOD, x.Channel = s.otherVODOf(tv, x.ChannelID)
			x.ChannelID = 0
		} else if x.Channel = names[x.ChannelID]; x.Channel == "" {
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

// latest is the later of a and b.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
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
	tv, token, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	// The TV's clock shows the server's time: now (unix ms) and its zone's UTC offset (s).
	now := s.now()
	_, offset := now.In(time.Local).Zone()
	info := gin.H{"serverVersion": version.Version, "time": now.UnixMilli(), "utcOffset": offset, "tmdb": s.tmdbOn(),
		"tvName": tv.Name, "subtitles": s.Subtitles != nil} // for the TV's Sobre screen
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

// tvCopy saves which copy of a channel the TV's account plays: {"channelId": n,
// "copyId": m}; copyId = channelId goes back to the best copy. 404 when the channel is
// not a visible stream or copyId is not one of its present copies.
func (s *Server) tvCopy(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		ChannelID int64 `json:"channelId"`
		CopyID    int64 `json:"copyId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {channelId, copyId}"})
		return
	}
	chs, err := s.Store.ListPlayable()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	found := false
	for _, ch := range chs {
		if ch.ID == body.ChannelID && ch.Kind == "stream" && !ch.Hidden && !ch.Missing {
			found = body.CopyID == ch.ID || isQuality(chs, ch.ID, body.CopyID)
			break
		}
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "no such copy of a visible channel"})
		return
	}
	if err := s.Store.SetCopy(tv.Owner, body.ChannelID, body.CopyID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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

// tvEPGNow is what is on now on every channel this TV may see that the guide covers, and
// the next two: {"<id>": {now: {title, start, stop}, next: [{title, start, stop}]}} (the
// home's channel cards; without descriptions, which for ~8,700 channels would be megabytes).
func (s *Server) tvEPGNow(c *gin.Context) {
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
	blocks, err := s.Store.TVBlocks(tv.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_, names := s.sourceNames()
	type programme struct {
		Title string `json:"title"`
		Start int64  `json:"start"`
		Stop  int64  `json:"stop"`
		Desc  string `json:"desc,omitempty"`
	}
	type entry struct {
		Now  *programme  `json:"now"`
		Next []programme `json:"next"`
	}
	now := s.now()
	g := s.EPG.Guide()
	out := map[string]entry{}
	for _, ch := range chs {
		if ch.Hidden || channelBlocked(blocks, ch, names) {
			continue
		}
		gid := g.Match(ch.Key, ch.Name)
		if gid == "" {
			continue
		}
		e := entry{Next: []programme{}}
		for _, p := range g.Upcoming(gid, now, 3) {
			pr := programme{Title: p.Title, Start: p.Start.Unix(), Stop: p.Stop.Unix()}
			if e.Now == nil && !p.Start.After(now) && p.Stop.After(now) {
				e.Now = &pr // no description: the card shown asks /epg?id= for it
				continue
			}
			if len(e.Next) < 2 {
				e.Next = append(e.Next, pr)
			}
		}
		if e.Now != nil || len(e.Next) > 0 {
			out[itoa(ch.ID)] = e
		}
	}
	c.JSON(http.StatusOK, out)
}
