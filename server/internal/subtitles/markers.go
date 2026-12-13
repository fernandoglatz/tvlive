package subtitles

import (
	"regexp"
	"sort"
	"strings"
)

// Gap is a stretch of a file without dialogue, in seconds.
type Gap struct {
	Start, End float64
}

// The rules reading a file's segments from its subtitle.
const (
	creditsMinLeft = 30.0  // credits: at least this long after the last line
	introLatest    = 600.0 // an opening starts in the first 10 minutes
	introShortest  = 20.0
	introLongest   = 150.0
)

var tagRe = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)

// music tells a line that is only a song or music (♪ lyrics, "[música]"): no dialogue.
func music(text string) bool {
	s := strings.TrimSpace(tagRe.ReplaceAllString(text, ""))
	if s == "" {
		return true
	}
	if strings.ContainsAny(s, "♪♫") {
		return true
	}
	low := strings.ToLower(s)
	return (strings.HasPrefix(low, "[") || strings.HasPrefix(low, "(")) &&
		(strings.Contains(low, "música") || strings.Contains(low, "music"))
}

// Markers reads where a file's segments are from its subtitle: credits (0: none) start
// after the last spoken line when the file (length seconds; 0: unknown) goes on for
// creditsMinLeft after it; an episode's intro is its longest stretch without dialogue that
// starts in the first introLatest seconds and lasts introShortest–introLongest (nil: none).
func Markers(cues []Cue, length float64, episode bool) (*Gap, float64) {
	spoken := make([]Cue, 0, len(cues))
	for _, c := range cues {
		if !music(c.Text) && c.End > c.Start {
			spoken = append(spoken, c)
		}
	}
	if len(spoken) == 0 {
		return nil, 0
	}
	sort.SliceStable(spoken, func(i, j int) bool { return spoken[i].Start < spoken[j].Start })
	var intro *Gap
	if episode {
		prev := 0.0
		for _, c := range spoken {
			if prev >= introLatest {
				break
			}
			if d := c.Start - prev; d >= introShortest && d <= introLongest && (intro == nil || d > intro.End-intro.Start) {
				intro = &Gap{Start: prev, End: c.Start}
			}
			if c.End > prev {
				prev = c.End
			}
		}
	}
	last := 0.0
	for _, c := range spoken {
		if c.End > last {
			last = c.End
		}
	}
	credits := 0.0
	if length > 0 && length-last >= creditsMinLeft {
		credits = last
	}
	return intro, credits
}
