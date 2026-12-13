package channels

import (
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func copyRow(id, src int64, key, name, copyOf string) store.Channel {
	return store.Channel{ID: id, SourceID: src, Key: key, Name: name, OriginalName: name, Kind: "stream",
		StreamRef: "http://iptv/" + key, CopyOf: copyOf, Hidden: copyOf != ""}
}

func ids(cs []store.Channel) []int64 {
	out := []int64{}
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

func TestCopiesByChannelGroupsPresentCopiesBestFirst(t *testing.T) {
	missing := copyRow(5, 1, "news-old", "News HD", "news")
	missing.Missing = true
	all := []store.Channel{
		copyRow(1, 1, "news", "News FHD", ""),
		copyRow(2, 1, "news-sd", "News SD", "news"),
		copyRow(3, 1, "news-hd", "News HD", "news"),
		copyRow(4, 2, "news-other", "News SD", "news"), // another source: not a copy
		missing,
		copyRow(6, 1, "movies", "Movies", ""),
	}
	got := CopiesByChannel(all)
	if g := ids(got[1]); len(g) != 3 || g[0] != 1 || g[1] != 3 || g[2] != 2 {
		t.Errorf("news copies = %v, want [1 3 2]", g)
	}
	if _, ok := got[6]; ok {
		t.Error("a channel without copies has no entry")
	}
	if _, ok := got[4]; ok {
		t.Error("a copy pointing at a key of another source has no main channel")
	}
}

func TestCopyLabels(t *testing.T) {
	cases := []struct {
		names []string
		want  []string
	}{
		{[]string{"News FHD", "News HD", "News SD"}, []string{"FHD", "HD", "SD"}},
		{[]string{"AMC [FHD]", "AMC [FHD][H265]", "AMC [HD]"}, []string{"FHD", "FHD H265", "HD"}},
		{[]string{"News HD", "News HD [alt]"}, []string{"HD", "HD 2"}},
		{[]string{"Music", "Music"}, []string{"Alt", "Alt 2"}},
		{[]string{"Docs 4K", "Docs HEVC"}, []string{"4K", "H265"}},
	}
	for _, c := range cases {
		var cs []store.Channel
		for i, n := range c.names {
			cs = append(cs, copyRow(int64(i+1), 1, n, n, ""))
		}
		got := CopyLabels(cs)
		for i := range c.want {
			if got[i] != c.want[i] {
				t.Errorf("%q: labels = %q, want %q", c.names, got, c.want)
				break
			}
		}
	}
	custom := copyRow(1, 1, "a", "News FHD", "")
	custom.Name = "Globo" // the admin's name: the tag still comes from the source's name
	if got := CopyLabels([]store.Channel{custom, copyRow(2, 1, "b", "News SD", "a")}); got[0] != "FHD" || got[1] != "SD" {
		t.Errorf("labels = %q", got)
	}
}

func TestQualityTextOfASingleChannel(t *testing.T) {
	for name, want := range map[string]string{"CNN Brasil [4K]": "4K", "HBO 2 [FHD][H265]": "FHD H265", "Globo": "", "Canal HEVC": "H265"} {
		if got := QualityText(copyRow(1, 1, "k", name, "")); got != want {
			t.Errorf("%q = %q, want %q", name, got, want)
		}
	}
}

func TestDisplayNameDropsQualityTags(t *testing.T) {
	for name, want := range map[string]string{
		"HBO 2 [FHD]":                 "HBO 2",
		"AMC [FHD][H265]":             "AMC",
		"CNN Brasil [4K]":             "CNN Brasil",
		"Sports 1080p":                "Sports",
		"News (HD) - Live":            "News - Live",
		"[24H] Futurama":              "[24H] Futurama",
		"HDTV Classics":               "HDTV Classics",
		"FHD":                         "FHD",
		"GLOBO NSC TV BLUMENAU [FHD]": "GLOBO NSC TV BLUMENAU",
	} {
		if got := DisplayName(copyRow(1, 1, "k", name, "")); got != want {
			t.Errorf("%q = %q, want %q", name, got, want)
		}
	}
	custom := copyRow(1, 1, "k", "HBO 2 [FHD]", "")
	custom.CustomName, custom.Name = "Meu HBO [FHD]", "Meu HBO [FHD]"
	if got := DisplayName(custom); got != "Meu HBO [FHD]" {
		t.Errorf("an admin-set name is kept: %q", got)
	}
}
