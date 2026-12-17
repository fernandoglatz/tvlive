package channels

import (
	"reflect"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func TestCategoryFromThePlaylistGroup(t *testing.T) {
	for group, want := range map[string]string{
		"Canais | ESPN":                       "Esportes",
		"Canais | SporTV":                     "Esportes",
		"Canais | Premiere":                   "Esportes",
		"Canais | DAZN":                       "Esportes",
		"Canais | Formula 1":                  "Esportes",
		"Canais | Copinhas e Estaduais  2026": "Esportes",
		"Canais | Jogos & Eventos":            "Esportes",
		"Canais | Globo Sul":                  "Abertos",
		"Canais | Record":                     "Abertos",
		"Canais | Abertos":                    "Abertos",
		"Canais | Notícias":                   "Notícias",
		"Canais | HBO Max":                    "Filmes e Séries",
		"Canais | Telecine":                   "Filmes e Séries",
		"Canais | Disney Plus":                "Filmes e Séries",
		"Canais | Series [24H]":               "24 horas",
		"Canais | 24 Horas":                   "24 horas",
		"Canais | Kids [24H]":                 "Infantil",
		"Canais | Infantis":                   "Infantil",
		"Canais | Documentários":              "Documentários",
		"Canais | Musicas [24H]":              "Música",
		"Canais | Art & Music":                "Música",
		"Canais | A Fazenda 18":               "Variedades",
		"Canais | Religiosos":                 "Religiosos",
		"Canais | Legendados":                 "Legendados",
	} {
		if got := Category(group, "Qualquer", nil); got != want {
			t.Errorf("%q = %q, want %q", group, got, want)
		}
	}
}

func TestCategoryKeepsCountriesAndUnknownGroups(t *testing.T) {
	sports := map[string]int{"Esportivo": 9}
	for _, c := range []struct{ group, name string }{
		{"Canais | Estados Unidos", "ESPN US"}, // a country's channels stay in their country, whatever they are
		{"Canais |  Turquia", "TRT Spor"},
		{"Canais | Reino Unido", "Sky Sports News"},
	} {
		if got := Category(c.group, c.name, sports); got != "" {
			t.Errorf("%q / %q = %q, want its own group", c.group, c.name, got)
		}
	}
	for _, c := range []struct{ group, name string }{{"Suporte Core", "Suporte"}, {"Canais | 4K", "Canal Qualquer 4K"}} {
		if got := Category(c.group, c.name, nil); got != "" {
			t.Errorf("nothing says what %q is = %q", c.name, got)
		}
	}
}

func TestCategoryFromTheNameThenTheGuide(t *testing.T) {
	if got := Category("Canais | 4K", "ESPN 4K", nil); got != "Esportes" {
		t.Errorf("by name = %q", got)
	}
	if got := Category("Canais | Variedades", "ESPN", nil); got != "Variedades" {
		t.Errorf("the group comes first = %q", got)
	}
	guide := map[string]int{"Desenho": 30, "Diversos": 50, "Infantil": 10}
	if got := Category("Canais | 4K", "Canal Estranho", guide); got != "Infantil" {
		t.Errorf("by the guide (unmapped categories aside) = %q", got)
	}
	if got := Category("Canais | 4K", "Canal Estranho", map[string]int{"Diversos": 5}); got != "" {
		t.Errorf("only unmapped categories = %q", got)
	}
}

func TestSmartGroupsRegroupAndOrderTheChannels(t *testing.T) {
	chs := []store.Channel{
		{ID: 1, Name: "Câmera", Kind: "camera", Group: "Câmeras", Position: 1},
		{ID: 2, Name: "Globo RJ", Kind: "stream", SourceID: 2, Group: "Canais | Globo Sudeste", OriginalGroup: "Canais | Globo Sudeste", Position: 2},
		{ID: 3, Name: "ESPN", Kind: "stream", SourceID: 2, Group: "Canais | ESPN", OriginalGroup: "Canais | ESPN", Position: 3},
		{ID: 4, Name: "CNN US", Kind: "stream", SourceID: 2, Group: "Canais | Estados Unidos", OriginalGroup: "Canais | Estados Unidos", Position: 4},
		{ID: 5, Name: "SBT", Kind: "stream", SourceID: 2, Group: "Canais | SBT", OriginalGroup: "Canais | SBT", Position: 5},
		{ID: 6, Name: "Meu", Kind: "stream", SourceID: 2, Group: "Favoritos da casa", OriginalGroup: "Canais | ESPN", CustomGroup: "Favoritos da casa", Position: 6},
		{ID: 7, Name: "89 FM", Kind: "stream", SourceID: 2, Group: "RADIOS", OriginalGroup: "RADIOS", Position: 7},
		{ID: 8, Name: "SporTV", Kind: "stream", SourceID: 2, Group: "Canais | SporTV", OriginalGroup: "Canais | SporTV", Position: 8},
		{ID: 9, Name: "Outra", Kind: "stream", SourceID: 3, Group: "Canais | ESPN", OriginalGroup: "Canais | ESPN", Position: 9},
	}
	smart := func(c store.Channel) bool { return c.SourceID == 2 }
	got := SmartGroups(chs, smart, nil, nil)
	var order []int64
	groups := map[int64]string{}
	for _, c := range got {
		order = append(order, c.ID)
		groups[c.ID] = c.Group
	}
	// The categories, in their order (Abertos, Esportes), where the first regrouped channel was
	// (the cameras before it keep their numbers); then the rest in the playlist's order.
	if want := []int64{1, 2, 5, 3, 8, 4, 6, 7, 9}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	for id, want := range map[int64]string{2: "Abertos", 5: "Abertos", 3: "Esportes", 8: "Esportes", 1: "Câmeras",
		4: "Canais | Estados Unidos", 6: "Favoritos da casa", 7: "RADIOS", 9: "Canais | ESPN"} {
		if groups[id] != want {
			t.Errorf("channel %d group = %q, want %q", id, groups[id], want)
		}
	}
	if chs[1].Group != "Canais | Globo Sudeste" {
		t.Error("the caller's channels are left as they were")
	}
	if got := SmartGroups(chs, func(store.Channel) bool { return false }, nil, nil); !reflect.DeepEqual(got, chs) {
		t.Error("no playlist with the flag: the list as it was")
	}
}

// Inside a category: the channels the guide knows first, then by name as people read it
// (quality tags aside: SPORTV before SPORTV 2; ESPN 2 before ESPN 10); other groups keep the
// playlist's order.
func TestSmartGroupsOrderInsideACategory(t *testing.T) {
	ch := func(id int64, name, group string) store.Channel {
		return store.Channel{ID: id, Name: name, OriginalName: name, Kind: "stream", SourceID: 2, Group: group, OriginalGroup: group}
	}
	chs := []store.Channel{
		ch(1, "SPORTV 2 [FHD]", "Canais | SporTV"),
		ch(2, "ESPN 2 [FHD]", "Canais | ESPN"),
		ch(3, "CNN US", "Canais | Estados Unidos"),
		ch(4, "Fox US 2", "Canais | Estados Unidos"),
		ch(5, "SPORTV [FHD]", "Canais | SporTV"),
		ch(6, "ESPN 10", "Canais | ESPN"),
		ch(7, "ESPN 1 [FHD]", "Canais | ESPN"),
		ch(8, "Fox US 1", "Canais | Estados Unidos"),
	}
	known := func(c store.Channel) bool { return c.ID == 7 || c.ID == 5 } // the guide has these
	got := SmartGroups(chs, func(store.Channel) bool { return true }, nil, known)
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	want := []string{"ESPN 1 [FHD]", "SPORTV [FHD]", "ESPN 2 [FHD]", "ESPN 10", "SPORTV 2 [FHD]", "CNN US", "Fox US 2", "Fox US 1"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("order = %q\nwant    %q", names, want)
	}
}
