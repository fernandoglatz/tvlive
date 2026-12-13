package channels

import "testing"

func TestVODStreamNamesRoundTrip(t *testing.T) {
	name := VODStreamName("movie", 123, 41)
	if name != "tvlive_vod10_m123_41" {
		t.Fatalf("name = %q", name)
	}
	kind, id, step, ok := ParseVODStream(name)
	if !ok || kind != "movie" || id != 123 || step != 41 {
		t.Errorf("parsed = %q %d %d %v", kind, id, step, ok)
	}
	if k, i, m, ok := ParseVODStream(VODStreamName("episode", 7, 0)); !ok || k != "episode" || i != 7 || m != 0 {
		t.Errorf("episode = %q %d %d %v", k, i, m, ok)
	}
	for _, bad := range []string{"tvlive_ch_1", "tvlive_vod10_x1_2", "tvlive_vod10_m1", "tvlive_vod10_m0_1", "tvlive_vod10_m1_-1",
		"tvlive_vod10_m1_2161", "tvlive_vod_m1_41"} { // the last: a per-minute name from before
		if _, _, _, ok := ParseVODStream(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
	if VODStreamName("movie", 1, 50000) != "tvlive_vod10_m1_2160" {
		t.Error("steps past the last seek point (6 h) are clamped")
	}
}

func TestVODStreamSourceSeeksWithTheMinutesTemplateAndReencodes(t *testing.T) {
	got := VODStreamSource("http://h/movie/u/p/1.mp4", "tvlive_vod", 41, "tvlive_h264")
	if got != "ffmpeg:http://h/movie/u/p/1.mp4#input=tvlive_vod_41#video=tvlive_h264#audio=aac" {
		t.Errorf("source = %q", got)
	}
	if VODStreamSource("http://h/a b.mp4", "tvlive_vod", 1, "v") != "" || VODStreamSource("file:///x", "tvlive_vod", 1, "v") != "" {
		t.Error("addresses go2rtc cannot take give no source")
	}
}
