// Package channels builds the channel list the TVs receive.
package channels

import (
	"net/url"
	"strconv"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

// TVChannel is one entry of the list sent to a TV.
type TVChannel struct {
	ID       int64  `json:"id"`
	Favorite bool   `json:"favorite"` // starred by the TV's account (set by the handler)
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Logo     string `json:"logo"`
	Group    string `json:"group"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	EPG      bool   `json:"epg,omitempty"` // the program guide has something on or coming up (set by the handler)
	// MSE (streams, when go2rtc is configured): the same channel through go2rtc as a
	// WebSocket, so the TV can keep a few minutes to rewind; URL stays the fallback.
	MSE string `json:"mse,omitempty"`
}

// ChannelStreamPrefix names the go2rtc streams tvlive registers for its channels.
const ChannelStreamPrefix = "tvlive_ch_"

// ChannelStreamName is the go2rtc stream a channel plays through.
func ChannelStreamName(id int64) string { return ChannelStreamPrefix + strconv.FormatInt(id, 10) }

// ChannelStreamID reads a channel id back from its go2rtc stream name.
func ChannelStreamID(name string) (int64, bool) {
	rest, ok := strings.CutPrefix(name, ChannelStreamPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// ChannelStreamSource is the go2rtc source for a stream channel: ffmpeg copies the
// video and turns the audio into AAC (what the TV's MSE player takes); input names an
// optional ffmpeg input template from go2rtc's config (shorter probing = faster start).
// "" when go2rtc cannot take the URL (not http(s), or spaces / '#' in it).
func ChannelStreamSource(streamURL, input string) string {
	u, err := url.Parse(streamURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		strings.ContainsAny(streamURL, " \t\r\n#") {
		return ""
	}
	src := "ffmpeg:" + streamURL + "#video=copy#audio=aac"
	if input != "" && !strings.ContainsAny(input, " #=") {
		src += "#input=" + input
	}
	return src
}

// BuildTVList keeps visible, present channels in list order, numbers them 1..n and
// turns camera channels into go2rtc MSE WebSocket URLs on the LAN host. A channel
// without a group-title is grouped under its source's name (sourceNames).
func BuildTVList(chs []store.Channel, lanBaseURL, token string, sourceNames map[int64]string) []TVChannel {
	out := []TVChannel{}
	for _, c := range chs {
		if c.Hidden || c.Missing {
			continue
		}
		u := c.StreamRef
		if c.Kind == "camera" {
			u = CameraURL(lanBaseURL, c.StreamRef, token)
		}
		out = append(out, TVChannel{ID: c.ID, Number: len(out) + 1, Name: c.Name, Logo: c.Logo, Group: GroupOf(c, sourceNames),
			Kind: c.Kind, URL: u})
	}
	return out
}

// CameraURL is the go2rtc MSE WebSocket address of a camera stream on the LAN host.
func CameraURL(lanBaseURL, stream, token string) string {
	wsBase := strings.TrimRight(lanBaseURL, "/")
	switch {
	case strings.HasPrefix(wsBase, "https://"):
		wsBase = "wss://" + strings.TrimPrefix(wsBase, "https://")
	case strings.HasPrefix(wsBase, "http://"):
		wsBase = "ws://" + strings.TrimPrefix(wsBase, "http://")
	}
	return wsBase + "/api/ws?" + url.Values{"src": {stream}, "token": {token}}.Encode()
}

// GroupOf is the group the TVs show a channel under: its (custom or source) group,
// else its source's name.
func GroupOf(c store.Channel, sourceNames map[int64]string) string {
	if c.Group != "" {
		return c.Group
	}
	return sourceNames[c.SourceID]
}
