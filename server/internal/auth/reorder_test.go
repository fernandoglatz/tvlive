package auth

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// SDPs go2rtc showed on 2026-12-05: GLOBO RJ (High, B-frames: max_num_reorder_frames 1)
// and A&E (Main, no B-frames: its SPS does not say).
const (
	sdpBFrames   = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=Z2QAKaxyFAeAIn5cBEAAAAMAQAAADzgYAAVBtAACoNu97gPhAIIs,aPkryw==; profile-level-id=640029\r\n"
	sdpNoBFrames = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1; sprop-parameter-sets=Z01AKpWgHgCJ+XAWoCAgKAAAH0gAB1MHAAADAJiWgAAmJaXeXBQ=,aO48gA==; profile-level-id=4d402a\r\n"
)

// fakeInspector answers StreamSDP from a script: one answer per look, the last repeated.
type fakeInspector struct {
	mu      sync.Mutex
	answers []string
	err     error
	names   []string
}

func (f *fakeInspector) StreamSDP(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names = append(f.names, name)
	if f.err != nil {
		return "", f.err
	}
	sdp := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	return sdp, nil
}

func (f *fakeInspector) looks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.names)
}

// reencodeFixture: the fixture's visible stream channel, go2rtc fakes and a Reencoder.
func reencodeFixture(t *testing.T, insp *fakeInspector) (fixture, *fakeRegistrar, string) {
	f := setup(t)
	reg := &fakeRegistrar{}
	f.a.Channels, f.a.Input = reg, "tvlive"
	f.a.Reencode = &Reencoder{Store: f.s, Inspect: insp, Input: "tvlive_vaapi", Video: "tvlive_h264",
		Every: time.Millisecond, Wait: time.Second}
	chs, _ := f.s.ListChannels(true)
	for _, c := range chs {
		if c.Kind == "stream" {
			return f, reg, "tvlive_ch_" + strconv.FormatInt(c.ID, 10)
		}
	}
	t.Fatal("no stream channel")
	return f, reg, ""
}

const (
	copySource     = "ffmpeg:http://iptv/1.ts#video=copy#audio=aac#input=tvlive"
	reencodeSource = "ffmpeg:http://iptv/1.ts#video=tvlive_h264#audio=aac#input=tvlive_vaapi"
)

func TestCheckReencodesAChannelWithBFramesFromItsNextTune(t *testing.T) {
	insp := &fakeInspector{answers: []string{sdpBFrames}}
	f, reg, name := reencodeFixture(t, insp)
	uri := "/api/ws?src=" + name + "&token=" + f.token

	if got := f.a.Check(uri); got != http.StatusOK {
		t.Fatalf("first tune = %d", got)
	}
	f.a.Reencode.wg.Wait()
	if got := f.a.Check(uri); got != http.StatusOK {
		t.Fatalf("second tune = %d", got)
	}
	if len(reg.sources) != 2 || reg.sources[0] != copySource || reg.sources[1] != reencodeSource {
		t.Errorf("registered %q: want a copy, then the re-encode", reg.sources)
	}
	if len(insp.names) != 1 || insp.names[0] != name {
		t.Errorf("looked at %q: want %s once", insp.names, name)
	}
	// Remembered across restarts.
	again := &Reencoder{Store: f.s, Inspect: &fakeInspector{answers: []string{""}}, Input: "tvlive_vaapi", Video: "tvlive_h264"}
	id, _ := strconv.ParseInt(name[len("tvlive_ch_"):], 10, 64)
	if !again.Has(id) {
		t.Error("a new Reencoder on the same store forgot the channel")
	}
}

func TestCheckKeepsCopyingAChannelWithoutBFrames(t *testing.T) {
	insp := &fakeInspector{answers: []string{sdpNoBFrames}}
	f, reg, name := reencodeFixture(t, insp)
	uri := "/api/ws?src=" + name + "&token=" + f.token
	f.a.Check(uri)
	f.a.Reencode.wg.Wait()
	f.a.Check(uri)
	f.a.Reencode.wg.Wait()
	if len(reg.sources) != 2 || reg.sources[0] != copySource || reg.sources[1] != copySource {
		t.Errorf("registered %q: want copies", reg.sources)
	}
	if insp.looks() != 1 {
		t.Errorf("looked %d times: once per server run is enough", insp.looks())
	}
}

func TestReencoderWaitsForTheStreamToStart(t *testing.T) {
	insp := &fakeInspector{answers: []string{"", "", sdpBFrames}}
	f, reg, name := reencodeFixture(t, insp)
	uri := "/api/ws?src=" + name + "&token=" + f.token
	f.a.Check(uri)
	f.a.Reencode.wg.Wait()
	f.a.Check(uri)
	if insp.looks() != 3 || len(reg.sources) != 2 || reg.sources[1] != reencodeSource {
		t.Errorf("looks %d, registered %q", insp.looks(), reg.sources)
	}
}

func TestReencoderGivesUpAndLooksAgainOnTheNextTune(t *testing.T) {
	for _, insp := range []*fakeInspector{
		{answers: []string{""}},                 // never started (the TV went away)
		{err: errors.New("go2rtc unreachable")}, // go2rtc down
	} {
		f, reg, name := reencodeFixture(t, insp)
		f.a.Reencode.Wait = 20 * time.Millisecond
		uri := "/api/ws?src=" + name + "&token=" + f.token
		f.a.Check(uri)
		f.a.Reencode.wg.Wait()
		first := insp.looks()
		f.a.Check(uri)
		f.a.Reencode.wg.Wait()
		if first == 0 || insp.looks() <= first {
			t.Errorf("looks %d then %d: want another look on the next tune", first, insp.looks())
		}
		if len(reg.sources) != 2 || reg.sources[1] != copySource {
			t.Errorf("registered %q: want copies", reg.sources)
		}
	}
}

func TestReencoderLeavesRadiosAlone(t *testing.T) {
	insp := &fakeInspector{answers: []string{sdpBFrames}}
	f, reg, _ := reencodeFixture(t, insp)
	src, _ := f.s.CreateSource(store.Source{Kind: "m3u", Name: "radios", URL: "http://z"})
	f.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "fm", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://iptv/fm"}})
	all, _ := f.s.ListChannels(false)
	for _, c := range all {
		if c.Key == "fm" {
			f.s.UpdateChannel(c.ID, "", false)
			f.a.Check("/api/ws?src=tvlive_ch_" + strconv.FormatInt(c.ID, 10) + "&token=" + f.token)
		}
	}
	f.a.Reencode.wg.Wait()
	if insp.looks() != 0 || len(reg.sources) != 1 || reg.sources[0] != "ffmpeg:http://iptv/fm#audio=aac#input=tvlive" {
		t.Errorf("looks %d, registered %q: a radio has no video to look at", insp.looks(), reg.sources)
	}
}

func TestReencoderWithoutTemplatesKeepsCopying(t *testing.T) {
	insp := &fakeInspector{answers: []string{sdpBFrames}}
	f, reg, name := reencodeFixture(t, insp)
	f.a.Reencode.Video = "" // misconfigured: nothing to re-encode with
	uri := "/api/ws?src=" + name + "&token=" + f.token
	f.a.Check(uri)
	f.a.Reencode.wg.Wait()
	f.a.Check(uri)
	if len(reg.sources) != 2 || reg.sources[1] != copySource {
		t.Errorf("registered %q: want copies", reg.sources)
	}
}

func TestReencoderReadsABrokenSettingAsEmpty(t *testing.T) {
	s := newStore(t)
	s.SetSetting(reencodeSetting, "12,x,,7")
	r := &Reencoder{Store: s}
	if !r.Has(12) || !r.Has(7) || r.Has(0) {
		t.Errorf("Has(12, 7, 0) = %v %v %v", r.Has(12), r.Has(7), r.Has(0))
	}
	var none *Reencoder
	if none.Has(12) {
		t.Error("a nil Reencoder re-encodes nothing")
	}
	none.Watch(12, "x") // no-op, no panic
}

// 2026-12-10, CNN "in slow motion": the server says which channels are interlaced (MSE can
// play fields slower than real time), so the next step rests on evidence.
func TestReencoderLogsAnInterlacedChannel(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	sdp := strings.Replace(sdpNoBFrames, "sprop-parameter-sets=", "sprop-parameter-sets=Z2QAKKzZQHgET94CIAAAAwAgAAAHg+LFssA=,", 1)
	insp := &fakeInspector{answers: []string{sdp}}
	f, _, name := reencodeFixture(t, insp)
	f.a.Check("/api/ws?src=" + name + "&token=" + f.token)
	f.a.Reencode.wg.Wait()
	if !strings.Contains(buf.String(), "is interlaced") {
		t.Errorf("log = %q, want the channel said interlaced", buf.String())
	}
}
