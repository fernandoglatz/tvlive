package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestVODCastsListsKeptCastsOfPresentTitles(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	entries := []VODEntry{
		{Kind: "movie", Key: "m1", Name: "Duna", Group: "G", URL: "http://h/movie/u/p/1.mp4"},
		{Kind: "movie", Key: "m2", Name: "Alien", Group: "G", URL: "http://h/movie/u/p/2.mp4"},
		{Kind: "movie", Key: "m3", Name: "Nada", Group: "G", URL: "http://h/movie/u/p/3.mp4"},
		{Kind: "movie", Key: "m4", Name: "Antigo", Group: "G", URL: "http://h/movie/u/p/4.mp4"},
		{Kind: "movie", Key: "m5", Name: "Sem elenco", Group: "G", URL: "http://h/movie/u/p/5.mp4"},
	}
	if err := s.UpsertVOD(src.ID, entries); err != nil {
		t.Fatal(err)
	}
	ids := movieIDs(t, s)
	at := time.Now()
	for key, data := range map[string]string{
		"m1": `{"tmdbId":438631,"people":[{"id":1190668,"name":"Timothée Chalamet","photo":"p.jpg"}]}`,
		"m2": `{"tmdbId":348,"people":[]}`, // a cast TMDB did not have
		"m4": `{"people":[{"id":5,"name":"Gone"}]}`,
		"m5": `{"synopsis":"from the guide"}`, // no people at all
	} {
		if err := s.SetVODDetails(ids[key], true, data, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetVODDetails(ids["m3"], false, "", at); err != nil { // nothing found: not JSON
		t.Fatal(err)
	}
	// m4 leaves the playlist: its cast no longer counts.
	if err := s.UpsertVOD(src.ID, entries[:3]); err != nil {
		t.Fatal(err)
	}

	got, err := s.VODCasts()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TitleID != ids["m1"] || got[0].Kind != "movie" {
		t.Fatalf("casts = %+v, want only Duna's", got)
	}
	var people []struct {
		ID   int64
		Name string
	}
	if err := json.Unmarshal([]byte(got[0].People), &people); err != nil || len(people) != 1 || people[0].ID != 1190668 {
		t.Errorf("people = %s (%v)", got[0].People, err)
	}
}

func TestVODCastsWithNothingKept(t *testing.T) {
	s := openTemp(t)
	got, err := s.VODCasts()
	if err != nil || len(got) != 0 {
		t.Errorf("casts = %v, %v; want none and no error", got, err)
	}
}
