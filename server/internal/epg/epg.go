// Package epg reads XMLTV program guides and matches their channels to tvlive's, by
// tvg-id first and else by a normalized name (guides often name channels like
// "São Paulo/SP  Globo HD ³", playlists like "GLOBO SP FHD"). Guides often list a
// channel they have no programmes for, so a match prefers a channel with programmes.
package epg

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Programme is one show of a guide channel.
type Programme struct {
	Start, Stop time.Time
	Title, Desc string
	Category    string // the first <category> ("" when none)
}

// Guide is one or more parsed XMLTV files. A nil *Guide is an empty guide.
type Guide struct {
	byChannel map[string][]Programme // guide channel id → programmes by start
	ids       map[string]bool        // every guide channel id
	names     map[string][]string    // normalized name (and name + city / state) → channel ids
	compact   map[string][]string    // the same names without spaces ("record tv" → "recordtv")
	idNames   map[string][]string    // guide channel id → its normalized display names
	memo      sync.Map               // Match answers: key + "\x00" + name → id
}

func newGuide() *Guide {
	return &Guide{byChannel: map[string][]Programme{}, ids: map[string]bool{},
		names: map[string][]string{}, compact: map[string][]string{}, idNames: map[string][]string{}}
}

var (
	folds = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n", "¹", " ", "²", " ", "³", " ")
	cityPrefix = regexp.MustCompile(`^\s*([^/]{2,40})/([a-z]{2})\s+(.*)$`)
	tags       = regexp.MustCompile(`\b(4k|uhd|2160p?|fhd|full\s*hd|1080[pi]?|hd|720p?|sd|480p?|576p?|h\.?265|hevc|h\.?264|avc|\d{2}fps|fps|leg|legendado)\b`)
	nonWord    = regexp.MustCompile(`[^a-z0-9]+`)
	// Words that only spell a name differently: "The History Channel" = "History",
	// "Home and Health" = "Home & Health".
	noise = map[string]bool{"the": true, "and": true, "channel": true}
	// Brazilian states: a playlist's regional feed ("BAND RJ") falls back to the network.
	states = map[string]bool{"ac": true, "al": true, "ap": true, "am": true, "ba": true, "ce": true, "df": true,
		"es": true, "go": true, "ma": true, "mt": true, "ms": true, "mg": true, "pa": true, "pb": true, "pr": true,
		"pe": true, "pi": true, "rj": true, "rn": true, "rs": true, "ro": true, "rr": true, "sc": true, "sp": true,
		"se": true, "to": true}
)

func fold(s string) string { return folds.Replace(strings.ToLower(s)) }

func clean(s string) string {
	s = strings.ReplaceAll(s, "+", " plus ")
	s = tags.ReplaceAllString(s, " ")
	words := strings.Fields(nonWord.ReplaceAllString(s, " "))
	out := words[:0]
	for _, w := range words {
		if w == "brazil" {
			w = "brasil"
		}
		if !noise[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// Normalize is a channel name reduced for matching: lower case, no accents, no
// "City/UF" prefix, no quality, codec or subtitle tags, no punctuation, no filler
// words ("the", "and", "channel"); "+" reads "plus" and "Brazil" "Brasil".
func Normalize(name string) string {
	s := fold(html.UnescapeString(name))
	if m := cityPrefix.FindStringSubmatch(s); m != nil {
		s = m[3]
	}
	return clean(s)
}

// Parse reads an XMLTV document.
func Parse(r io.Reader) (*Guide, error) {
	g := newGuide()
	dec := xml.NewDecoder(r)
	dec.Strict = false
	sawTV := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xmltv: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "tv":
			sawTV = true
		case "channel":
			var c struct {
				ID    string   `xml:"id,attr"`
				Names []string `xml:"display-name"`
			}
			if err := dec.DecodeElement(&c, &se); err != nil {
				return nil, fmt.Errorf("xmltv channel: %w", err)
			}
			g.addChannel(c.ID, c.Names)
		case "programme":
			var p struct {
				Start   string   `xml:"start,attr"`
				Stop    string   `xml:"stop,attr"`
				Channel string   `xml:"channel,attr"`
				Titles  []string `xml:"title"`
				Descs   []string `xml:"desc"`
				Cats    []string `xml:"category"`
			}
			if err := dec.DecodeElement(&p, &se); err != nil {
				return nil, fmt.Errorf("xmltv programme: %w", err)
			}
			start, err1 := parseTime(p.Start)
			stop, err2 := parseTime(p.Stop)
			if err1 != nil || err2 != nil || len(p.Titles) == 0 {
				continue
			}
			prog := Programme{Start: start, Stop: stop, Title: strings.TrimSpace(p.Titles[0])}
			if len(p.Descs) > 0 {
				prog.Desc = strings.TrimSpace(p.Descs[0])
			}
			if len(p.Cats) > 0 {
				prog.Category = strings.TrimSpace(p.Cats[0])
			}
			g.byChannel[p.Channel] = append(g.byChannel[p.Channel], prog)
		}
	}
	if !sawTV {
		return nil, errors.New("xmltv: no <tv> element")
	}
	for id := range g.byChannel {
		p := g.byChannel[id]
		sort.Slice(p, func(i, j int) bool { return p[i].Start.Before(p[j].Start) })
	}
	return g, nil
}

// addChannel indexes a guide channel under each display name, and under the name with
// its city and state when the guide prefixes them ("São Paulo/SP  Globo").
func (g *Guide) addChannel(id string, names []string) {
	if id == "" {
		return
	}
	g.ids[id] = true
	add := func(alias string) {
		if alias = strings.TrimSpace(alias); alias != "" {
			g.names[alias] = appendNew(g.names[alias], id)
			c := strings.ReplaceAll(alias, " ", "")
			g.compact[c] = appendNew(g.compact[c], id)
		}
	}
	for _, n := range names {
		base := Normalize(n)
		add(base)
		if base != "" {
			g.idNames[id] = appendNew(g.idNames[id], base)
		}
		if m := cityPrefix.FindStringSubmatch(fold(html.UnescapeString(n))); m != nil && base != "" {
			add(base + " " + clean(m[2]))
			add(base + " " + clean(m[1]))
		}
	}
}

func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse("20060102150405 -0700", s); err == nil {
		return t, nil
	}
	return time.Parse("20060102150405", s)
}

// Channels is how many channels the guide describes.
func (g *Guide) Channels() int {
	if g == nil {
		return 0
	}
	return len(g.ids)
}

func appendNew(list []string, id string) []string {
	for _, have := range list {
		if have == id {
			return list
		}
	}
	return append(list, id)
}

// Merge joins guides into one, in order: a channel id already taken keeps the first
// guide's programmes. Nil guides are skipped; no guides make a nil guide.
func Merge(guides ...*Guide) *Guide {
	var out *Guide
	for _, g := range guides {
		if g == nil {
			continue
		}
		if out == nil {
			out = newGuide()
		}
		for id := range g.ids {
			if !out.ids[id] {
				out.ids[id] = true
				out.byChannel[id] = g.byChannel[id]
			}
		}
		for alias, ids := range g.names {
			for _, id := range ids {
				out.names[alias] = appendNew(out.names[alias], id)
			}
		}
		for alias, ids := range g.compact {
			for _, id := range ids {
				out.compact[alias] = appendNew(out.compact[alias], id)
			}
		}
		for id, names := range g.idNames {
			for _, n := range names {
				out.idNames[id] = appendNew(out.idNames[id], n)
			}
		}
	}
	return out
}

// variants are the names tried for a playlist name, best first: as is, without a
// trailing "1" ("ESPN 1" = "ESPN") and without a trailing state ("BAND RJ" = "Band").
func variants(n string) []string {
	out := []string{n}
	words := strings.Fields(n)
	if len(words) > 1 {
		last := words[len(words)-1]
		if last == "1" || states[last] {
			out = append(out, strings.Join(words[:len(words)-1], " "))
		}
	}
	return out
}

// candidates are the guide channels a name may be, best first.
func (g *Guide) candidates(name string) []string {
	var out []string
	for _, v := range variants(Normalize(name)) {
		if v == "" {
			continue
		}
		for _, id := range g.names[v] {
			out = appendNew(out, id)
		}
		for _, id := range g.compact[strings.ReplaceAll(v, " ", "")] {
			out = appendNew(out, id)
		}
	}
	return out
}

// Match returns the guide channel for a tvlive channel: its tvg-id when the guide has
// it, else one found by name, preferring a channel with programmes over an empty one;
// "" when the guide does not cover it.
func (g *Guide) Match(key, name string) string {
	if g == nil {
		return ""
	}
	memoKey := key + "\x00" + name
	if id, ok := g.memo.Load(memoKey); ok {
		return id.(string)
	}
	first := ""
	if key != "" && g.ids[key] {
		first = key
	}
	best := ""
	if first != "" && len(g.byChannel[first]) > 0 {
		best = first
		if other := g.namedOther(first, name); other != "" {
			best = other // the playlist's tvg-id names another channel (2026-12-17)
		}
	} else {
		for _, id := range g.candidates(name) {
			if len(g.byChannel[id]) > 0 {
				best = id
				break
			}
			if first == "" {
				first = id
			}
		}
		if best == "" {
			best = first
		}
	}
	g.memo.Store(memoKey, best)
	return best
}

// generic words say what kind of channel it is, not which one: "Band News" and "Record
// News" share only "news".
var generic = map[string]bool{"tv": true, "canal": true, "rede": true, "news": true, "noticias": true,
	"brasil": true, "br": true, "plus": true, "network": true, "sports": true, "esporte": true, "esportes": true,
	"de": true, "da": true, "do": true, "e": true}

// namedOther is the guide channel named like the playlist channel (with programmes) when
// its tvg-id key names another channel: the key's display names share no distinctive
// word with the name. "" when the key may well be the channel.
func (g *Guide) namedOther(key, name string) string {
	cands := g.candidates(name)
	for _, id := range cands {
		if id == key {
			return ""
		}
	}
	other := ""
	for _, id := range cands {
		if len(g.byChannel[id]) > 0 {
			other = id
			break
		}
	}
	if other == "" {
		return ""
	}
	mine := map[string]bool{}
	for _, w := range strings.Fields(Normalize(name)) {
		if !generic[w] {
			mine[w] = true
		}
	}
	if len(mine) == 0 || len(g.idNames[key]) == 0 {
		return "" // nothing to tell them apart by ("TV Brasil"; a guide channel without names)
	}
	for _, n := range g.idNames[key] {
		for _, w := range strings.Fields(n) {
			if mine[w] {
				return ""
			}
		}
	}
	return other
}

// Covers reports whether the guide has something on or coming up at `at` for a
// tvlive channel.
func (g *Guide) Covers(key, name string, at time.Time) bool {
	id := g.Match(key, name)
	return id != "" && len(g.Upcoming(id, at, 1)) > 0
}

// Knows says the guide has programmes for the channel matching a playlist channel (key,
// name), at any time (stable over the day, unlike Covers).
func (g *Guide) Knows(key, name string) bool {
	if g == nil {
		return false
	}
	id := g.Match(key, name)
	return id != "" && len(g.byChannel[id]) > 0
}

// Categories counts the categories of the programmes of the guide channel matching a
// playlist channel (key, name): category → programmes; empty when it has none.
func (g *Guide) Categories(key, name string) map[string]int {
	out := map[string]int{}
	if g == nil {
		return out
	}
	id := g.Match(key, name)
	if id == "" {
		return out
	}
	for _, p := range g.byChannel[id] {
		if p.Category != "" {
			out[p.Category]++
		}
	}
	return out
}

// Upcoming lists up to n programmes of a guide channel from the one on at `at` on.
func (g *Guide) Upcoming(id string, at time.Time, n int) []Programme {
	if g == nil {
		return nil
	}
	p := g.byChannel[id]
	i := sort.Search(len(p), func(i int) bool { return p[i].Stop.After(at) })
	end := min(i+n, len(p))
	out := make([]Programme, 0, end-i)
	return append(out, p[i:end]...)
}

// Fetch downloads and parses a guide (plain or gzip-compressed XML).
func Fetch(ctx context.Context, client *http.Client, url string) (*Guide, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("guide: HTTP %d", resp.StatusCode)
	}
	body := bufio.NewReader(io.LimitReader(resp.Body, 512<<20))
	var r io.Reader = body
	if magic, _ := body.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return nil, fmt.Errorf("guide: %w", err)
		}
		defer gz.Close()
		r = gz
	}
	return Parse(r)
}
