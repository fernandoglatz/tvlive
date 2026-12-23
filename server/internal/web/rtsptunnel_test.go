package web

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"

	"github.com/coder/websocket"
)

// fakeRTSP is a go2rtc RTSP stand-in: it answers each request with its CSeq and the URL it
// was asked for (in a header), and sends what it gets on reqs.
func fakeRTSP(t *testing.T) (addr string, reqs chan string, conns chan net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	reqs, conns = make(chan string, 10), make(chan net.Conn, 2)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
			go func(c net.Conn) {
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cseq := ""
					for {
						h, _ := r.ReadString('\n')
						if strings.HasPrefix(h, "CSeq:") {
							cseq = strings.TrimSpace(h[5:])
						}
						if h == "\r\n" || h == "" {
							break
						}
					}
					reqs <- strings.TrimSpace(line)
					c.Write([]byte("RTSP/1.0 200 OK\r\nCSeq: " + cseq + "\r\nX-Asked: " + strings.Fields(line)[1] + "\r\n\r\n"))
				}
			}(c)
		}
	}()
	return ln.Addr().String(), reqs, conns
}

func tunnelEnv(t *testing.T) (*env, string, chan string, chan net.Conn, string) {
	e := newEnv(t)
	addr, reqs, conns := fakeRTSP(t)
	e.srv.Cfg.Go2rtcURL = "http://go2rtc:1984"
	e.srv.Cfg.Go2rtcRTSP = addr
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{{Key: "cam01", Name: "Jardim", Kind: "camera", StreamRef: "cam01"}})
	front := httptest.NewServer(e.h)
	t.Cleanup(front.Close)
	return e, "ws" + strings.TrimPrefix(front.URL, "http"), reqs, conns, e.pairTV()
}

func TestRTSPTunnelRefusesUnpairedAndForbiddenStreams(t *testing.T) {
	_, base, _, _, token := tunnelEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range []struct {
		q    string
		want int
	}{{"src=cam01&token=nope", http.StatusUnauthorized}, {"src=cam99&token=" + token, http.StatusForbidden}} {
		_, resp, err := websocket.Dial(ctx, base+"/api/tv/rtsp?"+c.q, nil)
		if err == nil || resp == nil || resp.StatusCode != c.want {
			t.Errorf("%s: err=%v resp=%v, want %d", c.q, err, resp, c.want)
		}
	}
}

func TestRTSPTunnelPinsRequestsToTheAuthorizedStream(t *testing.T) {
	e, base, reqs, conns, token := tunnelEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, base+"/api/tv/rtsp?src=cam01&token="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	r := bufio.NewReader(conn)
	conn.Write([]byte("DESCRIBE rtsp://127.0.0.1:5000/live RTSP/1.0\r\nCSeq: 2\r\n\r\n"))
	if got := <-reqs; got != "DESCRIBE rtsp://"+e.srv.Cfg.Go2rtcRTSP+"/cam01 RTSP/1.0" {
		t.Fatalf("go2rtc got %q", got)
	}
	status, _ := r.ReadString('\n')
	if !strings.HasPrefix(status, "RTSP/1.0 200") {
		t.Fatalf("answer %q", status)
	}
	for h, _ := r.ReadString('\n'); h != "\r\n"; h, _ = r.ReadString('\n') {
	}
	// Publishing is refused by tvlive itself, never forwarded.
	conn.Write([]byte("ANNOUNCE rtsp://127.0.0.1:5000/live RTSP/1.0\r\nCSeq: 3\r\n\r\n"))
	status, _ = r.ReadString('\n')
	if !strings.HasPrefix(status, "RTSP/1.0 405") {
		t.Fatalf("ANNOUNCE answered %q", status)
	}
	select {
	case got := <-reqs:
		t.Fatalf("ANNOUNCE reached go2rtc: %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	// go2rtc going away closes the TV's side.
	(<-conns).Close()
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		if _, err := r.ReadString('\n'); err != nil {
			break
		}
	}
}

func TestRTSPTunnelWithoutGo2rtcIsNotFound(t *testing.T) {
	e := newEnv(t)
	if w := e.do("GET", "/api/tv/rtsp?src=cam01&token=x", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("code = %d", w.Code)
	}
}
