package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// blockedEnv: channels in two groups and a camera; Sala may not see "Adultos" nor the
// camera, Quarto sees everything.
func blockedEnv(t *testing.T) (e *env, sala, quarto string, ids map[string]int64) {
	t.Helper()
	e = newEnv(t)
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "g", Name: "Globo", Group: "Abertos", Kind: "stream", StreamRef: "http://iptv/g"},
		{Key: "x", Name: "Canal X", Group: "Adultos", Kind: "stream", StreamRef: "http://iptv/x"},
		{Key: "s", Name: "SBT", Group: "Abertos", Kind: "stream", StreamRef: "http://iptv/s"},
	})
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{{Key: "c", Name: "Jardim", Kind: "camera", StreamRef: "cam01"}})
	ids = map[string]int64{}
	var all []int64
	for _, c := range mustList(t, e.s) {
		ids[c.Name] = c.ID
		all = append(all, c.ID)
	}
	e.s.SetChannelsHidden(all, false)
	sala, quarto = e.pairTVAs("ana@example.com", "Sala"), e.pairTVAs("ana@example.com", "Quarto")
	e.s.SetTVBlocks(tvID(t, e, "Sala"), store.Blocks{Groups: map[string]bool{"Adultos": true}, Channels: map[int64]bool{ids["Jardim"]: true}})
	return
}

func TestABlockedChannelIsNotOnThatTV(t *testing.T) {
	e, sala, quarto, ids := blockedEnv(t)
	var list []tvChannel
	decodeJSON(t, e.tvGet(sala, "/api/tv/channels", nil), &list)
	if len(list) != 2 || list[0].Name != "Globo" || list[1].Name != "SBT" || list[1].Number != 2 {
		t.Errorf("sala = %+v (no Adultos, no camera; numbered without them)", list)
	}
	decodeJSON(t, e.tvGet(quarto, "/api/tv/channels", nil), &list)
	if len(list) != 4 {
		t.Errorf("quarto sees everything: %+v", list)
	}
	if code := tune(e, sala, ids["Canal X"], false).Code; code != http.StatusNotFound {
		t.Errorf("tuning a blocked channel = %d", code)
	}
	if code := tune(e, quarto, ids["Canal X"], false).Code; code != http.StatusOK {
		t.Errorf("quarto tunes it = %d", code)
	}
	cam := "/api/ws?src=cam01&token="
	if got := e.srv.Authz.Check(cam + sala); got != http.StatusForbidden {
		t.Errorf("a blocked camera's stream for sala = %d", got)
	}
	if got := e.srv.Authz.Check(cam + quarto); got != http.StatusOK {
		t.Errorf("the camera for quarto = %d", got)
	}
}

func TestABlockedMovieCategoryIsNotOnThatTV(t *testing.T) {
	e, sala, quarto, _ := blockedEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "vod", URL: "http://v"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "Filmes | Drama", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Proibido", Group: "Filmes | Adultos", URL: "http://f/2.mp4"},
		{Kind: "movie", Key: "2", Name: "Proibido", Group: "Filmes | Drama", URL: "http://f/2.mp4"},
	})
	movies, _, _ := e.s.VODCatalog("movie")
	proibido := movies[1].ID
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Movies["Filmes | Adultos"] = true
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)

	var cat catalogJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	if len(cat.Titles) != 1 || len(cat.Categories) != 1 || cat.Categories[0].Name != "Drama" || len(cat.Categories[0].IDs) != 1 {
		t.Errorf("sala's catalog = %+v (the movie is gone from Drama too)", cat)
	}
	var found searchJSON
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/search?q=proibido", nil), &found)
	if len(found.Movies) != 0 {
		t.Errorf("search = %+v", found.Movies)
	}
	for _, path := range []string{"/api/tv/vod/play?kind=movie&id=" + itoa(proibido), "/api/tv/vod/details?kind=movie&id=" + itoa(proibido)} {
		if rec := e.tvGet(sala, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
	if code := e.tvPost(sala, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(proibido)+`}}`).Code; code != http.StatusNotFound {
		t.Errorf("tune = %d", code)
	}
	if code := e.tvPost(sala, "/api/tv/vod/start", `{"kind":"movie","id":`+itoa(proibido)+`,"position":0}`).Code; code != http.StatusNotFound {
		t.Errorf("start = %d", code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/vod/stream/movie/"+itoa(proibido)+"?token="+sala, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("stream = %d", rec.Code)
	}
	decodeJSON(t, e.tvGet(quarto, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	if len(cat.Titles) != 2 {
		t.Errorf("quarto's catalog = %+v", cat)
	}
}

func TestTheTVsRestrictionsPageShowsAndSavesThem(t *testing.T) {
	e, _, _, ids := blockedEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "vod", URL: "http://v"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "Filmes | Drama", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "It", Group: "Filmes | Terror", URL: "http://f/2.mp4"},
		{Kind: "series", Key: "9", Name: "X S01E01", Group: "Series | Adultos", URL: "http://f/9.mp4", Series: "X", Season: 1, Episode: 1},
	})
	sala := tvID(t, e, "Sala")
	page := e.do(http.MethodGet, "/tvs/"+itoa(sala)+"/blocks", "", nil)
	body := page.Body.String()
	if page.Code != http.StatusOK {
		t.Fatalf("page = %d", page.Code)
	}
	if strings.Contains(body, "%!") || strings.Contains(body, "{0}") || !strings.Contains(body, "What Sala may not see") ||
		!strings.Contains(body, "2 channels") {
		t.Error("the page's texts must be filled in (title with the TV's name, channel counts)")
	}
	for _, want := range []string{`value="Abertos"`, `value="Adultos" checked`, `value="` + itoa(ids["Jardim"]) + `" checked`,
		`value="Filmes | Drama"`, `value="Filmes | Terror"`, `value="Series | Adultos"`, "Canal X"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	form := url.Values{"group": {"Abertos"}, "channel": {itoa(ids["Canal X"])}, "movies": {"Filmes | Terror"}, "series": {"Series | Adultos"}}
	rec := e.form("/tvs/"+itoa(sala)+"/blocks", form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/tvs" {
		t.Fatalf("save = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	b, _ := e.s.TVBlocks(sala)
	if !b.Groups["Abertos"] || b.Groups["Adultos"] || !b.Channels[ids["Canal X"]] || b.Channels[ids["Jardim"]] ||
		!b.Movies["Filmes | Terror"] || !b.Series["Series | Adultos"] {
		t.Errorf("saved = %+v (the form replaces what was there)", b)
	}
	if rec := e.do(http.MethodGet, "/tvs/9999/blocks", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown TV = %d", rec.Code)
	}
	if !strings.Contains(e.do(http.MethodGet, "/tvs", "", nil).Body.String(), `href="/tvs/`+itoa(sala)+`/blocks"`) {
		t.Error("the TVs page links each TV's restrictions")
	}
}

func TestTheInfoCountsWhatThisTVHas(t *testing.T) {
	e, sala, quarto, _ := blockedEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "vod", URL: "http://v"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "r", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://r/1"}})
	for _, c := range mustList(t, e.s) {
		if c.Name == "89 FM" {
			e.s.UpdateChannel(c.ID, "", false)
		}
	}
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "Filmes | Drama", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Proibido", Group: "Filmes | Adultos", URL: "http://f/2.mp4"},
		{Kind: "series", Key: "9", Name: "Dark S01E01", Group: "Series | Netflix", URL: "http://f/9.mp4", Series: "Dark", Season: 1, Episode: 1},
		{Kind: "series", Key: "10", Name: "Dark S01E02", Group: "Series | Netflix", URL: "http://f/10.mp4", Series: "Dark", Season: 1, Episode: 2},
		{Kind: "series", Key: "11", Name: "X S01E01", Group: "Series | Adultos", URL: "http://f/11.mp4", Series: "X", Season: 1, Episode: 1},
	})
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Movies["Filmes | Adultos"], b.Series["Series | Adultos"] = true, true
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	type counts struct{ Channels, Radios, Cameras, Movies, Series, Episodes int }
	var got counts
	decodeJSON(t, e.tvGet(sala, "/api/tv/info/counts", nil), &got)
	if got != (counts{Channels: 2, Radios: 1, Cameras: 0, Movies: 1, Series: 1, Episodes: 2}) {
		t.Errorf("sala = %+v (what it may see)", got)
	}
	decodeJSON(t, e.tvGet(quarto, "/api/tv/info/counts", nil), &got)
	if got != (counts{Channels: 3, Radios: 1, Cameras: 1, Movies: 2, Series: 2, Episodes: 3}) {
		t.Errorf("quarto = %+v", got)
	}
	if rec := e.do(http.MethodGet, "/api/tv/info/counts", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}
