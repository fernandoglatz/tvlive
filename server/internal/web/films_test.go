package web

import (
	"net/http"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// oppenheimer stores a film in four copies over two categories (the 4K one in its own),
// plus another film; returns the movie ids by name.
func (e *env) oppenheimer() map[string]int64 {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	if err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Oppenheimer [L]", Group: "Filmes | Drama", Logo: "http://l/1", URL: "http://f/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Oppenheimer", Group: "Filmes | Drama", Logo: "http://l/2", URL: "http://f/2.mp4"},
		{Kind: "movie", Key: "3", Name: "Oppenheimer 4K [HDR]", Group: "Filmes | 4K", Logo: "http://l/3", URL: "http://f/3.mp4"},
		{Kind: "movie", Key: "4", Name: "Oppenheimer 4K [L]", Group: "Filmes | 4K", Logo: "http://l/4", URL: "http://f/4.mp4"},
		{Kind: "movie", Key: "5", Name: "Alien", Group: "Filmes | Drama", URL: "http://f/5.mp4"},
	}); err != nil {
		e.t.Fatal(err)
	}
	movies, _, _ := e.s.VODCatalog("movie")
	ids := map[string]int64{}
	for _, m := range movies {
		ids[m.Name] = m.ID
	}
	return ids
}

func TestCatalogShowsAFilmOncePerCategoryOnItsBestCopy(t *testing.T) {
	e := newEnv(t)
	ids := e.oppenheimer()
	ana := e.pairTVAs("ana@example.com", "Sala")
	e.tvPost(ana, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(ids["Oppenheimer [L]"])+`,"position":600,"duration":6000}`)
	var got catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &got)
	names := map[int64]string{}
	progress := map[int64]float64{}
	for _, m := range got.Titles {
		names[m.ID] = m.Name
		progress[m.ID] = m.Progress
	}
	best := ids["Oppenheimer 4K [HDR]"]
	if len(got.Titles) != 2 || names[best] != "Oppenheimer" || names[ids["Alien"]] != "Alien" {
		t.Fatalf("titles = %+v, want Oppenheimer once (its 4K dubbed copy, named without tags) and Alien", got.Titles)
	}
	if progress[best] != 0.1 {
		t.Errorf("the film's progress = %v, want 0.1 (watched on another copy)", progress[best])
	}
	for _, c := range got.Categories {
		if len(c.IDs) == 0 || c.IDs[0] != best && c.Name != "Drama" {
			continue
		}
		n := 0
		for _, id := range c.IDs {
			if id == best {
				n++
			}
		}
		if n != 1 {
			t.Errorf("category %q lists Oppenheimer %d times: %v", c.Name, n, c.IDs)
		}
	}
	if len(got.Categories) != 2 {
		t.Errorf("categories = %+v, want Drama and 4K (the film in both)", got.Categories)
	}
}

type copiesJSON struct {
	Copy   int64
	Copies []struct {
		ID                  int64
		UHD, HDR, Subtitled bool
		Progress            float64
	}
}

func TestVODCopiesRankedWithThePickOrTheOneInProgress(t *testing.T) {
	e := newEnv(t)
	ids := e.oppenheimer()
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got copiesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/copies?id="+itoa(ids["Oppenheimer [L]"]), nil), &got)
	want := []int64{ids["Oppenheimer 4K [HDR]"], ids["Oppenheimer"], ids["Oppenheimer 4K [L]"], ids["Oppenheimer [L]"]}
	if len(got.Copies) != 4 {
		t.Fatalf("copies = %+v", got.Copies)
	}
	for i, c := range got.Copies {
		if c.ID != want[i] {
			t.Errorf("copy %d = %d, want %d (4K dubbed, HD dubbed, 4K subtitled, HD subtitled)", i, c.ID, want[i])
		}
	}
	if !got.Copies[0].UHD || !got.Copies[0].HDR || got.Copies[0].Subtitled || !got.Copies[3].Subtitled || got.Copies[1].UHD {
		t.Errorf("tags = %+v", got.Copies)
	}
	if got.Copy != want[0] {
		t.Errorf("plays %d, want the best copy %d", got.Copy, want[0])
	}
	// Watching the HD dubbed copy halfway: that one plays (to continue it).
	e.tvPost(ana, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(ids["Oppenheimer"])+`,"position":3000,"duration":6000}`)
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/copies?id="+itoa(want[0]), nil), &got)
	if got.Copy != ids["Oppenheimer"] || got.Copies[1].Progress != 0.5 {
		t.Errorf("in progress: plays %d (progress %v), want %d", got.Copy, got.Copies[1].Progress, ids["Oppenheimer"])
	}
	// A pick wins.
	if rec := e.tvPost(ana, "/api/tv/vod/copy", `{"id":`+itoa(want[0])+`,"copyId":`+itoa(want[2])+`}`); rec.Code != http.StatusNoContent {
		t.Fatalf("pick = %d %s", rec.Code, rec.Body)
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/copies?id="+itoa(ids["Oppenheimer [L]"]), nil), &got)
	if got.Copy != want[2] {
		t.Errorf("after the pick plays %d, want %d", got.Copy, want[2])
	}
	if rec := e.tvPost(ana, "/api/tv/vod/copy", `{"id":`+itoa(want[0])+`,"copyId":`+itoa(ids["Alien"])+`}`); rec.Code != http.StatusNotFound {
		t.Errorf("another film as copy = %d, want 404", rec.Code)
	}
	bob := e.pairTVAs("bob@example.com", "Bob")
	decodeJSON(t, e.tvGet(bob, "/api/tv/vod/copies?id="+itoa(want[0]), nil), &got)
	if got.Copy != want[0] {
		t.Errorf("another account plays %d, want the best %d", got.Copy, want[0])
	}
}

func TestSearchShowsAFilmOnce(t *testing.T) {
	e := newEnv(t)
	ids := e.oppenheimer()
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got struct {
		Movies []struct {
			ID   int64
			Name string
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=oppen", nil), &got)
	if len(got.Movies) != 1 || got.Movies[0].ID != ids["Oppenheimer 4K [HDR]"] || got.Movies[0].Name != "Oppenheimer" {
		t.Errorf("search = %+v, want the film once", got.Movies)
	}
}

func TestInfoCountsCountEachOnce(t *testing.T) {
	e := newEnv(t)
	e.oppenheimer()
	e.cnnLinked() // CNN in 4K and FHD (one channel), CNN Money
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got struct{ Channels, Movies int }
	decodeJSON(t, e.tvGet(ana, "/api/tv/info/counts", nil), &got)
	if got.Movies != 2 || got.Channels != 2 {
		t.Errorf("counts = %+v, want 2 movies (Oppenheimer once, Alien) and 2 channels (CNN once, Money)", got)
	}
}

func TestNewsShowsAFilmOnce(t *testing.T) {
	e := newEnv(t)
	ids := e.oppenheimer()
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got newsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/news", nil), &got)
	names := map[int64]string{}
	for _, m := range got.Movies {
		names[m.ID] = m.Name
	}
	if len(got.Movies) != 2 || names[ids["Oppenheimer 4K [HDR]"]] != "Oppenheimer" || names[ids["Alien"]] != "Alien" {
		t.Errorf("news movies = %+v, want Oppenheimer once (its best copy) and Alien", got.Movies)
	}
}

// A film uploaded twice (the same kind of copy twice): the newer one first, the older one
// marked so the TV can say "outra versão" (a remake sharing the name stays reachable).
func TestVODCopiesMarkAnOlderUploadOfTheSameKind(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	if err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1200", Name: "Turbo", Group: "Filmes | Animação", URL: "http://f/1200.mp4"},
		{Kind: "movie", Key: "380000", Name: "Turbo [L]", Group: "Filmes | Animação", URL: "http://f/380000.mp4"},
		{Kind: "movie", Key: "380001", Name: "Turbo", Group: "Filmes | Lançamentos", URL: "http://f/380001.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := e.s.VODCatalog("movie")
	byKey := map[string]int64{}
	for _, m := range movies {
		byKey[m.Key] = m.ID
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got struct {
		Copies []struct {
			ID               int64
			Subtitled, Older bool
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/copies?id="+itoa(byKey["1200"]), nil), &got)
	if len(got.Copies) != 3 || got.Copies[0].ID != byKey["380001"] || got.Copies[1].ID != byKey["1200"] || !got.Copies[2].Subtitled {
		t.Fatalf("copies = %+v", got.Copies)
	}
	if got.Copies[0].Older || !got.Copies[1].Older || got.Copies[2].Older {
		t.Errorf("only the older dubbed upload is marked: %+v", got.Copies)
	}
}

// 2026-12-21, Buscar for "godz": Godzilla II twice (its plain copy's details gave it a TMDB
// id; the [4K] and [L] copies were uploaded a year before it), and Godzilla Minus One twice
// under the same name (the second was the black-and-white edition).
func TestSearchGodzilla(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	if err := e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "63449", Name: "Godzilla II: Rei Dos Monstros", Group: "Filmes", URL: "http://h/movie/u/p/63449.mp4"},
		{Kind: "movie", Key: "2278", Name: "Godzilla II: Rei Dos Monstros [4K]", Group: "Filmes | 4K", URL: "http://h/movie/u/p/2278.mp4"},
		{Kind: "movie", Key: "3237", Name: "Godzilla II: Rei dos Monstros [L]", Group: "Filmes | Legendados", URL: "http://h/movie/u/p/3237.mp4"},
		{Kind: "movie", Key: "206593", Name: "Godzilla Minus One", Group: "Filmes", URL: "http://h/movie/u/p/206593.mp4"},
		{Kind: "movie", Key: "206595", Name: "Godzilla Minus One [L]", Group: "Filmes | Legendados", URL: "http://h/movie/u/p/206595.mp4"},
		{Kind: "movie", Key: "234146", Name: "Godzilla Minus One [Preto e Branco]", Group: "Filmes", URL: "http://h/movie/u/p/234146.mp4"},
		{Kind: "movie", Key: "234147", Name: "Godzilla Minus One [Preto e Branco] [L]", Group: "Filmes | Legendados", URL: "http://h/movie/u/p/234147.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetProviderDates(src.ID, store.ProviderDates{Movies: map[string]int64{
		"63449": 1617454492, "2278": 1588959681, "3237": 1588960941, // 2021, 2020, 2020
		"206593": 1717527514, "206595": 1717527538, "234146": 1722527504, "234147": 1722527516}}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := e.s.VODCatalog("movie")
	ids := map[string]int64{}
	for _, m := range movies {
		ids[m.Name] = m.ID
	}
	if err := e.s.SetVODDetails(ids["Godzilla II: Rei Dos Monstros"], true, `{"found":true,"tmdbId":373571,"released":"29/05/2019","source":"tmdb-pt-BR"}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	var got struct {
		Movies []struct {
			ID   int64
			Name string
		}
	}
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/search?q=godz", nil), &got)
	names := []string{}
	for _, m := range got.Movies {
		names = append(names, m.Name)
	}
	want := map[string]bool{"Godzilla II: Rei Dos Monstros": true, "Godzilla Minus One": true, "Godzilla Minus One (Preto e Branco)": true}
	if len(names) != 3 {
		t.Fatalf("search = %q, want each film once and the edition named", names)
	}
	for _, n := range names {
		if !want[n] {
			t.Errorf("search = %q, want %v", names, want)
		}
	}
	for _, m := range got.Movies {
		if m.Name == "Godzilla II: Rei Dos Monstros" && m.ID != ids["Godzilla II: Rei Dos Monstros [4K]"] {
			t.Errorf("Godzilla II on copy %d, want its 4K (the best)", m.ID)
		}
	}
}
