package channels

import "testing"

func TestQualityOfPrefersTheNameAndLabelsTheScore(t *testing.T) {
	cases := []struct {
		name, group string
		score       int
		label       string
	}{
		{"News 4K", "", 4, "4K"},
		{"News [FHD]", "Canais | SD", 3, "FHD"},
		{"News 720p", "", 2, "HD"},
		{"News", "Canais | SD", 1, "SD"},
		{"HDTV Classics", "", 0, ""},
	}
	for _, c := range cases {
		s := QualityOf(c.name, c.group)
		if s != c.score || QualityLabel(s) != c.label {
			t.Errorf("%q/%q = %d %q, want %d %q", c.name, c.group, s, QualityLabel(s), c.score, c.label)
		}
	}
}
