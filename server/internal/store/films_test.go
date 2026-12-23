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

func TestMovieDatesGiveTheUploadAndTheReleaseYear(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertVOD(src.ID, []VODEntry{
		{Kind: "movie", Key: "m1", Name: "Godzilla II", Group: "G", URL: "http://h/movie/u/p/63449.mp4"},
		{Kind: "movie", Key: "m2", Name: "Godzilla II [4K]", Group: "G", URL: "http://h/movie/u/p/2278.mp4"},
		{Kind: "movie", Key: "m3", Name: "Duna", Group: "G", URL: "http://h/movie/u/p/1.mp4"},
		{Kind: "movie", Key: "m4", Name: "Nada", Group: "G", URL: "http://h/movie/u/p/2.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProviderDates(src.ID, ProviderDates{Movies: map[string]int64{"63449": 1617454492, "2278": 1588959681}}); err != nil {
		t.Fatal(err)
	}
	ids := movieIDs(t, s)
	if err := s.SetVODDetails(ids["m1"], true, `{"found":true,"tmdbId":373571,"released":"29/05/2019"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODDetails(ids["m3"], true, `{"found":true,"released":"21 de Outubro de 2021"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.MovieDates()
	if err != nil {
		t.Fatal(err)
	}
	if d := got[ids["m1"]]; d.Added != 1617454492 || d.Released != 2019 {
		t.Errorf("Godzilla II = %+v", d)
	}
	if d := got[ids["m2"]]; d.Added != 1588959681 || d.Released != 0 {
		t.Errorf("its 4K (no details) = %+v", d)
	}
	if d := got[ids["m3"]]; d.Released != 2021 {
		t.Errorf("the guide's long date = %+v", d)
	}
	if _, ok := got[ids["m4"]]; ok {
		t.Error("nothing known: left out")
	}
}
