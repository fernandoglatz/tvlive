package vodinfo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A hand-written page in the shape of the guide's search results.
const searchPage = `<html><body><main>
<article class="modern-card is-movie">
 <a class="card-main-link" href="/movie/MjQ1NjE%3D" aria-label="JORNADA DO HERÓI: OS BASTIDORES">
  <div><img src="https://lgfp.one/AAAA" alt="x"></div></a>
</article>
<article class="modern-card is-serie">
 <a class="card-main-link" href="/serie/NzU5Nw%3D%3D" aria-label="PERCY JACKSON E OS OLIMPIANOS [L]">
  <div><img src="https://lgfp.one/VPP0" alt="percy"></div></a>
</article>
<article class="modern-card is-serie">
 <a class="card-main-link" href="/serie/MjUwNQ%3D%3D" aria-label="PERCY JACKSON E OS OLIMPIANOS">
  <div><img src="https://lgfp.one/AVZI" alt="percy"></div></a>
</article>
<article class="modern-card is-movie">
 <a class="card-main-link" href="/movie/Njk0MzM%3D" aria-label="TERRA REVOLTA">
  <div><img src="https://lgfp.one/XUX9" alt="terra revolta"></div></a>
</article>
</main></body></html>`

// A hand-written page in the shape of the guide's details pages.
const detailsPage = `<html><head>
<meta property="og:image" content="http://lgfp.one/XUX9">
</head><body><main>
<h1 class="details__title">TERRA REVOLTA</h1>
<ul class="card__meta">
<li><span class="meta-label">Gênero:</span>
<span class="meta-value" data-tmdb-text="genre" data-tmdb-case="upper">DOCUMENTÁRIO</span></li>
<li><span class="meta-label">Data do Lançamento:</span>
<span class="meta-value" data-tmdb-text="releasedate"> 02 de Maio de 2024</span></li>
<li><span class="meta-value" data-tmdb-text="duration">01:16:20</span></li>
<li hidden><span class="meta-value" data-tmdb-text="actors"></span></li>
<li><span class="meta-value" data-tmdb-text="director">Joana &amp; Ana</span></li>
</ul>
<div class="card__description card__description--details" data-tmdb-text="description">
  A vida de João Pinheiro Neto &quot;Supra&quot;.
  Segunda linha.           </div>
</main></body></html>`

func guide(t *testing.T, pages map[string]string, seen *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.RequestURI())
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLookupFindsAMovieByItsName(t *testing.T) {
	var seen []string
	srv := guide(t, map[string]string{"/search": searchPage, "/movie/Njk0MzM=": detailsPage}, &seen)
	c := &Client{HTTP: srv.Client(), Base: srv.URL}
	d, ok, err := c.Lookup(context.Background(), "movie", "Terra Revolta", "")
	if err != nil || !ok {
		t.Fatalf("lookup = %v %v", ok, err)
	}
	want := Details{Synopsis: `A vida de João Pinheiro Neto "Supra". Segunda linha.`, Genre: "DOCUMENTÁRIO", Released: "02 de Maio de 2024",
		Duration: "01:16:20", Director: "Joana & Ana", Image: "http://lgfp.one/XUX9", URL: srv.URL + "/movie/Njk0MzM%3D"}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("details = %+v\nwant      %+v", d, want)
	}
	if len(seen) != 2 || seen[0] != "/search?search=Terra+Revolta" {
		t.Errorf("requests = %q", seen)
	}
}

func TestLookupMatchesTheKindAndTheMarkers(t *testing.T) {
	var seen []string
	srv := guide(t, map[string]string{"/search": searchPage, "/serie/NzU5Nw==": detailsPage, "/serie/MjUwNQ==": detailsPage}, &seen)
	c := &Client{HTTP: srv.Client(), Base: srv.URL}
	if _, ok, _ := c.Lookup(context.Background(), "series", "Percy Jackson e os Olimpianos [L]", ""); !ok {
		t.Fatal("the subtitled series should match")
	}
	if seen[len(seen)-1] != "/serie/NzU5Nw%3D%3D" {
		t.Errorf("opened %q, want the [L] one", seen[len(seen)-1])
	}
	if _, ok, _ := c.Lookup(context.Background(), "movie", "Percy Jackson e os Olimpianos", ""); ok {
		t.Error("a series is not a movie")
	}
}

func TestLookupMatchesByPosterWhenTheNameDiffers(t *testing.T) {
	var seen []string
	srv := guide(t, map[string]string{"/search": searchPage, "/movie/Njk0MzM=": detailsPage}, &seen)
	c := &Client{HTTP: srv.Client(), Base: srv.URL}
	if _, ok, _ := c.Lookup(context.Background(), "movie", "Terra Revolta (2024) [Dublado]", "http://lgfp.one/XUX9"); !ok {
		t.Error("the same poster is the same movie")
	}
	if _, ok, _ := c.Lookup(context.Background(), "movie", "Something Else", "http://other/poster"); ok {
		t.Error("no name and no poster in common: no details")
	}
}

func TestLookupFailures(t *testing.T) {
	var seen []string
	broken := guide(t, map[string]string{}, &seen) // every page 404
	c := &Client{HTTP: broken.Client(), Base: broken.URL}
	if _, ok, err := c.Lookup(context.Background(), "movie", "Terra Revolta", ""); ok || err == nil {
		t.Errorf("a failing guide = %v %v, want an error", ok, err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	c = &Client{HTTP: slow.Client(), Base: slow.URL, Timeout: 50 * time.Millisecond}
	start := time.Now()
	if _, _, err := c.Lookup(context.Background(), "movie", "x", ""); err == nil || time.Since(start) > time.Second {
		t.Errorf("a slow guide = %v after %v", err, time.Since(start))
	}
	if _, ok, err := c.Lookup(context.Background(), "movie", "  ", ""); ok || err != nil {
		t.Errorf("an empty name asks nothing: %v %v", ok, err)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"PERCY JACKSON E OS OLIMPIANOS [L]": "percy jackson e os olimpianos l",
		"Coração  de Mãe!":                  "coracao de mae",
		" Ação: o Filme ":                   "acao o filme",
	} {
		if got := normalize(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	if !strings.Contains(normalize("É"), "e") {
		t.Error("accents fold")
	}
}

const looseSearch = `<main>
<a class="card-main-link" href="/movie/AP8" aria-label="O MISTÉRIO DE MAYA"><img src="https://lgfp.one/AP8"></a>
<a class="card-main-link" href="/movie/AP9" aria-label="O MISTÉRIO DE MAYA [L]"><img src="https://lgfp.one/AP9"></a>
<a class="card-main-link" href="/serie/LONG" aria-label="AARO ALL DOMAIN ANOMALY RESOLUTIO..."><img src="https://lgfp.one/K"></a>
</main>`

func TestLookupFallsBackToTheSameTitleWithoutQualityOrCut(t *testing.T) {
	var seen []string
	srv := guide(t, map[string]string{"/search": looseSearch, "/movie/AP8": detailsPage, "/serie/LONG": detailsPage}, &seen)
	c := &Client{HTTP: srv.Client(), Base: srv.URL}
	if _, ok, _ := c.Lookup(context.Background(), "movie", "O Mistério de Maya 4K [DV][HDR]", "http://lgfp.one/XUY1"); !ok || seen[len(seen)-1] != "/movie/AP8" {
		t.Errorf("4K edition: ok=%v opened %q, want the plain movie", ok, seen[len(seen)-1])
	}
	if _, ok, _ := c.Lookup(context.Background(), "series", "AARO All Domain Anomaly Resolution Office [L]", ""); !ok || seen[len(seen)-1] != "/serie/LONG" {
		t.Errorf("cut title: ok=%v opened %q", ok, seen[len(seen)-1])
	}
	if _, ok, _ := c.Lookup(context.Background(), "movie", "O Mistério", ""); ok {
		t.Error("a shorter name is another title")
	}
}

const seriesPage = `<main><h1>DARK</h1>
<span class="meta-value" data-tmdb-text="genre">Drama</span>
<ul class="episodes-board__list">
<li class="episodes-board__item"><span class="episodes-board__num">01</span><div class="episodes-board__body">
<span class="episodes-board__ep-title">S01E01</span>
<span class="episodes-board__duration"><i class="icon"></i>
00:37:00                    </span></div></li>
<li class="episodes-board__item"><div class="episodes-board__body">
<span class="episodes-board__ep-title">S01E02</span>
<span class="episodes-board__duration"><i></i> 01:05:30 </span></div></li>
<li class="episodes-board__item"><div class="episodes-board__body">
<span class="episodes-board__ep-title">S02E01</span></div></li>
</ul></main>`

func TestLookupReadsTheEpisodesRunningTimes(t *testing.T) {
	var seen []string
	search := `<a class="card-main-link" href="/serie/D" aria-label="DARK"><img src="x"></a>`
	srv := guide(t, map[string]string{"/search": search, "/serie/D": seriesPage}, &seen)
	c := &Client{HTTP: srv.Client(), Base: srv.URL}
	d, ok, err := c.Lookup(context.Background(), "series", "Dark", "")
	if err != nil || !ok {
		t.Fatalf("lookup = %v %v", ok, err)
	}
	if len(d.Episodes) != 2 || d.Episodes["S01E01"] != "00:37:00" || d.Episodes["S01E02"] != "01:05:30" {
		t.Errorf("episodes = %v (an episode without a time is left out)", d.Episodes)
	}
}
