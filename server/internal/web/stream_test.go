package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

func TestCameraStreamChecksTheTokenAndPassesThroughToGo2rtc(t *testing.T) {
	e := newEnv(t)
	var got *http.Request
	go2rtc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Write([]byte("stream"))
	}))
	defer go2rtc.Close()

	if rec := e.do(http.MethodGet, "/api/ws?src=cam01&token=x", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("without GO2RTC_URL = %d", rec.Code)
	}
	e.srv.Cfg.Go2rtcURL = go2rtc.URL + "/"
	e.srv.Cfg.Go2rtcUser, e.srv.Cfg.Go2rtcPass = "u", "p"

	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{{Key: "cam01", Name: "Jardim", Kind: "camera", StreamRef: "cam01"}})
	token := e.pairTV()

	if rec := e.do(http.MethodGet, "/api/ws?src=cam01&token=wrong", "", nil); rec.Code != http.StatusUnauthorized || got != nil {
		t.Errorf("bad token = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/ws?src=cam99&token="+token, "", nil); rec.Code != http.StatusForbidden || got != nil {
		t.Errorf("not a channel = %d", rec.Code)
	}
	rec := e.do(http.MethodGet, "/api/ws?src=cam01&token="+token, "", map[string]string{"Cookie": "tvlive_session=secret"})
	if rec.Code != http.StatusOK || rec.Body.String() != "stream" || got == nil {
		t.Fatalf("pass-through = %d %s", rec.Code, rec.Body)
	}
	user, pass, _ := got.BasicAuth()
	if got.URL.Path != "/api/ws" || got.URL.RawQuery != "src=cam01" || user != "u" || pass != "p" || got.Header.Get("Cookie") != "" {
		t.Errorf("go2rtc got %s ?%s auth %s:%s cookie %q", got.URL.Path, got.URL.RawQuery, user, pass, got.Header.Get("Cookie"))
	}
}

func TestCameraStreamUpgradesToAWebSocket(t *testing.T) {
	e := newEnv(t)
	// A go2rtc stand-in: answers the upgrade and echoes one line back.
	go2rtc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" {
			http.Error(w, "want an upgrade", http.StatusBadRequest)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		rw.Flush()
		line, _ := rw.ReadString('\n')
		rw.WriteString("echo " + line)
		rw.Flush()
	}))
	defer go2rtc.Close()
	e.srv.Cfg.Go2rtcURL = go2rtc.URL
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{{Key: "cam01", Name: "Jardim", Kind: "camera", StreamRef: "cam01"}})
	token := e.pairTV()

	front := httptest.NewServer(e.h)
	defer front.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(conn, "GET /api/ws?src=cam01&token=%s HTTP/1.1\r\nHost: tv\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", token)
	r := bufio.NewReader(conn)
	status, _ := r.ReadString('\n')
	if !strings.Contains(status, "101") {
		t.Fatalf("status = %q", status)
	}
	for {
		h, _ := r.ReadString('\n')
		if h == "\r\n" || h == "" {
			break
		}
	}
	fmt.Fprint(conn, "hello\n")
	if got, _ := r.ReadString('\n'); got != "echo hello\n" {
		t.Errorf("tunnel = %q", got)
	}
}

type okRegistrar struct{}

func (okRegistrar) Register(context.Context, string, string) error { return nil }

func TestTVListOffersChannelsThroughGo2rtcWhenConfigured(t *testing.T) {
	e := newEnv(t)
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "a", Name: "News", Kind: "stream", StreamRef: "http://iptv/u/p/1"},
		{Key: "b", Name: "Odd", Kind: "stream", StreamRef: "rtmp://iptv/2"},
	})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID, chs[1].ID}, false)
	token := e.pairTV()
	list := func() []map[string]any {
		var out []map[string]any
		rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token})
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if got := list(); got[0]["mse"] != nil {
		t.Errorf("without go2rtc = %v", got[0]["mse"])
	}
	e.srv.Authz.Channels = okRegistrar{}
	got := list()
	want := "wss://tvlive-lan.example:8443/api/ws?src=tvlive_ch_" + itoa(chs[0].ID) + "&token=" + url.QueryEscape(token)
	if got[0]["mse"] != want || got[0]["url"] != "http://iptv/u/p/1" {
		t.Errorf("channel = %v", got[0])
	}
	if got[1]["mse"] != nil {
		t.Errorf("a URL go2rtc cannot take plays directly: %v", got[1]["mse"])
	}
}

// A TV that talks to tvlive straight (not through the trusted proxy, e.g. an old LG on a
// plain-HTTP LAN port) gets its streams from the address it used; TVs through the proxy
// keep the configured LAN address.
func TestStreamsComeFromTheAddressATVUsedWhenItBypassesTheProxy(t *testing.T) {
	e := newEnv(t)
	e.addCameras()
	token := e.pairTV()
	list := func(remote, host string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/tv/channels", nil)
		req.RemoteAddr = remote
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		var out []map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out) != 1 {
			t.Fatalf("channels = %d %s", rec.Code, rec.Body)
		}
		return out[0]["url"].(string)
	}
	q := "/api/ws?src=cam01_sd&token=" + url.QueryEscape(token)
	if got := list("192.0.2.1:5000", "tvlive-lan.example:8443"); got != "wss://tvlive-lan.example:8443"+q {
		t.Errorf("through the proxy = %s", got)
	}
	if got := list("192.168.1.22:41000", "192.168.1.10:8095"); got != "ws://192.168.1.10:8095"+q {
		t.Errorf("straight to tvlive = %s", got)
	}

	// Without a trusted proxy (built-in accounts), the configured address always wins.
	e.srv.Cfg.TrustedProxies = nil
	if got := list("192.168.1.22:41000", "192.168.1.10:8095"); got != "wss://tvlive-lan.example:8443"+q {
		t.Errorf("no proxy configured = %s", got)
	}
}

// A TV away from home reaches tvlive on the public address (TVLIVE_ADMIN_URL's host,
// through the proxy): its streams come from that public host, since the LAN address is
// out of its reach. TVs on any other host keep the LAN address.
func TestStreamsOfATVOnThePublicHostComeFromThePublicHost(t *testing.T) {
	e := newEnv(t)
	e.addCameras()
	e.srv.Cfg.AdminURL = "https://tvlive.example/"
	token := e.pairTV()
	list := func(host string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/tv/channels", nil)
		req.RemoteAddr = "192.0.2.1:5000" // the trusted proxy
		req.Host = host
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		var out []map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out) != 1 {
			t.Fatalf("channels = %d %s", rec.Code, rec.Body)
		}
		return out[0]["url"].(string)
	}
	q := "/api/ws?src=cam01_sd&token=" + url.QueryEscape(token)
	if got := list("tvlive.example"); got != "wss://tvlive.example"+q {
		t.Errorf("on the public host = %s", got)
	}
	if got := list("TVLIVE.example"); got != "wss://TVLIVE.example"+q {
		t.Errorf("on the public host, other case = %s", got)
	}
	for _, host := range []string{"tvlive-lan.example:8443", "tv.example.com"} {
		if got := list(host); got != "wss://tvlive-lan.example:8443"+q {
			t.Errorf("on %s = %s, want the LAN address", host, got)
		}
	}
}
