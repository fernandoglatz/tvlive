package store

import (
	"testing"
	"time"
)

func movie(key, name, group string) VODEntry {
	return VODEntry{Kind: "movie", Key: key, Name: name, Group: group, Logo: "http://l/" + key, URL: "http://h/movie/" + key + ".mp4"}
}

func episode(key, series string, season, ep int, group string) VODEntry {
	return VODEntry{Kind: "series", Key: key, Name: series + " S0xE0x", Group: group, Logo: "http://l/" + key,
		URL: "http://h/series/" + key + ".mp4", Series: series, Season: season, Episode: ep}
}

func TestUpsertVODBuildsTheCatalog(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	v := s.Version()
	err := s.UpsertVOD(src.ID, []VODEntry{
		movie("1", "Terra Revolta", "Filmes | Lancamentos"),
		movie("2", "Duna", "Filmes | Lancamentos"),
		movie("1", "Terra Revolta", "Filmes | Nacionais"), // the same file in another category
		episode("10", "Percy Jackson", 1, 2, "Series | Netflix"),
		episode("11", "Percy Jackson", 1, 1, "Series | Netflix"),
		episode("12", "Percy Jackson", 0, 1, "Series | Netflix"),
		episode("10", "Percy Jackson", 1, 2, "Series | Kids"), // the same episode listed twice
		episode("20", "A Promessa", 1, 1, "Series | Novelas"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Version() != v {
		t.Error("the catalog must not make the TVs reload their channel list")
	}
	titles, cats, err := s.VODCatalog("movie")
	if err != nil {
		t.Fatal(err)
	}
	if len(titles) != 2 || titles[0].Name != "Terra Revolta" || titles[1].Name != "Duna" {
		t.Fatalf("movies = %+v", titles)
	}
	if len(cats) != 2 || cats[0].Name != "Filmes | Lancamentos" || len(cats[0].IDs) != 2 || cats[1].Name != "Filmes | Nacionais" ||
		len(cats[1].IDs) != 1 || cats[1].IDs[0] != titles[0].ID {
		t.Fatalf("categories = %+v", cats)
	}
	series, scats, _ := s.VODCatalog("series")
	if len(series) != 2 || series[0].Name != "Percy Jackson" || series[0].Logo != "http://l/11" {
		t.Fatalf("series = %+v (the poster is the first episode's)", series)
	}
	if len(scats) != 3 || scats[1].Name != "Series | Kids" {
		t.Errorf("series categories = %+v", scats)
	}
	eps, err := s.VODEpisodes(series[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 3 || eps[0].Season != 0 || eps[1].Season != 1 || eps[1].Episode != 1 || eps[2].Episode != 2 {
		t.Fatalf("episodes = %+v (by season, then episode)", eps)
	}
	got, err := s.VODEpisode(eps[2].ID)
	if err != nil || got.URL != "http://h/series/10.mp4" || got.TitleID != series[0].ID {
		t.Errorf("episode = %+v %v", got, err)
	}
	m, err := s.VODTitle(titles[0].ID)
	if err != nil || m.URL != "http://h/movie/1.mp4" || m.Kind != "movie" || m.SourceID != src.ID {
		t.Errorf("movie = %+v %v", m, err)
	}
}

func TestUpsertVODKeepsIDsAndMarksWhatLeft(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G"), movie("2", "B", "G"), episode("10", "S", 1, 1, "Series"), episode("11", "S", 1, 2, "Series")})
	before, _, _ := s.VODCatalog("movie")
	series, _, _ := s.VODCatalog("series")
	eps, _ := s.VODEpisodes(series[0].ID)
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A renamed", "G"), episode("11", "S", 1, 2, "Series")})
	after, cats, _ := s.VODCatalog("movie")
	if len(after) != 1 || after[0].ID != before[0].ID || after[0].Name != "A renamed" {
		t.Errorf("movies = %+v (same id, new name; B gone)", after)
	}
	if len(cats) != 1 || len(cats[0].IDs) != 1 {
		t.Errorf("categories = %+v", cats)
	}
	if _, err := s.VODTitle(before[1].ID); err != ErrNotFound {
		t.Errorf("a movie that left = %v, want ErrNotFound", err)
	}
	left, _ := s.VODEpisodes(series[0].ID)
	if len(left) != 1 || left[0].ID != eps[1].ID {
		t.Errorf("episodes = %+v", left)
	}
	s.UpsertVOD(src.ID, nil)
	if all, _, _ := s.VODCatalog("series"); len(all) != 0 {
		t.Errorf("a series with no episodes left = %+v", all)
	}
}

func TestVODDetailsAndProgress(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G"), episode("10", "S", 1, 1, "Series"), episode("11", "S", 1, 2, "Series")})
	movies, _, _ := s.VODCatalog("movie")
	id := movies[0].ID
	if _, _, ok, err := s.VODDetails(id); ok || err != nil {
		t.Errorf("no details yet: ok=%v err=%v", ok, err)
	}
	at := time.Unix(1000, 0)
	if err := s.SetVODDetails(id, true, `{"synopsis":"x"}`, at); err != nil {
		t.Fatal(err)
	}
	data, fetched, ok, _ := s.VODDetails(id)
	if !ok || data != `{"synopsis":"x"}` || !fetched.Equal(at) {
		t.Errorf("details = %q %v %v", data, fetched, ok)
	}

	series, _, _ := s.VODCatalog("series")
	eps, _ := s.VODEpisodes(series[0].ID)
	s.SetVODProgress("ana", VODProgress{Kind: "movie", ItemID: id, Position: 600, Duration: 6000, Updated: time.Unix(10, 0)})
	s.SetVODProgress("ana", VODProgress{Kind: "episode", ItemID: eps[0].ID, Position: 100, Duration: 1000, Updated: time.Unix(20, 0)})
	s.SetVODProgress("ana", VODProgress{Kind: "episode", ItemID: eps[1].ID, Position: 500, Duration: 1000, Updated: time.Unix(30, 0)})
	s.SetVODProgress("ana", VODProgress{Kind: "movie", ItemID: id, Position: 900, Duration: 6000, Updated: time.Unix(40, 0)})
	got, err := s.VODProgressOf("ana", "movie")
	if err != nil || got[id].Position != 900 || len(got) != 1 {
		t.Errorf("movie progress = %+v %v", got, err)
	}
	if bob, _ := s.VODProgressOf("bob", "movie"); len(bob) != 0 {
		t.Errorf("another account = %+v", bob)
	}
	last, err := s.LastEpisodes("ana")
	if err != nil || last[series[0].ID].ItemID != eps[1].ID || last[series[0].ID].Position != 500 {
		t.Errorf("last episode per series = %+v %v", last, err)
	}
}

func TestUpsertVODInBatchesGivesTheSameCatalog(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	var es []VODEntry
	for i := 0; i < 25; i++ {
		es = append(es, movie(string(rune('a'+i)), "M"+string(rune('a'+i)), "G"), episode("e"+string(rune('a'+i)), "S", 1, i+1, "Series"))
	}
	old := vodBatch
	vodBatch = 7 // several transactions
	defer func() { vodBatch = old }()
	if err := s.UpsertVOD(src.ID, es); err != nil {
		t.Fatal(err)
	}
	movies, cats, _ := s.VODCatalog("movie")
	series, _, _ := s.VODCatalog("series")
	eps, _ := s.VODEpisodes(series[0].ID)
	if len(movies) != 25 || len(cats) != 1 || len(cats[0].IDs) != 25 || len(series) != 1 || len(eps) != 25 || series[0].Logo != "http://l/ea" {
		t.Errorf("movies=%d cats=%+v series=%+v episodes=%d", len(movies), len(cats), series, len(eps))
	}
}

func TestVODVersionChangesWithTheCatalog(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	v := s.VODVersion()
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "G")})
	if s.VODVersion() == v {
		t.Error("a stored catalog has a new version (searches rebuild their index)")
	}
}

func TestVODMediaIsRememberedPerFileAndSurvivesRefreshes(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	es := []VODEntry{movie("1", "A", "G"), episode("10", "S", 1, 1, "Series")}
	s.UpsertVOD(src.ID, es)
	movies, _, _ := s.VODCatalog("movie")
	series, _, _ := s.VODCatalog("series")
	eps, _ := s.VODEpisodes(series[0].ID)
	if err := s.SetVODMedia("movie", movies[0].ID, "h264", 4580); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODMedia("episode", eps[0].ID, "hevc", 2400); err != nil {
		t.Fatal(err)
	}
	s.UpsertVOD(src.ID, es) // a refresh keeps what was learnt
	m, _ := s.VODTitle(movies[0].ID)
	e, _ := s.VODEpisode(eps[0].ID)
	if m.Codec != "h264" || m.Length != 4580 || e.Codec != "hevc" || e.Length != 2400 {
		t.Errorf("movie %q %v, episode %q %v", m.Codec, m.Length, e.Codec, e.Length)
	}
	if err := s.SetVODMedia("song", 1, "x", 1); err == nil {
		t.Error("an unknown kind is refused")
	}
}
