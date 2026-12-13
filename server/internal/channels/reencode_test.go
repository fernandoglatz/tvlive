package channels

import "testing"

func TestChannelReencodeSourceUsesGo2rtcTemplates(t *testing.T) {
	got := ChannelReencodeSource("http://iptv/1.ts", "tvlive_vaapi", "tvlive_h264")
	if want := "ffmpeg:http://iptv/1.ts#video=tvlive_h264#audio=aac#input=tvlive_vaapi"; got != want {
		t.Errorf("source = %q, want %q", got, want)
	}
}

func TestChannelReencodeSourceRefusesWhatGo2rtcCannotTake(t *testing.T) {
	cases := []struct{ url, input, video string }{
		{"rtsp://cam/1", "in", "vid"},       // not http(s)
		{"http://iptv/a b", "in", "vid"},    // space in the URL
		{"http://iptv/1#x", "in", "vid"},    // '#' in the URL
		{"http://iptv/1", "", "vid"},        // no input template
		{"http://iptv/1", "in", ""},         // no video template
		{"http://iptv/1", "in#x", "vid"},    // template names cannot carry go2rtc params
		{"http://iptv/1", "in", "vid=copy"}, //
		{"http://iptv/1", "in", "v id"},     //
	}
	for _, c := range cases {
		if got := ChannelReencodeSource(c.url, c.input, c.video); got != "" {
			t.Errorf("ChannelReencodeSource(%q, %q, %q) = %q, want \"\"", c.url, c.input, c.video, got)
		}
	}
}
