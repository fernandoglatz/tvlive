package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// fakeApp is a TV app folder for /watch: its page, a script, the icon, and a file
// that must never be served.
func fakeApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	files := map[string]string{
		// The installed app's page is a loader; the interface is app.html.
		"index.html": "<!DOCTYPE html>\n<html>\n<head>\n<script src=\"src/config.js\"></script><script src=\"src/loader.js\"></script>\n</head>\n<body></body>\n</html>\n",
		"app.html": "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<link rel=\"stylesheet\" href=\"src/ui.css\">\n" +
			"<script src=\"$WEBAPIS/webapis/webapis.js\"></script>\n</head>\n<body>\n<div id=\"list\"></div>\n<div id=\"title\"></div>\n\n" +
			"<script src=\"src/config.js\"></script>\n<script src=\"src/i18n.js\"></script>\n<script src=\"src/app.js\"></script>\n</body>\n</html>\n",
		"src/app.js":    "var app = 1;\n",
		"src/i18n.js":   "var i18n = 1;\n",
		"src/ui.css":    "body { color: #fff; }\n",
		"src/config.js": "var config = {server: ''};\n",
		"icon.png":      "\x89PNG",
		"config.xml":    "<?xml version=\"1.0\"?>\n<widget xmlns=\"http://www.w3.org/ns/widgets\" id=\"x\" version=\"0.38.0\" viewmodes=\"fullscreen\"/>",
		"secret.json":   "{}",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func watchEnv(t *testing.T) *env {
	e := newEnv(t)
	e.srv.Cfg.WatchDir = fakeApp(t)
	return e
}

func TestWatchServesTheAppPage(t *testing.T) {
	e := watchEnv(t)
	rec := e.do(http.MethodGet, "/watch/", "", nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("page = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(body, "webapis.js") {
		t.Error("the Tizen script is left in")
	}
	for _, want := range []string{
		`<meta name="viewport" content="width=device-width, initial-scale=1, minimum-scale=1, maximum-scale=1, viewport-fit=cover">`,
		`window.TvLiveWatch={version:"`,
		`<script src="src/app.js">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s:\n%s", want, body)
		}
	}
	if strings.Index(body, "TvLiveWatch") > strings.Index(body, "src/app.js") {
		t.Error("the flag must come before the app's scripts")
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestWatchRedirectsToTheSlash(t *testing.T) {
	e := watchEnv(t)
	rec := e.do(http.MethodGet, "/watch", "", nil)
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/watch/" {
		t.Errorf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestWatchServesOnlyTheApp(t *testing.T) {
	e := watchEnv(t)
	rec := e.do(http.MethodGet, "/watch/src/app.js", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") || rec.Body.String() != "var app = 1;\n" {
		t.Errorf("script = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if rec := e.do(http.MethodGet, "/watch/icon.png", "", nil); rec.Code != http.StatusOK {
		t.Errorf("icon = %d", rec.Code)
	}
	for _, p := range []string{"/watch/config.xml", "/watch/secret.json", "/watch/src/../config.xml", "/watch/src/..%2fconfig.xml",
		"/watch/src/", "/watch/src/missing.js", "/watch/src/../../../../etc/passwd"} {
		if rec := e.do(http.MethodGet, p, "", nil); rec.Code == http.StatusOK {
			t.Errorf("%s = %d %q", p, rec.Code, rec.Body)
		}
	}
}

func TestWatchNeedsSignIn(t *testing.T) {
	e := watchEnv(t)
	for _, p := range []string{"/watch/", "/watch/src/app.js"} {
		// Another proxy user header name: not signed in.
		rec := e.do(http.MethodGet, p, "", map[string]string{"X-Forwarded-User": ""})
		if rec.Code == http.StatusOK {
			t.Errorf("%s without sign-in = %d", p, rec.Code)
		}
	}
}

func TestWatchWithoutTheAppSaysSo(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodGet, "/watch/", "", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "TVLIVE_WATCH_DIR") {
		t.Errorf("no app = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/watch/src/app.js", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no app script = %d", rec.Code)
	}
}

// link links a browser like the web player does and returns its token.
func link(t *testing.T, e *env, label string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"label": label})
	rec := e.do(http.MethodPost, "/watch/link", string(body), map[string]string{"Content-Type": "application/json"})
	var got struct{ Token string }
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.Token == "" {
		t.Fatalf("link = %d %s", rec.Code, rec.Body)
	}
	return got.Token
}

func TestWatchLinkCreatesABrowserTVOfTheAccount(t *testing.T) {
	e := watchEnv(t)
	token := link(t, e, "Firefox · Linux")
	tvs, _ := e.s.ListTVs()
	if len(tvs) != 1 || tvs[0].Name != "Firefox · Linux" || tvs[0].Kind != store.KindBrowser || tvs[0].Owner != defaultUser {
		t.Fatalf("tvs = %+v", tvs)
	}
	if rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token}); rec.Code != http.StatusOK {
		t.Errorf("channels with the browser's token = %d", rec.Code)
	}
}

func TestWatchLinkRefusesCrossSiteAndBadBodies(t *testing.T) {
	e := watchEnv(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if rec := e.do(http.MethodPost, "/watch/link", `{"label":"x"}`, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/watch/link", `nope`, hdr); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/watch/link", `{"label":"x"}`, map[string]string{"Content-Type": "application/json", "X-Forwarded-User": ""}); rec.Code == http.StatusOK {
		t.Errorf("not signed in = %d", rec.Code)
	}
	link(t, e, strings.Repeat("é", 100))
	link(t, e, "   ")
	tvs, _ := e.s.ListTVs()
	if len(tvs) != 2 || len([]rune(tvs[0].Name)) != maxTVName || tvs[1].Name != "Browser" {
		t.Errorf("names = %q, %q", tvs[0].Name, tvs[1].Name)
	}
}

func TestBrowserStreamsUseTheAddressItUsed(t *testing.T) {
	e := watchEnv(t)
	e.srv.Cfg.LanBaseURL = "http://192.168.1.5:8095"
	e.addCameras()
	browser := link(t, e, "Chrome · Android")
	tv := e.pairTV()
	cameraURL := func(token string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/tv/channels", nil)
		req.Host = "tv.example.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		var list []struct{ Kind, URL string }
		json.Unmarshal(rec.Body.Bytes(), &list)
		for _, ch := range list {
			if ch.Kind == "camera" {
				return ch.URL
			}
		}
		t.Fatalf("no camera in %s", rec.Body)
		return ""
	}
	if got := cameraURL(browser); !strings.HasPrefix(got, "wss://tv.example.com/api/ws?") {
		t.Errorf("browser camera = %s", got)
	}
	if got := cameraURL(tv); !strings.HasPrefix(got, "ws://192.168.1.5:8095/api/ws?") {
		t.Errorf("TV camera = %s", got)
	}
}

func TestTVsPageMarksBrowsersAndLinksTheWebPlayer(t *testing.T) {
	e := watchEnv(t)
	link(t, e, "Safari · iOS")
	e.pairTV()
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if strings.Count(page, `<span class="icon">computer</span>Safari · iOS`) != 1 || strings.Count(page, `<span class="icon">tv</span>Office`) != 1 {
		t.Errorf("icons wrong:\n%s", page)
	}
	if !strings.Contains(page, `href="/watch/"`) {
		t.Error("no link to the web player")
	}
}

func TestWatchPageNamesTheSignedInAccount(t *testing.T) {
	e := watchEnv(t)
	page := func(user string) string {
		return e.do(http.MethodGet, "/watch/", "", map[string]string{"X-Forwarded-User": user}).Body.String()
	}
	ana, bia := page("ana@example.com"), page("bia@example.com")
	accountOf := func(p string) string {
		i := strings.Index(p, `account:"`)
		if i < 0 {
			t.Fatalf("no account in the page:\n%s", p)
		}
		rest := p[i+len(`account:"`):]
		return rest[:strings.Index(rest, `"`)]
	}
	if a, b := accountOf(ana), accountOf(bia); a == "" || a == b || strings.Contains(ana, "ana@example.com") {
		t.Errorf("accounts %q and %q (the e-mail itself must not be in the page)", a, b)
	}
	if accountOf(page("ana@example.com")) != accountOf(ana) {
		t.Error("the same account must give the same value")
	}
}

func TestWatchPageLinksTheManifestForFullScreen(t *testing.T) {
	e := watchEnv(t)
	body := e.do(http.MethodGet, "/watch/", "", nil).Body.String()
	for _, want := range []string{
		`<link rel="manifest" href="/watch/manifest.webmanifest" crossorigin="use-credentials">`, // the proxy's sign-in needs the cookie
		`<meta name="theme-color" content="#000000">`,
		`<meta name="apple-mobile-web-app-capable" content="yes">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

func TestWatchManifestOpensFullScreenWithoutSigningIn(t *testing.T) {
	e := watchEnv(t)
	// Browsers fetch the manifest without the session's cookie: no account needed.
	req := httptest.NewRequest(http.MethodGet, "/watch/manifest.webmanifest", nil)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/manifest+json") {
		t.Fatalf("manifest = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var m struct {
		Name        string `json:"name"`
		StartURL    string `json:"start_url"`
		Scope       string `json:"scope"`
		Display     string `json:"display"`
		Orientation string `json:"orientation"`
		Icons       []struct {
			Src string `json:"src"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not JSON: %v\n%s", err, rec.Body.String())
	}
	if m.Name != "tvlive" || m.StartURL != "/watch/" || m.Scope != "/watch/" || m.Display != "fullscreen" || m.Orientation != "any" {
		t.Errorf("manifest = %+v", m)
	}
	if len(m.Icons) == 0 {
		t.Fatal("no icons")
	}
	for _, icon := range m.Icons {
		r := httptest.NewRecorder()
		e.h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, icon.Src, nil))
		if r.Code != http.StatusOK {
			t.Errorf("icon %s = %d without signing in", icon.Src, r.Code)
		}
	}
}
