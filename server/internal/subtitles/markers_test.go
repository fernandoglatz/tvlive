package subtitles

import "testing"

func lines(spans ...float64) []Cue {
	out := []Cue{}
	for i := 0; i+1 < len(spans); i += 2 {
		out = append(out, Cue{Start: spans[i], End: spans[i+1], Text: "fala"})
	}
	return out
}

func TestMarkersCreditsAfterTheLastLine(t *testing.T) {
	cues := lines(10, 12, 100, 103, 2900, 2905)
	cues = append(cues, Cue{Start: 2950, End: 2990, Text: "♪ a canção dos créditos ♪"}) // lyrics: no dialogue
	if _, credits := Markers(cues, 3000, true); credits != 2905 {
		t.Errorf("credits = %v, want 2905 (after the last spoken line)", credits)
	}
	if _, credits := Markers(cues, 2925, true); credits != 0 {
		t.Errorf("credits with 20 s left = %v, want none (under 30 s)", credits)
	}
	if _, credits := Markers(cues, 0, true); credits != 0 {
		t.Errorf("credits with the length unknown = %v, want none", credits)
	}
	if _, credits := Markers(nil, 3000, true); credits != 0 {
		t.Errorf("credits without lines = %v", credits)
	}
}

func TestMarkersIntroIsTheLongestEarlyGap(t *testing.T) {
	// A cold open, a 15 s pause, the opening (70 s; its song subtitled), the episode, and a
	// long quiet scene after 10 minutes.
	cues := lines(5, 30, 45, 60, 130, 140, 700, 702, 900, 905)
	cues = append(cues, Cue{Start: 80, End: 90, Text: "<i>♪ tema de abertura ♪</i>"})
	intro, _ := Markers(cues, 3000, true)
	if intro == nil || *intro != (Gap{Start: 60, End: 130}) {
		t.Errorf("intro = %+v, want 60–130 (the ♪ line ignored; the 15 s pause too short; the gap after 10 min too late)", intro)
	}
	if intro, _ := Markers(cues, 3000, false); intro != nil {
		t.Errorf("a movie's intro = %+v, want none", intro)
	}
}

func TestMarkersNoIntroWhenGapsAreTooShortOrTooLong(t *testing.T) {
	if intro, _ := Markers(lines(5, 10, 25, 30, 44, 50), 3000, true); intro != nil {
		t.Errorf("only short gaps: %+v", intro)
	}
	if intro, _ := Markers(lines(5, 10, 300, 310), 3000, true); intro != nil {
		t.Errorf("a 290 s gap is no opening: %+v", intro)
	}
	if intro, _ := Markers(lines(40, 45), 3000, true); intro == nil || *intro != (Gap{Start: 0, End: 40}) {
		t.Errorf("an opening before the first line = %+v, want 0–40", intro)
	}
}
