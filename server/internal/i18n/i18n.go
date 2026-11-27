// Package i18n translates the admin pages: English and Brazilian Portuguese, picked
// from a cookie set by the language switch, else from the browser's Accept-Language.
package i18n

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Supported languages; EN is the fallback.
const (
	EN = "en"
	PT = "pt-BR"
)

// Languages in the order the switch offers them.
var Languages = []string{EN, PT}

// Cookie remembers the language picked with the switch.
const Cookie = "tvlive_lang"

// Missing is what T returns for an unknown key: visible on the page and easy to test for.
func Missing(key string) string { return "[[missing:" + key + "]]" }

// T translates key into lang (English when lang or the key is unknown there) and,
// with args, formats it like fmt.Sprintf.
func T(lang, key string, args ...any) string {
	msg, ok := catalogs[lang][key]
	if !ok {
		msg, ok = catalogs[EN][key]
	}
	if !ok {
		return Missing(key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}

// Supported maps a language tag ("pt", "pt-BR", "en-US"...) to a supported language.
func Supported(tag string) (string, bool) {
	base := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(base, "-_"); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "en":
		return EN, true
	case "pt":
		return PT, true
	}
	return "", false
}

// FromRequest picks the language: the switch's cookie, else the browser's best
// supported Accept-Language, else English.
func FromRequest(r *http.Request) string {
	if c, err := r.Cookie(Cookie); err == nil {
		if lang, ok := Supported(c.Value); ok {
			return lang
		}
	}
	type option struct {
		tag string
		q   float64
	}
	var opts []option
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		q := 1.0
		for _, f := range fields[1:] {
			if v, ok := strings.CutPrefix(strings.TrimSpace(f), "q="); ok {
				if n, err := strconv.ParseFloat(v, 64); err == nil {
					q = n
				}
			}
		}
		opts = append(opts, option{tag: fields[0], q: q})
	}
	sort.SliceStable(opts, func(i, j int) bool { return opts[i].q > opts[j].q })
	for _, o := range opts {
		if lang, ok := Supported(o.tag); ok {
			return lang
		}
	}
	return EN
}

// Ago is how long ago t was, in lang ("never" for the zero time).
func Ago(lang string, t, now time.Time) string {
	if t.IsZero() {
		return T(lang, "time.never")
	}
	return T(lang, "time.ago", now.Sub(t).Round(time.Second).String())
}
