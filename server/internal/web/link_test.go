package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// cnnLinked stores CNN Brasil in two groups (4K and FHD, not copies of each other),
// CNN Brasil Money and another channel, all visible; returns them by key.
func (e *env) cnnLinked() map[string]store.Channel {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x", MaxStreams: 1})
	es := []store.ChannelEntry{
		{Key: "cnn4k", Name: "CNN Brasil [4K]", Group: "Canais | 4K", Kind: "stream", StreamRef: "http://iptv/cnn4k"},
		{Key: "cnnfhd", Name: "CNN BRASIL [FHD]", Group: "Canais | Notícias", Kind: "stream", StreamRef: "http://iptv/cnnfhd"},
		{Key: "money", Name: "CNN Brasil Money [FHD]", Group: "Canais | Notícias", Kind: "stream", StreamRef: "http://iptv/money"},
	}
	if err := e.s.UpsertChannels(src.ID, es); err != nil {
		e.t.Fatal(err)
	}
	byKey := map[string]store.Channel{}
	var ids []int64
	for _, ch := range mustList(e.t, e.s) {
		byKey[ch.Key] = ch
		ids = append(ids, ch.ID)
	}
	e.s.SetChannelsHidden(ids, false)
	return byKey
}

type linkedEntry struct {
	ID      int64
	Quality string
	Copy    int64
	Copies  []struct {
		ID       int64
		Label    string
		URL, MSE string
	}
}

func (e *env) linkedList(token string) map[int64]linkedEntry {
	e.t.Helper()
	var list []linkedEntry
	rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token})
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		e.t.Fatalf("list: %v %s", err, rec.Body)
	}
	out := map[int64]linkedEntry{}
	for _, l := range list {
		out[l.ID] = l
	}
	return out
}

func TestTVListOffersLinkedQualitiesWithTheirStreams(t *testing.T) {
	e := newEnv(t)
	e.srv.Authz.Channels = okRegistrar{}
	ch := e.cnnLinked()
	ana := e.pairTVAs("ana@example.com", "Sala")
	list := e.linkedList(ana)
	for _, row := range []int64{ch["cnn4k"].ID, ch["cnnfhd"].ID} {
		got := list[row]
		if len(got.Copies) != 2 || got.Copies[0].ID != ch["cnn4k"].ID || got.Copies[1].ID != ch["cnnfhd"].ID {
			t.Fatalf("row %d qualities = %+v, want 4K then FHD", row, got.Copies)
		}
		if got.Copies[0].Label != "4K" || got.Copies[1].Label != "FHD" {
			t.Errorf("labels = %q %q", got.Copies[0].Label, got.Copies[1].Label)
		}
		if got.Copies[1].URL != "http://iptv/cnnfhd" || !strings.Contains(got.Copies[1].MSE, "src=tvlive_ch_"+itoa(ch["cnnfhd"].ID)) {
			t.Errorf("the FHD quality's streams = %q %q", got.Copies[1].URL, got.Copies[1].MSE)
		}
	}
	if fhd := list[ch["cnnfhd"].ID]; fhd.Copy != ch["cnnfhd"].ID || fhd.Quality != "FHD" {
		t.Errorf("the FHD row plays itself by default: copy %d quality %q", fhd.Copy, fhd.Quality)
	}
	if money := list[ch["money"].ID]; len(money.Copies) != 0 {
		t.Errorf("CNN Brasil Money = %+v, want no qualities", money.Copies)
	}
}

func TestAccountPicksALinkedChannelAsQuality(t *testing.T) {
	e := newEnv(t)
	ch := e.cnnLinked()
	ana := e.pairTVAs("ana@example.com", "Sala")
	if code := e.pickCopy(ana, ch["cnn4k"].ID, ch["cnnfhd"].ID); code != http.StatusNoContent {
		t.Fatalf("pick = %d", code)
	}
	if got := e.linkedList(ana)[ch["cnn4k"].ID]; got.Copy != ch["cnnfhd"].ID || got.Quality != "FHD" {
		t.Errorf("4K row after the pick = copy %d quality %q", got.Copy, got.Quality)
	}
	if code := e.pickCopy(ana, ch["cnn4k"].ID, ch["money"].ID); code != http.StatusNotFound {
		t.Errorf("another channel as quality = %d, want 404", code)
	}
}

func (e *env) tuneCopy(token string, channelID, copyID int64) int {
	body := `{"channelId":` + itoa(channelID) + `,"copyId":` + itoa(copyID) + `}`
	return e.tvPost(token, "/api/tv/tune", body).Code
}

func TestTuneWithALinkedQualityCountsThatStream(t *testing.T) {
	e := newEnv(t)
	ch := e.cnnLinked()
	ana := e.pairTVAs("ana@example.com", "Sala")
	tv := e.tvByName("Sala")
	if code := e.tuneCopy(ana, ch["cnn4k"].ID, ch["cnnfhd"].ID); code != http.StatusOK {
		t.Fatalf("tune = %d", code)
	}
	if p := e.srv.Presence.NowPlaying(tv.ID); p.ChannelID != ch["cnn4k"].ID || p.StreamID != ch["cnnfhd"].ID {
		t.Errorf("presence = channel %d stream %d, want the 4K row playing the FHD stream", p.ChannelID, p.StreamID)
	}
}

func TestTuneWithAForeignQualityIsRefused(t *testing.T) {
	e := newEnv(t)
	ch := e.cnnLinked()
	ana := e.pairTVAs("ana@example.com", "Sala")
	tv := e.tvByName("Sala")
	if code := e.tuneCopy(ana, ch["cnn4k"].ID, ch["money"].ID); code != http.StatusNotFound {
		t.Errorf("tune with another channel as quality = %d, want 404", code)
	}
	if p := e.srv.Presence.NowPlaying(tv.ID); p.ChannelID != 0 {
		t.Errorf("presence changed: %+v", p)
	}
}

// tvByName is the paired TV called name.
func (e *env) tvByName(name string) store.TV {
	e.t.Helper()
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == name {
			return tv
		}
	}
	e.t.Fatalf("no TV %q", name)
	return store.TV{}
}

func TestAdminUnlinksAChannelFromSameNamedOnesAndLinksItAgain(t *testing.T) {
	e := newEnv(t)
	ch := e.cnnLinked()
	ana := e.pairTVAs("ana@example.com", "Sala")
	sel := func(action string) {
		t.Helper()
		v := url.Values{"action": {action}, "return": {"/"}, "id": {itoa(ch["cnnfhd"].ID)}}
		if rec := e.form("/channels/selected", v); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d %s", action, rec.Code, rec.Body)
		}
	}
	sel("unlink")
	if got := e.linkedList(ana)[ch["cnn4k"].ID]; len(got.Copies) != 0 {
		t.Errorf("after unlink the 4K row still offers %+v", got.Copies)
	}
	sel("relink")
	if got := e.linkedList(ana)[ch["cnn4k"].ID]; len(got.Copies) != 2 {
		t.Errorf("after relink the 4K row offers %+v, want 2", got.Copies)
	}
	page := e.do(http.MethodGet, "/", "", nil).Body.String()
	if !strings.Contains(page, `value="unlink"`) || !strings.Contains(page, `value="relink"`) {
		t.Error("the selection bar has no unlink / relink buttons")
	}
}
