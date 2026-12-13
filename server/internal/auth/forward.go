package auth

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"time"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/store"
)

// StreamAuthorizer answers /api/ws (Traefik's forwardAuth, or tvlive's own pass-through):
// is the token a live TV, and is src a visible camera, or a visible channel's go2rtc
// stream (registered in go2rtc right before the answer)?
type StreamAuthorizer struct {
	Store *store.Store
	// Extra streams any live TV may open even though no visible channel uses them
	// (the decoder probe's tiles, TVLIVE_PROBE_TILES).
	Extra []string
	// Channels registers channel streams in go2rtc; nil: channels only play directly.
	Channels Registrar
	// Input is the go2rtc ffmpeg input template for channel streams (optional).
	Input string
	// Reencode (optional) re-encodes the channels found with B-frames; nil: all copy.
	Reencode *Reencoder
	// VODInput is the prefix of go2rtc's per-step input templates (every VODStepSeconds) for movies and
	// episodes (TVLIVE_GO2RTC_VOD_INPUT; "" : files never play through go2rtc), and
	// VODVideo the video template that re-encodes them.
	VODInput, VODVideo string
}

// Registrar makes go2rtc serve a source under a name.
type Registrar interface {
	Register(ctx context.Context, name, source string) error
}

// Check returns the HTTP status for the original request URI (X-Forwarded-Uri).
func (a *StreamAuthorizer) Check(forwardedURI string) int {
	u, err := url.Parse(forwardedURI)
	if err != nil {
		return http.StatusUnauthorized
	}
	q := u.Query()
	if len(q["token"]) != 1 || len(q["src"]) != 1 || q.Get("token") == "" || q.Get("src") == "" {
		return http.StatusUnauthorized
	}
	tv, err := a.Store.FindTVByTokenHash(HashToken(q.Get("token")))
	if err != nil || tv.Revoked {
		return http.StatusUnauthorized
	}
	for _, src := range a.Extra {
		if src == q.Get("src") {
			return http.StatusOK
		}
	}
	chs, err := a.Store.ListPlayable() // hidden copies of visible channels play too
	if err != nil {
		return http.StatusInternalServerError
	}
	// What this TV may not see (set per TV on the TVs page) it cannot open either.
	blocks, err := a.Store.TVBlocks(tv.ID)
	if err != nil {
		return http.StatusInternalServerError
	}
	names := map[int64]string{}
	if srcs, err := a.Store.ListSources(); err == nil {
		for _, s := range srcs {
			names[s.ID] = s.Name
		}
	}
	blocked := func(c store.Channel) bool {
		c = radioOf(c, chs) // a copy is its channel
		return blocks.Channels[c.ID] || blocks.Groups[channels.GroupOf(c, names)]
	}
	if kind, id, step, ok := channels.ParseVODStream(q.Get("src")); ok {
		if a.vodBlocked(blocks, kind, id) {
			return http.StatusForbidden
		}
		return a.vodStream(kind, id, step)
	}
	if id, ok := channels.ChannelStreamID(q.Get("src")); ok {
		for _, c := range chs {
			if c.ID == id && blocked(c) {
				return http.StatusForbidden
			}
		}
		return a.channelStream(id, chs)
	}
	for _, c := range chs {
		if c.Kind == "camera" && !c.Hidden && !c.Missing && c.StreamRef == q.Get("src") && !blocked(c) {
			return http.StatusOK
		}
	}
	return http.StatusForbidden
}

// channelStream registers a visible stream channel, or a present copy of one (a TV's
// account may play another copy of a channel), in go2rtc and lets the TV in.
func (a *StreamAuthorizer) channelStream(id int64, chs []store.Channel) int {
	if a.Channels == nil {
		return http.StatusForbidden
	}
	for _, c := range chs {
		if c.ID != id || c.Kind != "stream" || c.Missing {
			continue
		}
		if c.Hidden && !copyOfVisible(c, chs) {
			return http.StatusForbidden
		}
		radio := channels.IsRadio(radioOf(c, chs))
		src := channels.ChannelStreamSource(c.StreamRef, a.Input, radio)
		if src == "" {
			return http.StatusForbidden
		}
		reencoded := false
		if !radio && a.Reencode.Has(c.ID) {
			if s := a.Reencode.Source(c.StreamRef); s != "" {
				src, reencoded = s, true
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.Channels.Register(ctx, channels.ChannelStreamName(id), src); err != nil {
			log.Printf("error: channel %d through go2rtc: %v", id, err)
			return http.StatusBadGateway
		}
		if !radio && !reencoded {
			a.Reencode.Watch(c.ID, c.Name) // B-frames? re-encoded from the next tune on
		}
		return http.StatusOK
	}
	return http.StatusForbidden
}

// radioOf is the channel whose group decides whether c plays as a radio: c itself, or
// the channel it is a copy of.
func radioOf(c store.Channel, chs []store.Channel) store.Channel {
	if c.CopyOf == "" {
		return c
	}
	for _, m := range chs {
		if m.SourceID == c.SourceID && m.Key == c.CopyOf {
			return m
		}
	}
	return c
}

// copyOfVisible tells whether c is a copy of a visible channel of its source.
func copyOfVisible(c store.Channel, chs []store.Channel) bool {
	if c.CopyOf == "" {
		return false
	}
	for _, m := range chs {
		if m.SourceID == c.SourceID && m.Key == c.CopyOf {
			return m.Kind == "stream" && !m.Hidden && !m.Missing
		}
	}
	return false
}

// vodStream registers an H.264 movie or episode of the catalog from step in go2rtc
// (shared by the TVs watching it) and lets the TV in. Other files play directly.
func (a *StreamAuthorizer) vodStream(kind string, id int64, step int) int {
	if a.Channels == nil || a.VODInput == "" || a.VODVideo == "" {
		return http.StatusForbidden
	}
	var fileURL, codec string
	switch kind {
	case "movie":
		t, err := a.Store.VODTitle(id)
		if err != nil || t.Kind != "movie" {
			return http.StatusForbidden
		}
		fileURL, codec = t.URL, t.Codec
	case "episode":
		e, err := a.Store.VODEpisode(id)
		if err != nil {
			return http.StatusForbidden
		}
		fileURL, codec = e.URL, e.Codec
	}
	src := channels.VODStreamSource(fileURL, a.VODInput, step, a.VODVideo)
	if codec != "h264" || src == "" {
		return http.StatusForbidden
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	name := channels.VODStreamName(kind, id, step)
	if err := a.Channels.Register(ctx, name, src); err != nil {
		log.Printf("error: %s through go2rtc: %v", name, err)
		return http.StatusBadGateway
	}
	return http.StatusOK
}

// vodBlocked tells whether a movie or episode's title is in a category the TV may not see.
func (a *StreamAuthorizer) vodBlocked(b store.Blocks, kind string, id int64) bool {
	title, cats := id, b.Movies
	if kind == "episode" {
		e, err := a.Store.VODEpisode(id)
		if err != nil {
			return true
		}
		title, cats = e.TitleID, b.Series
	}
	var list []string
	for c, on := range cats {
		if on {
			list = append(list, c)
		}
	}
	in, err := a.Store.VODTitleIn(title, list)
	return err != nil || in
}
