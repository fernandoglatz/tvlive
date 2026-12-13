package channels

import (
	"encoding/json"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func sample() []store.Channel {
	return []store.Channel{
		{ID: 1, Name: "Câmera 01", Kind: "camera", StreamRef: "cam01_sd", Position: 1},
		{ID: 2, Name: "Hidden", Kind: "camera", StreamRef: "cam02_sd", Position: 2, Hidden: true},
		{ID: 3, Name: "Gone", Kind: "stream", StreamRef: "http://x/gone.ts", Position: 3, Missing: true},
		{ID: 4, Name: "News", Logo: "http://logo/n.png", Group: "G", Kind: "stream", StreamRef: "http://iptv/live/1.ts", Position: 4},
	}
}

func TestBuildTVListNumbersVisibleOnly(t *testing.T) {
	got := BuildTVList(sample(), "https://lan.example:8443", "tok", nil)
	if len(got) != 2 || got[0].Number != 1 || got[1].Number != 2 || got[1].Name != "News" {
		t.Errorf("list = %+v", got)
	}
	if got[1].URL != "http://iptv/live/1.ts" || got[1].Logo != "http://logo/n.png" || got[1].Group != "G" || got[1].Kind != "stream" {
		t.Errorf("stream entry = %+v", got[1])
	}
}

func TestBuildTVListCameraURL(t *testing.T) {
	got := BuildTVList(sample(), "https://lan.example:8443/", "tok", nil)
	if got[0].URL != "wss://lan.example:8443/api/ws?src=cam01_sd&token=tok" {
		t.Errorf("https camera url = %s", got[0].URL)
	}
	got = BuildTVList(sample(), "http://lan.example", "tok", nil)
	if got[0].URL != "ws://lan.example/api/ws?src=cam01_sd&token=tok" {
		t.Errorf("http camera url = %s", got[0].URL)
	}
}

func TestBuildTVListEscapesSrc(t *testing.T) {
	chs := []store.Channel{{Name: "odd", Kind: "camera", StreamRef: "cam 1&x=y"}}
	got := BuildTVList(chs, "https://lan.example:8443", "a+b", nil)
	if got[0].URL != "wss://lan.example:8443/api/ws?src=cam+1%26x%3Dy&token=a%2Bb" {
		t.Errorf("escaped url = %s", got[0].URL)
	}
}

func TestBuildTVListEmpty(t *testing.T) {
	b, _ := json.Marshal(BuildTVList(nil, "https://lan.example", "t", nil))
	if string(b) != "[]" {
		t.Errorf("empty list JSON = %s", b)
	}
}

func TestTVChannelJSONNames(t *testing.T) {
	b, _ := json.Marshal(TVChannel{ID: 7, Favorite: true, Number: 1, Name: "n", Logo: "l", Group: "g", Kind: "camera", URL: "u"})
	want := `{"id":7,"favorite":true,"number":1,"name":"n","logo":"l","group":"g","kind":"camera","url":"u"}`
	if string(b) != want {
		t.Errorf("json = %s", b)
	}
}

func TestBuildTVListGroupFallsBackToSourceName(t *testing.T) {
	chs := []store.Channel{
		{SourceID: 1, Name: "Câmera 01", Kind: "camera", StreamRef: "cam01"},
		{SourceID: 2, Name: "News", Group: "Canais | News", Kind: "stream", StreamRef: "http://x/1.ts"},
		{SourceID: 2, Name: "Other", Kind: "stream", StreamRef: "http://x/2.ts"},
	}
	got := BuildTVList(chs, "https://lan", "t", map[int64]string{1: "Câmeras (DVR)", 2: "Free TV"})
	if got[0].Group != "Câmeras (DVR)" || got[1].Group != "Canais | News" || got[2].Group != "Free TV" {
		t.Errorf("groups = %q %q %q", got[0].Group, got[1].Group, got[2].Group)
	}
}

func TestGroupOfPrefersChannelGroupThenSourceName(t *testing.T) {
	names := map[int64]string{1: "cams"}
	if g := GroupOf(store.Channel{SourceID: 1, Group: "Favoritos"}, names); g != "Favoritos" {
		t.Errorf("with group = %q", g)
	}
	if g := GroupOf(store.Channel{SourceID: 1}, names); g != "cams" {
		t.Errorf("without group = %q", g)
	}
	if g := GroupOf(store.Channel{SourceID: 9}, names); g != "" {
		t.Errorf("unknown source = %q", g)
	}
}

func TestBuildTVListCarriesTheChannelID(t *testing.T) {
	got := BuildTVList([]store.Channel{{ID: 42, Name: "A", Kind: "stream", StreamRef: "http://s"}}, "https://lan", "t", nil)
	if len(got) != 1 || got[0].ID != 42 || got[0].Favorite {
		t.Errorf("got %+v", got)
	}
}

func TestChannelStreamNamesAndSources(t *testing.T) {
	name := ChannelStreamName(42)
	if name != "tvlive_ch_42" {
		t.Errorf("name = %q", name)
	}
	if id, ok := ChannelStreamID(name); !ok || id != 42 {
		t.Errorf("id = %d %v", id, ok)
	}
	for _, bad := range []string{"cam01_sd", "tvlive_ch_", "tvlive_ch_x", "tvlive_ch_-1", "tvlive_ch_0"} {
		if _, ok := ChannelStreamID(bad); ok {
			t.Errorf("ChannelStreamID(%q) accepted", bad)
		}
	}
	if got := ChannelStreamSource("http://h/u/p/1", "", false); got != "ffmpeg:http://h/u/p/1#video=copy#audio=aac" {
		t.Errorf("source = %q", got)
	}
	if got := ChannelStreamSource("https://h/live.ts", "tvlive", false); got != "ffmpeg:https://h/live.ts#video=copy#audio=aac#input=tvlive" {
		t.Errorf("with input = %q", got)
	}
	if got := ChannelStreamSource("http://h/1", "bad template", false); got != "ffmpeg:http://h/1#video=copy#audio=aac" {
		t.Errorf("an input with spaces is left out: %q", got)
	}
	for _, bad := range []string{"rtsp://h/1", "http://h/a b", "http://h/1#x", "file:///etc/passwd", "exec:rm", "", "http://"} {
		if got := ChannelStreamSource(bad, "", false); got != "" {
			t.Errorf("ChannelStreamSource(%q) = %q", bad, got)
		}
	}
}

func TestIsRadioByGroup(t *testing.T) {
	for grp, want := range map[string]bool{"RADIOS": true, "Rádios FM": true, "Canais | Radio": true, "Canais | Notícias": false, "Radiohead Shows": false, "": false} {
		c := store.Channel{Kind: "stream", Group: grp}
		if got := IsRadio(c); got != want {
			t.Errorf("%q = %v, want %v", grp, got, want)
		}
	}
	if IsRadio(store.Channel{Kind: "camera", Group: "RADIOS"}) {
		t.Error("a camera is never a radio")
	}
}

func TestChannelStreamSourceForARadioIsAudioOnly(t *testing.T) {
	if got := ChannelStreamSource("http://iptv/r/1", "tvlive", true); got != "ffmpeg:http://iptv/r/1#audio=aac#input=tvlive" {
		t.Errorf("radio = %q", got)
	}
}

func TestBuildTVListMarksRadios(t *testing.T) {
	got := BuildTVList([]store.Channel{{ID: 1, Name: "89 FM", Kind: "stream", Group: "RADIOS", StreamRef: "http://r/1"}}, "http://lan", "tok", nil)
	if len(got) != 1 || !got[0].Radio {
		t.Errorf("list = %+v", got)
	}
}
