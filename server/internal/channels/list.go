// Package channels builds the channel list the TVs receive.
package channels

import (
	"net/url"
	"regexp"
	"sort"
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
	EPG      bool   `json:"epg,omitempty"`   // the program guide has something on or coming up (set by the handler)
	Radio    bool   `json:"radio,omitempty"` // a radio (audio only): its own list on the TVs
	// MSE (streams, when go2rtc is configured): the same channel through go2rtc as a
	// WebSocket, so the TV can keep a few minutes to rewind; URL stays the fallback.
	MSE string `json:"mse,omitempty"`
	// Copies (streams listed in several qualities): the channel's copies, best first,
	// and Copy, the one that plays for the TV's account (URL and MSE point at it).
	Copies []Copy `json:"copies,omitempty"`
	Copy   int64  `json:"copy,omitempty"`
	// Quality is the label of the copy that plays ("FHD", "FHD H265"); "" when its name
	// has no quality tag. The name comes without it (DisplayName).
	Quality string `json:"quality,omitempty"`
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
// video and turns the audio into AAC (what the TV's MSE player takes); a radio
// (audioOnly) has the audio only. input names an optional ffmpeg input template from
// go2rtc's config (shorter probing = faster start). "" when go2rtc cannot take the URL
// (not http(s), or spaces / '#' in it).
func ChannelStreamSource(streamURL, input string, audioOnly bool) string {
	u, err := url.Parse(streamURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		strings.ContainsAny(streamURL, " \t\r\n#") {
		return ""
	}
	src := "ffmpeg:" + streamURL + "#video=copy#audio=aac"
	if audioOnly {
		src = "ffmpeg:" + streamURL + "#audio=aac"
	}
	if input != "" && !strings.ContainsAny(input, " #=") {
		src += "#input=" + input
	}
	return src
}

// BuildTVList keeps visible, present channels in list order (the admin's), numbers them
// 1..n and turns camera channels into go2rtc MSE WebSocket URLs on the LAN host. A
// channel without a group-title is grouped under its source's name (sourceNames).
func BuildTVList(chs []store.Channel, lanBaseURL, token string, sourceNames map[int64]string) []TVChannel {
	out := []TVChannel{}
	for _, c := range chs {
		if c.Hidden || c.Missing {
			continue
		}
		out = append(out, tvChannel(c, len(out)+1, GroupOf(c, sourceNames), lanBaseURL, token))
	}
	return out
}

func tvChannel(c store.Channel, number int, group, lanBaseURL, token string) TVChannel {
	u := c.StreamRef
	if c.Kind == "camera" {
		u = CameraURL(lanBaseURL, c.StreamRef, token)
	}
	return TVChannel{ID: c.ID, Number: number, Name: tvName(c), Logo: c.Logo, Group: group, Kind: c.Kind, URL: u, Radio: IsRadio(c)}
}

// BuildTVListByName is BuildTVList ordered by name (TVLIVE_SORT_BY_NAME): the channel
// groups as listed, each sorted by name; then the radio groups, sorted by name, each
// sorted by name; numbered 1..n in that order.
func BuildTVListByName(chs []store.Channel, lanBaseURL, token string, sourceNames map[int64]string) []TVChannel {
	type group struct {
		name  string
		radio bool
		chs   []store.Channel
	}
	var groups []*group
	at := map[string]*group{}
	for _, c := range chs {
		if c.Hidden || c.Missing {
			continue
		}
		name, radio := GroupOf(c, sourceNames), IsRadio(c)
		key := name
		if radio {
			key = "\x00radio\x00" + name
		}
		g := at[key]
		if g == nil {
			g = &group{name: name, radio: radio}
			at[key] = g
			groups = append(groups, g)
		}
		g.chs = append(g.chs, c)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].radio != groups[j].radio {
			return !groups[i].radio // radios after the channels
		}
		return groups[i].radio && NameLess(groups[i].name, groups[j].name)
	})
	out := []TVChannel{}
	for _, g := range groups {
		sort.SliceStable(g.chs, func(i, j int) bool { return NameLess(tvName(g.chs[i]), tvName(g.chs[j])) })
		for _, c := range g.chs {
			out = append(out, tvChannel(c, len(out)+1, g.name, lanBaseURL, token))
		}
	}
	return out
}

// tvName is the name a TV shows: a camera's as is, a stream's without quality tags.
func tvName(c store.Channel) string {
	if c.Kind == "camera" {
		return c.Name
	}
	return DisplayName(c)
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

var radioGroup = regexp.MustCompile(`(?i)(^|[^\p{L}])r[aá]dios?($|[^\p{L}])`)

// IsRadio tells whether a stream channel is a radio: its group says so ("RADIOS",
// "Rádios FM").
func IsRadio(c store.Channel) bool {
	return c.Kind == "stream" && radioGroup.MatchString(c.Group)
}

// GroupOf is the group the TVs show a channel under: its (custom or source) group,
// else its source's name.
func GroupOf(c store.Channel, sourceNames map[int64]string) string {
	if c.Group != "" {
		return c.Group
	}
	return sourceNames[c.SourceID]
}
