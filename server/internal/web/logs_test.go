package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/logs"
)

func TestTVsReportLogLinesWithALevel(t *testing.T) {
	e, sala, _, _, _, _ := twoTVs(t)
	auth := map[string]string{"Authorization": "Bearer " + sala, "Content-Type": "text/plain"}
	if rec := e.do(http.MethodPost, "/api/tv/log?level=error", "player error on 3 Globo: closed 1006", auth); rec.Code != http.StatusNoContent {
		t.Fatalf("log = %d", rec.Code)
	}
	e.do(http.MethodPost, "/api/tv/log", "probe tiles=4", auth)
	got := e.srv.Logs.List(logs.Filter{Source: "Sala"})
	if len(got) != 2 || got[0].Level != logs.Info || got[0].Message != "probe tiles=4" ||
		got[1].Level != logs.Error || got[1].Message != "player error on 3 Globo: closed 1006" {
		t.Fatalf("entries = %+v", got)
	}
	if rec := e.do(http.MethodPost, "/api/tv/log?level=error", "x", map[string]string{"Content-Type": "text/plain"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestLogsPageAndItsData(t *testing.T) {
	e := newEnv(t)
	e.srv.Logs.Add(logs.Info, "", "tvlive listening on :8080")
	e.srv.Logs.Add(logs.Error, "Sala", "player error on 3 Globo: <b>closed</b>")
	e.srv.Logs.Add(logs.Warn, "Cozinha", "fell back to direct playback")

	page := e.do(http.MethodGet, "/logs", "", nil)
	if page.Code != http.StatusOK {
		t.Fatalf("page = %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{`href="/logs"`, `<option value="Cozinha">`, `<option value="Sala">`, `id="log-table"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	var got struct {
		Entries []struct{ Level, Source, Message string }
	}
	rec := e.do(http.MethodGet, "/logs/data?level=warn", "", nil)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got.Entries) != 2 || got.Entries[0].Source != "Cozinha" {
		t.Fatalf("warn and up = %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(e.do(http.MethodGet, "/logs/data?source=-", "", nil).Body.Bytes(), &got)
	if len(got.Entries) != 1 || got.Entries[0].Message != "tvlive listening on :8080" {
		t.Errorf("the server's = %+v", got.Entries)
	}
	json.Unmarshal(e.do(http.MethodGet, "/logs/data?q=globo", "", nil).Body.Bytes(), &got)
	if len(got.Entries) != 1 || got.Entries[0].Source != "Sala" {
		t.Errorf("text = %+v", got.Entries)
	}
	if rec := e.do(http.MethodGet, "/logs/data", "", map[string]string{"X-Forwarded-User": ""}); rec.Code == http.StatusOK {
		t.Error("the logs are for signed-in people only")
	}
}

func TestServerEventsAreLogged(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	tune(e, sala, globo, false)
	tune(e, quarto, sbt, true) // takes the place (Sala does not answer: the wait runs out)
	var msgs []string
	for _, l := range e.srv.Logs.List(logs.Filter{Source: logs.ServerSource}) {
		msgs = append(msgs, l.Message)
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{`TV "Sala" paired`, `TV "Quarto" paired`, `"Quarto" took the playlist's place from Sala to play SBT`} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
}

func TestFavicon(t *testing.T) {
	e := newEnv(t)
	svg := e.do(http.MethodGet, "/favicon.svg", "", map[string]string{"X-Forwarded-User": ""})
	if svg.Code != http.StatusOK || svg.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(svg.Body.String(), "<svg") {
		t.Errorf("svg = %d %s", svg.Code, svg.Header().Get("Content-Type"))
	}
	ico := e.do(http.MethodGet, "/favicon.ico", "", map[string]string{"X-Forwarded-User": ""})
	if ico.Code != http.StatusOK || ico.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(ico.Body.String(), "\x89PNG") {
		t.Errorf("ico = %d %s", ico.Code, ico.Header().Get("Content-Type"))
	}
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if !strings.Contains(page, `<link rel="icon" href="/favicon.svg" type="image/svg+xml">`) {
		t.Error("pages link the icon")
	}
}
