package web

import (
	"net/http"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/alert"
)

// alerted: twoTVs (Globo 1? numbers follow the visible order) with an alert monitor on
// the same clock, recording its events.
func alerted(t *testing.T) (e *env, clock *time.Time, sala, quarto string, globo, sbt, cam int64, events *[]alert.Event) {
	e, clock, sala, quarto, globo, sbt, cam = clocked(t)
	var got []alert.Event
	events = &got
	e.srv.Alerts = &alert.Monitor{Now: func() time.Time { return *clock }, Notify: func(ev alert.Event) { got = append(got, ev) }}
	return
}

func tvLogLine(e *env, token, level, text string) int {
	return e.do(http.MethodPost, "/api/tv/log?level="+level, text, map[string]string{"Authorization": "Bearer " + token}).Code
}

// number is a channel's number on the TVs.
func number(t *testing.T, e *env, id int64) string {
	t.Helper()
	byID, _, err := e.srv.visibleChannels()
	if err != nil || byID[id].Number == 0 {
		t.Fatalf("channel %d not listed: %v", id, err)
	}
	return itoa(int64(byID[id].Number))
}

func TestPlaylistChannelsFailingOnTheTVsRaiseOneAlert(t *testing.T) {
	e, _, sala, quarto, globo, sbt, _, events := alerted(t)
	g, s := number(t, e, globo), number(t, e, sbt)
	tvLogLine(e, sala, "error", "player error on "+g+" Globo: go2rtc: mse: streams: exec: timeout")
	tvLogLine(e, sala, "error", "player error on "+g+" Globo: closed 1006")
	if len(*events) != 0 {
		t.Fatal("one channel on one TV is not an outage")
	}
	if code := tvLogLine(e, quarto, "error", "player error on "+s+" SBT: video error 4"); code != http.StatusNoContent {
		t.Fatalf("log = %d", code)
	}
	if len(*events) != 1 || (*events)[0].Kind != "down" {
		t.Fatalf("events = %+v", *events)
	}
}

func TestCamerasBrowserCodecsAndOtherLinesAreNotIPTVFailures(t *testing.T) {
	e, _, sala, quarto, globo, _, cam, events := alerted(t)
	c, g := number(t, e, cam), number(t, e, globo)
	for _, tok := range []string{sala, quarto} {
		tvLogLine(e, tok, "error", "player error on "+c+" Jardim: closed 1006")                                          // a camera
		tvLogLine(e, tok, "error", "player error on "+g+" Globo: unsupported: go2rtc: mse: streams: codecs not matched") // this browser only
		tvLogLine(e, tok, "warn", "Sala go2rtc failed (closed 1006): the channel plays directly, without rewind")        // still plays
		tvLogLine(e, tok, "info", "player error on "+g+" Globo: x")                                                      // not an error line
		tvLogLine(e, tok, "error", "player error on 999 Gone: x")                                                        // no such channel now
		tvLogLine(e, tok, "error", "something else broke")
	}
	if len(*events) != 0 {
		t.Fatalf("events = %+v", *events)
	}
}

func TestATVPlayingAPlaylistChannelAMinuteEndsTheOutage(t *testing.T) {
	e, clock, sala, quarto, globo, sbt, _, events := alerted(t)
	g, s := number(t, e, globo), number(t, e, sbt)
	for _, line := range []string{"player error on " + g + " Globo: a", "player error on " + s + " SBT: b", "player error on " + g + " Globo: c"} {
		tvLogLine(e, sala, "error", line)
	}
	tune(e, quarto, globo, false)
	poll(e, quarto)
	if len(*events) != 1 {
		t.Fatalf("just tuned: %+v", *events)
	}
	*clock = clock.Add(70 * time.Second)
	poll(e, quarto)
	if len(*events) != 2 || (*events)[1].Kind != "up" {
		t.Fatalf("events = %+v", *events)
	}
}

func TestNoAlertsConfiguredIsFine(t *testing.T) {
	e, _, sala, _, globo, _, _ := clocked(t)
	if code := tvLogLine(e, sala, "error", "player error on "+number(t, e, globo)+" Globo: a"); code != http.StatusNoContent {
		t.Fatalf("log = %d", code)
	}
	poll(e, sala)
}
