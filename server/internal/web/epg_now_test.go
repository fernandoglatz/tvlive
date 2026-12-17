package web

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

const guideNowXML = `<tv>
  <channel id="globo"><display-name>São Paulo/SP  Globo HD</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="globo"><title>Mais Você</title><desc>Culinária</desc></programme>
  <programme start="20261126110000 +0000" stop="20261126120000 +0000" channel="globo"><title>Encontro</title></programme>
  <programme start="20261126120000 +0000" stop="20261126130000 +0000" channel="globo"><title>Jornal Hoje</title></programme>
  <programme start="20261126130000 +0000" stop="20261126140000 +0000" channel="globo"><title>Sessão da Tarde</title></programme>
</tv>`

type epgNowJSON map[string]struct {
	Now *struct {
		Title, Desc string
		Start, Stop int64
	}
	Next []struct {
		Title       string
		Start, Stop int64
	}
}

func epgNowEnv(t *testing.T) (*env, []store.Channel, string) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(guideNowXML, at)
	e.s.SetSetting("epg_url", srv.URL)
	if err := e.srv.EPG.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "x1", Name: "GLOBO SP FHD", Group: "Abertos", Kind: "stream", StreamRef: "http://s/1"},
		{Key: "x2", Name: "Record", Group: "Abertos", Kind: "stream", StreamRef: "http://s/2"},
	})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID, chs[1].ID}, false)
	return e, chs, e.pairTV()
}

func TestEPGNowGivesWhatIsOnAndTheNextTwo(t *testing.T) {
	e, chs, token := epgNowEnv(t)
	var got epgNowJSON
	decodeJSON(t, e.tvGet(token, "/api/tv/epg/now", nil), &got)
	g, ok := got[itoa(chs[0].ID)]
	// No descriptions: ~8,700 channels' worth would be megabytes for an old TV (the card
	// shown asks /epg?id= for its own).
	if !ok || g.Now == nil || g.Now.Title != "Mais Você" || g.Now.Desc != "" ||
		g.Now.Start != time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("globo = %+v", g)
	}
	if len(g.Next) != 2 || g.Next[0].Title != "Encontro" || g.Next[1].Title != "Jornal Hoje" {
		t.Errorf("next = %+v", g.Next)
	}
	if _, ok := got[itoa(chs[1].ID)]; ok {
		t.Errorf("Record has no guide: left out; got %v", got)
	}
}

func TestEPGNowLeavesOutBlockedChannels(t *testing.T) {
	e, chs, token := epgNowEnv(t)
	b, _ := e.s.TVBlocks(tvID(t, e, "Office"))
	b.Groups["Abertos"] = true
	e.s.SetTVBlocks(tvID(t, e, "Office"), b)
	var got epgNowJSON
	decodeJSON(t, e.tvGet(token, "/api/tv/epg/now", nil), &got)
	if _, ok := got[itoa(chs[0].ID)]; ok {
		t.Errorf("a blocked channel's guide: %v", got)
	}
}

func TestEPGNowNeedsTheTVToken(t *testing.T) {
	e, _, _ := epgNowEnv(t)
	if rec := e.do(http.MethodGet, "/api/tv/epg/now", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

var _ = json.Marshal
