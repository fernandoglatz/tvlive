package channels

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"fernandoglatz/tvlive/internal/store"
)

var notAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// linkKeys remembers each name's LinkKey: the regexes cost ~10 µs a name, and the list
// and every tune look at all the playlist's channels (names seldom change).
var linkKeys sync.Map // name → key

// LinkKey is what two channels' names must share to be qualities of one channel: the
// name without quality and encoding tags, accents and case, punctuation as spaces
// ("CNN Brasil [4K]" and "CNN BRASIL [FHD]" → "cnn brasil"). "" never links.
func LinkKey(name string) string {
	if k, ok := linkKeys.Load(name); ok {
		return k.(string)
	}
	s := strings.ToLower(fold(StripCodec(StripQuality(name))))
	k := strings.TrimSpace(notAlnum.ReplaceAllString(s, " "))
	linkKeys.Store(name, k)
	return k
}

// QualitiesByChannel lists, for each visible stream channel that has more than one, the
// qualities a TV may play it in: its own copies (source dedupe) and every other visible
// stream channel of the same playlist with the same LinkKey (a channel listed in several
// groups, as "CNN Brasil [4K]" in 4K and "CNN BRASIL [FHD]" in Notícias), with their
// copies; none NoLink. Best quality first; on a tie the channel itself first. Channels
// without other qualities have no entry.
func QualitiesByChannel(all []store.Channel) map[int64][]store.Channel {
	ix := newQualityIndex(all)
	out := map[int64][]store.Channel{}
	for _, c := range all {
		if list := ix.of(c); len(list) > 1 {
			out[c.ID] = list
		}
	}
	return out
}

// QualitiesOf is QualitiesByChannel for one channel (nil when it has one quality only).
func QualitiesOf(all []store.Channel, id int64) []store.Channel {
	ix := newQualityIndex(all)
	for _, c := range all {
		if c.ID == id {
			if list := ix.of(c); len(list) > 1 {
				return list
			}
			return nil
		}
	}
	return nil
}

type linkRef struct {
	source int64
	key    string
}

// qualityIndex holds what finding a channel's qualities needs, worked out once.
type qualityIndex struct {
	copies  map[int64][]store.Channel
	linked  map[linkRef][]store.Channel
	quality map[int64]int
}

func newQualityIndex(all []store.Channel) qualityIndex {
	ix := qualityIndex{copies: CopiesByChannel(all), linked: map[linkRef][]store.Channel{}, quality: map[int64]int{}}
	for _, c := range all {
		if c.Kind != "stream" || c.Hidden || c.Missing || c.NoLink {
			continue
		}
		if k := LinkKey(c.Name); k != "" {
			ix.linked[linkRef{c.SourceID, k}] = append(ix.linked[linkRef{c.SourceID, k}], c)
		}
	}
	return ix
}

// of is c's qualities, best first (c itself first on a tie); nil when it has no other.
func (ix qualityIndex) of(c store.Channel) []store.Channel {
	if c.Kind != "stream" || c.Hidden || c.Missing {
		return nil
	}
	group := []store.Channel{c}
	if !c.NoLink {
		if k := LinkKey(c.Name); k != "" {
			group = ix.linked[linkRef{c.SourceID, k}]
		}
	}
	if len(group) < 2 && len(ix.copies[c.ID]) < 2 {
		return nil // the usual case: one quality only, nothing to build
	}
	var list []store.Channel
	seen := map[int64]bool{}
	for _, g := range group {
		for _, q := range append([]store.Channel{g}, copiesOf(ix.copies, g)...) {
			if !seen[q.ID] {
				seen[q.ID] = true
				list = append(list, q)
			}
		}
	}
	if len(list) < 2 {
		return list
	}
	for _, q := range list {
		if _, ok := ix.quality[q.ID]; !ok {
			ix.quality[q.ID] = copyQuality(q)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		qi, qj := ix.quality[list[i].ID], ix.quality[list[j].ID]
		if qi != qj {
			return qi > qj
		}
		return list[i].ID == c.ID && list[j].ID != c.ID
	})
	return list
}

// copiesOf is c's own copies (without c), as CopiesByChannel lists them.
func copiesOf(copies map[int64][]store.Channel, c store.Channel) []store.Channel {
	if cs := copies[c.ID]; len(cs) > 1 {
		return cs[1:]
	}
	return nil
}
