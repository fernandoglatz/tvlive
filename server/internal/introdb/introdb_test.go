package introdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fake answers like api.theintrodb.org for the media it knows (as the API answered on
// 2026-12-13) and records each query.
func fake(t *testing.T, status int) (*Client, *[]string) {
	seen := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		switch r.URL.RawQuery {
		case "episode=2&season=1&tmdb_id=1399":
			w.Write([]byte(`{"tmdb_id":1399,"type":"tv","season":1,"episode":2,
				"intro":[{"start_ms":5000,"end_ms":106000},{"start_ms":136386,"end_ms":235693}],
				"credits":[{"start_ms":3251326,"end_ms":null}]}`))
		case "episode=1&season=1&tmdb_id=70523":
			w.Write([]byte(`{"tmdb_id":70523,"type":"tv","season":1,"episode":1,"recap":[{"start_ms":0,"end_ms":0}],
				"credits":[{"start_ms":2907477,"end_ms":null}]}`))
		case "tmdb_id=27205&type=movie":
			w.Write([]byte(`{"tmdb_id":27205,"type":"movie","intro":[{"start_ms":null,"end_ms":38000}],
				"recap":[{"start_ms":60000,"end_ms":90000}],"credits":[{"start_ms":8455327,"end_ms":null}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"no submissions for this media","code":"no_submissions"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), Base: srv.URL}, &seen
}

func TestEpisodeSegments(t *testing.T) {
	c, seen := fake(t, 0)
	s, err := c.Episode(context.Background(), 1399, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if s.Intro == nil || *s.Intro != (Range{Start: 5, End: 106}) {
		t.Errorf("intro = %+v (the first)", s.Intro)
	}
	if s.Credits == nil || *s.Credits != (Range{Start: 3251.326}) {
		t.Errorf("credits = %+v (to the end: End 0)", s.Credits)
	}
	if s.Recap != nil {
		t.Errorf("recap = %+v, want none", s.Recap)
	}
	if (*seen)[0] != "/v2/media?episode=2&season=1&tmdb_id=1399" {
		t.Errorf("asked %v", *seen)
	}
}

func TestZeroLengthSegmentsAreDropped(t *testing.T) {
	c, _ := fake(t, 0)
	s, err := c.Episode(context.Background(), 70523, 1, 1)
	if err != nil || s.Recap != nil || s.Credits == nil {
		t.Errorf("dark = %+v %v (the 0–0 recap is junk)", s, err)
	}
}

func TestMovieSegments(t *testing.T) {
	c, _ := fake(t, 0)
	s, err := c.Movie(context.Background(), 27205)
	if err != nil {
		t.Fatal(err)
	}
	if *s.Intro != (Range{Start: 0, End: 38}) || *s.Recap != (Range{Start: 60, End: 90}) || s.Credits.Start != 8455.327 {
		t.Errorf("inception = %+v %+v %+v (a null start: from 0)", s.Intro, s.Recap, s.Credits)
	}
}

func TestUnknownAndFailures(t *testing.T) {
	c, _ := fake(t, 0)
	if _, err := c.Movie(context.Background(), 438631); !errors.Is(err, ErrNotFound) {
		t.Errorf("no submissions = %v, want ErrNotFound", err)
	}
	down, _ := fake(t, http.StatusInternalServerError)
	if _, err := down.Movie(context.Background(), 1); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("a 500 = %v, want an error that is not ErrNotFound", err)
	}
	if _, err := c.Episode(context.Background(), 0, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("no TMDB id = %v, want ErrNotFound without asking", err)
	}
}
