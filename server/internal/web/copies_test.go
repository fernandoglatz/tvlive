package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// newsCopies stores an m3u source with News in three qualities (FHD visible, HD and SD
// hidden copies) and a channel without copies; returns them by key.
func (e *env) newsCopies() (store.Source, map[string]store.Channel) {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x", Dedupe: true})
	es := []store.ChannelEntry{
		{Key: "fhd", Name: "News FHD", Group: "Live", Kind: "stream", StreamRef: "http://iptv/fhd"},
		{Key: "hd", Name: "News HD", Group: "Live", Kind: "stream", StreamRef: "http://iptv/hd", Duplicate: true, CopyOf: "fhd"},
		{Key: "sd", Name: "News SD", Group: "Live", Kind: "stream", StreamRef: "http://iptv/sd", Duplicate: true, CopyOf: "fhd"},
		{Key: "movies", Name: "Variety", Group: "Live", Kind: "stream", StreamRef: "http://iptv/movies"},
	}
	if err := e.s.UpsertChannels(src.ID, es); err != nil {
		e.t.Fatal(err)
	}
	byKey := map[string]store.Channel{}
	for _, ch := range mustList(e.t, e.s) {
		byKey[ch.Key] = ch
	}
	e.s.UpdateChannel(byKey["fhd"].ID, "", false)
	e.s.UpdateChannel(byKey["movies"].ID, "", false)
	return src, byKey
}

type copyEntry struct {
	ID      int64
	Name    string
	Quality string
	URL     string
	MSE     string
	Copy    int64
	Copies  []struct {
		ID    int64
		Label string
	}
}

func (e *env) copyList(token string) []copyEntry {
	e.t.Helper()
	var list []copyEntry
	rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token})
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		e.t.Fatalf("list: %v %s", err, rec.Body)
	}
	return list
}

func (e *env) pickCopy(token string, channelID, copyID int64) int {
	body := `{"channelId":` + itoa(channelID) + `,"copyId":` + itoa(copyID) + `}`
	return e.do(http.MethodPost, "/api/tv/copy", body,
		map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"}).Code
}

func TestAccountPicksACopyOfAChannel(t *testing.T) {
	e := newEnv(t)
	src, ch := e.newsCopies()
	ana1 := e.pairTVAs("ana@example.com", "Sala")
	ana2 := e.pairTVAs("ana@example.com", "Quarto")
	bob := e.pairTVAs("bob@example.com", "Bob")

	list := e.copyList(ana1)
	if len(list) != 2 {
		t.Fatalf("list = %+v", list)
	}
	news, movies := list[0], list[1]
	if news.ID != ch["fhd"].ID || news.URL != "http://iptv/fhd" || news.Copy != ch["fhd"].ID || len(news.Copies) != 3 ||
		news.Copies[0].Label != "FHD" || news.Copies[1].Label != "HD" || news.Copies[2].Label != "SD" ||
		news.Copies[1].ID != ch["hd"].ID {
		t.Fatalf("news = %+v", news)
	}
	if movies.Copies != nil || movies.Copy != 0 || movies.Quality != "" {
		t.Errorf("a channel without copies or a quality tag lists none: %+v", movies)
	}
	if news.Name != "News" || news.Quality != "FHD" {
		t.Errorf("the name drops its quality, which comes apart: %q %q", news.Name, news.Quality)
	}

	if code := e.pickCopy(ana1, ch["fhd"].ID, ch["hd"].ID); code != http.StatusNoContent {
		t.Fatalf("pick = %d", code)
	}
	if got := e.copyList(ana2)[0]; got.ID != ch["fhd"].ID || got.URL != "http://iptv/hd" || got.Copy != ch["hd"].ID || got.Quality != "HD" {
		t.Errorf("the account's other TV plays HD: %+v", got)
	}
	if got := e.copyList(bob)[0]; got.URL != "http://iptv/fhd" || got.Copy != ch["fhd"].ID {
		t.Errorf("another account keeps the best copy: %+v", got)
	}

	// The picked copy leaves the playlist: the best copy plays; it comes back when it does.
	full := []store.ChannelEntry{
		{Key: "fhd", Name: "News FHD", Group: "Live", Kind: "stream", StreamRef: "http://iptv/fhd"},
		{Key: "hd", Name: "News HD", Group: "Live", Kind: "stream", StreamRef: "http://iptv/hd", Duplicate: true, CopyOf: "fhd"},
		{Key: "movies", Name: "Variety", Group: "Live", Kind: "stream", StreamRef: "http://iptv/movies"},
	}
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{full[0], full[2]})
	if got := e.copyList(ana1)[0]; got.URL != "http://iptv/fhd" || got.Copies != nil {
		t.Errorf("missing copy: %+v", got)
	}
	e.s.UpsertChannels(src.ID, full)
	if got := e.copyList(ana1)[0]; got.URL != "http://iptv/hd" || len(got.Copies) != 2 {
		t.Errorf("copy back: %+v", got)
	}

	if code := e.pickCopy(ana1, ch["fhd"].ID, ch["fhd"].ID); code != http.StatusNoContent {
		t.Fatalf("back to the best = %d", code)
	}
	if got := e.copyList(ana2)[0]; got.URL != "http://iptv/fhd" {
		t.Errorf("cleared: %+v", got)
	}
}

func TestPickCopyRejectsWhatIsNotACopy(t *testing.T) {
	e := newEnv(t)
	_, ch := e.newsCopies()
	ana := e.pairTVAs("ana@example.com", "Sala")
	cases := map[string]struct {
		channel, copy int64
	}{
		"another channel as the copy": {ch["fhd"].ID, ch["movies"].ID},
		"unknown copy":                {ch["fhd"].ID, 9999},
		"unknown channel":             {9999, ch["hd"].ID},
		"a hidden copy as channel":    {ch["hd"].ID, ch["sd"].ID},
	}
	for name, c := range cases {
		if code := e.pickCopy(ana, c.channel, c.copy); code != http.StatusNotFound {
			t.Errorf("%s = %d", name, code)
		}
	}
	if code := e.pickCopy("nope", ch["fhd"].ID, ch["hd"].ID); code != http.StatusUnauthorized {
		t.Errorf("no TV = %d", code)
	}
	bad := e.do(http.MethodPost, "/api/tv/copy", `{"channelId":"x"}`, map[string]string{"Authorization": "Bearer " + ana, "Content-Type": "application/json"})
	if bad.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", bad.Code)
	}
	if got, _ := e.s.Copies("ana@example.com"); len(got) != 0 {
		t.Errorf("nothing saved: %v", got)
	}
}

func TestPickedCopyPlaysThroughItsOwnGo2rtcStream(t *testing.T) {
	e := newEnv(t)
	_, ch := e.newsCopies()
	e.srv.Authz.Channels = okRegistrar{}
	ana := e.pairTVAs("ana@example.com", "Sala")
	e.pickCopy(ana, ch["fhd"].ID, ch["sd"].ID)
	got := e.copyList(ana)[0]
	want := "wss://tvlive-lan.example:8443/api/ws?src=tvlive_ch_" + itoa(ch["sd"].ID) + "&token="
	if len(got.MSE) < len(want) || got.MSE[:len(want)] != want {
		t.Errorf("mse = %q, want prefix %q", got.MSE, want)
	}
}

func TestTwoAccountsOnDifferentCopiesNeedTwoPlaylistPlaces(t *testing.T) {
	e := newEnv(t)
	src, ch := e.newsCopies()
	src.MaxStreams = 1
	if err := e.s.UpdateSource(src); err != nil {
		t.Fatal(err)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	bob := e.pairTVAs("bob@example.com", "Bob")
	e.pickCopy(ana, ch["fhd"].ID, ch["hd"].ID)
	tune := func(token string) int {
		return e.do(http.MethodPost, "/api/tv/tune", `{"channelId":`+itoa(ch["fhd"].ID)+`}`,
			map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"}).Code
	}
	if code := tune(ana); code != http.StatusOK {
		t.Fatalf("ana = %d", code)
	}
	if code := tune(bob); code != http.StatusConflict {
		t.Errorf("bob on the best copy while ana plays HD = %d, want 409 (two provider connections)", code)
	}
	// The admin changing Bob's TV to News asks first too: his account plays the best copy.
	bobTV := tvID(t, e, "Bob")
	e.do(http.MethodPost, "/api/tv/tune", `{"channelId":0}`, // on, playing nothing
		map[string]string{"Authorization": "Bearer " + bob, "Content-Type": "application/json"})
	if rec := remote(e, bobTV, ch["fhd"].ID, false); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"conflict"`) {
		t.Errorf("admin change to another copy = %d %s, want a 409 conflict", rec.Code, rec.Body)
	}
	e.pickCopy(bob, ch["fhd"].ID, ch["hd"].ID)
	if rec := remote(e, bobTV, ch["fhd"].ID, false); rec.Code != http.StatusAccepted {
		t.Errorf("admin change to the same copy = %d", rec.Code)
	}
	if code := tune(bob); code != http.StatusOK {
		t.Errorf("bob on the same copy shares it = %d", code)
	}
}

func TestAChannelWithoutCopiesStillShowsItsQuality(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "cnn", Name: "CNN Brasil [4K]", Kind: "stream", StreamRef: "http://iptv/cnn"}})
	for _, ch := range mustList(t, e.s) {
		e.s.UpdateChannel(ch.ID, "", false)
	}
	got := e.copyList(e.pairTVAs("ana@example.com", "Sala"))
	if len(got) != 1 || got[0].Name != "CNN Brasil" || got[0].Quality != "4K" || got[0].Copies != nil {
		t.Errorf("list = %+v", got)
	}
}

func TestTheTVListIsSortedByNameOnlyWhenTheSettingIsOn(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "s", Name: "SBT", Group: "Abertos", Kind: "stream", StreamRef: "http://iptv/s"},
		{Key: "b", Name: "Band", Group: "Abertos", Kind: "stream", StreamRef: "http://iptv/b"},
	})
	for _, ch := range mustList(t, e.s) {
		e.s.UpdateChannel(ch.ID, "", false)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	if l := e.copyList(ana); len(l) != 2 || l[0].URL != "http://iptv/s" {
		t.Errorf("off: the admin's order, got %+v", l)
	}
	e.srv.Cfg.SortByName = true
	if l := e.copyList(ana); len(l) != 2 || l[0].URL != "http://iptv/b" {
		t.Errorf("on: by name, got %+v", l)
	}
}
