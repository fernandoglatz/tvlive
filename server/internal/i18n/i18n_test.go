package i18n

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCatalogsHaveTheSameKeys(t *testing.T) {
	for _, lang := range Languages {
		for key := range catalogs[EN] {
			if _, ok := catalogs[lang][key]; !ok {
				t.Errorf("%s misses %q", lang, key)
			}
		}
		for key := range catalogs[lang] {
			if _, ok := catalogs[EN][key]; !ok {
				t.Errorf("%s has %q, missing in %s", lang, key, EN)
			}
		}
	}
}

func TestTTranslatesFormatsAndMarksMissingKeys(t *testing.T) {
	if got := T(PT, "nav.channels"); got != "Canais" {
		t.Errorf("pt nav.channels = %q", got)
	}
	if got := T(EN, "pg.page", 2, 9); got != "page 2 of 9" {
		t.Errorf("en pg.page = %q", got)
	}
	if got := T("xx", "nav.channels"); got != "Channels" {
		t.Errorf("unknown language should fall back to English, got %q", got)
	}
	if got := T(EN, "no.such.key"); got != Missing("no.such.key") {
		t.Errorf("missing key = %q", got)
	}
}

func req(cookie, accept string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: Cookie, Value: cookie})
	}
	if accept != "" {
		r.Header.Set("Accept-Language", accept)
	}
	return r
}

func TestFromRequestPrefersCookieThenBrowserThenEnglish(t *testing.T) {
	cases := []struct{ cookie, accept, want string }{
		{"", "", EN},
		{"", "pt-BR,pt;q=0.9,en;q=0.8", PT},
		{"", "pt", PT},
		{"", "en-US,en;q=0.9", EN},
		{"", "de-DE,pt;q=0.5", PT}, // first supported one
		{"", "de-DE,fr;q=0.8", EN},
		{"", "en;q=0.2,pt;q=0.9", PT}, // by weight, not by order
		{"en", "pt-BR", EN},
		{"pt-BR", "en-US", PT},
		{"klingon", "pt-BR", PT}, // unknown cookie is ignored
	}
	for _, c := range cases {
		if got := FromRequest(req(c.cookie, c.accept)); got != c.want {
			t.Errorf("cookie %q accept %q = %s, want %s", c.cookie, c.accept, got, c.want)
		}
	}
}

func TestSupported(t *testing.T) {
	for code, want := range map[string]string{"en": EN, "pt-BR": PT, "pt": PT, "PT-br": PT, "es": "", "": ""} {
		got, ok := Supported(code)
		if got != want || ok != (want != "") {
			t.Errorf("Supported(%q) = %q %v", code, got, ok)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	if got := Ago(PT, time.Time{}, now); got != "nunca" {
		t.Errorf("pt zero = %q", got)
	}
	if got := Ago(EN, now.Add(-90*time.Second), now); got != "1m30s ago" {
		t.Errorf("en = %q", got)
	}
	if got := Ago(PT, now.Add(-90*time.Second), now); got != "há 1m30s" {
		t.Errorf("pt = %q", got)
	}
}
