// Package films tells a film's copies apart in the playlist ("Oppenheimer",
// "Oppenheimer 4K [HDR]", "Oppenheimer [L]", often twice each) and ranks them the way the
// user wants them played: 4K dubbed, HD dubbed, 4K subtitled, HD subtitled.
package films

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/details"
	"fernandoglatz/tvlive/internal/store"
)

// Copy is what a copy's name says about it.
type Copy struct {
	UHD       bool // 4K
	HDR       bool // HDR or Dolby Vision
	Subtitled bool // [L], "Legendado": the original audio with subtitles
}

var (
	uhdRe    = regexp.MustCompile(`(?i)\b(4k|uhd|2160p)\b`)
	hdrRe    = regexp.MustCompile(`(?i)\b(hdr|hdr10|dv|dolby vision)\b`)
	subsRe   = regexp.MustCompile(`(?i)\[l\]|\blegendado\b|\bleg\b`)
	nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
)

// Parse reads a copy's tags from its playlist name.
func Parse(name string) Copy {
	return Copy{UHD: uhdRe.MatchString(name), HDR: hdrRe.MatchString(name), Subtitled: subsRe.MatchString(name)}
}

// Key is the film a title is a copy of: "t:<TMDB id>" when known, else
// "n:<name without tags, accents and punctuation>|<the year its name says, 0 when none>".
func Key(name string, tmdb int64) string {
	if tmdb > 0 {
		return "t:" + strconv.FormatInt(tmdb, 10)
	}
	if k, ok := nameKeys.Load(name); ok {
		return k.(string)
	}
	clean, year := details.CleanName(name)
	n := strings.TrimSpace(nonAlnum.ReplaceAllString(channels.Fold(clean), " "))
	k := "n:" + n + "|" + strconv.Itoa(year)
	nameKeys.Store(name, k)
	return k
}

// nameKeys remembers each name's key: lists group ~35 k titles per answer, and the
// regexes cost ~15 µs a name (names seldom change).
var nameKeys sync.Map

// regular tells whether every kind of copy present appears the same number of times.
func regular(cs []store.VODTitle) bool {
	counts := map[int]int{}
	for _, c := range cs {
		counts[rank(Parse(c.Name))]++
	}
	n := -1
	for _, v := range counts {
		if n >= 0 && v != n {
			return false
		}
		n = v
	}
	return true
}

// rank orders copies: dubbed before subtitled, then 4K before the rest.
func rank(c Copy) int {
	r := 0
	if c.Subtitled {
		r += 2
	}
	if !c.UHD {
		r++
	}
	return r
}

// Group keys each title (keyOf: title id → film key, from its TMDB id when tmdb has it)
// and lists each film's copies best first (copies: film key → titles; ties in list order).
func Group(titles []store.VODTitle, tmdb map[int64]int64) (keyOf map[int64]string, copies map[string][]store.VODTitle) {
	keyOf = make(map[int64]string, len(titles))
	copies = map[string][]store.VODTitle{}
	for _, t := range titles {
		k := Key(t.Name, tmdb[t.ID])
		keyOf[t.ID] = k
		copies[k] = append(copies[k], t)
	}
	// A name alone is trusted only when its copies look like one film listed in one or
	// more categories: each kind of copy (4K/HD, dubbed/subtitled) the same number of
	// times. Else (remakes sharing a title: "O Grito" 2004, 2006, 2020) and for names with
	// nothing left to compare (other scripts), every title stays a film of its own.
	for k, cs := range copies {
		if !strings.HasPrefix(k, "n:") || (len(cs) > 1 && !strings.HasPrefix(k, "n:|") && regular(cs)) {
			continue
		}
		delete(copies, k)
		for _, t := range cs {
			own := "i:" + strconv.FormatInt(t.ID, 10)
			keyOf[t.ID] = own
			copies[own] = []store.VODTitle{t}
		}
	}
	for _, cs := range copies {
		if len(cs) > 1 {
			sort.SliceStable(cs, func(i, j int) bool { return rank(Parse(cs[i].Name)) < rank(Parse(cs[j].Name)) })
		}
	}
	return keyOf, copies
}
