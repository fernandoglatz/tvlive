package sources

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

const sampleM3U = `#EXTM3U
#EXT-X-SESSION-DATA:DATA-ID="com.xui.1_5_13"
#EXTINF:-1 tvg-id="news.br" tvg-name="News HD" tvg-logo="http://logo.test/news.png" group-title="Canais | News",News HD
http://iptv.test:80/live/u/p/101.ts

#EXTINF:-1 tvg-id="" tvg-name="Sport" group-title="Canais | Sport",Sport 24h
http://iptv.test:80/live/u/p/102.ts
#EXTINF:-1 tvg-name="Movie" group-title="Filmes | Acao",Some Movie
http://iptv.test:80/movie/u/p/5001.mp4
#EXTINF:-1 group-title="Series | Drama",Some Episode
http://iptv.test:80/series/u/p/9001.mp4
#EXTINF:-1 group-title="Canais | Orphan",Orphan without URL
#EXTINF:-1 group-title="Canais | Kids",Kids
https://cdn.test/kids/index.m3u8
`

func keepAll(store.ChannelEntry) bool { return true }

func TestParseM3UAttributes(t *testing.T) {
	got, err := ParseM3U(strings.NewReader(sampleM3U), keepAll)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	want := store.ChannelEntry{Key: "news.br", Name: "News HD", Logo: "http://logo.test/news.png",
		Group: "Canais | News", Kind: "stream", StreamRef: "http://iptv.test:80/live/u/p/101.ts"}
	if got[0] != want {
		t.Errorf("first entry = %+v, want %+v", got[0], want)
	}
	if got[1].Key != "/live/u/p/102.ts" {
		t.Errorf("empty tvg-id should key by the URL's path, got %q", got[1].Key)
	}
	if got[1].Name != "Sport 24h" {
		t.Errorf("display name comes after the comma, got %q", got[1].Name)
	}
}

func TestParseM3USkipsVOD(t *testing.T) {
	got, _ := ParseM3U(strings.NewReader(sampleM3U), keepAll)
	for _, e := range got {
		if strings.Contains(e.StreamRef, "/movie/") || strings.Contains(e.StreamRef, "/series/") {
			t.Errorf("VOD entry kept: %+v", e)
		}
	}
}

func TestParseM3UMalformedLinesIgnored(t *testing.T) {
	got, _ := ParseM3U(strings.NewReader(sampleM3U), keepAll)
	for _, e := range got {
		if e.Name == "Orphan without URL" {
			t.Errorf("EXTINF without a URL produced an entry: %+v", e)
		}
	}
	if got[2].Name != "Kids" || got[2].StreamRef != "https://cdn.test/kids/index.m3u8" {
		t.Errorf("entry after the orphan = %+v", got[2])
	}
}

func TestParseM3UIncludeGroupsAndExcludeRegex(t *testing.T) {
	keep, err := KeepFunc("Canais | News, Canais | Kids", "(?i)kids")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := ParseM3U(strings.NewReader(sampleM3U), keep)
	if len(got) != 1 || got[0].Name != "News HD" {
		t.Errorf("filtered = %+v", got)
	}
	if _, err := KeepFunc("", "(unclosed"); err == nil {
		t.Error("invalid regexp should be an error")
	}
	keepAllRules, _ := KeepFunc("", "")
	if all, _ := ParseM3U(strings.NewReader(sampleM3U), keepAllRules); len(all) != 3 {
		t.Errorf("empty rules keep everything live, got %d", len(all))
	}
}

func TestParseM3ULargeInputStreams(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		w := bufio.NewWriter(pw)
		fmt.Fprintln(w, "#EXTM3U")
		for i := 0; i < 100_000; i++ {
			group, path := "Series | X", "series"
			if i%50 == 0 {
				group, path = "Canais | Live", "live"
			}
			fmt.Fprintf(w, "#EXTINF:-1 tvg-id=\"\" group-title=%q,Entry %d\nhttp://iptv.test/%s/u/p/%d.ts\n", group, i, path, i)
		}
		w.Flush()
		pw.Close()
	}()
	keep, _ := KeepFunc("Canais | Live", "")
	start := time.Now()
	got, err := ParseM3U(pr, keep)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2000 {
		t.Errorf("kept %d entries, want 2000", len(got))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("parse took %v", d)
	}
}

func TestParseM3URejectsNonPlaylist(t *testing.T) {
	for _, body := range []string{"", "<html>nginx 404</html>"} {
		if _, err := ParseM3U(strings.NewReader(body), keepAll); err == nil {
			t.Errorf("body %q should be rejected", body)
		}
	}
}

func TestParsePlaylistReadsMoviesAndSeries(t *testing.T) {
	in := `#EXTM3U
#EXTINF:-1 tvg-id="g" tvg-name="Globo" group-title="Abertos",Globo
http://h/live/u/p/1
#EXTINF:-1 tvg-name="Terra Revolta" tvg-logo="http://l/X9" group-title="Filmes | Lancamentos",Terra Revolta
http://h/movie/u/p/449441.mp4
#EXTINF:-1 tvg-name="Percy Jackson e os Olimpianos [L] S03E06" tvg-logo="http://l/e6" group-title="Series | Legendadas",Percy Jackson e os Olimpianos [L] S03E06
http://h/series/u/p/449551.mp4
#EXTINF:-1 group-title="Series | Novelas",A Promessa S01 E12 O Retorno
http://h/series/u/p/12.mkv
#EXTINF:-1 group-title="Series | Novelas",Sem Episodio
http://h/series/u/p/13.mp4
#EXTINF:-1 group-title="Adultos",Hidden
http://h/movie/u/p/99.mp4
`
	keep, _ := KeepFunc("", "Hidden")
	live, vod, err := ParsePlaylist(strings.NewReader(in), keep)
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 || live[0].Name != "Globo" {
		t.Errorf("live = %+v", live)
	}
	want := []store.VODEntry{
		{Kind: "movie", Key: "449441", Name: "Terra Revolta", Group: "Filmes | Lancamentos", Logo: "http://l/X9", URL: "http://h/movie/u/p/449441.mp4"},
		{Kind: "series", Key: "449551", Name: "Percy Jackson e os Olimpianos [L] S03E06", Group: "Series | Legendadas", Logo: "http://l/e6",
			URL: "http://h/series/u/p/449551.mp4", Series: "Percy Jackson e os Olimpianos [L]", Season: 3, Episode: 6},
		{Kind: "series", Key: "12", Name: "A Promessa S01 E12 O Retorno", Group: "Series | Novelas", URL: "http://h/series/u/p/12.mkv",
			Series: "A Promessa", Season: 1, Episode: 12, Title: "O Retorno"},
		{Kind: "series", Key: "13", Name: "Sem Episodio", Group: "Series | Novelas", URL: "http://h/series/u/p/13.mp4", Series: "Sem Episodio"},
	}
	if len(vod) != len(want) {
		t.Fatalf("vod = %+v", vod)
	}
	for i := range want {
		if vod[i] != want[i] {
			t.Errorf("vod[%d] = %+v\nwant %+v", i, vod[i], want[i])
		}
	}
}

func TestParseM3UStillReturnsLiveOnly(t *testing.T) {
	live, err := ParseM3U(strings.NewReader("#EXTM3U\n#EXTINF:-1,A\nhttp://h/1\n#EXTINF:-1,M\nhttp://h/movie/1.mp4\n"), func(store.ChannelEntry) bool { return true })
	if err != nil || len(live) != 1 || live[0].Name != "A" {
		t.Errorf("live = %+v %v", live, err)
	}
}

func TestParseM3UKeysAnEntryWithoutTvgIDByItsPathNotItsHost(t *testing.T) {
	in := "#EXTM3U\n#EXTINF:-1 group-title=\"RADIOS\",89 FM\nhttp://atd32.example:8080/u/p/330664\n" +
		"#EXTINF:-1 tvg-id=\"g\",Globo\nhttp://atd32.example/u/p/1\n"
	got, err := ParseM3U(strings.NewReader(in), keepAll)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	if got[0].Key != "/u/p/330664" || got[0].StreamRef != "http://atd32.example:8080/u/p/330664" {
		t.Errorf("no tvg-id: key %q (the provider changes hosts), stream %q", got[0].Key, got[0].StreamRef)
	}
	if got[1].Key != "g" {
		t.Errorf("tvg-id key = %q", got[1].Key)
	}
}
