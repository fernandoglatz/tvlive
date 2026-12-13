package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTVAppManifestListsTheInterfaceFiles(t *testing.T) {
	e := watchEnv(t)
	tok := e.pairTVAs("ana@example.com", "Sala")
	rec := e.tvGet(tok, "/api/tv/app/manifest", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest = %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var m struct {
		Version string
		Shell   int
		Files   struct{ CSS, JS []string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.38.0" || m.Shell != 1 || strings.Join(m.Files.CSS, ",") != "src/ui.css" ||
		strings.Join(m.Files.JS, ",") != "src/i18n.js,src/app.js" {
		t.Errorf("manifest = %+v (no platform script, no config.js: the loader's stays)", m)
	}
	if rec := e.do(http.MethodGet, "/api/tv/app/manifest", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestTVAppServesTheMarkupAndFilesOfTheCurrentVersion(t *testing.T) {
	e := watchEnv(t)
	tok := e.pairTVAs("ana@example.com", "Sala")
	rec := e.tvGet(tok, "/api/tv/app/0.38.0/body.html", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "<div id=\"list\"></div>\n<div id=\"title\"></div>" {
		t.Errorf("body = %d %q (between <body> and the first script)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age=86400") {
		t.Errorf("cache = %q", rec.Header().Get("Cache-Control"))
	}
	byQuery := e.do(http.MethodGet, "/api/tv/app/0.38.0/src/app.js?token="+tok, "", nil)
	if byQuery.Code != http.StatusOK || byQuery.Body.String() != "var app = 1;\n" {
		t.Errorf("script by ?token= = %d %q", byQuery.Code, byQuery.Body.String())
	}
	if css := e.tvGet(tok, "/api/tv/app/0.38.0/src/ui.css", nil); css.Code != http.StatusOK {
		t.Errorf("styles with the header = %d", css.Code)
	}
	for path, want := range map[string]int{
		"/api/tv/app/0.37.0/src/app.js?token=" + tok:        http.StatusNotFound, // another version: the loader falls back
		"/api/tv/app/0.37.0/body.html?token=" + tok:         http.StatusNotFound,
		"/api/tv/app/0.38.0/src/../config.xml?token=" + tok: http.StatusNotFound,
		"/api/tv/app/0.38.0/src/nope.js?token=" + tok:       http.StatusNotFound,
		"/api/tv/app/0.38.0/src/app.js":                     http.StatusUnauthorized,
		"/api/tv/app/0.38.0/src/app.js?token=wrong":         http.StatusUnauthorized,
	} {
		if rec := e.do(http.MethodGet, path, "", nil); rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestWatchPageIsTheInterfaceNotTheLoader(t *testing.T) {
	e := watchEnv(t)
	body := e.do(http.MethodGet, "/watch/", "", nil).Body.String()
	if !strings.Contains(body, `<script src="src/app.js">`) || strings.Contains(body, "loader.js") {
		t.Errorf("the web player must serve app.html:\n%s", body)
	}
}
