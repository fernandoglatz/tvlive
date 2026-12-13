package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

// ListGo2rtc returns one camera entry per stream defined in go2rtc, sorted by name,
// leaving out the streams tvlive registers itself.
func ListGo2rtc(ctx context.Context, client *http.Client, baseURL, user, pass string) ([]store.ChannelEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/streams", nil)
	if err != nil {
		return nil, err
	}
	if user != "" || pass != "" {
		req.SetBasicAuth(user, pass)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("go2rtc /api/streams: HTTP %d", resp.StatusCode)
	}
	var streams map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&streams); err != nil {
		return nil, fmt.Errorf("go2rtc /api/streams: %w", err)
	}
	names := make([]string, 0, len(streams))
	for name := range streams {
		// tvlive's own run-time streams (IPTV channels played through go2rtc) are channels
		// already, not cameras.
		if strings.HasPrefix(name, OwnStreamPrefix) { // tvlive's own (channels, movies): never cameras
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]store.ChannelEntry, 0, len(names))
	for _, n := range names {
		out = append(out, store.ChannelEntry{Key: n, Name: n, Kind: "camera", StreamRef: n})
	}
	return out, nil
}

// Go2rtc registers streams in a go2rtc instance at run time.
type Go2rtc struct {
	HTTP       *http.Client
	BaseURL    string
	User, Pass string
}

// Register makes go2rtc serve source under name, in memory only: go2rtc's PATCH
// /api/streams does not write its config file (PUT would), and a go2rtc restart forgets
// it, so tvlive registers again on every tune.
func (g *Go2rtc) Register(ctx context.Context, name, source string) error {
	q := url.Values{"name": {name}, "src": {source}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, strings.TrimRight(g.BaseURL, "/")+"/api/streams?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	if g.User != "" || g.Pass != "" {
		req.SetBasicAuth(g.User, g.Pass)
	}
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("go2rtc register %s: HTTP %d", name, resp.StatusCode)
	}
	return nil
}

// StreamSDP returns the SDP of a running stream's first producer that has one: what
// go2rtc received (codecs, H.264 parameter sets). "" while it has not started.
func (g *Go2rtc) StreamSDP(ctx context.Context, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(g.BaseURL, "/")+"/api/streams?"+url.Values{"src": {name}}.Encode(), nil)
	if err != nil {
		return "", err
	}
	if g.User != "" || g.Pass != "" {
		req.SetBasicAuth(g.User, g.Pass)
	}
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("go2rtc stream %s: HTTP %d", name, resp.StatusCode)
	}
	var info struct {
		Producers []struct {
			SDP string `json:"sdp"`
		} `json:"producers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", fmt.Errorf("go2rtc stream %s: %w", name, err)
	}
	for _, p := range info.Producers {
		if p.SDP != "" {
			return p.SDP, nil
		}
	}
	return "", nil
}

// OwnStreamPrefix starts every go2rtc stream tvlive registers itself (channels.ChannelStreamPrefix,
// channels.VODStreamPrefix and any later one): skipped when listing go2rtc's cameras, so a
// renamed prefix cannot bring old streams in as cameras (2026-12-10: tvlive_vod_… after the
// move to tvlive_vod10_…).
const OwnStreamPrefix = "tvlive_"
