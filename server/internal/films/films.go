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
	"time"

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
	bracketRe = regexp.MustCompile(`\[([^\]]*)\]|\{([^}]*)\}`)
	uhdRe     = regexp.MustCompile(`(?i)\b(4k|uhd|2160p)\b`)
	hdrRe     = regexp.MustCompile(`(?i)\b(hdr|hdr10|dv|dolby vision)\b`)
	subsRe    = regexp.MustCompile(`(?i)\[l\]|\blegendado\b|\bleg\b`)
	nonAlnum  = regexp.MustCompile(`[^a-z0-9]+`)
)

// Parse reads a copy's tags from its playlist name.
func Parse(name string) Copy {
	return Copy{UHD: uhdRe.MatchString(name), HDR: hdrRe.MatchString(name), Subtitled: subsRe.MatchString(name)}
}

// copyWords: what a bracket tag says about a copy (quality, audio, a cinema recording);
// a tag with any other word names an edition.
var copyWords = map[string]bool{"l": true, "leg": true, "legendado": true, "dublado": true, "dub": true, "dual": true,
	"audio": true, "nacional": true, "4k": true, "uhd": true, "fhd": true, "full": true, "hd": true, "sd": true, "hdr": true,
	"hdr10": true, "dv": true, "dolby": true, "vision": true, "hybrid": true, "cinema": true, "2160p": true, "1080p": true,
	"720p": true, "h265": true, "hevc": true, "imax": true, "ts": true, "cam": true, "telesync": true}

// Edition is the edition a name's brackets give ("Godzilla Minus One [Preto e Branco]" →
// "Preto e Branco"; several joined with " · "), "" when its tags only tell the copy
// ([4K], [L], [HDR], [DV], [Hybrid], [Cinema]…): another version of the film, not a copy.
func Edition(name string) string {
	var eds []string
	for _, at := range bracketRe.FindAllStringIndex(name, -1) {
		if strings.TrimSpace(name[:at[0]]) == "" {
			continue // opening the name: the title's own ("[REC] 4: Apocalipse")
		}
		tag := strings.TrimSpace(name[at[0]+1 : at[1]-1])
		for _, w := range strings.Fields(nonAlnum.ReplaceAllString(channels.Fold(tag), " ")) {
			if !copyWords[w] {
				eds = append(eds, tag)
				break
			}
		}
	}
	return strings.Join(eds, " · ")
}

// Key is the film a title is a copy of: "t:<TMDB id>" when known, else
// "n:<name without tags, accents and punctuation>|<the year its name says, 0 when none>";
// an edition adds "|e:<edition>" (the black-and-white cut is not a copy of the film).
func Key(name string, tmdb int64) string {
	ed := ""
	if e := Edition(name); e != "" {
		ed = "|e:" + strings.TrimSpace(nonAlnum.ReplaceAllString(channels.Fold(e), " "))
	}
	if tmdb > 0 {
		return "t:" + strconv.FormatInt(tmdb, 10) + ed
	}
	if k, ok := nameKeys.Load(name); ok {
		return k.(string)
	}
	clean, year := details.CleanName(name)
	n := strings.TrimSpace(nonAlnum.ReplaceAllString(channels.Fold(clean), " "))
	k := "n:" + n + "|" + strconv.Itoa(year) + ed
	nameKeys.Store(name, k)
	return k
}

// nameKeys remembers each name's key: lists group ~35 k titles per answer, and the
// regexes cost ~15 µs a name (names seldom change).
var nameKeys sync.Map

// lentIDs gives a title without a TMDB id the one of a same-name copy uploaded with it (the
// provider numbers uploads in order: keys at most uploadedWith apart), so a film whose
// details were looked up on one copy only is still one film (2026-12-16: Novidades showed
// "Um Natal Diferente" twice). A remake uploaded long after never borrows. Else, when the
// name has one known id only and its copies do not look like several films, a title
// uploaded around that film's release borrows it (2026-12-21: "Godzilla II" in Buscar
// twice: its [4K] and [L] copies were uploaded a year before the plain one). Title id → id.
func lentIDs(titles []store.VODTitle, tmdb map[int64]int64, dates map[int64]store.MovieDate) map[int64]int64 {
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
	if len(dates) == 0 {
		return out
	}
	// The release year of each known id, and each name's titles (for the remakes check).
	released := map[int64]int{}
	named := map[string][]store.VODTitle{}
	for _, t := range titles {
		if id := tmdb[t.ID]; id > 0 && dates[t.ID].Released > 0 {
			released[id] = dates[t.ID].Released
		}
		named[Key(t.Name, 0)] = append(named[Key(t.Name, 0)], t)
	}
	for _, t := range titles {
		if tmdb[t.ID] > 0 || out[t.ID] > 0 || dates[t.ID].Added <= 0 {
			continue
		}
		name := Key(t.Name, 0)
		ids := map[int64]bool{}
		for _, kn := range byName[name] {
			ids[kn.id] = true
		}
		if len(ids) != 1 || crowded(named[name]) {
			continue
		}
		var id int64
		for only := range ids {
			id = only
		}
		up := time.Unix(dates[t.ID].Added, 0).UTC().Year()
		if r := released[id]; r > 0 && up >= r-1 && up <= r+releaseSpan {
			out[t.ID] = id
		}
	}
	return out
}

// releaseSpan: how many years after a film's release a copy of the same name is still
// taken for one of its copies (a 4K or Dolby Vision copy comes later; a remake, decades).
const releaseSpan = 5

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
// dates (may be nil): when each was uploaded and its film released, for lending ids.
func Group(titles []store.VODTitle, tmdb map[int64]int64, dates map[int64]store.MovieDate) (keyOf map[int64]string, copies map[string][]store.VODTitle) {
	keyOf = make(map[int64]string, len(titles))
	copies = map[string][]store.VODTitle{}
	lent := lentIDs(titles, tmdb, dates)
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
