package store

import (
	"testing"
	"time"
)

func TestVODFavoritesPerAccountByNameAndKind(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertVOD(src.ID, []VODEntry{movie("1", "Terra Revolta", "G"), movie("2", "Duna", "G"),
		episode("10", "Dark", 1, 1, "Series")}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := s.VODCatalog("movie")
	series, _, _ := s.VODCatalog("series")
	terra, duna, dark := movies[0].ID, movies[1].ID, series[0].ID
	v := s.Version()
	for _, id := range []int64{terra, duna} {
		if err := s.SetVODFavorite("ana@x", "movie", id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetVODFavorite("ana@x", "series", dark, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODFavorite("ana@x", "movie", duna, true); err != nil {
		t.Errorf("starring twice = %v, want nil", err)
	}
	if s.Version() == v {
		t.Error("a favorite must make the account's TVs reload (as channel favorites do)")
	}
	got, err := s.VODFavorites("ana@x", "movie")
	if err != nil || len(got) != 2 || got[0].Name != "Duna" || got[1].Name != "Terra Revolta" || got[0].Logo != "http://l/2" {
		t.Fatalf("movies = %+v %v (by name, with the poster)", got, err)
	}
	if got, _ := s.VODFavorites("ana@x", "series"); len(got) != 1 || got[0].ID != dark {
		t.Errorf("series = %+v", got)
	}
	if got, _ := s.VODFavorites("bia@x", "movie"); len(got) != 0 {
		t.Errorf("another account's = %+v, want none", got)
	}
	if err := s.SetVODFavorite("ana@x", "movie", terra, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.VODFavorites("ana@x", "movie"); len(got) != 1 || got[0].ID != duna {
		t.Errorf("after unstarring = %+v", got)
	}
}

func TestVODFavoriteRefusesUnknownTitlesAndHidesGoneOnes(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G"), movie("2", "B", "G")})
	movies, _, _ := s.VODCatalog("movie")
	if err := s.SetVODFavorite("ana@x", "movie", 99999, true); err != ErrNotFound {
		t.Errorf("an unknown title = %v, want ErrNotFound", err)
	}
	if err := s.SetVODFavorite("ana@x", "series", movies[0].ID, true); err != ErrNotFound {
		t.Errorf("a movie starred as a series = %v, want ErrNotFound", err)
	}
	if err := s.SetVODFavorite("ana@x", "episode", movies[0].ID, true); err != ErrNotFound {
		t.Errorf("an unknown kind = %v, want ErrNotFound", err)
	}
	s.SetVODFavorite("ana@x", "movie", movies[1].ID, true)
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G")}) // B leaves the playlist
	if got, _ := s.VODFavorites("ana@x", "movie"); len(got) != 0 {
		t.Errorf("a title gone from the playlist = %+v, want none", got)
	}
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G"), movie("2", "B", "G")}) // and comes back
	if got, _ := s.VODFavorites("ana@x", "movie"); len(got) != 1 {
		t.Errorf("back in the playlist = %+v, want it starred again", got)
	}
}

func TestVODTMDBIDsFromKeptDetails(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "Duna 4K", "G"), movie("2", "Duna FHD", "G"), movie("3", "Sem", "G")})
	movies, _, _ := s.VODCatalog("movie")
	now := time.Now()
	s.SetVODDetails(movies[0].ID, true, `{"tmdbId":438631}`, now)
	s.SetVODDetails(movies[1].ID, true, `{"tmdbId":438631}`, now)
	s.SetVODDetails(movies[2].ID, true, `{"synopsis":"no id"}`, now)
	got, err := s.VODTMDBIDs()
	if err != nil || len(got["movie"]) != 1 || got["movie"][438631] == 0 || len(got["series"]) != 0 {
		t.Errorf("ids = %v %v", got, err)
	}
}
