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
	chs, err := a.Store.ListChannels(true)
	if err != nil {
		return http.StatusInternalServerError
	}
	if id, ok := channels.ChannelStreamID(q.Get("src")); ok {
		return a.channelStream(id, chs)
	}
	for _, c := range chs {
		if c.Kind == "camera" && c.StreamRef == q.Get("src") {
			return http.StatusOK
		}
	}
	return http.StatusForbidden
}

// channelStream registers a visible stream channel in go2rtc and lets the TV in.
func (a *StreamAuthorizer) channelStream(id int64, chs []store.Channel) int {
	if a.Channels == nil {
		return http.StatusForbidden
	}
	for _, c := range chs {
		if c.ID != id || c.Kind != "stream" {
			continue
		}
		src := channels.ChannelStreamSource(c.StreamRef, a.Input)
		if src == "" {
			return http.StatusForbidden
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.Channels.Register(ctx, channels.ChannelStreamName(id), src); err != nil {
			log.Printf("error: channel %d through go2rtc: %v", id, err)
			return http.StatusBadGateway
		}
		return http.StatusOK
	}
	return http.StatusForbidden
}
