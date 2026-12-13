package store

import (
	"testing"
	"time"
)

func movieIDs(t *testing.T, s *Store) map[string]int64 {
	t.Helper()
	titles, _, err := s.VODCatalog("movie")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, m := range titles {
		out[m.Key] = m.ID
	}
	return out
}

func TestProviderTMDBIDsAreStoredOnMoviesAndDetailsFillTheRest(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertVOD(src.ID, []VODEntry{
		{Kind: "movie", Key: "m1", Name: "Duna", Group: "G", URL: "http://h/movie/u/p/449740.mp4"},
		{Kind: "movie", Key: "m2", Name: "Duna 4K", Group: "G", URL: "http://h/movie/u/p/449741.mp4"},
		{Kind: "movie", Key: "m3", Name: "Alien", Group: "G", URL: "http://h/movie/u/p/1.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProviderDates(src.ID, ProviderDates{MovieTMDB: map[string]int64{"449740": 438631, "449741": 438631}}); err != nil {
		t.Fatal(err)
	}
	ids := movieIDs(t, s)
	if err := s.SetVODDetails(ids["m3"], true, `{"found":true,"tmdbId":348}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.MovieTMDBIDs()
	if err != nil {
		t.Fatal(err)
	}
	if got[ids["m1"]] != 438631 || got[ids["m2"]] != 438631 || got[ids["m3"]] != 348 {
		t.Errorf("tmdb ids = %v (panel for m1, m2; details for m3)", got)
	}
	// A later sync without the id keeps it.
	if err := s.SetProviderDates(src.ID, ProviderDates{MovieTMDB: map[string]int64{}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.MovieTMDBIDs(); got[ids["m1"]] != 438631 {
		t.Errorf("an id not given again was lost: %v", got)
	}
}

func TestCopyPicksPerAccountAndFilm(t *testing.T) {
	s := openTemp(t)
	if err := s.SetVODCopyPick("ana@x", "t:438631", 12); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODCopyPick("ana@x", "t:438631", 13); err != nil { // changed
		t.Fatal(err)
	}
	if err := s.SetVODCopyPick("bob@x", "t:438631", 14); err != nil {
		t.Fatal(err)
	}
	ana, err := s.VODCopyPicks("ana@x")
	if err != nil || len(ana) != 1 || ana["t:438631"] != 13 {
		t.Errorf("ana = %v %v", ana, err)
	}
	if none, _ := s.VODCopyPicks("carla@x"); len(none) != 0 {
		t.Errorf("carla = %v", none)
	}
}

// 2026-12-10: a title the guide had nothing for keeps empty details; json_extract failed
// on them ("malformed JSON") and the movie catalog answered 500.
func TestMovieTMDBIDsSkipDetailsThatAreNotJSON(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertVOD(src.ID, []VODEntry{{Kind: "movie", Key: "m1", Name: "Nada", Group: "G", URL: "http://h/movie/u/p/1.mp4"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODDetails(movieIDs(t, s)["m1"], false, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := s.MovieTMDBIDs(); err != nil || len(got) != 0 {
		t.Errorf("MovieTMDBIDs = %v, %v; want none and no error", got, err)
	}
}
