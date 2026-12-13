package web

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/subtitles"
)

// fakeSubs answers like SubDL: options per title, a file per download path.
type fakeSubs struct {
	options   map[string][]subtitles.Option // by title
	files     map[string]string             // by path
	searchErr error
	searches  []subtitles.Query
	downloads []string
}

func (f *fakeSubs) Search(_ context.Context, q subtitles.Query) ([]subtitles.Option, error) {
	f.searches = append(f.searches, q)
	return f.options[q.Title], f.searchErr
}

func (f *fakeSubs) Download(_ context.Context, link string) (string, error) {
	f.downloads = append(f.downloads, link)
	text, ok := f.files[link]
	if !ok {
		return "", errors.New("HTTP 404")
	}
	return text, nil
}

const srtDuna = "1\n00:00:01,000 --> 00:00:03,500\nOlá\n"

type subsJSON struct {
	Enabled bool
	Langs   []string
}

type subJSON struct {
	Lang, Release string
	Cues          []subtitles.Cue
}

func subsEnv(t *testing.T) (*env, *fakeSubs, string, int64) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	subs := &fakeSubs{
		options: map[string][]subtitles.Option{"Duna": {
			{Lang: "pt", Release: "broken", URL: "/subtitle/1.zip"},
			{Lang: "pt", Release: "Duna.WEB", URL: "/subtitle/2.zip"},
			{Lang: "en", Release: "Dune.1080p", URL: "/subtitle/3.zip"},
		}},
		files: map[string]string{"/subtitle/2.zip": srtDuna, "/subtitle/3.zip": "1\n00:00:01,000 --> 00:00:02,000\nHi\n"},
	}
	e.srv.Subtitles = subs
	ana := e.pairTVAs("ana@example.com", "Sala")
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	var duna int64
	for _, m := range cat.Titles {
		if m.Name == "Duna" {
			duna = m.ID
		}
	}
	return e, subs, ana, duna
}

func TestSubtitlesListLanguagesAndDownloadOnce(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	var list subsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil), &list)
	if !list.Enabled || len(list.Langs) != 2 || list.Langs[0] != "pt" || list.Langs[1] != "en" {
		t.Fatalf("subtitles = %+v", list)
	}
	if len(subs.searches) != 1 || subs.searches[0] != (subtitles.Query{Title: "Duna"}) {
		t.Errorf("searches = %+v", subs.searches)
	}
	var sub subJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitle?kind=movie&lang=pt&id="+itoa(duna), nil), &sub)
	if sub.Lang != "pt" || sub.Release != "Duna.WEB" || len(sub.Cues) != 1 || sub.Cues[0] != (subtitles.Cue{Start: 1, End: 3.5, Text: "Olá"}) {
		t.Fatalf("subtitle = %+v (the broken one skipped)", sub)
	}
	bia := e.pairTVAs("bia@example.com", "Quarto")
	decodeJSON(t, e.tvGet(bia, "/api/tv/vod/subtitle?kind=movie&lang=pt&id="+itoa(duna), nil), &sub)
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil), &list)
	if len(subs.downloads) != 2 || len(subs.searches) != 1 || sub.Release != "Duna.WEB" {
		t.Errorf("downloads = %v, searches = %d: kept once downloaded, the search remembered", subs.downloads, len(subs.searches))
	}
	if rec := e.tvGet(ana, "/api/tv/vod/subtitle?kind=movie&lang=fr&id="+itoa(duna), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a language not found: %d", rec.Code)
	}
}

func TestSubtitlesForAnEpisodeSearchItsSeriesSeasonAndNumber(t *testing.T) {
	e, subs, ana, _ := subsEnv(t)
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	var s seriesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(cat.Titles[0].ID), nil), &s)
	ep2 := s.Seasons[1].Episodes[1].ID
	var list subsJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitles?kind=episode&id="+itoa(ep2), nil), &list)
	if len(subs.searches) != 1 || subs.searches[0] != (subtitles.Query{Title: "Dark", Season: 1, Episode: 2}) || !list.Enabled || len(list.Langs) != 0 {
		t.Errorf("searches = %+v, list = %+v", subs.searches, list)
	}
}

func TestSubtitlesRefusedOrOff(t *testing.T) {
	e, _, ana, duna := subsEnv(t)
	if rec := e.tvGet("nope", "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("unpaired: %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id=999999", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown movie: %d", rec.Code)
	}
	if rec := e.tvGet(ana, "/api/tv/vod/subtitle?kind=series&lang=pt&id="+itoa(duna), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad kind: %d", rec.Code)
	}
	b, _ := e.s.TVBlocks(tvID(t, e, "Sala"))
	b.Movies["Filmes | Ação"] = true
	e.s.SetTVBlocks(tvID(t, e, "Sala"), b)
	if rec := e.tvGet(ana, "/api/tv/vod/subtitle?kind=movie&lang=pt&id="+itoa(duna), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a movie blocked on that TV: %d", rec.Code)
	}
	e.s.SetTVBlocks(tvID(t, e, "Sala"), store.Blocks{})

	fresh := &fakeSubs{searchErr: errors.New("HTTP 403: Invalid api key")}
	e.srv.Subtitles = fresh
	e.srv.subs = subtitleCache{} // forget the search kept for Duna
	if rec := e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil); rec.Code != http.StatusBadGateway {
		t.Errorf("SubDL failing: %d", rec.Code)
	}

	var list subsJSON
	e.srv.Subtitles = nil
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil), &list)
	if list.Enabled || len(list.Langs) != 0 {
		t.Errorf("no key: %+v", list)
	}
}

func TestSubtitlesSearchByTheTitlesTMDBID(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	if err := e.s.SetVODDetails(duna, true, `{"synopsis":"x","released":"21/10/2021","tmdbId":438631,"source":"tmdb-pt-BR"}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	e.tvGet(ana, "/api/tv/vod/subtitles?kind=movie&id="+itoa(duna), nil)
	if len(subs.searches) != 1 || subs.searches[0] != (subtitles.Query{Title: "Duna", Year: 2021, TMDBID: 438631}) {
		t.Errorf("searches = %+v, want the TMDB id with the name", subs.searches)
	}
	// An episode: its series' TMDB id.
	var cat catalogJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/catalog?kind=series", nil), &cat)
	if err := e.s.SetVODDetails(cat.Titles[0].ID, true, `{"tmdbId":70523,"source":"tmdb-pt-BR"}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var s seriesJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/series/"+itoa(cat.Titles[0].ID), nil), &s)
	e.tvGet(ana, "/api/tv/vod/subtitles?kind=episode&id="+itoa(s.Seasons[1].Episodes[1].ID), nil)
	if len(subs.searches) != 2 || subs.searches[1] != (subtitles.Query{Title: "Dark", Season: 1, Episode: 2, TMDBID: 70523}) {
		t.Errorf("episode search = %+v", subs.searches)
	}
}

func TestSubtitleChoosesTheCutOfTheFile(t *testing.T) {
	e, subs, ana, duna := subsEnv(t)
	subs.options["Duna"] = []subtitles.Option{
		{Lang: "pt", Release: "Duna 2 CD 25 FPS", URL: "/cd"},
		{Lang: "pt", Release: "Duna.2021.WEB", URL: "/web"},
		{Lang: "pt", Release: "Duna.2021.EXTENDED.1080p", URL: "/ext"},
	}
	subs.files = map[string]string{"/cd": srtDuna, "/web": srtDuna, "/ext": srtDuna}
	if err := e.s.SetVODMedia("movie", duna, "h264", 200*60); err != nil { // a 3:20 file of a 2:35 film
		t.Fatal(err)
	}
	if err := e.s.SetVODDetails(duna, true, `{"duration":"2h 35min","source":"tmdb-pt-BR","tmdbId":438631,"people":[]}`, e.srv.now()); err != nil {
		t.Fatal(err)
	}
	var sub subJSON
	decodeJSON(t, e.tvGet(ana, "/api/tv/vod/subtitle?kind=movie&id="+itoa(duna)+"&lang=pt", nil), &sub)
	if sub.Release != "Duna.2021.EXTENDED.1080p" || len(subs.downloads) != 1 {
		t.Errorf("chose %q after %v, want the extended cut at once", sub.Release, subs.downloads)
	}
}
