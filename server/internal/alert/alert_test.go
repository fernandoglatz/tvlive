package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type rig struct {
	m      *Monitor
	clock  *time.Time
	events []Event
}

func newRig() *rig {
	at := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	r := &rig{clock: &at}
	r.m = &Monitor{Now: func() time.Time { return *r.clock }, Notify: func(e Event) { r.events = append(r.events, e) }}
	return r
}

func (r *rig) after(d time.Duration) { *r.clock = r.clock.Add(d) }

func TestOneChannelFailingIsNotAnOutage(t *testing.T) {
	r := newRig()
	for range 5 {
		r.m.Failure("Sala", "12 Canal X", "closed 1006")
		r.after(5 * time.Second)
	}
	if len(r.events) != 0 || r.m.Down() {
		t.Fatalf("one channel on one TV retrying = %+v", r.events)
	}
}

func TestFailuresAcrossChannelsMakeOneDownAlert(t *testing.T) {
	r := newRig()
	r.m.Failure("Sala", "12 Canal X", "go2rtc: mse: streams: exec: timeout")
	r.after(time.Minute)
	r.m.Failure("Sala", "13 Canal Y", "closed 1006")
	if len(r.events) != 0 {
		t.Fatal("two failures are not enough")
	}
	r.after(time.Minute)
	r.m.Failure("Sala", "14 Canal <Z>", "video error 4")
	if len(r.events) != 1 || r.events[0].Kind != "down" || !r.m.Down() {
		t.Fatalf("events = %+v", r.events)
	}
	e := r.events[0]
	for _, want := range []string{"IPTV DOWN", "12 Canal X", "13 Canal Y", "14 Canal &lt;Z&gt;", "exec: timeout", "Sala"} {
		if !strings.Contains(e.Text, want) {
			t.Errorf("down text lacks %q:\n%s", want, e.Text)
		}
	}
	if len(e.Reasons) != 3 || !e.Since.Equal(r.clock.Add(-2*time.Minute)) {
		t.Errorf("event = %+v", e)
	}
	r.m.Failure("Quarto", "15 Canal W", "closed 1006")
	if len(r.events) != 1 {
		t.Error("one alert per outage")
	}
}

func TestTheSameChannelFailingOnTwoTVsIsAnOutage(t *testing.T) {
	r := newRig()
	r.m.Failure("Sala", "12 Canal X", "a")
	r.m.Failure("Sala", "12 Canal X", "a")
	r.m.Failure("Quarto", "12 Canal X", "b")
	if len(r.events) != 1 || r.events[0].Kind != "down" {
		t.Fatalf("events = %+v", r.events)
	}
}

func TestOldFailuresLeaveTheWindow(t *testing.T) {
	r := newRig()
	r.m.Failure("Sala", "12 Canal X", "a")
	r.m.Failure("Sala", "13 Canal Y", "a")
	r.after(11 * time.Minute)
	r.m.Failure("Sala", "14 Canal Z", "a")
	if len(r.events) != 0 {
		t.Fatalf("failures 11 minutes apart = %+v", r.events)
	}
}

func TestAChannelPlayingAMinuteBringsItBackUp(t *testing.T) {
	r := newRig()
	for _, ch := range []string{"1 A", "2 B", "3 C"} {
		r.m.Failure("Sala", ch, "x")
	}
	start := *r.clock
	r.after(30 * time.Second)
	r.m.Playing("Quarto", "4 D", start.Add(-time.Hour)) // Quarto had no failures, but it is too early? no: playing an hour
	if len(r.events) != 2 || r.events[1].Kind != "up" || r.m.Down() {
		t.Fatalf("events = %+v", r.events)
	}
	if !strings.Contains(r.events[1].Text, "IPTV back UP") || !strings.Contains(r.events[1].Text, "4 D") || !strings.Contains(r.events[1].Text, "Quarto") {
		t.Errorf("up text:\n%s", r.events[1].Text)
	}
}

func TestPlayingIsNotHealthyTooSoonOrRightAfterAFailure(t *testing.T) {
	r := newRig()
	for _, ch := range []string{"1 A", "2 B", "3 C"} {
		r.m.Failure("Sala", ch, "x")
	}
	r.m.Playing("Quarto", "4 D", r.clock.Add(-20*time.Second)) // just tuned
	r.after(30 * time.Second)
	// Sala retries the same channel (tunes it again, so "playing since" is old) but it failed 30 s ago.
	r.m.Playing("Sala", "3 C", r.clock.Add(-10*time.Minute))
	if len(r.events) != 1 {
		t.Fatalf("events = %+v", r.events)
	}
	r.after(31 * time.Second)
	r.m.Playing("Sala", "3 C", r.clock.Add(-10*time.Minute))
	if len(r.events) != 2 || r.events[1].Kind != "up" {
		t.Fatalf("a minute without failures = %+v", r.events)
	}
}

func TestPlayingWhileUpSaysNothing(t *testing.T) {
	r := newRig()
	r.m.Playing("Sala", "1 A", r.clock.Add(-time.Hour))
	if len(r.events) != 0 {
		t.Fatalf("events = %+v", r.events)
	}
}

func TestAFailedPlaylistRefreshIsAnOutageUntilItRefreshes(t *testing.T) {
	r := newRig()
	r.m.Playlist("Minha lista", "Get \"http://x\": connection refused")
	if len(r.events) != 1 || r.events[0].Kind != "down" || !strings.Contains(r.events[0].Text, "Minha lista") {
		t.Fatalf("events = %+v", r.events)
	}
	r.after(5 * time.Minute)
	r.m.Playlist("Minha lista", "")
	if len(r.events) != 2 || r.events[1].Kind != "up" || !strings.Contains(r.events[1].Text, "5m") {
		t.Fatalf("events = %+v", r.events)
	}
}

func TestARefreshDoesNotEndAStreamOutage(t *testing.T) {
	r := newRig()
	for _, ch := range []string{"1 A", "2 B", "3 C"} {
		r.m.Failure("Sala", ch, "x")
	}
	r.m.Playlist("Minha lista", "")
	if len(r.events) != 1 || !r.m.Down() {
		t.Fatalf("the list loading says nothing about streams playing: %+v", r.events)
	}
}

func TestANilMonitorDoesNothing(t *testing.T) {
	var m *Monitor
	m.Failure("Sala", "1 A", "x")
	m.Playing("Sala", "1 A", time.Now())
	m.Playlist("L", "x")
	if m.Down() {
		t.Error("nil monitor down")
	}
}

func TestWebhookPostsTheEventWithItsToken(t *testing.T) {
	var got struct {
		Event, Text string
		Reasons     []string
	}
	var token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get(TokenHeader)
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	h := &Webhook{URL: srv.URL, Token: "s3cret", HTTP: srv.Client()}
	err := h.Send(context.Background(), Event{Kind: "down", Text: "🔴 IPTV DOWN", Reasons: []string{"a"}})
	if err != nil || token != "s3cret" || got.Event != "down" || got.Text != "🔴 IPTV DOWN" || len(got.Reasons) != 1 {
		t.Fatalf("err %v token %q got %+v", err, token, got)
	}
}

func TestWebhookFailsOnAnErrorAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	h := &Webhook{URL: srv.URL, HTTP: srv.Client()}
	if err := h.Send(context.Background(), Event{Kind: "up"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("err = %v", err)
	}
	h = &Webhook{URL: "http://127.0.0.1:1/nothing", HTTP: &http.Client{Timeout: time.Second}}
	if err := h.Send(context.Background(), Event{Kind: "up"}); err == nil {
		t.Error("unreachable webhook must fail")
	}
}

func TestDeliverRetriesThenGivesUp(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	h := &Webhook{URL: srv.URL, HTTP: srv.Client(), Wait: time.Millisecond}
	if err := h.Deliver(Event{Kind: "down"}); err != nil || calls != 3 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
	calls = -100 // keeps failing
	if err := h.Deliver(Event{Kind: "down"}); err == nil {
		t.Error("gives up after its tries")
	}
}
