package auth

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestNewTokenHashes(t *testing.T) {
	plain, hash := NewToken()
	plain2, _ := NewToken()
	if len(plain) < 40 || plain == plain2 {
		t.Errorf("tokens look weak: %q %q", plain, plain2)
	}
	if HashToken(plain) != hash || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(hash) {
		t.Errorf("hash %q", hash)
	}
}

func TestPairingFlow(t *testing.T) {
	s := newStore(t)
	p := &Pairings{Store: s, Now: time.Now}
	code, err := p.Start("Samsung RU7100")
	if err != nil || !regexp.MustCompile(`^\d{6}$`).MatchString(code) {
		t.Fatalf("code %q, %v", code, err)
	}
	if tok, status, err := p.Poll(code); err != nil || status != "pending" || tok != "" {
		t.Fatalf("poll before approval = %q %q %v", tok, status, err)
	}
	tv, err := p.Approve(code, "Office")
	if err != nil || tv.Name != "Office" {
		t.Fatalf("approve = %+v %v", tv, err)
	}
	tok, status, err := p.Poll(code)
	if err != nil || status != "approved" || HashToken(tok) != tv.TokenHash {
		t.Fatalf("poll after approval = %q %q %v", tok, status, err)
	}
	if _, _, err := p.Poll(code); err != ErrNotFound {
		t.Errorf("second poll err = %v, want ErrNotFound", err)
	}
	if _, err := p.Approve(code, "again"); err != ErrNotFound {
		t.Errorf("approve consumed code err = %v", err)
	}
}

func TestPairingExpires(t *testing.T) {
	s := newStore(t)
	now := time.Unix(1_700_000_000, 0)
	p := &Pairings{Store: s, Now: func() time.Time { return now }}
	code, _ := p.Start("tv")
	now = now.Add(11 * time.Minute)
	if _, _, err := p.Poll(code); err != ErrNotFound {
		t.Errorf("expired poll err = %v", err)
	}
	if _, err := p.Approve(code, "x"); err != ErrNotFound {
		t.Errorf("expired approve err = %v", err)
	}
}

func TestPairingUnknownCode(t *testing.T) {
	p := &Pairings{Store: newStore(t), Now: time.Now}
	if _, _, err := p.Poll("000000"); err != ErrNotFound {
		t.Errorf("unknown poll err = %v", err)
	}
}

type fixture struct {
	s     *store.Store
	a     *StreamAuthorizer
	token string
	tv    store.TV
}

func setup(t *testing.T) fixture {
	s := newStore(t)
	src, _ := s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://go2rtc:1984"})
	s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "cam01_sd", Name: "c1", Kind: "camera", StreamRef: "cam01_sd"},
		{Key: "cam02_sd", Name: "c2", Kind: "camera", StreamRef: "cam02_sd"},
	})
	m3u, _ := s.CreateSource(store.Source{Kind: "m3u", Name: "list", URL: "http://x"})
	s.UpsertChannels(m3u.ID, []store.ChannelEntry{{Key: "s", Name: "s", Kind: "stream", StreamRef: "http://iptv/1.ts"}})
	chs, _ := s.ListChannels(false)
	for _, c := range chs {
		switch c.Key {
		case "cam02_sd":
			s.UpdateChannel(c.ID, "", true)
		case "s":
			s.UpdateChannel(c.ID, "", false)
		}
	}
	plain, hash := NewToken()
	tv, _ := s.CreateTV("Office", hash)
	return fixture{s: s, a: &StreamAuthorizer{Store: s}, token: plain, tv: tv}
}

func TestCheckValid(t *testing.T) {
	f := setup(t)
	if got := f.a.Check("/api/ws?src=cam01_sd&token=" + f.token); got != http.StatusOK {
		t.Errorf("valid = %d", got)
	}
}

func TestCheckRevokedTV401(t *testing.T) {
	f := setup(t)
	f.s.RevokeTV(f.tv.ID)
	if got := f.a.Check("/api/ws?src=cam01_sd&token=" + f.token); got != http.StatusUnauthorized {
		t.Errorf("revoked = %d", got)
	}
}

func TestCheckMissingOrRepeatedParams401(t *testing.T) {
	f := setup(t)
	for _, uri := range []string{
		"/api/ws?src=cam01_sd",
		"/api/ws?token=" + f.token,
		"/api/ws?src=cam01_sd&token=wrong",
		"/api/ws?src=cam01_sd&token=" + f.token + "&token=" + f.token,
		"/api/ws?src=cam01_sd&src=cam02_sd&token=" + f.token,
		"",
		"%zz",
	} {
		if got := f.a.Check(uri); got != http.StatusUnauthorized {
			t.Errorf("Check(%q) = %d, want 401", uri, got)
		}
	}
}

func TestCheckHiddenCamera403(t *testing.T) {
	f := setup(t)
	if got := f.a.Check("/api/ws?src=cam02_sd&token=" + f.token); got != http.StatusForbidden {
		t.Errorf("hidden camera = %d", got)
	}
	if got := f.a.Check("/api/ws?src=cam99&token=" + f.token); got != http.StatusForbidden {
		t.Errorf("unknown camera = %d", got)
	}
}

func TestCheckNonCameraSrc403(t *testing.T) {
	f := setup(t)
	if got := f.a.Check("/api/ws?src=http://iptv/1.ts&token=" + f.token); got != http.StatusForbidden {
		t.Errorf("stream src = %d", got)
	}
}

func TestCheckAllowsExtraStreamsToLiveTVsOnly(t *testing.T) {
	f := setup(t)
	f.a.Extra = []string{"cam02_sd"}
	if got := f.a.Check("/api/ws?src=cam02_sd&token=" + f.token); got != http.StatusOK {
		t.Errorf("extra stream = %d", got)
	}
	if got := f.a.Check("/api/ws?src=cam02_sd&token=nope"); got != http.StatusUnauthorized {
		t.Errorf("extra stream without a valid token = %d", got)
	}
	if got := f.a.Check("/api/ws?src=cam03_sd&token=" + f.token); got != http.StatusForbidden {
		t.Errorf("stream not in the extra list = %d", got)
	}
}

func TestApproveWithoutANameUsesTheTVsLabel(t *testing.T) {
	p := &Pairings{Store: newStore(t), Now: time.Now}
	code, _ := p.Start("Samsung URU7100")
	tv, err := p.Approve(code, "")
	if err != nil || tv.Name != "Samsung URU7100" {
		t.Fatalf("approve = %+v %v", tv, err)
	}
}

type fakeRegistrar struct {
	names, sources []string
	err            error
}

func (f *fakeRegistrar) Register(_ context.Context, name, source string) error {
	f.names = append(f.names, name)
	f.sources = append(f.sources, source)
	return f.err
}

func TestCheckRegistersAVisibleChannelInGo2rtc(t *testing.T) {
	f := setup(t)
	chs, _ := f.s.ListChannels(true)
	var stream, camera store.Channel
	for _, c := range chs {
		if c.Kind == "stream" {
			stream = c
		} else {
			camera = c
		}
	}
	uri := func(src string) string { return "/api/ws?src=" + src + "&token=" + f.token }
	name := "tvlive_ch_" + strconv.FormatInt(stream.ID, 10)

	if got := f.a.Check(uri(name)); got != http.StatusForbidden {
		t.Errorf("without go2rtc = %d", got)
	}
	reg := &fakeRegistrar{}
	f.a.Channels, f.a.Input = reg, "tvlive"
	if got := f.a.Check(uri(name)); got != http.StatusOK {
		t.Fatalf("visible channel = %d", got)
	}
	if len(reg.names) != 1 || reg.names[0] != name || reg.sources[0] != "ffmpeg:http://iptv/1.ts#video=copy#audio=aac#input=tvlive" {
		t.Errorf("registered %q %q", reg.names, reg.sources)
	}
	if got := f.a.Check("/api/ws?src=" + name + "&token=wrong"); got != http.StatusUnauthorized || len(reg.names) != 1 {
		t.Errorf("bad token = %d (must not register)", got)
	}
	if got := f.a.Check(uri("tvlive_ch_" + strconv.FormatInt(camera.ID, 10))); got != http.StatusForbidden {
		t.Errorf("a camera id as a channel stream = %d", got)
	}
	if got := f.a.Check(uri("tvlive_ch_99999")); got != http.StatusForbidden {
		t.Errorf("unknown channel = %d", got)
	}
	f.s.UpdateChannel(stream.ID, "", true)
	if got := f.a.Check(uri(name)); got != http.StatusForbidden {
		t.Errorf("hidden channel = %d", got)
	}
	f.s.UpdateChannel(stream.ID, "", false)
	reg.err = errors.New("go2rtc down")
	if got := f.a.Check(uri(name)); got != http.StatusBadGateway {
		t.Errorf("go2rtc refused = %d", got)
	}
}

func TestCheckRegistersAHiddenCopyOfAVisibleChannel(t *testing.T) {
	f := setup(t)
	src, _ := f.s.CreateSource(store.Source{Kind: "m3u", Name: "dedupe", URL: "http://y"})
	f.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "fhd", Name: "News FHD", Kind: "stream", StreamRef: "http://iptv/fhd"},
		{Key: "hd", Name: "News HD", Kind: "stream", StreamRef: "http://iptv/hd", Duplicate: true, CopyOf: "fhd"},
		{Key: "loose", Name: "Other", Kind: "stream", StreamRef: "http://iptv/loose"},
	})
	byKey := map[string]store.Channel{}
	all, _ := f.s.ListChannels(false)
	for _, c := range all {
		if c.SourceID == src.ID {
			byKey[c.Key] = c
		}
	}
	f.s.UpdateChannel(byKey["fhd"].ID, "", false)
	reg := &fakeRegistrar{}
	f.a.Channels = reg
	uri := func(id int64) string {
		return "/api/ws?src=tvlive_ch_" + strconv.FormatInt(id, 10) + "&token=" + f.token
	}

	if got := f.a.Check(uri(byKey["hd"].ID)); got != http.StatusOK {
		t.Fatalf("hidden copy of a visible channel = %d", got)
	}
	if len(reg.sources) != 1 || reg.sources[0] != "ffmpeg:http://iptv/hd#video=copy#audio=aac" {
		t.Errorf("registered %q", reg.sources)
	}
	if got := f.a.Check(uri(byKey["loose"].ID)); got != http.StatusForbidden {
		t.Errorf("hidden stream that is no copy = %d", got)
	}
	f.s.UpdateChannel(byKey["fhd"].ID, "", true)
	if got := f.a.Check(uri(byKey["hd"].ID)); got != http.StatusForbidden {
		t.Errorf("copy of a hidden channel = %d", got)
	}
}

func TestCheckRegistersARadioAudioOnly(t *testing.T) {
	f := setup(t)
	src, _ := f.s.CreateSource(store.Source{Kind: "m3u", Name: "radios", URL: "http://z"})
	f.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "fm", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://iptv/fm"}})
	var fm store.Channel
	all, _ := f.s.ListChannels(false)
	for _, c := range all {
		if c.Key == "fm" {
			fm = c
		}
	}
	f.s.UpdateChannel(fm.ID, "", false)
	reg := &fakeRegistrar{}
	f.a.Channels = reg
	if got := f.a.Check("/api/ws?src=tvlive_ch_" + strconv.FormatInt(fm.ID, 10) + "&token=" + f.token); got != http.StatusOK {
		t.Fatalf("radio = %d", got)
	}
	if len(reg.sources) != 1 || reg.sources[0] != "ffmpeg:http://iptv/fm#audio=aac" {
		t.Errorf("registered %q", reg.sources)
	}
}

func TestCheckRegistersAnH264FileAtItsMinute(t *testing.T) {
	f := setup(t)
	src, _ := f.s.CreateSource(store.Source{Kind: "m3u", Name: "vod", URL: "http://v"})
	f.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "G", URL: "http://iptv/movie/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Maya", Group: "G", URL: "http://iptv/movie/2.mp4"},
	})
	movies, _, _ := f.s.VODCatalog("movie")
	duna, maya := movies[0].ID, movies[1].ID
	f.s.SetVODMedia("movie", duna, "h264", 6000)
	f.s.SetVODMedia("movie", maya, "hevc", 6000)
	reg := &fakeRegistrar{}
	f.a.Channels = reg
	uri := func(name string) string { return "/api/ws?src=" + name + "&token=" + f.token }
	if got := f.a.Check(uri(channels.VODStreamName("movie", duna, 41))); got != http.StatusForbidden {
		t.Errorf("without the VOD templates = %d", got)
	}
	f.a.VODInput, f.a.VODVideo = "tvlive_vod10", "tvlive_h264"
	if got := f.a.Check(uri(channels.VODStreamName("movie", duna, 41))); got != http.StatusOK {
		t.Fatalf("h264 movie = %d", got)
	}
	if len(reg.sources) != 1 || reg.names[0] != "tvlive_vod10_m"+strconv.FormatInt(duna, 10)+"_41" ||
		reg.sources[0] != "ffmpeg:http://iptv/movie/1.mp4#input=tvlive_vod10_41#video=tvlive_h264#audio=aac" {
		t.Errorf("registered %q %q", reg.names, reg.sources)
	}
	if got := f.a.Check(uri(channels.VODStreamName("movie", maya, 0))); got != http.StatusForbidden {
		t.Errorf("hevc movie (plays directly) = %d", got)
	}
	if got := f.a.Check(uri(channels.VODStreamName("movie", 9999, 0))); got != http.StatusForbidden {
		t.Errorf("unknown movie = %d", got)
	}
	if got := f.a.Check("/api/ws?src=" + channels.VODStreamName("movie", duna, 0) + "&token=wrong"); got != http.StatusUnauthorized {
		t.Errorf("bad token = %d", got)
	}
}
