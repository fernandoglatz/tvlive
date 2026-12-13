package channels

import (
	"regexp"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

// Quality tags, best first; matched as whole words in a name or a group title.
var qualityTags = []struct {
	score int
	label string
	re    *regexp.Regexp
}{
	{4, "4K", regexp.MustCompile(`(?i)\b(4k|uhd|2160p?)\b`)},
	{3, "FHD", regexp.MustCompile(`(?i)\b(fhd|full\s*hd|1080[pi]?)\b`)},
	{2, "HD", regexp.MustCompile(`(?i)\b(hd|720p?)\b`)},
	{1, "SD", regexp.MustCompile(`(?i)\b(sd|480p?|576p?)\b`)},
}

// Quality scores the quality tag in text: 4 (4K) down to 1 (SD), 0 without a tag.
func Quality(text string) int {
	for _, q := range qualityTags {
		if q.re.MatchString(text) {
			return q.score
		}
	}
	return 0
}

// QualityOf scores a channel copy: the tag in its name, else the one in its group title.
func QualityOf(name, group string) int {
	if s := Quality(name); s != 0 {
		return s
	}
	return Quality(group)
}

// QualityLabel names a score ("4K", "FHD", "HD", "SD"); "" for 0.
func QualityLabel(score int) string {
	for _, q := range qualityTags {
		if q.score == score {
			return q.label
		}
	}
	return ""
}

// StripQuality replaces every quality tag in name with a space.
func StripQuality(name string) string {
	for _, q := range qualityTags {
		name = q.re.ReplaceAllString(name, " ")
	}
	return name
}

// Tags that describe the encoding, not the channel.
var codecTag = regexp.MustCompile(`(?i)\b(h\.?265|hevc|h\.?264|avc|fps|50fps|60fps)\b`)
var h265Tag = regexp.MustCompile(`(?i)\b(h\.?265|hevc)\b`)
var emptyBrackets = regexp.MustCompile(`\[\s*\]|\(\s*\)|\{\s*\}`)
var spaces = regexp.MustCompile(`\s+`)

// StripCodec replaces every encoding tag in name with a space.
func StripCodec(name string) string { return codecTag.ReplaceAllString(name, " ") }

// QualityText labels a copy: its quality tag (from the source's name, else its group
// title), plus "H265" when its name says so ("FHD H265"); "" without either.
func QualityText(c store.Channel) string {
	label := QualityLabel(QualityOf(c.OriginalName, c.OriginalGroup))
	if h265Tag.MatchString(c.OriginalName) {
		label = strings.TrimSpace(label + " H265")
	}
	return label
}

// DisplayName is the name the TVs show: the admin's name as typed, else the source's
// name without quality and encoding tags (the TV shows those apart) and the empty
// brackets they leave; the name as is when nothing else is left.
func DisplayName(c store.Channel) string {
	if c.CustomName != "" || c.OriginalName == "" {
		return c.Name
	}
	n := emptyBrackets.ReplaceAllString(StripQuality(StripCodec(c.OriginalName)), " ")
	n = strings.Trim(spaces.ReplaceAllString(n, " "), " -|:·")
	if n == "" {
		return c.OriginalName
	}
	return n
}
