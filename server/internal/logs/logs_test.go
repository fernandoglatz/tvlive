package logs

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"
)

func book(max int) (*Book, *bytes.Buffer) {
	var out bytes.Buffer
	at := time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)
	b := New(max, &out)
	b.Now = func() time.Time { at = at.Add(time.Second); return at }
	return b, &out
}

func TestNewestFirstAndOnlyTheLatestAreKept(t *testing.T) {
	b, _ := book(3)
	for i := 1; i <= 5; i++ {
		b.Add(Info, "", fmt.Sprintf("m%d", i))
	}
	got := b.List(Filter{})
	if len(got) != 3 || got[0].Message != "m5" || got[2].Message != "m3" {
		t.Fatalf("entries = %+v", got)
	}
	if got[0].ID <= got[1].ID {
		t.Error("ids grow")
	}
}

func TestAddAlsoPrintsTheLine(t *testing.T) {
	b, out := book(10)
	b.Add(Error, "Sala", "player error on 3 Globo: closed 1006")
	if !strings.Contains(out.String(), "error Sala: player error on 3 Globo: closed 1006") {
		t.Errorf("printed %q", out.String())
	}
}

func TestCaptureReadsTheLevelFromThePrefix(t *testing.T) {
	b, out := book(10)
	l := log.New(b.Capture(), "", log.LstdFlags)
	l.Printf("tvlive listening on :8080")
	l.Printf("warn: no accounts yet")
	l.Printf("error: refresh: source 3: playlist: HTTP 503")
	l.Printf("two\nlines")
	got := b.List(Filter{})
	want := []struct{ level, msg string }{{Info, "lines"}, {Info, "two"}, {Error, "refresh: source 3: playlist: HTTP 503"}, {Warn, "no accounts yet"}, {Info, "tvlive listening on :8080"}}
	if len(got) != len(want) {
		t.Fatalf("entries = %+v", got)
	}
	for i, w := range want {
		if got[i].Level != w.level || got[i].Message != w.msg || got[i].Source != "" {
			t.Errorf("entry %d = %+v, want %s %q", i, got[i], w.level, w.msg)
		}
	}
	if out.Len() != 0 {
		t.Error("captured lines are not printed again (the log package already printed them)")
	}
}

func TestFilters(t *testing.T) {
	b, _ := book(10)
	b.Add(Info, "", "server up")
	b.Add(Warn, "Sala", "fell back to direct playback")
	b.Add(Error, "Cozinha", "player error on 4 SporTV: append failed")
	b.Add(Info, "Cozinha", "app 0.17.0 started")
	msgs := func(f Filter) []string {
		var out []string
		for _, e := range b.List(f) {
			out = append(out, e.Message)
		}
		return out
	}
	if got := msgs(Filter{Level: Warn}); len(got) != 2 {
		t.Errorf("warn and up = %v", got)
	}
	if got := msgs(Filter{Level: Error}); len(got) != 1 || got[0] != "player error on 4 SporTV: append failed" {
		t.Errorf("errors = %v", got)
	}
	if got := msgs(Filter{Source: "Cozinha"}); len(got) != 2 {
		t.Errorf("one TV = %v", got)
	}
	if got := msgs(Filter{Source: ServerSource}); len(got) != 1 || got[0] != "server up" {
		t.Errorf("the server = %v", got)
	}
	if got := msgs(Filter{Query: "SPORTV"}); len(got) != 1 {
		t.Errorf("text, any case = %v", got)
	}
	if got := msgs(Filter{Limit: 1}); len(got) != 1 || got[0] != "app 0.17.0 started" {
		t.Errorf("limit = %v", got)
	}
	if got := b.Sources(); strings.Join(got, ",") != "Cozinha,Sala" {
		t.Errorf("sources = %v", got)
	}
}

func TestLevelOf(t *testing.T) {
	for in, want := range map[string]string{"error": Error, "WARN": Warn, "warning": Warn, "info": Info, "": Info, "debug": Info} {
		if got := LevelOf(in); got != want {
			t.Errorf("LevelOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSecretsInAddressesAreHidden(t *testing.T) {
	b, out := book(10)
	b.Add(Error, "", `refresh: source 1: Get "http://joe:s3cret@iptv.example.com:8080/get.php?username=joe&password=s3cret&type=m3u": EOF`)
	got := b.List(Filter{})[0].Message
	if strings.Contains(got, "s3cret") || strings.Contains(out.String(), "s3cret") {
		t.Fatalf("a password leaked: %q / %q", got, out.String())
	}
	if !strings.Contains(got, "http://…@iptv.example.com:8080/get.php?…") {
		t.Errorf("message = %q", got)
	}
	b.Add(Info, "", "guide from https://epg.example.com/BR1.xml.gz loaded")
	if got := b.List(Filter{})[0].Message; got != "guide from https://epg.example.com/BR1.xml.gz loaded" {
		t.Errorf("a plain address stays: %q", got)
	}
}

func TestTVTokensInStreamAddressesAreHidden(t *testing.T) {
	b, out := book(10)
	b.Add(Error, "Sala", "player error: ws://tvlive.example:8080/api/ws?src=cam01_sd&token=tv-s3cret closed")
	b.Add(Error, "Sala", "player error: wss://tvlive.example/api/ws?src=cam01_sd&token=tv-s3cret closed")
	for _, e := range b.List(Filter{}) {
		if strings.Contains(e.Message, "tv-s3cret") {
			t.Errorf("a TV token leaked: %q", e.Message)
		}
	}
	if strings.Contains(out.String(), "tv-s3cret") {
		t.Errorf("a TV token was printed: %q", out.String())
	}
	if got := b.List(Filter{})[0].Message; got != "player error: wss://tvlive.example/api/ws?… closed" {
		t.Errorf("message = %q", got)
	}
}

func TestLongMessagesAreCut(t *testing.T) {
	b, _ := book(10)
	b.Add(Info, strings.Repeat("s", 200), strings.Repeat("x", 5000))
	e := b.List(Filter{})[0]
	if len(e.Message) > MaxMessage || len(e.Source) > 64 || !strings.HasSuffix(e.Message, "…") {
		t.Errorf("message %d, source %d bytes", len(e.Message), len(e.Source))
	}
}
