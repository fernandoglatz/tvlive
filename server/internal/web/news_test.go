package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

type newsJSON struct {
	ChannelAdded map[int64]int64
	Days         int
	Channels     []int64
	Movies       []struct {
		ID       int64
		Name     string
		Logo     string
		Added    int64
		Progress float64
	}
	Series []struct {
		ID          int64
		Name        string
		Added       int64
		NewEpisodes int
		Latest      struct{ Season, Episode int }
	}
}

func TestTVNewsListsWhatIsNew(t *testing.T) {
	e := newEnv(t)
	now := time.Unix(1_800_000_000, 0)
	e.srv.Now = func() time.Time { return now }
	at := func(ago time.Duration) { e.s.SetClock(func() time.Time { return now.Add(-ago) }) }
	old, fresh := 100*24*time.Hour, 24*time.Hour

	// Channels and titles stored 100 days ago are old; what arrived yesterday is new.
	at(old)
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	cam := func(keys ...string) []store.ChannelEntry {
		var es []store.ChannelEntry
		for _, k := range keys {
			es = append(es, store.ChannelEntry{Key: k, Name: "Ch " + k, Group: "Cams", Kind: "camera", StreamRef: k})
		}
		return es
	}
	e.s.UpsertChannels(cams.ID, cam("a"))
	src := e.vodCatalog("http://files")
	at(fresh)
	e.s.UpsertChannels(cams.ID, cam("a", "d", "hidden", "blocked"))
	extra := []store.VODEntry{
		{Kind: "movie", Key: "3", Name: "Nova", Group: "Filmes | Ação", Logo: "http://l/3", URL: "http://files/movie/3.mp4"},
		{Kind: "series", Key: "13", Name: "Dark S01E03", Group: "Series | Netflix", URL: "http://files/series/13.mp4", Series: "Dark", Season: 1, Episode: 3},
		{Kind: "series", Key: "20", Name: "Lost S01E01", Group: "Series | ABC", URL: "http://files/series/20.mp4", Series: "Lost", Season: 1, Episode: 1},
	}
	again := []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Terra Revolta", Group: "Filmes | Drama", Logo: "http://l/1", URL: "http://files/movie/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Duna", Group: "Filmes | Ação", Logo: "http://l/2", URL: "http://files/movie/2.mp4"},
		{Kind: "series", Key: "10", Name: "Dark S01E01", Group: "Series | Netflix", URL: "http://files/series/10.mp4", Series: "Dark", Season: 1, Episode: 1},
		{Kind: "series", Key: "11", Name: "Dark S01E02 O Fim", Group: "Series | Netflix", URL: "http://files/series/11.mp4", Series: "Dark", Season: 1, Episode: 2, Title: "O Fim"},
		{Kind: "series", Key: "12", Name: "Dark S00E01", Group: "Series | Netflix", URL: "http://files/series/12.mp4", Series: "Dark", Season: 0, Episode: 1},
	}
	if err := e.s.UpsertVOD(src.ID, append(again, extra...)); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, c := range mustList(t, e.s) {
		ids[c.Key] = c.ID
	}
	e.s.SetChannelsHidden([]int64{ids["hidden"]}, true)
	sala := e.pairTVAs("ana@example.com", "Sala")
	e.s.SetTVBlocks(tvID(t, e, "Sala"), store.Blocks{Channels: map[int64]bool{ids["blocked"]: true}})

	var movies catalogJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/catalog?kind=movie", nil), &movies)
	var nova int64
	for _, m := range movies.Titles {
		if m.Name == "Nova" {
			nova = m.ID
		}
	}
	e.tvPost(sala, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(nova)+`,"position":600,"duration":6000}`)

	var got newsJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/news", nil), &got)
	if got.Days != 14 {
		t.Errorf("days = %d, want the default 14", got.Days)
	}
	if len(got.Channels) != 1 || got.Channels[0] != ids["d"] {
		t.Errorf("channels = %v, want only the new visible one (%d)", got.Channels, ids["d"])
	}
	if len(got.ChannelAdded) != 1 || got.ChannelAdded[ids["d"]] != now.Add(-fresh).Unix() {
		t.Errorf("channelAdded = %v, want {%d: %d} (each listed channel's date, for the timeline)", got.ChannelAdded, ids["d"], now.Add(-fresh).Unix())
	}
	if len(got.Movies) != 1 || got.Movies[0].Name != "Nova" || got.Movies[0].Logo != "http://l/3" ||
		got.Movies[0].Progress != 0.1 || got.Movies[0].Added != now.Add(-fresh).Unix() {
		t.Errorf("movies = %+v", got.Movies)
	}
	series := map[string]string{}
	for _, s := range got.Series {
		b, _ := json.Marshal(s)
		series[s.Name] = string(b)
	}
	if len(got.Series) != 2 || !strings.Contains(series["Lost"], `"NewEpisodes":0`) ||
		!strings.Contains(series["Dark"], `"NewEpisodes":1,"Latest":{"Season":1,"Episode":3}`) {
		t.Errorf("series = %v", series)
	}
	if rec := e.do(http.MethodGet, "/api/tv/news", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestSourcesFormSavesTheNewsWindow(t *testing.T) {
	e := newEnv(t)
	save := func(days string) {
		v := url.Values{"epg_url": {""}, "epg_refresh_hours": {"12"}, "news_days": {days}}
		if rec := e.form("/sources/save", v); rec.Code != http.StatusSeeOther {
			t.Fatalf("save = %d %s", rec.Code, rec.Body)
		}
	}
	save("7")
	if got := e.s.NewsDays(); got != 7 {
		t.Errorf("news days = %d, want 7", got)
	}
	for _, bad := range []string{"0", "500", "abc", ""} {
		save(bad)
		if got := e.s.NewsDays(); got != 7 {
			t.Errorf("after %q news days = %d, want it unchanged (7)", bad, got)
		}
	}
	page := e.do(http.MethodGet, "/sources", "", map[string]string{"X-Forwarded-User": "admin@example.com"})
	if !strings.Contains(page.Body.String(), `name="news_days" value="7"`) {
		t.Errorf("the sources page does not show the window")
	}
}
