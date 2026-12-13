package web

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

type otherVODJSON struct {
	TV, Channel     string
	Online, Playing bool
	ChannelID       int64
	VOD             *struct {
		Kind, Name, Logo string
		ID               int64
	}
}

func tvNamed(t *testing.T, e *env, name string) store.TV {
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == name {
			return tv
		}
	}
	t.Fatalf("no TV %q", name)
	return store.TV{}
}

// 2026-12-13: Outras TVs left out the TVs playing (or last on) a movie or an episode:
// their negative presence ids were looked up among the channels and blanked.
func TestOtherTVsShowTheMovieOrSeriesTheyPlay(t *testing.T) {
	e, sala, _, _, _, _ := twoTVs(t)
	e.vodCatalog("http://files") // movies Terra Revolta, Duna; series Dark
	e.pairTVAs("ana@example.com", "Cozinha")
	e.srv.Presence.Now = func() time.Time { return time.Now() }
	movies, _, _ := e.s.VODCatalog("movie")
	series, _, _ := e.s.VODCatalog("series")
	duna := movies[1]
	dark := series[0]
	eps, _ := e.s.VODEpisodes(dark.ID)
	duna_, err := e.srv.vodItemOf("movie", duna.ID)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := e.srv.vodItemOf("episode", eps[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.played(tvNamed(t, e, "Quarto"), vodPlaying(duna_))
	e.srv.played(tvNamed(t, e, "Cozinha"), vodPlaying(ep))

	get := func() map[string]otherVODJSON {
		rec := e.do(http.MethodGet, "/api/tv/others", "", map[string]string{"Authorization": "Bearer " + sala})
		if rec.Code != http.StatusOK {
			t.Fatalf("others = %d", rec.Code)
		}
		var list []otherVODJSON
		json.Unmarshal(rec.Body.Bytes(), &list)
		out := map[string]otherVODJSON{}
		for _, o := range list {
			out[o.TV] = o
		}
		return out
	}
	got := get()
	q := got["Quarto"]
	if !q.Playing || q.ChannelID != 0 || q.VOD == nil || q.VOD.Kind != "movie" || q.VOD.ID != duna.ID || q.VOD.Name != "Duna" ||
		q.VOD.Logo != "http://l/2" || q.Channel != "Duna" {
		t.Errorf("Quarto = %+v %+v (its movie, to open)", q, q.VOD)
	}
	c := got["Cozinha"]
	if !c.Playing || c.VOD == nil || c.VOD.Kind != "series" || c.VOD.ID != dark.ID || c.VOD.Name != "Dark" || c.Channel != ep.Name || c.Channel == "" {
		t.Errorf("Cozinha = %+v %+v (its series, the episode as the line)", c, c.VOD)
	}

	// Off: what they played last, the same way.
	e.srv.Presence.Now = func() time.Time { return time.Now().Add(time.Minute) }
	got = get()
	if q := got["Quarto"]; q.Online || q.Playing || q.VOD == nil || q.VOD.ID != duna.ID {
		t.Errorf("Quarto off = %+v %+v", q, q.VOD)
	}

	// Blocked for the TV asking: not offered.
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Movies = map[string]bool{"Filmes | Ação": true}
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	got = get()
	if q := got["Quarto"]; q.VOD != nil || q.Channel != "" {
		t.Errorf("a movie blocked here = %+v %+v (listed as nothing)", q, q.VOD)
	}
}
