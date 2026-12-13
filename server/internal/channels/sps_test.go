package channels

import "testing"

// SPSs taken from IPTV channels on 2026-12-05 (base64 NAL units, as go2rtc's SDP carries them).
const (
	spsGloboRJ    = "Z2QAKaxyFAeAIn5cBEAAAAMAQAAADzgYAAVBtAACoNu97gPhAIIs" // High, max_num_reorder_frames 1 (IBBBP)
	spsCNT        = "J2QAH6wTGlgUAW7AWoMDAyAAAH0gAB1MEeLEkLA="             // High, max_num_reorder_frames 3
	spsAandE      = "Z01AKpWgHgCJ+XAWoCAgKAAAH0gAB1MHAAADAJiWgAAmJaXeXBQ=" // Main, no bitstream_restriction (no B-frames)
	spsBandSports = "Z2QAKawrIA8ARPy4CIAAAfSAAHUwcAAAHoSAAAPQkBd5cFA="     // High, no bitstream_restriction (no B-frames)
)

// sdpWith is the SDP go2rtc showed for GLOBO RJ's producer, with another SPS in it.
func sdpWith(sps string) string {
	return "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=No Name\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\n" +
		"a=tool:libavformat 62.12.103\r\nm=video 0 RTP/AVP 96\r\na=framerate:30\r\n" +
		"a=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=" + sps +
		",aPkryw==; profile-level-id=640029\r\na=control:streamid=0\r\nm=audio 0 RTP/AVP 97\r\n" +
		"b=AS:128\r\na=rtpmap:97 MPEG4-GENERIC/48000/2\r\na=control:streamid=1\r\n"
}

func TestReordersFramesReadsTheSPSInTheSDP(t *testing.T) {
	cases := []struct {
		name            string
		sdp             string
		reorders, known bool
	}{
		{"B-frames, one reordered (GLOBO RJ)", sdpWith(spsGloboRJ), true, true},
		{"B-frames, three reordered (CNT)", sdpWith(spsCNT), true, true},
		{"Main profile that does not say (A&E)", sdpWith(spsAandE), false, false},
		{"High profile that does not say (BAND SPORTS)", sdpWith(spsBandSports), false, false},
		{"no SDP yet", "", false, false},
		{"audio only", "v=0\r\nm=audio 0 RTP/AVP 97\r\na=rtpmap:97 MPEG4-GENERIC/48000/2\r\n", false, false},
		{"not base64", sdpWith("%%%"), false, false},
		{"not an SPS (a PPS first)", sdpWith("aPkryw=="), false, false},
		{"cut short", sdpWith(spsGloboRJ[:12]), false, false},
		{"empty parameter sets", sdpWith(""), false, false},
	}
	for _, c := range cases {
		reorders, known := ReordersFrames(c.sdp)
		if reorders != c.reorders || known != c.known {
			t.Errorf("%s: ReordersFrames = %v, %v; want %v, %v", c.name, reorders, known, c.reorders, c.known)
		}
	}
}

func TestReordersFramesSaysNoForABaselineSPSWithoutVUI(t *testing.T) {
	// Baseline profile (66) cannot carry B-frames, VUI or not: 66, constraint_set0/1, level 30,
	// sps id 0, log2_max_frame_num 4, poc type 2, 1 ref, 1280x720, frame_mbs_only, no VUI.
	if reorders, known := ReordersFrames(sdpWith("Z0LAHtoBQBbk")); reorders || !known {
		t.Errorf("baseline = %v, %v; want false, true", reorders, known)
	}
}

// SPSs of ffmpeg's test pattern encoded by libx264 (High, 1080), interlaced and not
// (2026-12-10, generated in the go2rtc container).
const (
	spsInterlaced  = "Z2QAKKzZQHgET94CIAAAAwAgAAAHg+LFssA="
	spsProgressive = "Z2QAKKzZQHgCJ+XARAAAAwAEAAADAPA8YMZY"
)

func TestInterlacedReadsFrameMbsOnly(t *testing.T) {
	if got, known := Interlaced(sdpWith(spsInterlaced)); !got || !known {
		t.Errorf("interlaced SPS = %v %v, want true true", got, known)
	}
	if got, known := Interlaced(sdpWith(spsProgressive)); got || !known {
		t.Errorf("progressive SPS = %v %v, want false true", got, known)
	}
	if _, known := Interlaced("v=0\r\nm=video 0 RTP/AVP 96\r\n"); known {
		t.Error("no SPS in the SDP: unknown")
	}
}
