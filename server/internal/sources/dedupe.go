package sources

import (
	"regexp"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

// Quality tags, best first; matched as whole words in the name and the group title.
var qualityTags = []struct {
	score int
	re    *regexp.Regexp
}{
	{4, regexp.MustCompile(`(?i)\b(4k|uhd|2160p?)\b`)},
	{3, regexp.MustCompile(`(?i)\b(fhd|full\s*hd|1080[pi]?)\b`)},
	{2, regexp.MustCompile(`(?i)\b(hd|720p?)\b`)},
	{1, regexp.MustCompile(`(?i)\b(sd|480p?|576p?)\b`)},
}

// Tags that describe the encoding, not the channel; removed before comparing names.
var codecTag = regexp.MustCompile(`(?i)\b(h\.?265|hevc|h\.?264|avc|fps|50fps|60fps)\b`)
var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func quality(text string) int {
	for _, q := range qualityTags {
		if q.re.MatchString(text) {
			return q.score
		}
	}
	return 0
}

// baseName is the channel name without quality/codec tags, brackets or punctuation.
func baseName(name string) string {
	n := codecTag.ReplaceAllString(name, " ")
	for _, q := range qualityTags {
		n = q.re.ReplaceAllString(n, " ")
	}
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(n), " "))
}

// Dedupe returns every entry in source order and marks as Duplicate all but the best
// copy of each channel name within its group (the exact group title: a copy in
// another group is its own channel): the best quality tag (from its name, else its
// group title) wins and ties keep the first. Duplicates
// stay in the list (hidden when new) so the admin can still pick another copy. An
// entry whose key repeats an earlier one is not stored (the store keeps the first), so
// it cannot be the copy that wins.
func Dedupe(entries []store.ChannelEntry) []store.ChannelEntry {
	type pick struct {
		index, score int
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
		score := quality(e.Name)
		if score == 0 {
			score = quality(e.Group)
		}
		p, ok := best[key]
		switch {
		case !ok:
			best[key] = &pick{index: i, score: score}
		case score > p.score:
			out[p.index].Duplicate = true
			p.index, p.score = i, score
		default:
			out[i].Duplicate = true
		}
	}
	return out
}
