package web

import (
	"net/http"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func TestTVVODFavoritesStarListAndHideBlocked(t *testing.T) {
	e, sala, quarto, _ := blockedEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "vod", URL: "http://v"})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "Filmes | Drama", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Proibido", Group: "Filmes | Adultos", URL: "http://f/2.mp4"},
	})
	movies, _, _ := e.s.VODCatalog("movie")
	duna, proibido := movies[0].ID, movies[1].ID
	if rec := e.do(http.MethodGet, "/api/tv/vod/favorites", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.tvPost(quarto, "/api/tv/vod/favorite", `{"kind":"episode","id":1,"favorite":true}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad kind = %d", rec.Code)
	}
	if rec := e.tvPost(quarto, "/api/tv/vod/favorite", `{"kind":"series","id":`+itoa(duna)+`,"favorite":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("a movie as a series = %d", rec.Code)
	}
	for _, id := range []int64{duna, proibido} {
		if rec := e.tvPost(quarto, "/api/tv/vod/favorite", `{"kind":"movie","id":`+itoa(id)+`,"favorite":true}`); rec.Code != http.StatusNoContent {
			t.Fatalf("star = %d %s", rec.Code, rec.Body)
		}
	}
	var got searchJSON
	decodeJSON(t, e.tvGet(quarto, "/api/tv/vod/favorites", nil), &got)
	if len(got.Movies) != 2 || got.Movies[0].Name != "Duna" || len(got.Series) != 0 {
		t.Errorf("quarto's favorites = %+v", got)
	}
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Movies["Filmes | Adultos"] = true
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	got = searchJSON{}
	decodeJSON(t, e.tvGet(sala, "/api/tv/vod/favorites", nil), &got)
	if len(got.Movies) != 1 || got.Movies[0].ID != duna {
		t.Errorf("sala's favorites = %+v (the blocked one hidden; same account)", got)
	}
	if rec := e.tvPost(sala, "/api/tv/vod/favorite", `{"kind":"movie","id":`+itoa(proibido)+`,"favorite":false}`); rec.Code != http.StatusNotFound {
		t.Errorf("a blocked title from sala = %d", rec.Code)
	}
}
