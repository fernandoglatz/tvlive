package web

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/vodinfo"
)

// fakeChannel answers the trailer channel's trailers by name and year.
type fakeChannel struct {
	mu    sync.Mutex
	keys  map[string][]string // "name|year"
	asked []string
}

func (f *fakeChannel) Trailers(_ context.Context, name string, year int, _ time.Duration) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := name + "|" + itoa(int64(year))
	f.asked = append(f.asked, k)
	return f.keys[k]
}

func trailersOf(d map[string]any) []string {
	var out []string
	list, _ := d["trailers"].([]any)
	for _, k := range list {
		s, _ := k.(string)
		out = append(out, s)
	}
	return out
}

func TestVODDetailsPutTheChannelsTrailersFirst(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "Paul…", Source: "tmdb-pt-BR",
		Released: "22/10/2021", People: []vodinfo.Person{}, Trailer: "tmdbdub0001", Trailers: []string{"tmdbdub0001", "chanleg0001"}}}
	ch := &fakeChannel{keys: map[string][]string{"Duna|2021": {"chandub0001", "chanleg0001"}}}
	e.srv.ChannelTrailers = ch
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	var duna int64
	for _, m := range cat.Titles {
		if m.Name == "Duna" {
			duna = m.ID
		}
	}
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(duna), nil), &d)
	want := []string{"chandub0001", "chanleg0001", "tmdbdub0001"}
	if got := trailersOf(d); !reflect.DeepEqual(got, want) || d["trailer"] != "chandub0001" {
		t.Errorf("trailers %v / %v, want %v (the channel's first, each once)", got, d["trailer"], want)
	}
	// Kept details are not changed: the channel is asked each time (it keeps its own answers).
	raw, _, _, _ := e.s.VODDetails(duna)
	if raw == "" || strings.Contains(raw, "chandub0001") {
		t.Errorf("kept details carry the channel's trailers: %s", raw)
	}
}

func TestVODDetailsWithoutChannelTrailers(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "x", Source: "tmdb-pt-BR",
		People: []vodinfo.Person{}, Trailer: "tmdbdub0001", Trailers: []string{"tmdbdub0001"}}}
	ch := &fakeChannel{}
	e.srv.ChannelTrailers = ch
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(cat.Titles[0].ID), nil), &d)
	if got := trailersOf(d); !reflect.DeepEqual(got, []string{"tmdbdub0001"}) || d["trailer"] != "tmdbdub0001" {
		t.Errorf("none on the channel: %v / %v (TMDB's as they were)", got, d["trailer"])
	}
	// The year comes from the name when the details have no release date.
	if len(ch.asked) != 1 || ch.asked[0] != cat.Titles[0].Name+"|0" {
		t.Errorf("asked %v", ch.asked)
	}
	// Series are not on a cinema's channel.
	var series catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &series)
	e.tvGet(ana, "/api/tv/vod/details?kind=series&id="+itoa(series.Titles[0].ID), nil)
	if len(ch.asked) != 1 {
		t.Errorf("a series asked the channel: %v", ch.asked)
	}
	// No channel (TVLIVE_TRAILER_CHANNEL=off): TMDB's only.
	e.srv.ChannelTrailers = nil
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/details?kind=movie&id="+itoa(cat.Titles[0].ID), nil), &d)
	if got := trailersOf(d); !reflect.DeepEqual(got, []string{"tmdbdub0001"}) {
		t.Errorf("no channel: %v", got)
	}
}

func TestTMDBDetailsPutTheChannelsTrailersFirst(t *testing.T) {
	e, f, ana := trendingEnv(t)
	f.byID["movie 1"] = vodinfo.Details{Synopsis: "Colheita", TMDBID: 1, Released: "20/11/2026", Trailer: "tmdbtrl0001",
		Trailers: []string{"tmdbtrl0001"}, Source: "tmdb-pt-BR"}
	f.byID["series 70523"] = vodinfo.Details{Synopsis: "Dark", TMDBID: 70523, Trailer: "darktrl0001", Trailers: []string{"darktrl0001"}, Source: "tmdb-pt-BR"}
	ch := &fakeChannel{keys: map[string][]string{"Jogos Vorazes: Amanhecer na Colheita|2026": {"JxTJYPApzYc"}}}
	e.srv.ChannelTrailers = ch
	var d map[string]any
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/details?kind=movie&id=1&title=Jogos+Vorazes:+Amanhecer+na+Colheita&year=2026", nil), &d)
	if got := trailersOf(d); !reflect.DeepEqual(got, []string{"JxTJYPApzYc", "tmdbtrl0001"}) || d["trailer"] != "JxTJYPApzYc" {
		t.Errorf("trailers %v / %v", got, d["trailer"])
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/tmdb/details?kind=series&id=70523&title=Dark&year=2017", nil), &d)
	if got := trailersOf(d); !reflect.DeepEqual(got, []string{"darktrl0001"}) || len(ch.asked) != 1 {
		t.Errorf("series: %v, asked %v", got, ch.asked)
	}
}

func TestReleasedYear(t *testing.T) {
	for in, want := range map[any]int{"22/10/2021": 2021, "2026": 0, "": 0, nil: 0, "xx/yy/abcd": 0, 12: 0} {
		if got := releasedYear(map[string]any{"released": in}); got != want {
			t.Errorf("releasedYear(%v) = %d, want %d", in, got, want)
		}
	}
}
