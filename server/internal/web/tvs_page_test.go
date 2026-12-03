package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRemoveARevokedTVAndItsHistory(t *testing.T) {
	e, clock, sala, _, globo, _, _ := clocked(t)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, time.Minute)
	id := itoa(tvID(t, e, "Sala"))
	if rec := e.form("/tvs/"+id+"/delete", nil); rec.Code != http.StatusConflict {
		t.Fatalf("an active TV = %d", rec.Code)
	}
	e.form("/tvs/"+id+"/revoke", nil)
	if rec := e.form("/tvs/"+id+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body)
	}
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == "Sala" {
			t.Fatal("still listed")
		}
	}
	if rec := e.do(http.MethodGet, "/tvs/"+id+"/history", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("history after = %d", rec.Code)
	}
	if rec := e.form("/tvs/9999/delete", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown TV = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/tvs/"+id+"/delete", "", map[string]string{"Origin": "https://evil.example"}); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site = %d", rec.Code)
	}
}

func TestTVsPageOffersRemoveOnRevokedTVsAndWatchHereOnPlayingOnes(t *testing.T) {
	e, _, sala, _, globo, _, _ := clocked(t)
	tune(e, sala, globo, false)
	salaID, quartoID := itoa(tvID(t, e, "Sala")), itoa(tvID(t, e, "Quarto"))
	e.form("/tvs/"+quartoID+"/revoke", url.Values{})
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	row := func(id string) string {
		r := page[strings.Index(page, `data-tv="`+id+`"`):]
		return r[:strings.Index(r, "</tr>")]
	}
	sala, quarto := row(salaID), row(quartoID)
	if !strings.Contains(quarto, `action="/tvs/`+quartoID+`/delete"`) || strings.Contains(sala, "/delete") {
		t.Errorf("Remove only on the revoked TV:\nSala: %s\nQuarto: %s", sala, quarto)
	}
	want := `href="/watch/?channel=` + itoa(globo) + `"`
	if !strings.Contains(sala, want) || !strings.Contains(sala, `target="_blank"`) {
		t.Errorf("Sala lacks %s:\n%s", want, sala)
	}
	if !strings.Contains(quarto, `class="icon-btn watch-tv" hidden`) {
		t.Errorf("a TV playing nothing hides Watch here:\n%s", quarto)
	}
	if !strings.Contains(page, `'/watch/?channel='`) {
		t.Error("the live refresh keeps Watch here in step")
	}
}
