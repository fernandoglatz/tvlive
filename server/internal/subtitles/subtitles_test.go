package subtitles

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	w.Close()
	return buf.Bytes()
}

// fakeSubDL answers like api.subdl.com (as seen live, 2026-12): a film_name search
// resolves one title (results: name, year, type, sd_id) whatever the year asked; each
// request takes one language well (several bring mostly English); download links carry
// the key. dl.subdl.com serves the zips.
func fakeSubDL(t *testing.T, calls *[]string, zips map[string][]byte) *httptest.Server {
	t.Helper()
	subs := map[string][]map[string]any{
		"BR_PT": {{"release_name": "Duna.2021.WEB", "language": "BR_PT", "url": "/subtitle/2-22.zip?api_key=secretkey"}},
		"PT":    {{"release_name": "Duna.2021.PT", "language": "PT", "url": "/subtitle/3-33.zip"}},
		"EN": {{"release_name": "Dune.2021.1080p", "language": "EN", "url": "/subtitle/1-11.zip"},
			{"release_name": "Dune.2021.FA", "language": "FA", "url": "/subtitle/4-44.zip"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.URL.Path+"?"+r.URL.RawQuery)
		q := r.URL.Query()
		if r.URL.Path == "/api/v1/subtitles" {
			if q.Get("api_key") != "secretkey" {
				w.WriteHeader(http.StatusForbidden)
				json.NewEncoder(w).Encode(map[string]any{"status": false, "error": "not_authorized"})
				return
			}
			var title map[string]any
			switch {
			case q.Get("sd_id") == "77" || q.Get("film_name") == "Duna" || q.Get("tmdb_id") == "438631":
				title = map[string]any{"name": "Dune", "year": 2021, "type": "movie", "sd_id": 77}
			case q.Get("film_name") == "Dark":
				title = map[string]any{"name": "Dark", "year": 2017, "type": "tv", "sd_id": 88}
			default:
				json.NewEncoder(w).Encode(map[string]any{"status": false, "error": "can't find movie or tv"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"status": true, "results": []map[string]any{title},
				"subtitles": subs[q.Get("languages")]})
			return
		}
		if data, ok := zips[r.URL.Path]; ok {
			w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func client(srv *httptest.Server, key string) *Client {
	return &Client{HTTP: srv.Client(), Base: srv.URL + "/api/v1", DLBase: srv.URL, Key: key}
}

func TestSearchResolvesTheTitleThenAsksEachLanguage(t *testing.T) {
	var calls []string
	c := client(fakeSubDL(t, &calls, nil), "secretkey")
	got, err := c.Search(context.Background(), Query{Title: "Duna", Year: 2021})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Lang != "pt" || got[0].Release != "Duna.2021.WEB" || got[1].Release != "Duna.2021.PT" ||
		got[2].Lang != "en" || got[2].Release != "Dune.2021.1080p" {
		t.Errorf("options = %+v (Brazilian, then Portugal's, then English; no others)", got)
	}
	if len(calls) != 3 {
		t.Fatalf("calls = %v: one per language", calls)
	}
	for _, want := range []string{"film_name=Duna", "type=movie", "year=2021", "languages=BR_PT"} {
		if !strings.Contains(calls[0], want) {
			t.Errorf("first search %q lacks %s", calls[0], want)
		}
	}
	for i, lang := range []string{"PT", "EN"} {
		if !strings.Contains(calls[i+1], "sd_id=77") || !strings.Contains(calls[i+1], "languages="+lang) || strings.Contains(calls[i+1], "film_name") {
			t.Errorf("search %d = %q: the title found, by its id, in %s", i+1, calls[i+1], lang)
		}
	}
	calls = nil
	c.Search(context.Background(), Query{Title: "Dark", Season: 1, Episode: 2})
	for _, want := range []string{"type=tv", "season_number=1", "episode_number=2"} {
		if !strings.Contains(calls[0], want) || !strings.Contains(calls[2], want) {
			t.Errorf("episode searches %q … %q lack %s", calls[0], calls[2], want)
		}
	}
}

func TestSearchRefusesAnotherTitle(t *testing.T) {
	var calls []string
	c := client(fakeSubDL(t, &calls, nil), "secretkey")
	for _, q := range []Query{
		{Title: "Duna", Year: 1984},         // SubDL found the 2021 film: not this one
		{Title: "Dark", Year: 0, Season: 0}, // a movie asked, a series found
		{Title: "Duna", Season: 1, Episode: 1},
	} {
		calls = nil
		got, err := c.Search(context.Background(), q)
		if err != nil || len(got) != 0 {
			t.Errorf("%+v = %v, %v; want nothing (another title's subtitles would be out of sync)", q, got, err)
		}
		if len(calls) != 1 {
			t.Errorf("%+v: %d calls, want 1 (no language asked for the wrong title)", q, len(calls))
		}
	}
	if got, _ := c.Search(context.Background(), Query{Title: "Duna", Year: 2020}); len(got) != 3 {
		t.Errorf("a year off by one is the same film (release vs premiere): %v", got)
	}
}

func TestSearchNothingAndFailures(t *testing.T) {
	var calls []string
	srv := fakeSubDL(t, &calls, nil)
	got, err := client(srv, "secretkey").Search(context.Background(), Query{Title: "Nada"})
	if err != nil || len(got) != 0 {
		t.Errorf("nothing found = %v, %v; want empty, no error", got, err)
	}
	_, err = client(srv, "wrong").Search(context.Background(), Query{Title: "Duna"})
	if err == nil {
		t.Error("a refused key is an error")
	}
	if _, err := client(srv, "secretkey").Search(context.Background(), Query{}); err == nil {
		t.Error("no title is an error")
	}
	dead := &Client{HTTP: srv.Client(), Base: "http://127.0.0.1:1/api/v1", Key: "secretkey"}
	if _, err := dead.Search(context.Background(), Query{Title: "Duna"}); err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("unreachable: %v (an error, without the key)", err)
	}
}

func TestDownloadUnzipsAndReadsLatin1(t *testing.T) {
	latin, _ := charmap.Windows1252.NewEncoder().String("1\r\n00:00:01,500 --> 00:00:04,000\r\nOlá, <i>ação</i>!\r\n\r\n2\r\n00:01:02,000 --> 00:01:05,250\r\n{\\an8}Segunda\r\nlinha\r\n")
	zips := map[string][]byte{
		"/subtitle/2-22.zip": zipOf(t, map[string][]byte{"__MACOSX/._duna.srt": []byte("junk"), "readme.txt": []byte("x"), "duna.srt": []byte(latin)}),
		"/subtitle/5-55.zip": zipOf(t, map[string][]byte{"readme.txt": []byte("no subtitle")}),
		"/subtitle/6-66.zip": []byte("Rar!not a zip"),
	}
	var calls []string
	c := client(fakeSubDL(t, &calls, zips), "secretkey")
	text, err := c.Download(context.Background(), "/subtitle/2-22.zip")
	if err != nil {
		t.Fatal(err)
	}
	cues := ParseCues(text)
	if len(cues) != 2 || cues[0] != (Cue{Start: 1.5, End: 4, Text: "Olá, ação!"}) || cues[1] != (Cue{Start: 62, End: 65.25, Text: "Segunda\nlinha"}) {
		t.Errorf("cues = %+v", cues)
	}
	for _, bad := range []string{"/subtitle/5-55.zip", "/subtitle/6-66.zip", "/subtitle/404.zip", "https://evil.example/x.zip"} {
		if _, err := c.Download(context.Background(), bad); err == nil {
			t.Errorf("Download(%q): want an error", bad)
		}
	}
	if _, err := c.Download(context.Background(), "/subtitle/2-22.zip?api_key=secretkey"); err != nil {
		t.Errorf("a link with the key (as SubDL gives it): %v", err)
	}
	dead := &Client{HTTP: c.HTTP, DLBase: "http://127.0.0.1:1", Key: "secretkey"}
	if _, err := dead.Download(context.Background(), "/subtitle/2-22.zip?api_key=secretkey"); err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("unreachable: %v (an error, without the key)", err)
	}
}

func TestParseCues(t *testing.T) {
	utf8BOM := "\uFEFF1\n00:00:01,000 --> 00:00:02,000\nOi\n"
	if c := ParseCues(utf8BOM); len(c) != 1 || c[0].Text != "Oi" {
		t.Errorf("BOM: %+v", c)
	}
	vtt := ParseCues("WEBVTT\n\n00:00:01.000 --> 00:00:02.500 align:start\nHi\n\n01:00:00.000 --> 01:00:01.000\n<b>Bye</b>\n")
	if len(vtt) != 2 || vtt[0] != (Cue{Start: 1, End: 2.5, Text: "Hi"}) || vtt[1].Start != 3600 || vtt[1].Text != "Bye" {
		t.Errorf("vtt = %+v", vtt)
	}
	if len(ParseCues("garbage")) != 0 {
		t.Error("nothing readable: no cues")
	}
	if c := ParseCues("1\n00:00:05,000 --> 00:00:04,000\nbackwards\n\n2\n00:00:06,000 --> 00:00:07,000\n\n"); len(c) != 0 {
		t.Errorf("a cue ending before it starts, or empty, is dropped: %+v", c)
	}
}

func TestTitleYear(t *testing.T) {
	for _, tc := range []struct {
		name, released, title string
		year                  int
	}{
		{"101 Dálmatas (1961)", "", "101 Dálmatas", 1961},
		{"Duna", "02 de Maio de 2024", "Duna", 2024},
		{"Duna [4K] (2021)", "", "Duna", 2021},
		{"Matrix", "", "Matrix", 0},
	} {
		title, year := TitleYear(tc.name, tc.released)
		if title != tc.title || year != tc.year {
			t.Errorf("TitleYear(%q, %q) = %q, %d", tc.name, tc.released, title, year)
		}
	}
}

func TestSearchByTheTMDBIDWhenKnown(t *testing.T) {
	var calls []string
	srv := fakeSubDL(t, &calls, nil)
	// SubDL knows titles by their English names: the Portuguese one finds nothing, the
	// TMDB id finds the very title.
	opts, err := client(srv, "secretkey").Search(context.Background(), Query{Title: "Duna: Parte Um", Year: 2021, TMDBID: 438631})
	if err != nil || len(opts) != 3 {
		t.Fatalf("options = %+v %v", opts, err)
	}
	if !strings.Contains(calls[0], "tmdb_id=438631") || strings.Contains(calls[0], "film_name") {
		t.Errorf("first ask = %s, want by tmdb_id only", calls[0])
	}
	// A TMDB id SubDL does not know: by name then.
	calls = nil
	opts, err = client(srv, "secretkey").Search(context.Background(), Query{Title: "Duna", Year: 2021, TMDBID: 1})
	if err != nil || len(opts) != 3 || !strings.Contains(calls[1], "film_name=Duna") {
		t.Errorf("fallback by name: %+v %v %v", opts, err, calls)
	}
}

func TestRankPrefersTheFilesCutAndWholeSubtitles(t *testing.T) {
	cd := Option{Lang: "pt", Release: "2 CD - 25 FPS - XviD.Wingman.aXXo - POR-BR"}
	ee := Option{Lang: "pt", Release: "The.Lord.Of.The.Rings.The.Fellowship.Of.The.Ring.2001.EE.720p.BRRIP"}
	cinema := Option{Lang: "pt", Release: "The.Lord.of.the.Rings.2001.720p.BluRay"}
	order := func(opts []Option) []string {
		var out []string
		for _, o := range opts {
			out = append(out, o.Release[:12])
		}
		return out
	}
	in := []Option{cd, ee, cinema}
	if got := order(Rank(in, 13690, 179)); !equal(got, order([]Option{ee, cinema, cd})) {
		t.Errorf("an extended file (3:48 for a 2:59 film): %v", got)
	}
	if got := order(Rank(in, 179*60, 179)); !equal(got, order([]Option{cinema, ee, cd})) {
		t.Errorf("the cinema cut: %v", got)
	}
	if got := order(Rank(in, 0, 0)); !equal(got, order([]Option{ee, cinema, cd})) {
		t.Errorf("length unknown: SubDL's order, split ones last: %v", got)
	}
	if in[0] != cd {
		t.Error("Rank must not reorder its argument")
	}
	for _, name := range []string{"Movie.CD1.srt", "Movie 2CD", "Movie.cd2"} {
		if got := Rank([]Option{{Release: name}, {Release: "Whole"}}, 0, 0); got[0].Release != "Whole" {
			t.Errorf("%q is a split subtitle", name)
		}
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRuntimeMinutes(t *testing.T) {
	for in, want := range map[string]float64{"2h 59min": 179, "53 min": 53, "2h": 120, "01:47:35": 107.58333333333333, "": 0, "x": 0} {
		if got := RuntimeMinutes(in); got != want {
			t.Errorf("RuntimeMinutes(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestRankPutsCinemaRecordingsLast(t *testing.T) {
	opts := []Option{
		{Release: "Mickey.17.2025.1080p.TELESYNC.x264.COLLECTiVE"},
		{Release: "Mickey.17.2025.HDTS.x264"},
		{Release: "Mickey.17.2025.CAM.XviD"},
		{Release: "Mickey 17 2025 HDCAM"},
		{Release: "Mickey.17.2025.DVDScr.XviD"},
		{Release: "Mickey.17.2025.1080p.WEB-DL.DDP5.1"},
		{Release: "Mickey.17.2025.TS.x264"},
		{Release: "Mickey.17.2025.BluRay.1080p"},
	}
	var got []string
	for _, o := range Rank(opts, 0, 0) {
		got = append(got, o.Release)
	}
	if got[0] != "Mickey.17.2025.1080p.WEB-DL.DDP5.1" || got[1] != "Mickey.17.2025.BluRay.1080p" {
		t.Errorf("first = %v (a WEB or Blu-ray release before any recorded in a cinema)", got[:2])
	}
	// Names that only look like a tag are not recordings.
	for _, r := range []string{"Castle.S01E01.720p", "The.Batman.2022.WEB", "Scream.2022.1080p.WEB", "Tsunami.2009.BluRay"} {
		if cinemaRe.MatchString(r) {
			t.Errorf("%q taken for a cinema recording", r)
		}
	}
}
