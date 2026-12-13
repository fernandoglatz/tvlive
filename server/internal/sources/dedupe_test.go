package sources

import (
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func e(name, group, url string) store.ChannelEntry {
	return store.ChannelEntry{Key: url, Name: name, Group: group, Kind: "stream", StreamRef: url}
}

func names(es []store.ChannelEntry) []string {
	out := []string{}
	for _, x := range es {
		out = append(out, x.Name)
	}
	return out
}

// kept is the names Dedupe did not mark as a duplicate.
func kept(es []store.ChannelEntry) []string {
	out := []string{}
	for _, x := range es {
		if !x.Duplicate {
			out = append(out, x.Name)
		}
	}
	return out
}

func sameList(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestDedupeKeepsEveryCopyAndMarksTheLesserOnes(t *testing.T) {
	in := []store.ChannelEntry{
		e("News SD", "Live", "u1"),
		e("News HD", "Live", "u2"),
		e("News FHD", "Live", "u3"),
		e("News 4K", "Live", "u4"),
		e("Sports 720p", "Live", "u5"),
		e("Sports 1080p", "Live", "u6"),
		e("Kids [H265] FHD", "Live", "u7"),
		e("Kids HD", "Live", "u8"),
		e("Movies", "Live", "u9"),
	}
	got := Dedupe(in)
	sameList(t, names(got), names(in)) // nothing dropped, source order kept
	sameList(t, kept(got), []string{"News 4K", "Sports 1080p", "Kids [H265] FHD", "Movies"})
	for _, x := range in {
		if x.Duplicate {
			t.Fatal("Dedupe modified its input")
		}
	}
}

func TestDedupeNeverComparesAcrossGroups(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{
		e("Docs", "Canais | HD", "a"),
		e("Docs", "Canais | 4K", "b"),
		e("Docs", "Canais | SD", "c"),
	})
	if len(kept(got)) != 3 {
		t.Errorf("copies in different groups are different channels: %+v", got)
	}
}

func TestDedupeUsesGroupQualityWithinAGroup(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{
		e("Docs", "Canais | 4K", "plain"), // no tag in the name: the group's 4K counts
		e("Docs SD", "Canais | 4K", "sd"), // its own SD tag wins over the group's
	})
	if got[0].Duplicate || !got[1].Duplicate {
		t.Errorf("got %+v", got)
	}
}

func TestDedupeTieKeepsFirstAndUnknownLosesToTagged(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{
		e("Music", "G", "first"),
		e("Music", "G", "second"),
		e("Talk", "G", "plain"),
		e("Talk HD", "G", "hd"),
	})
	var best []string
	for _, x := range got {
		if !x.Duplicate {
			best = append(best, x.StreamRef)
		}
	}
	sameList(t, best, []string{"first", "hd"})
}

func TestDedupeKeepsACopyInAnotherGroup(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{
		e("SPORTV [FHD]", "Canais | SporTV", "fhd"),
		e("SporTV [4K]", "Canais | 4K", "4k"),
		e("SporTV [HD]", "Canais | SporTV", "hd"),
		e("[24H] Futurama", "Canais | Kids [24H]", "kids"),
		e("[24H] Futurama", "Canais | Series [24H]", "series"),
	})
	var best []string
	for _, x := range got {
		if !x.Duplicate {
			best = append(best, x.StreamRef)
		}
	}
	sameList(t, best, []string{"fhd", "4k", "kids", "series"})
}

func TestDedupeIgnoresACopyTheStoreDrops(t *testing.T) {
	// Playlists reuse a tvg-id (the key) for two copies; the store keeps only the first
	// entry of a key, so a later one must not win and leave the stored copy hidden.
	in := []store.ChannelEntry{
		{Key: "sportv.br", Name: "SporTV [4K]", Group: "Canais | 4K", Kind: "stream", StreamRef: "u4k"},
		{Key: "sp.sportv", Name: "SPORTV [FHD]", Group: "Canais | SporTV", Kind: "stream", StreamRef: "ufhd"},
		{Key: "sportv.br", Name: "SPORTV [FHD]", Group: "Canais | SporTV", Kind: "stream", StreamRef: "again"},
		{Key: "sportv.br", Name: "SPORTV [4K]", Group: "Canais | SporTV", Kind: "stream", StreamRef: "better"},
	}
	got := Dedupe(in)
	if got[0].Duplicate || got[1].Duplicate || !got[2].Duplicate || !got[3].Duplicate {
		t.Errorf("duplicate flags = %v %v %v %v, want the two stored copies kept",
			got[0].Duplicate, got[1].Duplicate, got[2].Duplicate, got[3].Duplicate)
	}
}

func TestDedupeDistinctNamesStay(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{e("Channel 1 HD", "G", "a"), e("Channel 11 HD", "G", "b"), e("HDTV Classics", "G", "c")})
	if len(kept(got)) != 3 {
		t.Errorf("distinct channels marked as duplicates: %+v", got)
	}
}

func TestDedupeEmpty(t *testing.T) {
	if got := Dedupe(nil); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestDedupeLinksEachCopyToTheWinner(t *testing.T) {
	got := Dedupe([]store.ChannelEntry{
		e("News SD", "Live", "u1"),
		e("News HD", "Live", "u2"),
		e("News FHD", "Live", "u3"),
		e("Movies", "Live", "u4"),
		{Key: "u3", Name: "News 4K", Group: "Live", Kind: "stream", StreamRef: "again"}, // repeated key: not stored
	})
	want := []string{"u3", "u3", "", "", ""}
	for i, w := range want {
		if got[i].CopyOf != w {
			t.Errorf("%s: CopyOf = %q, want %q", got[i].Name, got[i].CopyOf, w)
		}
	}
}
