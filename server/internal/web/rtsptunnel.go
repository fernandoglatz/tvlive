package web

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/rtsptunnel"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

const (
	// rtspDial: how long go2rtc's RTSP port has to answer.
	rtspDial = 5 * time.Second
	// rtspIdle: either side silent this long ends the tunnel (players send a keep-alive
	// about every 30 s; a stream sends packets all the time).
	rtspIdle = 60 * time.Second
)

// rtspTunnel serves /api/tv/rtsp for the Android app's native player: the TV's token and
// stream (src) are checked like /api/ws, then the WebSocket carries RTSP to go2rtc's RTSP
// port, every request pinned to that stream and limited to playing (rtsptunnel.Rewriter).
// It works wherever /api/tv/ does (at home and through the public host), and go2rtc's port
// stays out of the TVs' reach.
func (s *Server) rtspTunnel(c *gin.Context) {
	if s.Cfg.Go2rtcRTSP == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if status := s.Authz.Check(c.Request.URL.RequestURI()); status != http.StatusOK {
		c.AbortWithStatus(status)
		return
	}
	src := c.Query("src")
	upstream, err := net.DialTimeout("tcp", s.Cfg.Go2rtcRTSP, rtspDial)
	if err != nil {
		c.AbortWithStatus(http.StatusBadGateway)
		return
	}
	defer upstream.Close()
	// The app's page is a local file (no origin to check): the token is the check.
	ws, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tv := &lockedConn{Conn: websocket.NetConn(ctx, ws, websocket.MessageBinary)}
	defer tv.Close()

	// go2rtc → TV, as it comes.
	go func() {
		defer cancel()
		defer tv.Close()
		buf := make([]byte, 64<<10)
		for {
			upstream.SetReadDeadline(time.Now().Add(rtspIdle))
			n, err := upstream.Read(buf)
			if n > 0 {
				if _, werr := tv.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// TV → go2rtc, one request or frame at a time.
	rw := &rtsptunnel.Rewriter{Target: "rtsp://" + s.Cfg.Go2rtcRTSP + "/" + src, User: s.Cfg.Go2rtcRTSPUser, Pass: s.Cfg.Go2rtcRTSPPass}
	in := bufio.NewReader(deadlineReader{tv, rtspIdle})
	for ctx.Err() == nil {
		out, deny, err := rw.Next(in)
		if err != nil {
			if err != io.EOF && ctx.Err() == nil {
				s.Logs.Add(logs.Warn, "", "rtsp tunnel "+src+": "+err.Error())
			}
			return
		}
		if deny != nil {
			if _, err := tv.Write(deny); err != nil {
				return
			}
			continue
		}
		upstream.SetWriteDeadline(time.Now().Add(rtspIdle))
		if _, err := upstream.Write(out); err != nil {
			return
		}
	}
}

// lockedConn serializes writes to the TV (the go2rtc copy and refusals both write).
type lockedConn struct {
	net.Conn
	mu sync.Mutex
}

func (l *lockedConn) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Conn.Write(b)
}

// deadlineReader sets a fresh read deadline before every read.
type deadlineReader struct {
	c    net.Conn
	idle time.Duration
}

func (d deadlineReader) Read(b []byte) (int, error) {
	d.c.SetReadDeadline(time.Now().Add(d.idle))
	return d.c.Read(b)
}
