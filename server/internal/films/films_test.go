package films

import (
	"testing"
	"time"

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
	keyOf, copies := Group(titles, map[int64]int64{5: 841}, nil)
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
	keyOf, _ := Group(titles, map[int64]int64{13: 0, 14: 0}, nil)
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
	if keyOf, _ = Group(titles, tmdb, nil); keyOf[1] != keyOf[4] || keyOf[2] != keyOf[3] {
		t.Errorf("with one TMDB id they are one film: %q %q", keyOf[1], keyOf[4])
	}
}

// 2026-12-14 (Novidades showed duplicates): copies with uneven counts are still one film
// (Cara-de-Barro: two 4K uploads, one dubbed, one [L]; Turbo: two dubbed, one [L]); a name
// splits only when one kind of copy comes 3 or more times (a remake set: "O Grito").
// Alike copies: the newest upload (the provider's higher key) first.
func TestGroupMergesUnevenCopiesAndPutsTheNewestUploadFirst(t *testing.T) {
	keyed := func(id int64, name, key string) store.VODTitle { m := movie(id, name); m.Key = key; return m }
	titles := []store.VODTitle{
		keyed(1, "Cara-de-Barro 4K", "449612"), keyed(2, "Cara-de-Barro", "449430"), keyed(3, "Cara-de-Barro [L]", "449429"),
		keyed(4, "Cara-de-Barro 4K", "449871"),
		keyed(5, "Turbo", "1200"), keyed(6, "Turbo", "380001"), keyed(7, "Turbo [L]", "380000"),
	}
	keyOf, copies := Group(titles, nil, nil)
	for _, id := range []int64{2, 3, 4} {
		if keyOf[id] != keyOf[1] {
			t.Errorf("Cara-de-Barro copy %d apart: %q vs %q", id, keyOf[id], keyOf[1])
		}
	}
	if keyOf[6] != keyOf[5] || keyOf[7] != keyOf[5] {
		t.Errorf("Turbo split: %q %q %q", keyOf[5], keyOf[6], keyOf[7])
	}
	var order []int64
	for _, c := range copies[keyOf[1]] {
		order = append(order, c.ID)
	}
	if want := []int64{4, 1, 2, 3}; !equal(order, want) {
		t.Errorf("Cara-de-Barro ranked %v, want %v (the newest 4K first)", order, want)
	}
	order = nil
	for _, c := range copies[keyOf[5]] {
		order = append(order, c.ID)
	}
	if want := []int64{6, 5, 7}; !equal(order, want) {
		t.Errorf("Turbo ranked %v, want %v", order, want)
	}
}

func equal(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A series in a dubbed and an [L] version (same name, same playlist): each is the other's
// twin; a name with more than one of either, or another playlist's, pairs nothing.
func TestSeriesTwins(t *testing.T) {
	series := func(id, src int64, name string) store.VODTitle {
		return store.VODTitle{ID: id, SourceID: src, Kind: "series", Name: name}
	}
	twins := SeriesTwins([]store.VODTitle{
		series(1, 2, "Dreamland (2026)"), series(2, 2, "Dreamland (2026) [L]"),
		series(3, 2, "Percy Jackson e os Olimpianos [L]"),
		series(4, 2, "Dark"), series(5, 2, "Dark"), series(6, 2, "Dark [L]"),
		series(7, 3, "Noturno (2026) [L]"), series(8, 2, "Noturno (2026)"),
	})
	if twins[1] != 2 || twins[2] != 1 {
		t.Errorf("Dreamland twins = %d %d", twins[1], twins[2])
	}
	for _, id := range []int64{3, 4, 5, 6, 7, 8} {
		if twins[id] != 0 {
			t.Errorf("series %d paired with %d", id, twins[id])
		}
	}
}

// 2026-12-16 (Novidades showed "Um Natal Diferente" twice): one copy's details were looked
// up (a TMDB id), its [L] copy's not yet: they are still one film. A copy borrows the id
// only from one uploaded with it (the provider's keys next to each other): a remake uploaded
// years apart never does.
func TestGroupLendsAKnownTMDBIDToItsNameSiblings(t *testing.T) {
	keyed := func(id int64, name, key string) store.VODTitle { m := movie(id, name); m.Key = key; return m }
	titles := []store.VODTitle{
		keyed(1, "Um Natal Diferente", "453658"), keyed(2, "Um Natal Diferente [L]", "453657"),
		keyed(3, "A Hora do Espanto", "1200"), keyed(4, "A Hora do Espanto", "415377"), keyed(5, "A Hora do Espanto [L]", "415376"),
		keyed(6, "Duna", "2000"), keyed(7, "Duna 4K", "440001"), keyed(8, "Duna [L]", "440000"), // the 1984 film known; the 2021 one not
	}
	keyOf, copies := Group(titles, map[int64]int64{1: 1197662, 3: 11797, 4: 36648, 6: 841}, nil)
	if keyOf[1] != "t:1197662" || keyOf[2] != keyOf[1] {
		t.Errorf("Um Natal Diferente keys = %q %q, want both t:1197662", keyOf[1], keyOf[2])
	}
	if len(copies["t:1197662"]) != 2 {
		t.Errorf("copies = %v", copies["t:1197662"])
	}
	if keyOf[3] == keyOf[4] {
		t.Errorf("two known films sharing a name merged: %q", keyOf[3])
	}
	if keyOf[5] != keyOf[4] {
		t.Errorf("the [L] copy uploaded with the 2011 film = %q, want %q (its key is next to it)", keyOf[5], keyOf[4])
	}
	if keyOf[7] == keyOf[6] || keyOf[8] == keyOf[6] || keyOf[7] != keyOf[8] {
		t.Errorf("Duna: the known 1984 film lent its id to copies uploaded long after: %q %q %q", keyOf[6], keyOf[7], keyOf[8])
	}
}

// Names with nothing left to compare (other scripts) never lend each other an id.
func TestGroupNeverLendsBetweenNamesWithNothingToCompare(t *testing.T) {
	keyed := func(id int64, name, key string) store.VODTitle { m := movie(id, name); m.Key = key; return m }
	keyOf, _ := Group([]store.VODTitle{keyed(1, "ది ప్యారడైజ్", "500"), keyed(2, "פינק ליידי", "501")}, map[int64]int64{1: 77}, nil)
	if keyOf[2] == keyOf[1] {
		t.Errorf("two other-script titles merged: %q", keyOf[1])
	}
}

// 2026-12-21 (Buscar showed "Godzilla II: Rei Dos Monstros" twice): the plain copy's details
// gave it a TMDB id; its [4K] and [L] copies, uploaded a year before it, kept a film of
// their own. A copy borrows the only id its name has when it was uploaded around that
// film's release (a year before to five after); a film decades older never lends.
func TestGroupLendsTheNamesOnlyIDToCopiesUploadedAroundItsRelease(t *testing.T) {
	keyed := func(id int64, name, key string) store.VODTitle { m := movie(id, name); m.Key = key; return m }
	year := func(y int) int64 { return time.Date(y, 5, 8, 12, 0, 0, 0, time.UTC).Unix() }
	titles := []store.VODTitle{
		keyed(1, "Godzilla II: Rei Dos Monstros", "63449"), keyed(2, "Godzilla II: Rei Dos Monstros [4K]", "2278"),
		keyed(3, "Godzilla II: Rei dos Monstros [L]", "3237"),
		keyed(4, "Duna", "2000"), keyed(5, "Duna 4K", "440001"), keyed(6, "Duna [L]", "440000"),
	}
	dates := map[int64]store.MovieDate{
		1: {Added: year(2021), Released: 2019}, 2: {Added: year(2020)}, 3: {Added: year(2020)},
		4: {Added: year(2019), Released: 1984}, 5: {Added: year(2021)}, 6: {Added: year(2021)},
	}
	keyOf, copies := Group(titles, map[int64]int64{1: 479455, 4: 841}, dates)
	if keyOf[2] != "t:479455" || keyOf[3] != "t:479455" || len(copies["t:479455"]) != 3 {
		t.Errorf("Godzilla II keys = %q %q %q, want one film", keyOf[1], keyOf[2], keyOf[3])
	}
	if keyOf[5] == keyOf[4] || keyOf[6] == keyOf[4] {
		t.Errorf("Duna: the 1984 film lent its id to copies uploaded in 2021: %q %q", keyOf[5], keyOf[6])
	}
	// Without the dates (not known yet): as before, never.
	if keyOf, _ = Group(titles, map[int64]int64{1: 479455}, nil); keyOf[2] == keyOf[1] {
		t.Error("lent without knowing when it was uploaded")
	}
	// Two ids for the name (remakes known): only the copies uploaded with one borrow.
	two := []store.VODTitle{keyed(1, "A Hora do Espanto", "1200"), keyed(2, "A Hora do Espanto", "415377"), keyed(3, "A Hora do Espanto [L]", "9000")}
	twoDates := map[int64]store.MovieDate{1: {Added: year(2012), Released: 1985}, 2: {Added: year(2012), Released: 2011}, 3: {Added: year(2012)}}
	if keyOf, _ = Group(two, map[int64]int64{1: 11797, 2: 36648}, twoDates); keyOf[3] == keyOf[1] || keyOf[3] == keyOf[2] {
		t.Errorf("a name with two known films: the [L] copy borrowed %q", keyOf[3])
	}
}

// An edition in brackets ("[Preto e Branco]", "[Versão Estendida]") is another version of
// the film, never one of its copies; copy tags ([4K], [L], [HDR], [DV], [Hybrid], [Cinema])
// are not editions.
func TestEditionsAreFilmsOfTheirOwn(t *testing.T) {
	for name, want := range map[string]string{
		"Godzilla Minus One [Preto e Branco]":        "Preto e Branco",
		"Godzilla Minus One [Preto e Branco] [L]":    "Preto e Branco",
		"O Senhor dos Anéis [Versão Estendida] 4K":   "Versão Estendida",
		"Godzilla Minus One 4K [DV][HDR]":            "",
		"Duna [4K] [L]":                              "",
		"Pecadores [Cinema]":                         "",
		"Jogos Vorazes 4K [Hybrid]":                  "",
		"Oppenheimer {Dual Audio}":                   "",
		"[REC] 4: Apocalipse [L]":                    "", // brackets at the start: the title's own
		"Todo Mundo em Pânico [Extended Edition] 4K": "Extended Edition",
	} {
		if got := Edition(name); got != want {
			t.Errorf("Edition(%q) = %q, want %q", name, got, want)
		}
	}
	if Key("Godzilla Minus One [Preto e Branco]", 0) == Key("Godzilla Minus One", 0) {
		t.Error("the black-and-white edition shares the film's name key")
	}
	if Key("Godzilla Minus One [Preto e Branco]", 940721) == Key("Godzilla Minus One", 940721) {
		t.Error("the black-and-white edition shares the film's TMDB key")
	}
	if Key("Godzilla Minus One [Preto e Branco] [L]", 0) != Key("Godzilla Minus One [Preto e Branco]", 0) {
		t.Error("the edition's own copies are one film")
	}
	keyOf, _ := Group([]store.VODTitle{movie(1, "Godzilla Minus One"), movie(2, "Godzilla Minus One [Preto e Branco]"),
		movie(3, "Godzilla Minus One [L]"), movie(4, "Godzilla Minus One [Preto e Branco] [L]")}, nil, nil)
	if keyOf[1] == keyOf[2] || keyOf[1] != keyOf[3] || keyOf[2] != keyOf[4] {
		t.Errorf("keys %q %q %q %q: the film and its black-and-white edition, two copies each", keyOf[1], keyOf[3], keyOf[2], keyOf[4])
	}
}
