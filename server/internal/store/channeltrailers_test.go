package store

import (
	"reflect"
	"testing"
	"time"
)

func TestChannelTrailersAreKeptPerKey(t *testing.T) {
	s := openTemp(t)
	if _, _, ok, err := s.ChannelTrailers("@ingresso-com|duna parte 2|2024"); ok || err != nil {
		t.Fatalf("nothing kept yet: ok=%v err=%v", ok, err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.SetChannelTrailers("@ingresso-com|duna parte 2|2024", []string{"2JSy9OgwP7I", "SZPa8SyDhZg"}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChannelTrailers("@ingresso-com|filme sem trailer|2025", nil, at); err != nil {
		t.Fatal(err)
	}
	keys, when, ok, err := s.ChannelTrailers("@ingresso-com|duna parte 2|2024")
	if err != nil || !ok || !reflect.DeepEqual(keys, []string{"2JSy9OgwP7I", "SZPa8SyDhZg"}) || !when.Equal(at) {
		t.Errorf("kept = %v %v %v %v", keys, when, ok, err)
	}
	keys, _, ok, err = s.ChannelTrailers("@ingresso-com|filme sem trailer|2025")
	if err != nil || !ok || len(keys) != 0 {
		t.Errorf("a miss is kept as none: %v %v %v", keys, ok, err)
	}
	if err := s.SetChannelTrailers("@ingresso-com|duna parte 2|2024", []string{"yKgC409auJs"}, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if keys, when, _, _ := s.ChannelTrailers("@ingresso-com|duna parte 2|2024"); !reflect.DeepEqual(keys, []string{"yKgC409auJs"}) || !when.Equal(at.Add(time.Hour)) {
		t.Errorf("replaced = %v %v", keys, when)
	}
}
