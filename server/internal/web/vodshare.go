package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/mp4probe"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
)

// Movies and episodes shared through go2rtc: an H.264 file plays as one go2rtc stream
// per title and step of 10 s (re-encoded on the GPU), so the TVs watching it share one
// provider connection; a jump starts a stream at another step and the other TVs on
// the title are told to join it. Other files (HEVC, MKV…) play directly, one TV each.

// vodShare is the stream a shared title plays now: from step, since started.
type vodShare struct {
	step    int
	started time.Time
}

type vodShares struct {
	mu sync.Mutex
	m  map[string]vodShare
}

// vodSharing tells whether H.264 files go through go2rtc (the templates are configured).
func (s *Server) vodSharing() bool {
	return s.Authz != nil && s.Authz.Channels != nil && s.Authz.VODInput != "" && s.Authz.VODVideo != ""
}

func (s *Server) vodShared(it vodItem) bool { return s.vodSharing() && it.Codec == "h264" }

// directStreamID keeps a direct file apart for each TV in presence: every TV playing it
// opens its own provider connection.
func directStreamID(tvID int64) int64 { return -(3_000_000_000 + tvID) }

// vodPresence is what presence records for a TV playing it: one shared stream per
// title, or one per TV for a file it plays directly (or not read yet).
func (s *Server) vodPresence(tv store.TV, it vodItem) presence.Playing {
	p := vodPlaying(it)
	if !s.vodShared(it) {
		p.StreamID = directStreamID(tv.ID)
	}
	return p
}

// learnMedia reads a file's codec and length once (when unknown and files can be
// shared) and remembers them. A failed read is not remembered: asked again next time.
func (s *Server) learnMedia(ctx context.Context, it *vodItem) {
	if it.Codec != "" || !s.vodSharing() {
		return
	}
	probe := s.VODProbe
	if probe == nil {
		probe = func(ctx context.Context, u string) (mp4probe.Info, error) { return mp4probe.Probe(ctx, vodFiles, u) }
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	info, err := probe(ctx, it.URL)
	switch {
	case errors.Is(err, mp4probe.ErrUnknown):
		info = mp4probe.Info{Codec: "other"}
	case err != nil:
		s.Logs.Add(logs.Warn, "", "reading "+it.Name+": "+err.Error())
		return
	}
	if err := s.Store.SetVODMedia(it.Kind, it.ID, info.Codec, info.Length); err == nil {
		it.Codec, it.Length = info.Codec, info.Length
	}
}

// sameStream lists the other TVs playing the stream p plays.
func (s *Server) sameStream(tvID int64, p presence.Playing) []presence.Watch {
	var out []presence.Watch
	for _, w := range s.Presence.Watching(tvID) {
		if w.Kind == "stream" && w.Stream() == p.Stream() {
			out = append(out, w)
		}
	}
	return out
}

type vodStartBody struct {
	Kind     string  `json:"kind"`
	ID       int64   `json:"id"`
	Position float64 `json:"position"`
}

// tvVODStart tells a TV (which holds the playlist's place: tune) how to play a movie or
// episode from position: {mode: "shared", mse, start, position, duration, joined} through
// go2rtc (joining the title where it is when another TV watches it), or {mode: "direct",
// url, proxy, position, duration}.
func (s *Server) tvVODStart(c *gin.Context) {
	tv, token, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body vodStartBody
	if err := c.ShouldBindJSON(&body); err != nil || body.Position < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {kind: movie|episode, id, position}"})
		return
	}
	s.sawItem(tv, body.Kind, body.ID, true)
	it, err := s.vodItemFor(tv, body.Kind, body.ID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return
	}
	s.learnMedia(c.Request.Context(), &it)
	p := s.vodPresence(tv, it)
	if !s.vodShared(it) {
		s.played(tv, p)
		c.JSON(http.StatusOK, gin.H{"mode": "direct", "url": it.URL, "position": body.Position, "duration": it.Length,
			"proxy": "/api/tv/vod/stream/" + it.Kind + "/" + itoa(it.ID) + "?token=" + url.QueryEscape(token)})
		return
	}
	key := it.Kind + itoa(it.ID)
	now := s.now()
	s.vodShares.mu.Lock()
	if s.vodShares.m == nil {
		s.vodShares.m = map[string]vodShare{}
	}
	sh, exists := s.vodShares.m[key]
	joined := exists && len(s.sameStream(tv.ID, p)) > 0
	if !joined {
		sh = vodShare{step: stepOf(body.Position), started: now}
		s.vodShares.m[key] = sh
	}
	s.vodShares.mu.Unlock()
	s.played(tv, p)
	s.answerShared(c, tv, token, it, sh, joined)
}

// tvVODSeek moves a shared title to position for every TV on it: a new go2rtc stream
// from that step; the other TVs are told to join it. A direct file is seeked on the TV.
func (s *Server) tvVODSeek(c *gin.Context) {
	tv, token, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body vodStartBody
	if err := c.ShouldBindJSON(&body); err != nil || body.Position < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {kind: movie|episode, id, position}"})
		return
	}
	it, err := s.vodItemFor(tv, body.Kind, body.ID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not in the catalog"})
		return
	}
	if !s.vodShared(it) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "this file plays on the TV: seek it there"})
		return
	}
	sh := vodShare{step: stepOf(body.Position), started: s.now()}
	s.vodShares.mu.Lock()
	if s.vodShares.m == nil {
		s.vodShares.m = map[string]vodShare{}
	}
	s.vodShares.m[it.Kind+itoa(it.ID)] = sh
	s.vodShares.mu.Unlock()
	p := s.vodPresence(tv, it)
	for _, w := range s.sameStream(tv.ID, p) {
		s.Presence.Send(w.TVID, presence.Notice{By: tv.Name, Channel: it.Name, VODKind: it.Kind, VODID: it.ID,
			Position: float64(sh.step * channels.VODStepSeconds), Moved: true})
	}
	s.answerShared(c, tv, token, it, sh, false)
}

func (s *Server) answerShared(c *gin.Context, tv store.TV, token string, it vodItem, sh vodShare, joined bool) {
	start := float64(sh.step * channels.VODStepSeconds)
	live := start + s.now().Sub(sh.started).Seconds()
	stream := channels.VODStreamName(it.Kind, it.ID, sh.step)
	c.JSON(http.StatusOK, gin.H{"mode": "shared", "mse": channels.CameraURL(s.streamBase(c.Request, tv), stream, token),
		"start": start, "position": live, "duration": it.Length, "joined": joined})
}

// stepOf is the seek point (every VODStepSeconds, within the templates) at or before pos.
func stepOf(pos float64) int {
	return max(0, min(int(pos/channels.VODStepSeconds), channels.VODMaxStep))
}
