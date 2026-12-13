package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/mp4probe"
	"fernandoglatz/tvlive/internal/store"
)

type startJSON struct {
	Mode            string
	MSE, URL, Proxy string
	Start, Position float64
	Duration        float64
	Joined          bool
}

// sharingEnv: go2rtc and its VOD templates configured; files probe as h264 unless their
// URL says hevc.
func sharingEnv(t *testing.T) (*env, map[string]int64, *[]string) {
	t.Helper()
	e := newEnv(t)
	e.srv.Authz.Channels = okRegistrar{}
	e.srv.Authz.VODInput, e.srv.Authz.VODVideo = "tvlive_vod", "tvlive_h264"
	probes := &[]string{}
	e.srv.VODProbe = func(_ context.Context, u string) (mp4probe.Info, error) {
		*probes = append(*probes, u)
		switch {
		case strings.Contains(u, "hevc"):
			return mp4probe.Info{Codec: "hevc", Length: 7000}, nil
		case strings.Contains(u, "down"):
			return mp4probe.Info{}, errors.New("provider down")
		}
		return mp4probe.Info{Codec: "h264", Width: 1920, Height: 1080, Length: 6000}, nil
	}
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x", MaxStreams: 1})
	e.s.UpsertVOD(src.ID, []store.VODEntry{
		{Kind: "movie", Key: "1", Name: "Duna", Group: "G", URL: "http://f/h264/1.mp4"},
		{Kind: "movie", Key: "2", Name: "Maya 4K", Group: "G", URL: "http://f/hevc/2.mp4"},
		{Kind: "movie", Key: "3", Name: "Caiu", Group: "G", URL: "http://f/down/3.mp4"},
	})
	movies, _, _ := e.s.VODCatalog("movie")
	ids := map[string]int64{}
	for _, m := range movies {
		ids[m.Name] = m.ID
	}
	return e, ids, probes
}

func (e *env) vodTune(token string, id int64) int {
	return e.tvPost(token, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(id)+`}}`).Code
}

func (e *env) vodStart(token, path string, id int64, position int) startJSON {
	e.t.Helper()
	rec := e.tvPost(token, path, `{"kind":"movie","id":`+itoa(id)+`,"position":`+itoa(int64(position))+`}`)
	var out startJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		e.t.Fatalf("%s = %d %s", path, rec.Code, rec.Body)
	}
	return out
}

func TestVODStartSharesH264FilesThroughGo2rtcAndPlaysTheRestDirectly(t *testing.T) {
	e, ids, probes := sharingEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	e.vodTune(ana, ids["Duna"])
	got := e.vodStart(ana, "/api/tv/vod/start", ids["Duna"], 2475)
	want := "/api/ws?src=tvlive_vod10_m" + itoa(ids["Duna"]) + "_247&token="
	if got.Mode != "shared" || !strings.Contains(got.MSE, want) || got.Start != 2470 || got.Duration != 6000 || got.Joined {
		t.Fatalf("duna = %+v (shared from 2470 s: the 10 s step at or before 2475)", got)
	}
	if m, _ := e.s.VODTitle(ids["Duna"]); m.Codec != "h264" || m.Length != 6000 {
		t.Errorf("remembered = %q %v", m.Codec, m.Length)
	}
	maya := e.vodStart(ana, "/api/tv/vod/start", ids["Maya 4K"], 600)
	if maya.Mode != "direct" || maya.URL != "http://f/hevc/2.mp4" || maya.Position != 600 || maya.Duration != 7000 {
		t.Errorf("hevc = %+v (plays on the TV)", maya)
	}
	down := e.vodStart(ana, "/api/tv/vod/start", ids["Caiu"], 0)
	if down.Mode != "direct" {
		t.Errorf("unreadable now = %+v (direct, and asked again next time)", down)
	}
	if m, _ := e.s.VODTitle(ids["Caiu"]); m.Codec != "" {
		t.Errorf("a failed read is not remembered: %q", m.Codec)
	}
	e.vodStart(ana, "/api/tv/vod/start", ids["Duna"], 0)
	n := 0
	for _, p := range *probes {
		if strings.Contains(p, "h264") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("duna was read %d times, want once", n)
	}
}

func TestASecondTVJoinsTheTitleWhereItIs(t *testing.T) {
	e, ids, _ := sharingEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	bob := e.pairTVAs("bob@example.com", "Quarto")
	e.vodTune(ana, ids["Duna"])
	e.vodStart(ana, "/api/tv/vod/start", ids["Duna"], 2470)
	if code := e.vodTune(bob, ids["Duna"]); code != http.StatusOK {
		t.Fatalf("bob on the same shared movie = %d, want it to share the place", code)
	}
	got := e.vodStart(bob, "/api/tv/vod/start", ids["Duna"], 0)
	if !got.Joined || !strings.Contains(got.MSE, "_247&") || got.Position < 2470 {
		t.Errorf("bob = %+v, want ana's stream at its point", got)
	}
}

func TestTwoTVsOnADirectFileNeedTwoPlaces(t *testing.T) {
	e, ids, _ := sharingEnv(t)
	e.s.SetVODMedia("movie", ids["Maya 4K"], "hevc", 7000)
	ana := e.pairTVAs("ana@example.com", "Sala")
	bob := e.pairTVAs("bob@example.com", "Quarto")
	if code := e.vodTune(ana, ids["Maya 4K"]); code != http.StatusOK {
		t.Fatalf("ana = %d", code)
	}
	if code := e.vodTune(bob, ids["Maya 4K"]); code != http.StatusConflict {
		t.Errorf("bob on the same direct file = %d, want 409 (each TV opens its own connection)", code)
	}
}

func TestASeekMovesEveryTVOnTheTitle(t *testing.T) {
	e, ids, _ := sharingEnv(t)
	ana := e.pairTVAs("ana@example.com", "Sala")
	bob := e.pairTVAs("bob@example.com", "Quarto")
	e.vodTune(ana, ids["Duna"])
	e.vodStart(ana, "/api/tv/vod/start", ids["Duna"], 2470)
	e.vodTune(bob, ids["Duna"])
	e.vodStart(bob, "/api/tv/vod/start", ids["Duna"], 0)
	got := e.vodStart(ana, "/api/tv/vod/seek", ids["Duna"], 3016)
	if !strings.Contains(got.MSE, "_301&") || got.Start != 3010 {
		t.Fatalf("seek = %+v", got)
	}
	var notice struct {
		Notice *struct {
			By       string
			VODKind  string
			VODID    int64
			Position float64
			Moved    bool
		}
	}
	json.Unmarshal(poll(e, bob).Body.Bytes(), &notice)
	if n := notice.Notice; n == nil || n.By != "Sala" || n.VODKind != "movie" || n.VODID != ids["Duna"] || n.Position != 3010 || !n.Moved {
		t.Errorf("bob's notice = %+v", notice.Notice)
	}
	rec := e.tvPost(ana, "/api/tv/vod/seek", `{"kind":"movie","id":`+itoa(ids["Maya 4K"])+`,"position":10}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("seeking a direct file on the server = %d, want 400 (the TV seeks it)", rec.Code)
	}
}

func TestATVSharingAChannelFollowsOntoASharedMovie(t *testing.T) {
	e, ids, _ := sharingEnv(t)
	src, _ := e.s.GetSource(1)
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "h", Name: "HBO", Kind: "stream", StreamRef: "http://iptv/h"}})
	var hbo int64
	for _, c := range mustList(t, e.s) {
		if c.Name == "HBO" {
			hbo = c.ID
		}
	}
	e.s.UpdateChannel(hbo, "", false)
	e.s.SetVODMedia("movie", ids["Duna"], "h264", 6000)
	e.srv.TakeOverWait = 50 * time.Millisecond
	chrome := e.pairTVAs("ana@example.com", "Chrome")
	lg := e.pairTVAs("ana@example.com", "LG")
	tune(e, chrome, hbo, false)
	tune(e, lg, hbo, false)
	if code := e.vodTune(chrome, ids["Duna"]); code != http.StatusOK {
		t.Fatalf("chrome to the movie = %d (the LG follows)", code)
	}
	var notice struct {
		Notice *struct {
			Follow  bool
			VODKind string
			VODID   int64
			Channel string
		}
	}
	json.Unmarshal(poll(e, lg).Body.Bytes(), &notice)
	if n := notice.Notice; n == nil || !n.Follow || n.VODKind != "movie" || n.VODID != ids["Duna"] || n.Channel != "Duna" {
		t.Errorf("the LG's notice = %+v, want to follow onto the movie", notice.Notice)
	}
}

// countingRegistrar counts the streams registered in go2rtc.
type countingRegistrar struct{ names *[]string }

func (r countingRegistrar) Register(_ context.Context, name, _ string) error {
	*r.names = append(*r.names, name)
	return nil
}

// Movies and series play directly once TVLIVE_GO2RTC_VOD_INPUT is unset (the home
// server's choice, 2026-12-10), even H.264 files go2rtc could share; channels still
// go through go2rtc.
func TestWithoutVODTemplatesH264FilesPlayDirectly(t *testing.T) {
	e, ids, probes := sharingEnv(t)
	registered := &[]string{}
	e.srv.Authz.Channels = countingRegistrar{names: registered}
	e.srv.Authz.VODInput = ""
	ana := e.pairTVAs("ana@example.com", "Sala")
	e.vodTune(ana, ids["Duna"])
	got := e.vodStart(ana, "/api/tv/vod/start", ids["Duna"], 2475)
	if got.Mode != "direct" || got.MSE != "" || got.URL != "http://f/h264/1.mp4" || got.Position != 2475 {
		t.Fatalf("duna = %+v, want direct from 2475 s", got)
	}
	if len(*registered) != 0 || len(*probes) != 0 {
		t.Errorf("go2rtc registered %v, probed %v: want nothing", *registered, *probes)
	}
}
