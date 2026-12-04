package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListGo2rtcSendsBasicAuthAndSorts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "gw" || p != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/streams" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"cam02_sd":{"producers":[]},"cam01_sd":{"producers":[]},"cam01":{}}`))
	}))
	defer srv.Close()

	got, err := ListGo2rtc(context.Background(), srv.Client(), srv.URL+"/", "gw", "secret")
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, e := range got {
		keys = append(keys, e.Key)
		if e.Kind != "camera" || e.StreamRef != e.Key || e.Name != e.Key {
			t.Errorf("entry %+v", e)
		}
	}
	if len(keys) != 3 || keys[0] != "cam01" || keys[1] != "cam01_sd" || keys[2] != "cam02_sd" {
		t.Errorf("keys = %v", keys)
	}
}

func TestListGo2rtcErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	if _, err := ListGo2rtc(context.Background(), srv.Client(), srv.URL, "x", "y"); err == nil {
		t.Error("401 should be an error")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not json")) }))
	defer bad.Close()
	if _, err := ListGo2rtc(context.Background(), bad.Client(), bad.URL, "", ""); err == nil {
		t.Error("invalid JSON should be an error")
	}
}

func TestGo2rtcRegisterPatchesInMemory(t *testing.T) {
	var got *http.Request
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.WriteHeader(status)
	}))
	defer srv.Close()
	g := &Go2rtc{HTTP: srv.Client(), BaseURL: srv.URL + "/", User: "u", Pass: "p"}
	if err := g.Register(context.Background(), "tvlive_ch_7", "ffmpeg:http://h/1#video=copy#audio=aac"); err != nil {
		t.Fatal(err)
	}
	user, pass, _ := got.BasicAuth()
	if got.Method != http.MethodPatch || got.URL.Path != "/api/streams" || got.URL.Query().Get("name") != "tvlive_ch_7" ||
		got.URL.Query().Get("src") != "ffmpeg:http://h/1#video=copy#audio=aac" || user != "u" || pass != "p" {
		t.Errorf("request = %s %s %q", got.Method, got.URL.Path, got.URL.RawQuery)
	}
	status = http.StatusBadRequest
	if err := g.Register(context.Background(), "x", "y"); err == nil {
		t.Error("a refused registration is an error")
	}
}

// tvlive registers its own go2rtc streams (tvlive_ch_<id>) to play IPTV channels through
// go2rtc: they are channels already, not cameras.
func TestListGo2rtcSkipsTvlivesOwnChannelStreams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"cam11":{},"tvlive_ch_608":{},"tvlive_ch_61":{},"mosaic":{}}`))
	}))
	defer srv.Close()
	got, err := ListGo2rtc(context.Background(), srv.Client(), srv.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Key != "cam11" || got[1].Key != "mosaic" {
		t.Errorf("entries = %+v", got)
	}
}
