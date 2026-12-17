package epg

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sample = `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="Globo.SP.br"><display-name lang="pt">São Paulo/SP  Globo HD ³</display-name></channel>
  <channel id="SporTV.br"><display-name>São Paulo/SP  SporTV HD ³</display-name><display-name>SporTV</display-name></channel>
  <channel id="CNN.br"><display-name>CNN Brasil HD</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="Globo.SP.br"><title lang="pt">Mais Você</title><desc>Culinária.</desc></programme>
  <programme start="20261126110000 +0000" stop="20261126120000 +0000" channel="Globo.SP.br"><title>Encontro</title></programme>
  <programme start="20261126080000 +0000" stop="20261126100000 +0000" channel="Globo.SP.br"><title>Bom Dia</title></programme>
  <programme start="20261126120000 +0000" stop="20261126130000 +0000" channel="Globo.SP.br"><title>SP1</title></programme>
  <programme start="20261126100000 -0300" stop="20261126120000 -0300" channel="CNN.br"><title>CNN Arena</title></programme>
  <programme start="bad" stop="20261126120000 +0000" channel="CNN.br"><title>Broken</title></programme>
</tv>`

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"São Paulo/SP  Globo HD ³": "globo",
		"GLOBO SP FHD":             "globo sp",
		"Globo (H265)":             "globo",
		"SporTV 2 [4K]":            "sportv 2",
		"Discovery Turbo HD":       "discovery turbo",
		"CNN Brasil":               "cnn brasil",
		"HBO Família":              "hbo familia",
		"":                         "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseKeepsChannelsAndSortedProgrammes(t *testing.T) {
	g, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if g.Channels() != 3 {
		t.Errorf("channels = %d", g.Channels())
	}
	p := g.byChannel["Globo.SP.br"]
	if len(p) != 4 || p[0].Title != "Bom Dia" || p[1].Title != "Mais Você" || p[1].Desc != "Culinária." {
		t.Errorf("programmes = %+v", p)
	}
	if len(g.byChannel["CNN.br"]) != 1 {
		t.Errorf("a programme with a bad time is skipped: %+v", g.byChannel["CNN.br"])
	}
	if c := g.byChannel["CNN.br"][0]; !c.Start.Equal(time.Date(2026, 11, 26, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("offset not applied: %v", c.Start)
	}
}

func TestParseRejectsNonXMLTV(t *testing.T) {
	if _, err := Parse(strings.NewReader("#EXTM3U\n")); err == nil {
		t.Error("want an error for a non-XMLTV body")
	}
}

func TestMatchByIDThenByNameWithCityAliases(t *testing.T) {
	g, _ := Parse(strings.NewReader(sample))
	cases := []struct{ key, name, want string }{
		{"CNN.br", "Whatever", "CNN.br"},       // tvg-id wins
		{"", "Globo HD", "Globo.SP.br"},        // name
		{"", "GLOBO SP FHD", "Globo.SP.br"},    // name + state from the guide's "City/UF" prefix
		{"", "Globo São Paulo", "Globo.SP.br"}, // name + city
		{"x", "SporTV", "SporTV.br"},           // a second display-name
		{"", "Record", ""},                     // no guide
	}
	for _, c := range cases {
		if got := g.Match(c.key, c.name); got != c.want {
			t.Errorf("Match(%q, %q) = %q, want %q", c.key, c.name, got, c.want)
		}
	}
}

func TestUpcomingStartsWithWhatIsOnNow(t *testing.T) {
	g, _ := Parse(strings.NewReader(sample))
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	got := g.Upcoming("Globo.SP.br", at, 2)
	if len(got) != 2 || got[0].Title != "Mais Você" || got[1].Title != "Encontro" {
		t.Errorf("upcoming = %+v", got)
	}
	if got := g.Upcoming("nope", at, 5); len(got) != 0 {
		t.Errorf("unknown channel = %+v", got)
	}
	var empty *Guide
	if got := empty.Upcoming("Globo.SP.br", at, 5); got != nil {
		t.Errorf("no guide yet = %+v", got)
	}
	if got := empty.Match("a", "b"); got != "" {
		t.Errorf("no guide match = %q", got)
	}
}

func TestFetchHandlesGzipAndErrors(t *testing.T) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte(sample))
	w.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/guide.xml.gz":
			rw.Write(gz.Bytes())
		case "/guide.xml":
			rw.Write([]byte(sample))
		default:
			http.NotFound(rw, r)
		}
	}))
	defer srv.Close()
	for _, path := range []string{"/guide.xml.gz", "/guide.xml"} {
		g, err := Fetch(context.Background(), srv.Client(), srv.URL+path)
		if err != nil || g.Channels() != 3 {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/missing"); err == nil {
		t.Error("404 should fail")
	}
}

func TestNormalizeSpellings(t *testing.T) {
	for in, want := range map[string]string{
		"Music Box Brazil":             "music box brasil",
		"HBO+":                         "hbo plus",
		"HBO PLUS [FHD]":               "hbo plus",
		"The History Channel":          "history",
		"HISTORY CHANNEL [FHD]":        "history",
		"Discovery Home and Health":    "discovery home health",
		"DISCOVERY HOME & HEALTH":      "discovery home health",
		"Sabor &amp; Arte":             "sabor arte",
		"TNT [FHD] LEG":                "tnt",
		"MEGAPIX [FHD] [LEGENDADO]":    "megapix",
		"São Paulo/SP  Telecine Fun ³": "telecine fun",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// Two guides as the free Brazilian ones are: the first lists channels it has no
// programmes for, the second has them under plainer names.
const listed = `<tv>
  <channel id="SP.Globo"><display-name>São Paulo/SP  Globo</display-name></channel>
  <channel id="SP.RecordNews.empty"><display-name>São Paulo/SP  Record News</display-name></channel>
  <channel id="SP.RecordNews"><display-name>São Paulo/SP Record News</display-name></channel>
  <channel id="ESPN"><display-name>ESPN</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="SP.RecordNews"><title>Jornal</title></programme>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="ESPN"><title>SportsCenter</title></programme>
</tv>`

const aired = `<tv>
  <channel id="Globo"><display-name>Globo</display-name></channel>
  <channel id="RecordTV"><display-name>Record TV</display-name></channel>
  <channel id="ESPN"><display-name>ESPN (second guide)</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="Globo"><title>Mais Você</title></programme>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="RecordTV"><title>Hoje em Dia</title></programme>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="ESPN"><title>Other</title></programme>
</tv>`

func mustParse(t *testing.T, doc string) *Guide {
	t.Helper()
	g, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestMatchPrefersAChannelWithProgrammes(t *testing.T) {
	g := Merge(mustParse(t, listed), mustParse(t, aired))
	cases := []struct{ key, name, want string }{
		{"", "RECORD NEWS [FHD]", "SP.RecordNews"}, // same name twice: the one with programmes
		{"", "GLOBO SP [FHD]", "Globo"},            // "Globo SP" is empty: the state falls back to the network
		{"", "GLOBO RJ", "Globo"},                  // a state the guide has no alias for
		{"", "RECORDTV SP [FHD]", "RecordTV"},      // "RecordTV" = "Record TV"
		{"", "ESPN 1 [FHD]", "ESPN"},               // "ESPN 1" = "ESPN"
		{"SP.Globo", "Globo SP", "Globo"},          // an empty tvg-id loses to a name with programmes
		{"", "SBT SP", ""},                         // not in any guide
	}
	for _, c := range cases {
		if got := g.Match(c.key, c.name); got != c.want {
			t.Errorf("Match(%q, %q) = %q, want %q", c.key, c.name, got, c.want)
		}
	}
	if got := g.Match("", "GLOBO SP [FHD]"); got != "Globo" {
		t.Errorf("a remembered answer stays the same: %q", got)
	}
	if got := mustParse(t, listed).Match("", "Globo SP"); got != "SP.Globo" {
		t.Errorf("with nothing better an empty channel still matches: %q", got)
	}
}

func TestMergeKeepsTheFirstGuidesProgrammesForASharedID(t *testing.T) {
	g := Merge(nil, mustParse(t, listed), mustParse(t, aired))
	if g.Channels() != 6 {
		t.Errorf("channels = %d", g.Channels())
	}
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	if p := g.Upcoming("ESPN", at, 1); len(p) != 1 || p[0].Title != "SportsCenter" {
		t.Errorf("ESPN = %+v", p)
	}
	if Merge() != nil || Merge(nil) != nil {
		t.Error("no guides merge into no guide")
	}
}

func TestCoversNeedsSomethingOnOrComingUp(t *testing.T) {
	g := Merge(mustParse(t, listed), mustParse(t, aired))
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	if !g.Covers("", "Globo SP", at) {
		t.Error("Globo is on now")
	}
	if g.Covers("", "Globo SP", at.Add(2*time.Hour)) {
		t.Error("the guide has nothing after 11:00")
	}
	if g.Covers("", "SBT", at) {
		t.Error("SBT is not in the guides")
	}
	if mustParse(t, listed).Covers("", "Globo SP", at) {
		t.Error("a channel without programmes is not covered")
	}
	var none *Guide
	if none.Covers("", "Globo", at) {
		t.Error("no guide covers nothing")
	}
}

// A guide channel's programme categories (XMLTV <category>, the first of each programme),
// counted, for the playlists that group their channels by what they are.
func TestGuideCategoriesOfAChannel(t *testing.T) {
	g, err := Parse(strings.NewReader(`<tv>
  <channel id="Cartoon.br"><display-name>Cartoon Network</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="Cartoon.br"><title>A</title><category lang="pt">Desenho</category><category lang="en">Kids</category></programme>
  <programme start="20261126110000 +0000" stop="20261126120000 +0000" channel="Cartoon.br"><title>B</title><category lang="pt">Desenho</category></programme>
  <programme start="20261126120000 +0000" stop="20261126130000 +0000" channel="Cartoon.br"><title>C</title><category>Diversos</category></programme>
  <programme start="20261126130000 +0000" stop="20261126140000 +0000" channel="Cartoon.br"><title>D</title></programme>
</tv>`))
	if err != nil {
		t.Fatal(err)
	}
	got := g.Categories("", "Cartoon Network HD")
	if len(got) != 2 || got["Desenho"] != 2 || got["Diversos"] != 1 {
		t.Errorf("categories = %v", got)
	}
	if got := g.Categories("", "Canal Desconhecido"); len(got) != 0 {
		t.Errorf("a channel the guide lacks = %v", got)
	}
	var none *Guide
	if got := none.Categories("", "Cartoon Network"); len(got) != 0 {
		t.Errorf("no guide = %v", got)
	}
}

// Knows: the guide has programmes for the channel (by its key or name), at any time.
func TestGuideKnowsAChannel(t *testing.T) {
	g, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if !g.Knows("", "GLOBO SP FHD") || !g.Knows("", "CNN Brasil") {
		t.Error("channels with programmes are known")
	}
	if g.Knows("", "SporTV") {
		t.Error("a guide channel without programmes is not")
	}
	if g.Knows("", "Canal Desconhecido") {
		t.Error("a channel the guide lacks is not")
	}
	var none *Guide
	if none.Knows("", "Globo") {
		t.Error("no guide knows nothing")
	}
}

// 2026-12-17: the provider's "BAND NEWS [FHD]" carries tvg-id record.news.br, and the
// TVs showed Record News' guide on it. A tvg-id whose guide names share no distinctive
// word with the channel's name gives way to a guide channel of that very name.
func TestMatchDistrustsATvgIDOfAnotherChannel(t *testing.T) {
	g, err := Parse(strings.NewReader(`<tv>
<channel id="record.news.br"><display-name>Record News</display-name></channel>
<channel id="band.news.br"><display-name>Band News</display-name></channel>
<channel id="globo.sp.br"><display-name>TV Globo São Paulo</display-name></channel>
<channel id="globo.rj.br"><display-name>Globo</display-name></channel>
<channel id="sportv2.br"><display-name>SporTV2</display-name></channel>
<channel id="empty.br"><display-name>Canal Vazio</display-name></channel>
<channel id="nameless.br"></channel>
<channel id="tvbrasil.br"><display-name>TV Brasil</display-name></channel>
<channel id="redetv.br"><display-name>RedeTV</display-name></channel>
<programme channel="record.news.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>Conexão Record News</title></programme>
<programme channel="band.news.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>Band News Manhã</title></programme>
<programme channel="globo.sp.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>SP1</title></programme>
<programme channel="globo.rj.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>RJ1</title></programme>
<programme channel="sportv2.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>Futebol</title></programme>
<programme channel="nameless.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>X</title></programme>
<programme channel="tvbrasil.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>Repórter Brasil</title></programme>
<programme channel="redetv.br" start="20261217010000 +0000" stop="20261217020000 +0000"><title>Rede TV News</title></programme>
</tv>`))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ key, name, want, why string }{
		{"record.news.br", "BAND NEWS [FHD]", "band.news.br", "another channel's tvg-id: the name wins"},
		{"band.news.br", "BAND NEWS [FHD][H265]", "band.news.br", "its own tvg-id"},
		{"record.news.br", "Record News HD", "record.news.br", "its own tvg-id"},
		{"globo.sp.br", "Globo", "globo.sp.br", "a regional tvg-id sharing the network's name stays"},
		{"sportv2.br", "SPORTV 2", "sportv2.br", "the name spelled apart is still its own"},
		{"record.news.br", "Canal Desconhecido", "record.news.br", "a name the guide does not know: the tvg-id"},
		{"record.news.br", "Canal Vazio", "record.news.br", "a name whose channel has no programmes: the tvg-id"},
		{"nameless.br", "Band News", "nameless.br", "a guide channel without names: nothing to compare, the tvg-id"},
		{"redetv.br", "TV Brasil", "redetv.br", "a name of generic words only: nothing to compare, the tvg-id"},
	}
	for _, c := range cases {
		if got := g.Match(c.key, c.name); got != c.want {
			t.Errorf("Match(%q, %q) = %q, want %q (%s)", c.key, c.name, got, c.want, c.why)
		}
	}
}
