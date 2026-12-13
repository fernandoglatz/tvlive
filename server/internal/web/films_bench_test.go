package web

import (
	"strconv"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

// The movie catalog as the home server has it: ~33 k movies, a third of them copies.
func BenchmarkMovieCatalog33k(b *testing.B) {
	e := newEnv(&testing.T{})
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	var es []store.VODEntry
	for i := 0; i < 33000; i++ {
		name := "Filme " + strconv.Itoa(i%20000)
		if i >= 20000 {
			name += " [L]"
		}
		es = append(es, store.VODEntry{Kind: "movie", Key: strconv.Itoa(i), Name: name, Group: "G" + strconv.Itoa(i%40), URL: "http://f/" + strconv.Itoa(i) + ".mp4"})
	}
	if err := e.s.UpsertVOD(src.ID, es); err != nil {
		b.Fatal(err)
	}
	ana := e.pairTVAs("ana@example.com", "Sala")
	e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil) // the index built once
	b.ResetTimer()
	for b.Loop() {
		e.tvGet(ana, "/api/tv/vod/catalog?kind=movie", nil)
	}
}
