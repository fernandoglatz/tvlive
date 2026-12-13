package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/i18n"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/version"
)

// The web player: the TV app (Cfg.WatchDir) served at /watch/ to signed-in accounts,
// where it runs as the "browser" platform.

// watchMissing answers when there is no TV app to serve.
func (s *Server) watchMissing(c *gin.Context) bool {
	if s.Cfg.WatchDir != "" {
		return false
	}
	c.String(http.StatusNotFound, i18n.T(i18n.FromRequest(c.Request), "watch.missing"))
	return true
}

// watchPage serves the app's interface page (app.html) for browsers: without Samsung's webapis script,
// with a viewport for phones, the web app manifest (added to the home screen it opens
// without the browser's bars) and window.TvLiveWatch (which picks the browser platform)
// before the app's scripts.
func (s *Server) watchPage(c *gin.Context) {
	if s.watchMissing(c) {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.Cfg.WatchDir, "app.html")) // the interface (index.html: the TVs' loader)
	if err != nil {
		c.String(http.StatusNotFound, i18n.T(i18n.FromRequest(c.Request), "watch.missing"))
		return
	}
	v, _ := json.Marshal(version.Version) // escapes <, > and & too
	a, _ := json.Marshal(accountTag(userOf(c)))
	head := "<head>\n" +
		`<meta name="viewport" content="width=device-width, initial-scale=1, minimum-scale=1, maximum-scale=1, viewport-fit=cover">` + "\n" +
		// With the session's cookie: a sign-in proxy in front (oauth) guards every path.
		`<link rel="manifest" href="/watch/manifest.webmanifest" crossorigin="use-credentials">` + "\n" +
		`<meta name="theme-color" content="#000000">` + "\n" +
		`<meta name="apple-mobile-web-app-capable" content="yes">` + "\n" +
		"<script>window.TvLiveWatch={version:" + string(v) + ",account:" + string(a) + "};</script>"
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(line, "$WEBAPIS/webapis/webapis.js") {
			continue
		}
		if strings.TrimSpace(line) == "<head>" {
			line = head
		}
		out = append(out, line)
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(strings.Join(out, "\n")))
}

// watchManifest is the web player's web app manifest: added to a phone's home screen it
// opens full screen, in either orientation. Public here and the same for everyone (the
// page links it with the cookie too, for a sign-in proxy in front); its icons are the
// public favicons.
var watchManifest = []byte(`{
  "name": "tvlive",
  "short_name": "tvlive",
  "start_url": "/watch/",
  "scope": "/watch/",
  "display": "fullscreen",
  "orientation": "any",
  "background_color": "#000000",
  "theme_color": "#000000",
  "icons": [
    {"src": "/favicon.svg", "sizes": "any", "type": "image/svg+xml"},
    {"src": "/favicon.png", "sizes": "117x117", "type": "image/png"}
  ]
}
`)

func serveWatchManifest(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "application/manifest+json", watchManifest)
}

// accountTag names the signed-in account in the page without its e-mail: the browser
// keeps its token per account, so another account signing in on it links again rather
// than playing as the first one's TV.
func accountTag(user string) string {
	if user == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.ToLower(user)))
	return hex.EncodeToString(sum[:8])
}

// watchIcon serves the app's icon.
func (s *Server) watchIcon(c *gin.Context) {
	if s.watchMissing(c) {
		return
	}
	s.watchServe(c, "icon.png")
}

// watchFile serves a file of the app's src/ folder, and nothing outside it.
func (s *Server) watchFile(c *gin.Context) {
	if s.watchMissing(c) {
		return
	}
	p := c.Param("path")
	if strings.Contains(p, "..") || strings.Contains(p, "\\") {
		c.Status(http.StatusNotFound)
		return
	}
	rel := strings.TrimPrefix(path.Clean("/"+p), "/")
	if rel == "" {
		c.Status(http.StatusNotFound)
		return
	}
	s.watchServe(c, "src/"+rel)
}

func (s *Server) watchServe(c *gin.Context, rel string) {
	full := filepath.Join(s.Cfg.WatchDir, filepath.FromSlash(rel))
	if st, err := os.Stat(full); err != nil || !st.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.File(full)
}

// watchLink links the browser the web player runs in as a TV of the signed-in account,
// with no pairing code: {"label"} (its name, e.g. "Firefox · Linux") → {"token"}.
func (s *Server) watchLink(c *gin.Context) {
	var body struct {
		Label string `json:"label"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON {label}"})
		return
	}
	name := strings.TrimSpace(body.Label)
	if r := []rune(name); len(r) > maxTVName {
		name = strings.TrimSpace(string(r[:maxTVName]))
	}
	if name == "" {
		name = "Browser"
	}
	plain, hash := auth.NewToken()
	tv, err := s.Store.CreateTV(name, hash)
	if err == nil {
		err = s.Store.SetTVKind(tv.ID, store.KindBrowser)
	}
	user := userOf(c)
	if err == nil && user != "" {
		err = s.Store.SetTVOwner(tv.ID, user)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("browser %q linked to %s", name, user))
	c.JSON(http.StatusOK, gin.H{"token": plain})
}

// streamBase is where a TV opens camera and channel streams: a browser on the address
// it reached this server on (the page's own, so never a LAN address it may not reach or
// a plain-HTTP one an HTTPS page may not open), a TV on lanBase.
func (s *Server) streamBase(r *http.Request, tv store.TV) string {
	if tv.Kind == store.KindBrowser {
		return requestBase(r)
	}
	return s.lanBase(r)
}
