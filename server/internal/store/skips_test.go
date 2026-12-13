package store

import (
	"testing"
	"time"
)

func TestVODSkipsAreKeptPerItemAndName(t *testing.T) {
	s := openTemp(t)
	if _, _, ok, err := s.VODSkips("episode", 32, "Dark S01E02"); ok || err != nil {
		t.Fatalf("nothing kept yet: ok=%v err=%v", ok, err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.SetVODSkips("episode", 32, "Dark S01E02", `{"source":"theintrodb"}`, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODSkips("episode", 32, "Dark S01E02", `{"source":"subtitles"}`, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	data, fetched, ok, err := s.VODSkips("episode", 32, "Dark S01E02")
	if err != nil || !ok || data != `{"source":"subtitles"}` || !fetched.Equal(at.Add(time.Hour)) {
		t.Errorf("kept = %q %v %v %v (replaced)", data, fetched, ok, err)
	}
	if _, _, ok, _ := s.VODSkips("movie", 32, "Dark S01E02"); ok {
		t.Error("a movie with the same id is another item")
	}
	if _, _, ok, _ := s.VODSkips("episode", 32, "Outro nome"); ok {
		t.Error("an id now used by another item: not its answer")
	}
}
