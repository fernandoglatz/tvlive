package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// An Xtream panel's API (player_api.php) tells when each channel, movie and episode was
// added: Novidades takes those dates over tvlive's own first-seen ones.

// XtreamAccount is a panel's address and the account the playlist's addresses carry.
type XtreamAccount struct {
	Base, User, Pass string
}

var xtreamMovieRe = regexp.MustCompile(`^(https?://[^/]+)/movie/([^/]+)/([^/]+)/\d+\.[A-Za-z0-9]+$`)

// XtreamAccountOf reads the account from a movie's address
// (<base>/movie/<user>/<pass>/<id>.<ext>); false when it is not a panel's.
func XtreamAccountOf(movieURL string) (XtreamAccount, bool) {
	m := xtreamMovieRe.FindStringSubmatch(movieURL)
	if m == nil {
		return XtreamAccount{}, false
	}
	return XtreamAccount{Base: m[1], User: m[2], Pass: m[3]}, true
}

// flexInt reads a number the panels send as a number, a string or null.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch x := v.(type) {
	case float64:
		*f = flexInt(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		*f = flexInt(n)
	default:
		*f = 0
	}
	return nil
}

type xtreamItem struct {
	StreamID     flexInt `json:"stream_id"`
	SeriesID     flexInt `json:"series_id"`
	ID           flexInt `json:"id"`
	Added        flexInt `json:"added"`
	LastModified flexInt `json:"last_modified"`
	// A movie's TMDB id: panels give it as "tmdb" (often text) or "tmdb_id".
	TMDB   flexInt `json:"tmdb"`
	TMDBID flexInt `json:"tmdb_id"`
}

// xtreamGet asks the panel one action into v. Its errors never carry the address (it
// holds the account's password).
func xtreamGet(ctx context.Context, hc *http.Client, a XtreamAccount, action string, extra url.Values, v any) error {
	q := url.Values{"username": {a.User}, "password": {a.Pass}, "action": {action}}
	for k, vs := range extra {
		q[k] = vs
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Base+"/player_api.php?"+q.Encode(), nil)
	if err != nil {
		return fmt.Errorf("%s: bad panel address", action)
	}
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%s: %v", action, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", action, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<20)).Decode(v); err != nil {
		return fmt.Errorf("%s: not the panel's JSON (%v)", action, err)
	}
	return nil
}

// FetchProviderDates reads the panel's dates: live channels and movies by stream id, and
// the episodes of the series modified at or after since (one request per series, pause
// apart).
func FetchProviderDates(ctx context.Context, hc *http.Client, a XtreamAccount, since time.Time,
	pause time.Duration) (store.ProviderDates, error) {
	d := store.ProviderDates{Live: map[string]int64{}, Movies: map[string]int64{}, Episodes: map[string]int64{}, MovieTMDB: map[string]int64{}}
	for _, k := range []struct {
		action string
		into   map[string]int64
	}{{"get_live_streams", d.Live}, {"get_vod_streams", d.Movies}} {
		var items []xtreamItem
		if err := xtreamGet(ctx, hc, a, k.action, nil, &items); err != nil {
			return d, err
		}
		for _, it := range items {
			if it.StreamID > 0 && it.Added > 0 {
				k.into[strconv.FormatInt(int64(it.StreamID), 10)] = int64(it.Added)
			}
			if k.action == "get_vod_streams" && it.StreamID > 0 {
				if id := max(int64(it.TMDB), int64(it.TMDBID)); id > 0 {
					d.MovieTMDB[strconv.FormatInt(int64(it.StreamID), 10)] = id
				}
			}
		}
	}
	var series []xtreamItem
	if err := xtreamGet(ctx, hc, a, "get_series", nil, &series); err != nil {
		return d, err
	}
	for _, sr := range series {
		if sr.SeriesID <= 0 || int64(sr.LastModified) < since.Unix() {
			continue
		}
		var info struct {
			Episodes map[string][]xtreamItem `json:"episodes"`
		}
		id := strconv.FormatInt(int64(sr.SeriesID), 10)
		if err := xtreamGet(ctx, hc, a, "get_series_info", url.Values{"series_id": {id}}, &info); err != nil {
			return d, err
		}
		for _, eps := range info.Episodes {
			for _, ep := range eps {
				if ep.ID > 0 && ep.Added > 0 {
					d.Episodes[strconv.FormatInt(int64(ep.ID), 10)] = int64(ep.Added)
				}
			}
		}
		if pause > 0 {
			select {
			case <-ctx.Done():
				return d, ctx.Err()
			case <-time.After(pause):
			}
		}
	}
	return d, nil
}

// MovieTMDBID is a movie's TMDB id as the panel tells it (get_vod_info), by its stream
// id; 0 when the panel has none or cannot say.
func MovieTMDBID(ctx context.Context, hc *http.Client, a XtreamAccount, streamID string) int64 {
	if streamID == "" {
		return 0
	}
	var v struct {
		Info json.RawMessage `json:"info"`
	}
	if err := xtreamGet(ctx, hc, a, "get_vod_info", url.Values{"vod_id": {streamID}}, &v); err != nil {
		return 0
	}
	var info struct {
		TMDBID flexInt `json:"tmdb_id"`
	}
	if json.Unmarshal(v.Info, &info) != nil { // the panels answer [] when they know nothing
		return 0
	}
	return int64(info.TMDBID)
}
