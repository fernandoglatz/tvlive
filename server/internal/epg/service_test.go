package epg

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServiceRefreshLoadsTheGuideAndKeepsTheLastGoodOne(t *testing.T) {
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(sample))
	}))
	defer srv.Close()
	url := ""
	s := &Service{HTTP: srv.Client(), URL: func() string { return url }, Now: func() time.Time { return time.Unix(100, 0) }}

	if err := s.Refresh(context.Background()); err != nil || s.Guide() != nil {
		t.Fatalf("no URL: nothing to do, got %v %v", err, s.Guide())
	}
	url = srv.URL
	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := s.Status()
	if s.Guide().Channels() != 3 || st.Channels != 3 || !st.Fetched.Equal(time.Unix(100, 0)) || st.Err != "" {
		t.Errorf("status = %+v", st)
	}
	fail = true
	if err := s.Refresh(context.Background()); err == nil {
		t.Fatal("want the fetch error")
	}
	if s.Guide().Channels() != 3 || s.Status().Err == "" {
		t.Errorf("a failed refresh keeps the old guide and reports the error: %+v", s.Status())
	}
}

func TestNilServiceIsEmpty(t *testing.T) {
	var s *Service
	if s.Guide() != nil || s.Status().Channels != 0 {
		t.Error("nil service")
	}
	if err := s.Refresh(context.Background()); !errors.Is(err, ErrNoService) {
		t.Errorf("refresh = %v", err)
	}
}

func TestURLsSplitsOnSpacesCommasAndLines(t *testing.T) {
	got := URLs(" https://a/1.xml.gz,https://b/2.xml\n\nhttps://c/3.xml ")
	if len(got) != 3 || got[0] != "https://a/1.xml.gz" || got[2] != "https://c/3.xml" {
		t.Errorf("urls = %q", got)
	}
	if len(URLs("  ")) != 0 {
		t.Error("blank setting")
	}
}

func TestServiceMergesSeveralGuidesAndReportsTheOnesThatFail(t *testing.T) {
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/listed":
			w.Write([]byte(listed))
		case r.URL.Path == "/aired" && !down:
			w.Write([]byte(aired))
		default:
			http.Error(w, "down", http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	setting := srv.URL + "/listed\n" + srv.URL + "/aired"
	s := &Service{HTTP: srv.Client(), URL: func() string { return setting }, Now: func() time.Time { return time.Unix(100, 0) }}
	if err := s.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Guide().Channels() != 6 || s.Guide().Match("", "Globo SP") != "Globo" {
		t.Errorf("merged = %d channels, Globo → %q", s.Guide().Channels(), s.Guide().Match("", "Globo SP"))
	}
	down = true
	if err := s.Refresh(context.Background()); err == nil {
		t.Fatal("want the failed guide reported")
	}
	if st := s.Status(); st.Channels != 4 || st.Err == "" {
		t.Errorf("the guides that load are used, the failure shown: %+v", st)
	}
	setting = srv.URL + "/gone"
	if err := s.Refresh(context.Background()); err == nil {
		t.Fatal("want an error")
	}
	if s.Status().Channels != 4 {
		t.Error("when every guide fails the previous one stays")
	}
}

func TestIntervalAndDue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sample)) }))
	defer srv.Close()
	now := time.Unix(1000, 0)
	hours := 0
	s := &Service{HTTP: srv.Client(), URL: func() string { return srv.URL }, Now: func() time.Time { return now },
		Every: func() time.Duration { return time.Duration(hours) * time.Hour }}
	if s.Interval() != RefreshEvery {
		t.Errorf("unset interval = %v", s.Interval())
	}
	if !s.Due() {
		t.Error("never loaded: due")
	}
	s.Refresh(context.Background())
	if s.Due() || !s.Status().Next.Equal(now.Add(RefreshEvery)) {
		t.Errorf("just loaded: due %v next %v", s.Due(), s.Status().Next)
	}
	hours = 2
	now = now.Add(2 * time.Hour)
	if !s.Due() {
		t.Error("a shorter interval takes effect at once")
	}
	var none *Service
	if none.Interval() != RefreshEvery {
		t.Error("nil service")
	}
}

// logged captures what the log package prints while fn runs.
func logged(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	fn()
	return buf.String()
}

func TestRefreshLogsWhatHappened(t *testing.T) {
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/aired" && down {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(aired))
	}))
	defer srv.Close()
	setting := srv.URL + "/listed " + srv.URL + "/aired"
	s := &Service{HTTP: srv.Client(), URL: func() string { return setting }, Now: time.Now}
	if out := logged(t, func() { s.Refresh(context.Background()) }); !strings.HasPrefix(out, "guide loaded: ") {
		t.Errorf("ok = %q", out)
	}
	down = true
	if out := logged(t, func() { s.Refresh(context.Background()) }); !strings.HasPrefix(out, "warn: guide: ") {
		t.Errorf("one failed = %q", out)
	}
	setting = srv.URL + "/aired"
	if out := logged(t, func() { s.Refresh(context.Background()) }); !strings.HasPrefix(out, "error: guide: ") {
		t.Errorf("all failed = %q", out)
	}
}
