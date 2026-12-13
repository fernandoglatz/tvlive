package channels

import (
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func TestLinkKey(t *testing.T) {
	same := []string{"CNN Brasil [4K]", "CNN BRASIL [FHD]", "cnn  brasil HD", "CNN Brasil"}
	for _, n := range same {
		if LinkKey(n) != LinkKey(same[0]) || LinkKey(n) == "" {
			t.Errorf("LinkKey(%q) = %q, want %q", n, LinkKey(n), LinkKey(same[0]))
		}
	}
	if LinkKey("CNN Brasil Money [FHD]") == LinkKey("CNN Brasil [4K]") {
		t.Error("CNN Brasil Money is another channel")
	}
	if LinkKey("São Paulo TV") != LinkKey("SAO PAULO TV") {
		t.Error("accents and case do not matter")
	}
	if LinkKey("[4K]") != "" {
		t.Errorf("a name of tags only = %q, want empty (never links)", LinkKey("[4K]"))
	}
}

func linkRow(id, src int64, key, name, group string) store.Channel {
	return store.Channel{ID: id, SourceID: src, Key: key, Name: name, OriginalName: name, Group: group, OriginalGroup: group,
		Kind: "stream", StreamRef: "http://iptv/" + key}
}

func TestQualitiesLinkSameNamesAcrossGroups(t *testing.T) {
	unlinked := linkRow(5, 1, "cnn-hd", "CNN Brasil HD", "Outros")
	unlinked.NoLink = true
	hiddenCopy := copyRow(6, 1, "cnn-fhd-2", "CNN BRASIL [FHD] 2", "cnn-fhd")
	all := []store.Channel{
		linkRow(1, 1, "cnn-4k", "CNN Brasil [4K]", "Canais | 4K"),
		linkRow(2, 1, "cnn-fhd", "CNN BRASIL [FHD]", "Canais | Notícias"),
		linkRow(3, 1, "money", "CNN Brasil Money [FHD]", "Canais | Notícias"),
		linkRow(4, 2, "cnn-other", "CNN Brasil [FHD]", "Outra lista"), // another playlist
		unlinked,
		hiddenCopy,
		{ID: 7, SourceID: 1, Key: "cam", Name: "CNN Brasil", Kind: "camera"},
	}
	got := QualitiesByChannel(all)
	if g := ids(got[1]); len(g) != 3 || g[0] != 1 || g[1] != 2 || g[2] != 6 {
		t.Errorf("4K row = %v, want [1 2 6]: itself, the FHD in another group, its copy", g)
	}
	if g := ids(got[2]); len(g) != 3 || g[0] != 1 || g[1] != 2 || g[2] != 6 {
		t.Errorf("FHD row = %v, want [1 2 6]: best first", g)
	}
	for _, id := range []int64{3, 4, 5, 7} {
		if _, ok := got[id]; ok {
			t.Errorf("channel %d got qualities %v, want none", id, ids(got[id]))
		}
	}
}

func TestQualitiesKeepPlainCopies(t *testing.T) {
	all := []store.Channel{
		copyRow(1, 1, "news", "News FHD", ""),
		copyRow(2, 1, "news-sd", "News SD", "news"),
	}
	if g := ids(QualitiesByChannel(all)[1]); len(g) != 2 || g[0] != 1 || g[1] != 2 {
		t.Errorf("copies = %v, want [1 2]", g)
	}
}

func TestQualitiesOfIsOneChannelsEntry(t *testing.T) {
	all := []store.Channel{
		linkRow(1, 1, "cnn-4k", "CNN Brasil [4K]", "Canais | 4K"),
		linkRow(2, 1, "cnn-fhd", "CNN BRASIL [FHD]", "Canais | Notícias"),
		linkRow(3, 1, "money", "CNN Brasil Money [FHD]", "Canais | Notícias"),
	}
	if g := ids(QualitiesOf(all, 2)); len(g) != 2 || g[0] != 1 || g[1] != 2 {
		t.Errorf("QualitiesOf(2) = %v, want [1 2]", g)
	}
	if g := QualitiesOf(all, 3); g != nil {
		t.Errorf("one quality only = %v, want nil", ids(g))
	}
	if g := QualitiesOf(all, 99); g != nil {
		t.Errorf("no such channel = %v, want nil", ids(g))
	}
}
