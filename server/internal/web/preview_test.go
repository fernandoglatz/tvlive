package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func tunePreview(e *env, token string, id int64) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"channelId": id, "preview": true})
	return e.do(http.MethodPost, "/api/tv/tune", string(body), map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"})
}

func TestAPreviewTakesAFreePlaceWithoutHistory(t *testing.T) {
	e, _, quarto, globo, _, _ := twoTVs(t)
	if rec := tunePreview(e, quarto, globo); rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	id := quartoID(t, e)
	if hist, _ := e.s.History(id, time.Time{}, 10); len(hist) != 0 {
		t.Errorf("a preview is no history: %+v", hist)
	}
	if recent, _ := e.s.RecentChannels(id, 10); len(recent) != 0 {
		t.Errorf("nor a recent channel: %+v", recent)
	}
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.ID == id && tv.LastChannelID != 0 {
			t.Errorf("nor its last channel: %d", tv.LastChannelID)
		}
	}
	if p := e.srv.Presence.NowPlaying(id); p.ChannelID != 0 {
		t.Errorf("nobody sees it playing: %+v", p)
	}
}

func TestAPreviewIsBusyWhenThePlaylistIsFull(t *testing.T) {
	e, sala, quarto, globo, sbt, cam := twoTVs(t)
	tune(e, sala, globo, false)
	rec := tunePreview(e, quarto, sbt)
	if rec.Code != http.StatusConflict {
		t.Fatalf("full playlist = %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got["busy"] != true || got["conflict"] != nil {
		t.Errorf("busy, without naming TVs (no take-over is offered): %s", rec.Body)
	}
	if rec := tunePreview(e, quarto, globo); rec.Code != http.StatusOK {
		t.Errorf("previewing what another TV watches = %d", rec.Code)
	}
	if rec := tunePreview(e, quarto, cam); rec.Code != http.StatusOK {
		t.Errorf("cameras always preview = %d", rec.Code)
	}
	if rec := tunePreview(e, quarto, 9999); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
	vod := `{"vod":{"kind":"movie","id":1},"preview":true}`
	if rec := e.do(http.MethodPost, "/api/tv/tune", vod, map[string]string{"Authorization": "Bearer " + quarto, "Content-Type": "application/json"}); rec.Code != http.StatusBadRequest {
		t.Errorf("movies have trailers, not previews = %d", rec.Code)
	}
}

func TestAPreviewStopFreesItsPlaceButNotRealViewing(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	tunePreview(e, quarto, globo)
	if rec := tunePreview(e, quarto, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body)
	}
	if rec := tunePreview(e, sala, sbt); rec.Code != http.StatusOK {
		t.Errorf("the place is free again = %d", rec.Code)
	}
	tune(e, quarto, globo, false) // Sala's preview gives way (below)
	tunePreview(e, quarto, 0)     // a late stop of an earlier preview
	if p := e.srv.Presence.NowPlaying(quartoID(t, e)); p.ChannelID != globo {
		t.Errorf("real viewing stays: %+v", p)
	}
}

func TestRealViewingTakesAPreviewsPlaceWithoutAsking(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	if rec := tunePreview(e, sala, globo); rec.Code != http.StatusOK {
		t.Fatalf("preview = %d", rec.Code)
	}
	// Sala long-polls; Quarto tunes SBT for real: Sala is told to end its preview.
	polled := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		polled <- e.do(http.MethodGet, "/api/tv/changes?since="+itoa(int64(e.s.Version())), "", map[string]string{"Authorization": "Bearer " + sala})
	}()
	time.Sleep(100 * time.Millisecond)
	tuned := make(chan *httptest.ResponseRecorder, 1)
	go func() { tuned <- tune(e, quarto, sbt, false) }()

	var notice struct {
		Notice struct {
			ChannelID  int64 `json:"channelId"`
			EndPreview bool  `json:"endPreview"`
		} `json:"notice"`
	}
	select {
	case rec := <-polled:
		json.Unmarshal(rec.Body.Bytes(), &notice)
	case <-time.After(2 * time.Second):
		t.Fatal("the previewing TV was not told")
	}
	if !notice.Notice.EndPreview || notice.Notice.ChannelID != globo {
		t.Fatalf("notice = %+v", notice)
	}
	select {
	case <-tuned:
		t.Fatal("must wait until the preview stopped")
	case <-time.After(150 * time.Millisecond):
	}
	tunePreview(e, sala, 0)
	select {
	case rec := <-tuned:
		if rec.Code != http.StatusOK {
			t.Errorf("tune = %d %s (no conflict question)", rec.Code, rec.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the tune did not go on")
	}
}

func TestAConflictWithRealViewingStillAsksAndLeavesPreviewsAlone(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	tune(e, sala, globo, false)
	third := e.pairTVAs("ana@example.com", "Cozinha")
	tunePreview(e, third, globo) // shares Sala's stream
	rec := tune(e, quarto, sbt, false)
	if rec.Code != http.StatusConflict {
		t.Fatalf("tune = %d", rec.Code)
	}
	var got struct{ Conflict []struct{ TV string } }
	json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got.Conflict) != 1 || got.Conflict[0].TV != "Sala" {
		t.Errorf("only real viewing is named: %s", rec.Body)
	}
}

// Back from a channel to the home (2026-12-17): the channel goes on behind the home as a
// preview; the real viewing ends there, its history session closed, nobody sees it playing.
func TestRealViewingTurnedIntoAPreviewEndsItsSession(t *testing.T) {
	e, clock, sala, quarto, globo, sbt, _ := clocked(t)
	tune(e, quarto, globo, false)
	watchFor(e, clock, quarto, time.Minute)
	id := quartoID(t, e)
	if rec := tunePreview(e, quarto, globo); rec.Code != http.StatusOK {
		t.Fatalf("preview of what it watched = %d %s", rec.Code, rec.Body)
	}
	hist, _ := e.s.History(id, time.Time{}, 10)
	if len(hist) != 1 || hist[0].Open || hist[0].ChannelID != globo {
		t.Errorf("its session is closed: %+v", hist)
	}
	if p := e.srv.Presence.NowPlaying(id); p.ChannelID != 0 {
		t.Errorf("nobody sees it playing: %+v", p)
	}
	if rec := tunePreview(e, sala, sbt); rec.Code != http.StatusConflict {
		t.Errorf("its place is held against other previews = %d", rec.Code)
	}
	if rec := tune(e, sala, sbt, false); rec.Code != http.StatusOK {
		t.Errorf("real viewing still takes it = %d %s", rec.Code, rec.Body)
	}
}
