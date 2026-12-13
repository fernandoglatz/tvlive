package channels

import (
	"sort"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func TestNameLessIgnoresCaseAndAccentsAndSortsNumbersNaturally(t *testing.T) {
	names := []string{"canal 10", "Ação", "Canal 2", "Azul", "Árvore", "arara", "Canal 2 HD", "10 Minutos", "9 Meses"}
	sort.SliceStable(names, func(i, j int) bool { return NameLess(names[i], names[j]) })
	want := []string{"9 Meses", "10 Minutos", "Ação", "arara", "Árvore", "Azul", "Canal 2", "Canal 2 HD", "canal 10"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("sorted = %q\nwant      %q", names, want)
		}
	}
}

func TestBuildTVListSortsByNameInsideGroupsAndPutsRadiosLastByGroupName(t *testing.T) {
	ch := func(id int64, name, group string) store.Channel {
		return store.Channel{ID: id, Name: name, Group: group, Kind: "stream", StreamRef: "http://s/" + name}
	}
	list := []store.Channel{
		ch(1, "SBT", "Abertos"),
		ch(2, "Rádio Z", "Rádios Sul"),
		ch(3, "Globo", "Abertos"),
		ch(4, "CNN", "Notícias"),
		ch(5, "89 FM", "RADIOS"),
		ch(6, "Band", "Abertos"),
		ch(7, "Antena 1", "Rádios Sul"),
		ch(8, "BandNews", "Notícias"),
	}
	got := BuildTVListByName(list, "http://lan", "tok", nil)
	var names []string
	for i, c := range got {
		if c.Number != i+1 {
			t.Fatalf("numbers follow the order: %+v", got)
		}
		names = append(names, c.Name)
	}
	want := []string{"Band", "Globo", "SBT", "BandNews", "CNN", "89 FM", "Antena 1", "Rádio Z"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("order = %q\nwant    %q (channel groups as listed, radio groups by name, last)", names, want)
		}
	}
}

func TestBuildTVListKeepsTheListedOrder(t *testing.T) {
	got := BuildTVList([]store.Channel{
		{ID: 1, Name: "SBT", Group: "Abertos", Kind: "stream", StreamRef: "http://s/1"},
		{ID: 2, Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://s/2"},
		{ID: 3, Name: "Band", Group: "Abertos", Kind: "stream", StreamRef: "http://s/3"},
	}, "http://lan", "tok", nil)
	if len(got) != 3 || got[0].Name != "SBT" || got[1].Name != "89 FM" || got[2].Name != "Band" || got[2].Number != 3 {
		t.Errorf("unsorted = %+v (the admin's order, numbers as before)", got)
	}
}
