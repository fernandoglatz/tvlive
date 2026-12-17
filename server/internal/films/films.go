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

// lentIDs gives a title without a TMDB id the one of a same-name copy uploaded with it (the
// provider numbers uploads in order: keys at most uploadedWith apart), so a film whose
// details were looked up on one copy only is still one film (2026-12-16: Novidades showed
// "Um Natal Diferente" twice). A remake uploaded long after never borrows. Title id → id.
func lentIDs(titles []store.VODTitle, tmdb map[int64]int64) map[int64]int64 {
	type known struct {
		key, id int64
	}
	byName := map[string][]known{}
	for _, t := range titles {
		k, err := strconv.ParseInt(t.Key, 10, 64)
		if id := tmdb[t.ID]; id > 0 && err == nil {
			if name := Key(t.Name, 0); !strings.HasPrefix(name, "n:|") { // nothing to compare: never
				byName[name] = append(byName[name], known{k, id})
			}
		}
	}
	out := map[int64]int64{}
	if len(byName) == 0 {
		return out
	}
	for _, t := range titles {
		if tmdb[t.ID] > 0 {
			continue
		}
		k, err := strconv.ParseInt(t.Key, 10, 64)
		if err != nil {
			continue
		}
		for _, kn := range byName[Key(t.Name, 0)] {
			if d := k - kn.key; d >= -uploadedWith && d <= uploadedWith {
				out[t.ID] = kn.id
				break
			}
		}
	}
	return out
}

// uploadedWith: how far apart (in the provider's keys) copies uploaded together can be.
const uploadedWith = 50

// crowded tells whether one kind of copy (4K/HD, dubbed/subtitled) comes 3 or more times:
// a set of films sharing a name ("O Grito": 2004, 2006, 2020), not one film's copies.
func crowded(cs []store.VODTitle) bool {
	counts := map[int]int{}
	for _, c := range cs {
		r := rank(Parse(c.Name))
		counts[r]++
		if counts[r] >= 3 {
			return true
		}
	}
	return false
}

// newer tells whether a is a later upload than b (the provider numbers them in order);
// false when either key is not a number.
func newer(a, b store.VODTitle) bool {
	x, err1 := strconv.ParseInt(a.Key, 10, 64)
	y, err2 := strconv.ParseInt(b.Key, 10, 64)
	return err1 == nil && err2 == nil && x > y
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
	lent := lentIDs(titles, tmdb)
	for _, t := range titles {
		id := tmdb[t.ID]
		if id <= 0 {
			id = lent[t.ID]
		}
		k := Key(t.Name, id)
		keyOf[t.ID] = k
		copies[k] = append(copies[k], t)
	}
	// A name alone is one film, whatever its copies' counts (a film uploaded again, its 4K
	// added later: 2026-12-14, Novidades showed them as duplicates), unless one kind of copy
	// comes 3 or more times (remakes sharing a title: "O Grito" 2004, 2006, 2020) or nothing
	// is left of the name to compare (other scripts): then every title is a film of its own.
	for k, cs := range copies {
		if !strings.HasPrefix(k, "n:") || (len(cs) > 1 && !strings.HasPrefix(k, "n:|") && !crowded(cs)) {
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
			sort.SliceStable(cs, func(i, j int) bool {
				ri, rj := rank(Parse(cs[i].Name)), rank(Parse(cs[j].Name))
				if ri != rj {
					return ri < rj
				}
				return newer(cs[i], cs[j]) // alike copies: the newest upload first
			})
		}
	}
	return keyOf, copies
}

// SeriesTwins pairs a series listed in a dubbed and a subtitled ([L]) version: same name
// without the tag, same playlist, exactly one of each (series id → its twin's id).
func SeriesTwins(titles []store.VODTitle) map[int64]int64 {
	type pair struct{ dubbed, subtitled []int64 }
	groups := map[string]*pair{}
	for _, t := range titles {
		name := Key(t.Name, 0)
		if strings.HasPrefix(name, "n:|") {
			continue // nothing left of the name to compare (other scripts)
		}
		k := strconv.FormatInt(t.SourceID, 10) + "|" + name
		p := groups[k]
		if p == nil {
			p = &pair{}
			groups[k] = p
		}
		if Parse(t.Name).Subtitled {
			p.subtitled = append(p.subtitled, t.ID)
		} else {
			p.dubbed = append(p.dubbed, t.ID)
		}
	}
	out := map[int64]int64{}
	for _, p := range groups {
		if len(p.dubbed) == 1 && len(p.subtitled) == 1 {
			out[p.dubbed[0]], out[p.subtitled[0]] = p.subtitled[0], p.dubbed[0]
		}
	}
	return out
}
