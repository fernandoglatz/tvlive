package web

import (
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// A playlist with "Agrupar canais por categoria" on: the TVs see its channels by what they
// are (ESPN and SporTV in Esportes, Globo and SBT in Abertos), the categories first, numbered
// in that order; a restriction by the playlist's group still applies; off: as listed.
func TestSmartGroupsOnTheTVs(t *testing.T) {
	e := newEnv(t)
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "e", Name: "ESPN", Group: "Canais | ESPN", Kind: "stream", StreamRef: "http://iptv/e"},
		{Key: "g", Name: "Globo RJ", Group: "Canais | Globo Sudeste", Kind: "stream", StreamRef: "http://iptv/g"},
		{Key: "u", Name: "CNN US", Group: "Canais | Estados Unidos", Kind: "stream", StreamRef: "http://iptv/u"},
		{Key: "s", Name: "SporTV", Group: "Canais | SporTV", Kind: "stream", StreamRef: "http://iptv/s"},
		{Key: "b", Name: "SBT", Group: "Canais | SBT", Kind: "stream", StreamRef: "http://iptv/b"},
		{Key: "x", Name: "Canal X", Group: "Canais | Adultos", Kind: "stream", StreamRef: "http://iptv/x"},
	})
	var all []int64
	for _, c := range mustList(t, e.s) {
		all = append(all, c.ID)
	}
	e.s.SetChannelsHidden(all, false)
	sala := e.pairTVAs("ana@example.com", "Sala")
	e.s.SetTVBlocks(tvID(t, e, "Sala"), store.Blocks{Groups: map[string]bool{"Canais | SBT": true}})

	list := func() (names, groups []string) {
		var got []struct {
			Number      int
			Name, Group string
		}
		decodeJSON(t, e.tvGet(sala, "/api/tv/channels", nil), &got)
		for i, c := range got {
			if c.Number != i+1 {
				t.Errorf("%s is number %d at %d", c.Name, c.Number, i+1)
			}
			names, groups = append(names, c.Name), append(groups, c.Group)
		}
		return
	}
	names, groups := list()
	if want := "ESPN,Globo RJ,CNN US,SporTV,Canal X"; join(names) != want {
		t.Errorf("off: %s, want %s", join(names), want)
	}
	if groups[0] != "Canais | ESPN" {
		t.Errorf("off: the playlist's groups, got %v", groups)
	}

	iptv.SmartGroups = true
	if err := e.s.UpdateSource(iptv); err != nil {
		t.Fatal(err)
	}
	names, groups = list()
	if want := "Globo RJ,ESPN,SporTV,CNN US,Canal X"; join(names) != want {
		t.Errorf("on: %s, want %s (Abertos, Esportes, then the rest; SBT still blocked)", join(names), want)
	}
	if want := "Abertos,Esportes,Esportes,Canais | Estados Unidos,Canais | Adultos"; join(groups) != want {
		t.Errorf("on: groups %s, want %s", join(groups), want)
	}
}

func join(xs []string) string { return strings.Join(xs, ",") }
