package films

import (
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func TestParseTellsTheCopy(t *testing.T) {
	cases := map[string]Copy{
		"Oppenheimer":             {},
		"Oppenheimer 4K [HDR]":    {UHD: true, HDR: true},
		"Oppenheimer [L]":         {Subtitled: true},
		"Interestelar [4K]":       {UHD: true},
		"Duna 4k [HDR]":           {UHD: true, HDR: true},
		"Avatar UHD [L]":          {UHD: true, Subtitled: true},
		"Duna [L] (2021)":         {Subtitled: true},
		"A Lenda (Legendado)":     {Subtitled: true},
		"O Senhor dos Anéis [DV]": {HDR: true},
		"Lindo 4 Kids":            {},
	}
	for name, want := range cases {
		if got := Parse(name); got != want {
			t.Errorf("Parse(%q) = %+v, want %+v", name, got, want)
		}
	}
}

func TestKeyByTMDBElseByNameAndYear(t *testing.T) {
	if Key("Duna 4K", 438631) != "t:438631" {
		t.Errorf("with an id = %q", Key("Duna 4K", 438631))
	}
	same := []string{"Oppenheimer", "Oppenheimer 4K [HDR]", "Oppenheimer [L]", "OPPENHEIMER"}
	for _, n := range same {
		if Key(n, 0) != Key(same[0], 0) {
			t.Errorf("Key(%q) = %q, want %q", n, Key(n, 0), Key(same[0], 0))
		}
	}
	if Key("Duna [L] (2021)", 0) == Key("Duna", 0) {
		t.Error("a year in the name keeps it apart from a name without")
	}
	if Key("Avatar: O Caminho da Água", 0) != Key("Avatar - O Caminho da Agua", 0) {
		t.Errorf("accents and punctuation: %q vs %q", Key("Avatar: O Caminho da Água", 0), Key("Avatar - O Caminho da Agua", 0))
	}
}

func movie(id int64, name string) store.VODTitle {
	return store.VODTitle{ID: id, Kind: "movie", Name: name}
}

func TestGroupRanksFourKDubbedFirstAndNeverMergesAKnownIDWithANameOnly(t *testing.T) {
	titles := []store.VODTitle{
		movie(1, "Oppenheimer [L]"),
		movie(2, "Oppenheimer"),
		movie(3, "Oppenheimer 4K [HDR]"),
		movie(4, "Oppenheimer 4K [L]"),
		movie(5, "Duna"),     // known: the 1984 film
		movie(6, "Duna 4K"),  // not known: stays apart from 5
		movie(7, "Duna [L]"), // not known: with 6
	}
	keyOf, copies := Group(titles, map[int64]int64{5: 841})
	if keyOf[1] != keyOf[2] || keyOf[2] != keyOf[3] || keyOf[3] != keyOf[4] {
		t.Fatalf("Oppenheimer's copies = %v", keyOf)
	}
	var order []int64
	for _, c := range copies[keyOf[1]] {
		order = append(order, c.ID)
	}
	if len(order) != 4 || order[0] != 3 || order[1] != 2 || order[2] != 4 || order[3] != 1 {
		t.Errorf("ranked = %v, want [3 2 4 1]: 4K dubbed, HD dubbed, 4K subtitled, HD subtitled", order)
	}
	if keyOf[5] != "t:841" || keyOf[6] == keyOf[5] || keyOf[6] != keyOf[7] {
		t.Errorf("Duna keys = %q %q %q", keyOf[5], keyOf[6], keyOf[7])
	}
}

// Without TMDB ids, a name group merges only when its copies look like one film listed in
// one or more categories: each kind of copy the same number of times (real data,
// 2026-12-10: "O Grito" is the 2004, 2006 and 2020 films, 5 dubbed and 3 subtitled).
func TestGroupByNameOnlyWhenItLooksLikeOneFilm(t *testing.T) {
	titles := []store.VODTitle{
		movie(1, "O Grito"), movie(2, "O Grito"), movie(3, "O Grito"), movie(4, "O Grito [L]"),
		movie(5, "Duna: Parte Dois"), movie(6, "Duna: Parte Dois"), movie(7, "Duna: Parte Dois 4K"),
		movie(8, "Duna: Parte Dois 4K"), movie(9, "Duna: Parte Dois [L]"), movie(10, "Duna: Parte Dois [L]"),
		movie(11, "ది ప్యారడైజ్ 4K [DV][HDR]"), movie(12, "פינק ליידי"),
		movie(13, "Pinóquio"), movie(14, "Pinóquio"), movie(15, "Pinóquio"), movie(16, "Pinóquio 4K"),
	}
	keyOf, _ := Group(titles, map[int64]int64{13: 0, 14: 0})
	for _, ids := range [][2]int64{{1, 2}, {1, 4}, {13, 14}, {11, 12}} {
		if keyOf[ids[0]] == keyOf[ids[1]] {
			t.Errorf("titles %d and %d merged (%q): not one film for sure", ids[0], ids[1], keyOf[ids[0]])
		}
	}
	for _, id := range []int64{6, 7, 8, 9, 10} {
		if keyOf[id] != keyOf[5] {
			t.Errorf("Duna: Parte Dois copy %d = %q, want %q (two of each kind: two categories)", id, keyOf[id], keyOf[5])
		}
	}
	tmdb := map[int64]int64{1: 9552, 2: 9552, 3: 9552, 4: 9552}
	if keyOf, _ = Group(titles, tmdb); keyOf[1] != keyOf[4] || keyOf[2] != keyOf[3] {
		t.Errorf("with one TMDB id they are one film: %q %q", keyOf[1], keyOf[4])
	}
}
