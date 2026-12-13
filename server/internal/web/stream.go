package web

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// cameraStream serves /api/ws for TVs: it checks the TV token and the camera like the
// forwardAuth endpoint, then passes the WebSocket through to go2rtc (GO2RTC_URL), so
// no proxy is needed in front. Without GO2RTC_URL there are no cameras to serve.
func (s *Server) cameraStream(c *gin.Context) {
	if s.Cfg.Go2rtcURL == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if status := s.Authz.Check(c.Request.URL.RequestURI()); status != http.StatusOK {
		c.AbortWithStatus(status)
		return
	}
	target, err := url.Parse(strings.TrimRight(s.Cfg.Go2rtcURL, "/"))
	if err != nil {
		c.AbortWithStatus(http.StatusBadGateway)
		return
	}
	src := c.Query("src")
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.URL.Path = strings.TrimRight(target.Path, "/") + "/api/ws"
			r.Out.URL.RawQuery = url.Values{"src": {src}}.Encode() // the TV token stays here
			r.Out.Host = target.Host
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Authorization")
			if s.Cfg.Go2rtcUser != "" {
				r.Out.SetBasicAuth(s.Cfg.Go2rtcUser, s.Cfg.Go2rtcPass)
			}
		},
	}
	proxy.ServeHTTP(streamWriter{c.Writer}, c.Request)
}

// streamWriter gives the proxy what a WebSocket pass-through needs (writing, flushing,
// taking over the connection) without gin's CloseNotify, which panics when the
// underlying writer lacks it.
type streamWriter struct{ w gin.ResponseWriter }

func (s streamWriter) Header() http.Header         { return s.w.Header() }
func (s streamWriter) Write(b []byte) (int, error) { return s.w.Write(b) }
func (s streamWriter) WriteHeader(code int)        { s.w.WriteHeader(code) }
func (s streamWriter) Flush()                      { s.w.Flush() }
func (s streamWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return s.w.Hijack()
}

// requestBase is the address a request reached this server on ("http://192.168.1.5:8080").
func requestBase(r *http.Request) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// lanBase is where TVs open camera streams: TVLIVE_LAN_BASE_URL, else the address the
// TV used. With a trusted proxy configured, a TV that talks to tvlive straight (not
// through the proxy, e.g. an older LG that cannot use the proxy's certificate and is
// pointed at a plain-HTTP LAN port) also gets the address it used.
func (s *Server) lanBase(r *http.Request) string {
	if s.Cfg.LanBaseURL == "" {
		return requestBase(r)
	}
	if len(s.Cfg.TrustedProxies) > 0 && !s.Cfg.Trusted(remoteAddr(r)) {
		return requestBase(r)
	}
	// On the public (admin) host: a TV away from home. The LAN address is out of its
	// reach; the public host it used is not.
	if s.Cfg.AdminURL != "" {
		if u, err := url.Parse(s.Cfg.AdminURL); err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host) {
			return requestBase(r)
		}
	}
	return s.Cfg.LanBaseURL
}

// adminBase is where the admin pages are: TVLIVE_ADMIN_URL, else the address the TV
// used (fine for a phone on the same network).
func (s *Server) adminBase(r *http.Request) string {
	if s.Cfg.AdminURL != "" {
		return strings.TrimRight(s.Cfg.AdminURL, "/") + "/"
	}
	return requestBase(r) + "/"
}
