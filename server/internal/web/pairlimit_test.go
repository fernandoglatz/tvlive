package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// The pairing endpoints are open (an unpaired TV has nothing else), and a TV away from
// home reaches them on the public address: the server caps new codes and stops
// answering polls for a while once too many asked for codes that do not exist.

func clockedEnv(t *testing.T) (*env, *time.Time) {
	e := newEnv(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	return e, &now
}

func startPairing(e *env) (int, string) {
	rec := e.do(http.MethodPost, "/api/tv/pair", `{"label":"LG"}`, map[string]string{"Content-Type": "application/json"})
	var out struct {
		Code string `json:"code"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Code
}

func TestPairingStartsAreCappedPerMinute(t *testing.T) {
	e, now := clockedEnv(t)
	for i := range pairStartsPerWindow {
		if code, _ := startPairing(e); code != http.StatusOK {
			t.Fatalf("start %d = %d", i+1, code)
		}
	}
	if code, _ := startPairing(e); code != http.StatusTooManyRequests {
		t.Errorf("one more in the same minute = %d, want 429", code)
	}
	*now = now.Add(pairWindow + time.Second)
	if code, _ := startPairing(e); code != http.StatusOK {
		t.Errorf("a minute later = %d", code)
	}
}

func TestGuessingPairingCodesStopsAllPollsForAMinute(t *testing.T) {
	e, now := clockedEnv(t)
	_, real := startPairing(e)
	poll := func(code string) int { return e.do(http.MethodGet, "/api/tv/pair/"+code, "", nil).Code }
	guess := 0
	next := func() string { // codes that do not exist
		for {
			guess++
			if c := fmt.Sprintf("%06d", guess); c != real {
				return c
			}
		}
	}
	for i := range pairMissesPerWindow {
		if got := poll(next()); got != http.StatusNotFound {
			t.Fatalf("guess %d = %d", i+1, got)
		}
	}
	if got := poll(next()); got != http.StatusTooManyRequests {
		t.Errorf("one guess too many = %d, want 429", got)
	}
	// Even the real code is not looked up meanwhile: a guess that hits must not tell.
	if got := poll(real); got != http.StatusTooManyRequests {
		t.Errorf("real code while blocked = %d, want 429 (the TV app retries)", got)
	}
	*now = now.Add(pairWindow + time.Second)
	if got := poll(real); got != http.StatusAccepted {
		t.Errorf("real code a minute later = %d, want 202 pending", got)
	}
}

func TestPollsOfARealCodeAreNotGuesses(t *testing.T) {
	e, _ := clockedEnv(t)
	_, real := startPairing(e)
	for i := range 3 * pairMissesPerWindow { // a TV polls every few seconds for minutes
		if got := e.do(http.MethodGet, "/api/tv/pair/"+real, "", nil).Code; got != http.StatusAccepted {
			t.Fatalf("poll %d = %d", i+1, got)
		}
	}
}
