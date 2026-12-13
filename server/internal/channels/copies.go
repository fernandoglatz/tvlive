package channels

import (
	"sort"
	"strconv"

	"fernandoglatz/tvlive/internal/store"
)

// Copy is one copy of a channel a TV may pick (a quality of it).
type Copy struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	// URL and MSE play this quality (MSE: through go2rtc, when it can take it).
	URL string `json:"url,omitempty"`
	MSE string `json:"mse,omitempty"`
}

// CopiesByChannel groups the present stream copies (source dedupe) under the channel
// they copy: channel id → the channel itself, then its copies best quality first (list
// order on ties). Channels without copies have no entry.
func CopiesByChannel(all []store.Channel) map[int64][]store.Channel {
	type ref struct {
		source int64
		key    string
	}
	mains := map[ref]store.Channel{}
	for _, c := range all {
		if c.Kind == "stream" && !c.Missing {
			mains[ref{c.SourceID, c.Key}] = c
		}
	}
	out := map[int64][]store.Channel{}
	for _, c := range all {
		if c.CopyOf == "" || c.Kind != "stream" || c.Missing {
			continue
		}
		main, ok := mains[ref{c.SourceID, c.CopyOf}]
		if !ok || main.ID == c.ID {
			continue
		}
		if out[main.ID] == nil {
			out[main.ID] = []store.Channel{main}
		}
		out[main.ID] = append(out[main.ID], c)
	}
	for _, cs := range out {
		rest := cs[1:]
		sort.SliceStable(rest, func(i, j int) bool { return copyQuality(rest[i]) > copyQuality(rest[j]) })
	}
	return out
}

func copyQuality(c store.Channel) int { return QualityOf(c.OriginalName, c.OriginalGroup) }

// CopyLabels names each copy for the TV: its QualityText ("FHD", "FHD H265"), "Alt"
// without one; labels still alike are numbered ("FHD 2").
func CopyLabels(copies []store.Channel) []string {
	labels := make([]string, len(copies))
	seen := map[string]int{}
	for i, c := range copies {
		l := QualityText(c)
		if l == "" {
			l = "Alt"
		}
		seen[l]++
		if seen[l] > 1 {
			l += " " + strconv.Itoa(seen[l])
		}
		labels[i] = l
	}
	return labels
}
