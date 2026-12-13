package sources

import (
	"regexp"
	"strings"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/store"
)

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// baseName is the channel name without quality/codec tags, brackets or punctuation.
func baseName(name string) string {
	n := channels.StripQuality(channels.StripCodec(name)) // encoding and quality tags
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(n), " "))
}

// Dedupe returns every entry in source order and marks as Duplicate all but the best
// copy of each channel name within its group (the exact group title: a copy in
// another group is its own channel): the best quality tag (from its name, else its
// group title) wins and ties keep the first. Each other copy names the winner's key in
// CopyOf, so a TV can offer it in the winner's place. Duplicates
// stay in the list (hidden when new) so the admin can still pick another copy. An
// entry whose key repeats an earlier one is not stored (the store keeps the first), so
// it cannot be the copy that wins.
func Dedupe(entries []store.ChannelEntry) []store.ChannelEntry {
	type pick struct {
		index, score int
		members      []int // every stored copy of this channel, the winner included
	}
	best := map[string]*pick{}
	out := make([]store.ChannelEntry, len(entries))
	copy(out, entries)
	seenKeys := map[string]bool{}
	for i, e := range out {
		if seenKeys[e.Key] {
			out[i].Duplicate = true
			continue
		}
		seenKeys[e.Key] = true
		key := baseName(e.Name)
		if key == "" {
			key = e.Key
		}
		key += "\x00" + strings.TrimSpace(e.Group)
		score := channels.QualityOf(e.Name, e.Group)
		p, ok := best[key]
		switch {
		case !ok:
			best[key] = &pick{index: i, score: score, members: []int{i}}
		case score > p.score:
			out[p.index].Duplicate = true
			p.index, p.score = i, score
			p.members = append(p.members, i)
		default:
			out[i].Duplicate = true
			p.members = append(p.members, i)
		}
	}
	for _, p := range best {
		for _, i := range p.members {
			if i != p.index {
				out[i].CopyOf = out[p.index].Key
			}
		}
	}
	return out
}
