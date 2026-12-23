package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/alert"
	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/trailers"
)

func TestResetPasswordCommand(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &auth.Accounts{Store: st, Now: time.Now}
	a.Setup("ana@example.com", "password123")
	if code := command(a, []string{"reset-password", "ana@example.com"}); code != 0 {
		t.Errorf("reset = %d", code)
	}
	if u, _ := st.GetUser("ana@example.com"); !u.MustChange {
		t.Error("the temporary password must be changed")
	}
	if code := command(a, []string{"reset-password", "nobody@example.com"}); code != 1 {
		t.Errorf("unknown account = %d", code)
	}
	if code := command(a, []string{"bogus"}); code != 2 {
		t.Errorf("usage = %d", code)
	}
}

func TestAlertsGoToTheLogAndTheWebhook(t *testing.T) {
	got := make(chan string, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- r.Header.Get(alert.TokenHeader) + " " + string(body)
	}))
	defer hook.Close()
	book := logs.New(100, io.Discard)
	m := newAlerts(config.Config{AlertURL: hook.URL, AlertToken: "s3cret"}, book)
	m.Playlist("Minha lista", "connection refused")
	select {
	case b := <-got:
		if !strings.HasPrefix(b, "s3cret ") || !strings.Contains(b, `"event":"down"`) {
			t.Errorf("webhook got %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the webhook was not called")
	}
	lines := book.List(logs.Filter{})
	if len(lines) == 0 || lines[0].Level != logs.Warn || !strings.Contains(lines[0].Message, "IPTV down") || !strings.Contains(lines[0].Message, "connection refused") {
		t.Errorf("log = %+v", lines)
	}
	m.Playlist("Minha lista", "")
	<-got
	if lines := book.List(logs.Filter{}); !strings.Contains(lines[0].Message+lines[len(lines)-1].Message, "IPTV back up") {
		t.Errorf("log = %+v", lines)
	}
}

func TestAlertsWithoutAWebhookOnlyLog(t *testing.T) {
	book := logs.New(100, io.Discard)
	m := newAlerts(config.Config{}, book)
	m.Playlist("Minha lista", "connection refused")
	if lines := book.List(logs.Filter{}); len(lines) != 1 || !strings.Contains(lines[0].Message, "IPTV down") {
		t.Errorf("log = %+v", lines)
	}
}

func TestAlertsReachTheWebhookInOrderEvenWhileItFails(t *testing.T) {
	var mu sync.Mutex
	var order []string
	calls := 0
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		down := strings.Contains(string(body), `"event":"down"`)
		if down {
			calls++
			if calls == 1 { // the down event's first try fails: it is retried
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		if down {
			order = append(order, "down")
		} else {
			order = append(order, "up")
		}
	}))
	defer hook.Close()
	m := newAlertsWith(config.Config{AlertURL: hook.URL}, logs.New(100, io.Discard), 100*time.Millisecond)
	m.Playlist("Minha lista", "connection refused")
	m.Playlist("Minha lista", "") // up, right away, while down is still being retried
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(order)
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || order[0] != "down" || order[1] != "up" {
		t.Fatalf("order = %v", order)
	}
}

func TestChannelTrailersFollowTheSettings(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Config{YTDLP: "yt-dlp", YTDLPProxy: "socks5h://warp:1080", TrailerChannel: "@ingresso-com"}
	f, ok := channelTrailers(cfg, st, nil).(*trailers.Channel)
	if !ok || f.Handle != "@ingresso-com" || f.Search != (trailers.YTDLP{Path: "yt-dlp", Proxy: "socks5h://warp:1080"}) {
		t.Errorf("finder = %+v", f)
	}
	if c := trailerCache(cfg); c == nil || c.Fetcher != (trailers.YTDLP{Path: "yt-dlp", Proxy: "socks5h://warp:1080"}) {
		t.Errorf("the trailer fetches go through the proxy too: %+v", c)
	}
	for _, off := range []config.Config{{YTDLP: "", TrailerChannel: "@ingresso-com"}, {YTDLP: "yt-dlp", TrailerChannel: ""}} {
		if f := channelTrailers(off, st, nil); f != nil {
			t.Errorf("%+v: finder %v, want none", off, f)
		}
	}
}
