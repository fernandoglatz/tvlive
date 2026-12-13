package store

import (
	"testing"
	"time"
)

func TestVODSubtitleKeptPerItemAndLanguage(t *testing.T) {
	s := openTemp(t)
	if _, ok, err := s.VODSubtitle("movie", 7, "pt", "Duna"); ok || err != nil {
		t.Fatalf("nothing kept yet: ok=%v err=%v", ok, err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.SetVODSubtitle("movie", 7, "pt", VODSubtitle{Name: "Duna", Release: "Duna.WEB", Cues: `[{"s":1}]`, Fetched: at}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.VODSubtitle("movie", 7, "pt", "Duna")
	if err != nil || !ok || got.Release != "Duna.WEB" || got.Cues != `[{"s":1}]` || !got.Fetched.Equal(at) {
		t.Errorf("kept = %+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, _ := s.VODSubtitle("movie", 7, "en", "Duna"); ok {
		t.Error("another language is not kept")
	}
	if _, ok, _ := s.VODSubtitle("episode", 7, "pt", "Duna"); ok {
		t.Error("an episode with the same id is another item")
	}
	if _, ok, _ := s.VODSubtitle("movie", 7, "pt", "Outro Filme"); ok {
		t.Error("the id now names another title: what was kept is not its subtitle")
	}
	s.SetVODSubtitle("movie", 7, "pt", VODSubtitle{Name: "Duna", Release: "Duna.BluRay", Cues: "[]", Fetched: at})
	if got, _, _ := s.VODSubtitle("movie", 7, "pt", "Duna"); got.Release != "Duna.BluRay" {
		t.Errorf("replaced = %+v", got)
	}
}
