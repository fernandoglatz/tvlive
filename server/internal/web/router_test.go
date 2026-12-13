package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/version"
)

type fakeRefresher struct {
	mu    sync.Mutex
	calls []int64
	// Test answers with these, and keeps what it was asked.
	testEntries []store.ChannelEntry
	testErr     error
	tested      store.Source
}

func (f *fakeRefresher) Test(_ context.Context, src store.Source) ([]store.ChannelEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tested = src
	return f.testEntries, f.testErr
}

func (f *fakeRefresher) RefreshSource(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	return nil
}

// waitCalls waits for the background refresh to reach the fake.
func (f *fakeRefresher) waitCalls(n int) []int64 {
	for i := 0; i < 100; i++ {
		f.mu.Lock()
		got := append([]int64(nil), f.calls...)
		f.mu.Unlock()
		if len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

type env struct {
	t   *testing.T
	s   *store.Store
	h   http.Handler
	ref *fakeRefresher
	srv *Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ref := &fakeRefresher{}
	srv := &Server{
		Store:     s,
		Pairings:  &auth.Pairings{Store: s, Now: time.Now},
		Accounts:  &auth.Accounts{Store: s, Now: time.Now},
		Authz:     &auth.StreamAuthorizer{Store: s},
		Refresher: ref,
		// Proxy sign-in, trusting httptest's client address (192.0.2.1).
		Cfg: config.Config{LanBaseURL: "https://tvlive-lan.example:8443", Auth: config.AuthProxy,
			AuthHeader: "X-Forwarded-User", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
	}
	return &env{t: t, s: s, h: NewRouter(srv), ref: ref, srv: srv}
}

// defaultUser signs admin requests in (through the trusted proxy) unless a test says who.
const defaultUser = "admin@example.com"

func (e *env) do(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/auth/") {
		req.Header.Set("X-Forwarded-User", defaultUser)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) form(path string, values url.Values) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, path, values.Encode(), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
}

// pairTV runs the whole pairing flow over HTTP and returns the token.
func (e *env) pairTV() string {
	e.t.Helper()
	rec := e.do(http.MethodPost, "/api/tv/pair", `{"label":"Samsung"}`, map[string]string{"Content-Type": "application/json"})
	var started struct{ Code string }
	json.Unmarshal(rec.Body.Bytes(), &started)
	if rec.Code != http.StatusOK || len(started.Code) != 6 {
		e.t.Fatalf("pair start = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/api/tv/pair/"+started.Code, "", nil); rec.Code != http.StatusAccepted {
		e.t.Fatalf("pending poll = %d", rec.Code)
	}
	if rec := e.form("/tvs/approve", url.Values{"code": {started.Code}, "name": {"Office"}}); rec.Code != http.StatusSeeOther {
		e.t.Fatalf("approve = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/api/tv/pair/"+started.Code, "", nil)
	var done struct{ Token string }
	json.Unmarshal(rec.Body.Bytes(), &done)
	if rec.Code != http.StatusOK || done.Token == "" {
		e.t.Fatalf("approved poll = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/api/tv/pair/"+started.Code, "", nil); rec.Code != http.StatusNotFound {
		e.t.Fatalf("poll after token = %d", rec.Code)
	}
	return done.Token
}

func (e *env) addCameras() {
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://go2rtc:1984"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "cam01_sd", Name: "Câmera 01", Kind: "camera", StreamRef: "cam01_sd"}})
}

func TestPairingRoundTrip(t *testing.T) {
	newEnv(t).pairTV()
}

func TestPairStartRejectsBadBody(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(http.MethodPost, "/api/tv/pair", `not json`, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", rec.Code)
	}
}

func TestChannelsRequiresToken(t *testing.T) {
	e := newEnv(t)
	for _, h := range []map[string]string{nil, {"Authorization": "Bearer nope"}, {"Authorization": "Basic x"}} {
		if rec := e.do(http.MethodGet, "/api/tv/channels", "", h); rec.Code != http.StatusUnauthorized {
			t.Errorf("headers %v = %d", h, rec.Code)
		}
	}
}

func TestChannelsShapeAndTouch(t *testing.T) {
	e := newEnv(t)
	e.addCameras()
	token := e.pairTV()
	rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token})
	if rec.Code != http.StatusOK {
		t.Fatalf("channels = %d %s", rec.Code, rec.Body)
	}
	var list []map[string]any
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["number"].(float64) != 1 || list[0]["kind"] != "camera" ||
		list[0]["url"] != "wss://tvlive-lan.example:8443/api/ws?src=cam01_sd&token="+url.QueryEscape(token) {
		t.Errorf("list = %v", list)
	}
	tvs, _ := e.s.ListTVs()
	if tvs[0].LastSeen.IsZero() {
		t.Error("channels call did not touch LastSeen")
	}
}

func TestStreamAuthEndpoint(t *testing.T) {
	e := newEnv(t)
	e.addCameras()
	token := e.pairTV()
	cases := map[string]int{
		"/api/ws?src=cam01_sd&token=" + url.QueryEscape(token): http.StatusOK,
		"/api/ws?src=cam01_sd&token=bad":                       http.StatusUnauthorized,
		"/api/ws?src=cam09&token=" + url.QueryEscape(token):    http.StatusForbidden,
	}
	for uri, want := range cases {
		if rec := e.do(http.MethodGet, "/auth/stream", "", map[string]string{"X-Forwarded-Uri": uri}); rec.Code != want {
			t.Errorf("%s = %d, want %d", uri, rec.Code, want)
		}
	}
}

func TestRevokedTVLosesAccess(t *testing.T) {
	e := newEnv(t)
	token := e.pairTV()
	tvs, _ := e.s.ListTVs()
	if rec := e.form("/tvs/"+itoa(tvs[0].ID)+"/revoke", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token}); rec.Code != http.StatusUnauthorized {
		t.Errorf("revoked channels = %d", rec.Code)
	}
}

func TestAdminSourceLifecycle(t *testing.T) {
	e := newEnv(t)
	rec := e.form("/sources", url.Values{"kind": {"m3u"}, "name": {"Free TV"}, "url": {"https://free.example/list.m3u"},
		"include_groups": {"News"}, "exclude_names": {""}, "refresh_hours": {"12"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	page := e.do(http.MethodGet, "/sources", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Free TV") {
		t.Fatalf("sources page = %d", page.Code)
	}
	srcs, _ := e.s.ListSources()
	if len(srcs) != 1 || srcs[0].RefreshHours != 12 || srcs[0].IncludeGroups != "News" {
		t.Fatalf("stored = %+v", srcs)
	}
	id := itoa(srcs[0].ID)
	if rec := e.form("/sources/"+id+"/refresh", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("refresh = %d", rec.Code)
	}
	if calls := e.ref.waitCalls(1); len(calls) != 1 {
		t.Errorf("refresh calls = %v", calls)
	}
	if rec := e.form("/sources", url.Values{"kind": {"ftp"}, "name": {"x"}, "url": {"x"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad kind = %d", rec.Code)
	}
	if rec := e.form("/sources/"+id+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("delete = %d", rec.Code)
	}
	if srcs, _ := e.s.ListSources(); len(srcs) != 0 {
		t.Errorf("source not deleted")
	}
}

func TestAdminChannelEditAndMove(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "a", Name: "a", Kind: "camera", StreamRef: "a"},
		{Key: "b", Name: "b", Kind: "camera", StreamRef: "b"},
	})
	chs, _ := e.s.ListChannels(false)
	if rec := e.form("/channels/"+itoa(chs[1].ID), url.Values{"name": {"Garagem"}, "hidden": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("edit = %d", rec.Code)
	}
	if rec := e.form("/channels/"+itoa(chs[1].ID)+"/move", url.Values{"position": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("move = %d", rec.Code)
	}
	chs, _ = e.s.ListChannels(false)
	if chs[0].Name != "Garagem" || !chs[0].Hidden {
		t.Errorf("after edit+move = %+v", chs[0])
	}
	page := e.do(http.MethodGet, "/?show=all", "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Garagem") {
		t.Errorf("channels page = %d", page.Code)
	}
}

func TestAdminRejectsCrossSitePost(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodPost, "/sources", "kind=m3u&name=x&url=http://x", map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://evil.example", "Host": "tvlive.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site post = %d", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	if rec := newEnv(t).do(http.MethodGet, "/healthz", "", nil); rec.Code != http.StatusOK {
		t.Errorf("healthz = %d", rec.Code)
	}
}

type blockingRefresher struct {
	started chan context.Context
	release chan struct{}
}

func (b *blockingRefresher) RefreshSource(ctx context.Context, _ int64) error {
	b.started <- ctx
	<-b.release
	return ctx.Err()
}

func (b *blockingRefresher) Test(context.Context, store.Source) ([]store.ChannelEntry, error) {
	return nil, nil
}

func TestRefreshRunsInBackgroundAndOutlivesTheRequest(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "big", URL: "http://x"})
	b := &blockingRefresher{started: make(chan context.Context, 1), release: make(chan struct{})}
	srv := &Server{Store: e.s, Pairings: e.srv.Pairings, Accounts: e.srv.Accounts,
		Authz: &auth.StreamAuthorizer{Store: e.s}, Refresher: b, Cfg: e.srv.Cfg}
	h := NewRouter(srv)

	reqCtx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/sources/"+itoa(src.ID)+"/refresh", nil).WithContext(reqCtx)
	req.Header.Set("X-Forwarded-User", defaultUser)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { h.ServeHTTP(rec, req); close(done) }()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler waited for the refresh instead of returning")
	}
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	cancel() // the browser/proxy request is gone
	var refreshCtx context.Context
	select {
	case refreshCtx = <-b.started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh never started")
	}
	if refreshCtx.Err() != nil {
		t.Errorf("refresh context was cancelled with the request: %v", refreshCtx.Err())
	}
	close(b.release)
}

func TestChannelsBulkShowHideWholeFilter(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "IPTV", URL: "http://x"})
	entries := make([]store.ChannelEntry, 0, 400)
	for i := 0; i < 400; i++ {
		g := "Brasil"
		if i%2 == 0 {
			g = "EUA"
		}
		entries = append(entries, store.ChannelEntry{Key: strconv.Itoa(i), Name: "Ch " + strconv.Itoa(i), Group: g, Kind: "stream", StreamRef: "http://s/" + strconv.Itoa(i)})
	}
	e.s.UpsertChannels(src.ID, entries) // m3u → all hidden

	// Show all "Brasil" of this source (200 of 400), beyond the 300-row page cap.
	if rec := e.form("/bulk-channels", url.Values{"action": {"show"}, "source": {itoa(src.ID)}, "q": {"brasil"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("bulk show = %d %s", rec.Code, rec.Body)
	}
	chs, _ := e.s.ListChannels(false)
	shown, hidden := 0, 0
	for _, ch := range chs {
		if ch.Group == "Brasil" && !ch.Hidden {
			shown++
		}
		if ch.Group == "EUA" && ch.Hidden {
			hidden++
		}
	}
	if shown != 200 || hidden != 200 {
		t.Errorf("Brasil shown=%d (want 200), EUA still hidden=%d (want 200)", shown, hidden)
	}

	// Hide them again.
	e.form("/bulk-channels", url.Values{"action": {"hide"}, "source": {itoa(src.ID)}, "q": {"brasil"}})
	for _, ch := range mustList(t, e.s) {
		if ch.Group == "Brasil" && !ch.Hidden {
			t.Fatal("Brasil not hidden again")
		}
	}
}

func TestChannelsBulkRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	if rec := e.form("/bulk-channels", url.Values{"action": {"show"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("no filter = %d", rec.Code) // refuse to touch every channel
	}
	if rec := e.form("/bulk-channels", url.Values{"action": {"x"}, "q": {"a"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad action = %d", rec.Code)
	}
}

func mustList(t *testing.T, s *store.Store) []store.Channel {
	t.Helper()
	chs, err := s.ListChannels(false)
	if err != nil {
		t.Fatal(err)
	}
	return chs
}

func TestChangesRequiresToken(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(http.MethodGet, "/api/tv/changes?since=1", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestChangesReturnsAtOnceWhenBehindAndWaitsOtherwise(t *testing.T) {
	e := newEnv(t)
	e.addCameras()
	token := e.pairTV()
	auth := map[string]string{"Authorization": "Bearer " + token}

	rec := e.do(http.MethodGet, "/api/tv/changes?since=0", "", auth)
	var first struct{ Version string }
	json.Unmarshal(rec.Body.Bytes(), &first)
	if rec.Code != http.StatusOK || first.Version == "" || first.Version == "0" {
		t.Fatalf("first = %d %s", rec.Code, rec.Body)
	}

	chs, _ := e.s.ListChannels(false)
	go func() {
		time.Sleep(50 * time.Millisecond)
		e.s.UpdateChannel(chs[0].ID, "Garagem", false)
	}()
	start := time.Now()
	rec = e.do(http.MethodGet, "/api/tv/changes?since="+first.Version, "", auth)
	var next struct{ Version string }
	json.Unmarshal(rec.Body.Bytes(), &next)
	if rec.Code != http.StatusOK || next.Version == first.Version {
		t.Fatalf("after change = %d %s", rec.Code, rec.Body)
	}
	if d := time.Since(start); d < 40*time.Millisecond || d > 2*time.Second {
		t.Errorf("long poll took %v", d)
	}
}

func TestChangesTimesOutWithSameVersion(t *testing.T) {
	e := newEnv(t)
	token := e.pairTV()
	srv := &Server{Store: e.s, Pairings: &auth.Pairings{Store: e.s, Now: time.Now},
		Authz: &auth.StreamAuthorizer{Store: e.s}, Refresher: e.ref,
		Cfg: config.Config{LanBaseURL: "https://l"}, ChangesWait: 60 * time.Millisecond}
	h := NewRouter(srv)
	v := strconv.FormatUint(e.s.Version(), 10)
	req := httptest.NewRequest(http.MethodGet, "/api/tv/changes?since="+v, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"version":"`+v+`"`) {
		t.Errorf("timeout = %d %s", rec.Code, rec.Body)
	}
}

// threeChannels adds a go2rtc source with visible channels a, b, c (group "Cams").
func (e *env) threeChannels() (store.Source, map[string]store.Channel) {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	var es []store.ChannelEntry
	for _, k := range []string{"a", "b", "c"} {
		es = append(es, store.ChannelEntry{Key: k, Name: "Ch " + k, Group: "Cams", Kind: "camera", StreamRef: k})
	}
	if err := e.s.UpsertChannels(src.ID, es); err != nil {
		e.t.Fatal(err)
	}
	byKey := map[string]store.Channel{}
	for _, ch := range mustList(e.t, e.s) {
		byKey[ch.Key] = ch
	}
	return src, byKey
}

func TestChannelsSelectedActions(t *testing.T) {
	e := newEnv(t)
	_, ch := e.threeChannels()
	sel := func(action string, extra url.Values, keys ...string) {
		t.Helper()
		v := url.Values{"action": {action}, "return": {"/?show=all"}}
		for k, vs := range extra {
			v[k] = vs
		}
		for _, k := range keys {
			v.Add("id", itoa(ch[k].ID))
		}
		rec := e.form("/channels/selected", v)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?show=all" {
			t.Fatalf("%s = %d %s (Location %q)", action, rec.Code, rec.Body, rec.Header().Get("Location"))
		}
	}
	byKey := func() map[string]store.Channel {
		m := map[string]store.Channel{}
		for _, c := range mustList(t, e.s) {
			m[c.Key] = c
		}
		return m
	}

	sel("group", url.Values{"group": {"  Favoritos "}}, "a", "c")
	got := byKey()
	if got["a"].Group != "Favoritos" || got["c"].Group != "Favoritos" || got["b"].Group != "Cams" {
		t.Errorf("groups = %q %q %q", got["a"].Group, got["b"].Group, got["c"].Group)
	}

	sel("hide", nil, "a", "b")
	got = byKey()
	if !got["a"].Hidden || !got["b"].Hidden || got["c"].Hidden {
		t.Errorf("after hide: a=%v b=%v c=%v", got["a"].Hidden, got["b"].Hidden, got["c"].Hidden)
	}
	sel("show", nil, "b")
	if byKey()["b"].Hidden {
		t.Error("b should be visible again")
	}

	sel("move", url.Values{"position": {"1"}}, "c", "b")
	order := ""
	for _, c := range mustList(t, e.s) {
		order += c.Key
	}
	if order != "bca" {
		t.Errorf("order = %s, want bca", order)
	}

	// An empty group gives the channels their source's group back.
	sel("group", url.Values{"group": {""}}, "a")
	if g := byKey()["a"].Group; g != "Cams" {
		t.Errorf("a group after reset = %q", g)
	}
}

func TestChannelsSelectedRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	_, ch := e.threeChannels()
	id := itoa(ch["a"].ID)
	cases := []struct {
		name string
		v    url.Values
		want int
	}{
		{"nothing selected", url.Values{"action": {"hide"}}, http.StatusBadRequest},
		{"bad action", url.Values{"action": {"x"}, "id": {id}}, http.StatusBadRequest},
		{"bad id", url.Values{"action": {"hide"}, "id": {"abc"}}, http.StatusBadRequest},
		{"move without position", url.Values{"action": {"move"}, "id": {id}}, http.StatusBadRequest},
		{"move unknown channel", url.Values{"action": {"move"}, "id": {"9999"}, "position": {"1"}}, http.StatusNotFound},
	}
	for _, c := range cases {
		if rec := e.form("/channels/selected", c.v); rec.Code != c.want {
			t.Errorf("%s = %d, want %d", c.name, rec.Code, c.want)
		}
	}
	if chs := mustList(t, e.s); chs[0].Hidden || chs[0].Key != "a" {
		t.Errorf("rejected requests changed the list: %+v", chs[0])
	}
}

func TestChannelsPageListsAllByDefaultAndFiltersByGroup(t *testing.T) {
	e := newEnv(t)
	_, ch := e.threeChannels()
	e.s.SetChannelsHidden([]int64{ch["b"].ID}, true)
	e.s.SetChannelsGroup([]int64{ch["c"].ID}, "Favoritos")

	page := e.do(http.MethodGet, "/", "", nil).Body.String()
	for _, name := range []string{"Ch a", "Ch b", "Ch c"} {
		if !strings.Contains(page, `placeholder="`+name+`"`) {
			t.Errorf("default page misses %s (hidden channels must be listed too)", name)
		}
	}
	if strings.Count(page, `<span class="tag">hidden</span>`) != 1 {
		t.Error("the hidden channel should carry a hidden tag")
	}
	if !strings.Contains(page, `<option value="Favoritos"`) {
		t.Error("group filter should offer Favoritos")
	}

	page = e.do(http.MethodGet, "/?group=Favoritos", "", nil).Body.String()
	if !strings.Contains(page, `placeholder="Ch c"`) || strings.Contains(page, `placeholder="Ch a"`) {
		t.Errorf("group filter did not narrow to Favoritos")
	}
	page = e.do(http.MethodGet, "/?show=visible", "", nil).Body.String()
	if strings.Contains(page, `placeholder="Ch b"`) {
		t.Error("show=visible lists a hidden channel")
	}
}

func TestChannelsBulkShowSkipsDuplicates(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "IPTV", URL: "http://x"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "1", Name: "News HD", Group: "G", Kind: "stream", StreamRef: "http://s/1", Duplicate: true},
		{Key: "2", Name: "News FHD", Group: "G", Kind: "stream", StreamRef: "http://s/2"},
	})
	if rec := e.form("/bulk-channels", url.Values{"action": {"show"}, "group": {"G"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("bulk show by group = %d %s", rec.Code, rec.Body)
	}
	for _, ch := range mustList(t, e.s) {
		if ch.Key == "1" && !ch.Hidden {
			t.Error("Show all should leave duplicates hidden")
		}
		if ch.Key == "2" && ch.Hidden {
			t.Error("Show all should show the kept copy")
		}
	}
}

func TestAdminPagesShareTheAppBarAndMarkTheCurrentTab(t *testing.T) {
	e := newEnv(t)
	for path, tab := range map[string]string{"/": "/", "/sources": "/sources", "/tvs": "/tvs"} {
		page := e.do(http.MethodGet, path, "", nil).Body.String()
		if !strings.Contains(page, `class="appbar"`) {
			t.Errorf("%s: no app bar", path)
		}
		if strings.Count(page, `aria-current="page"`) != 1 || !strings.Contains(page, `href="`+tab+`" aria-current="page"`) {
			t.Errorf("%s: current tab should be %s only", path, tab)
		}
	}
}

// manyChannels adds n visible camera channels named "Ch 1".."Ch n" in list order.
func (e *env) manyChannels(n int) {
	e.t.Helper()
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	es := make([]store.ChannelEntry, 0, n)
	for i := 1; i <= n; i++ {
		k := strconv.Itoa(i)
		es = append(es, store.ChannelEntry{Key: k, Name: "Ch " + k, Kind: "camera", StreamRef: k})
	}
	if err := e.s.UpsertChannels(src.ID, es); err != nil {
		e.t.Fatal(err)
	}
}

func TestChannelsPagePaginates(t *testing.T) {
	e := newEnv(t)
	e.manyChannels(250)

	page := e.do(http.MethodGet, "/?per=100&page=2", "", nil).Body.String()
	if !strings.Contains(page, `placeholder="Ch 101"`) || !strings.Contains(page, `placeholder="Ch 200"`) {
		t.Error("page 2 should list channels 101-200")
	}
	if strings.Contains(page, `placeholder="Ch 100"`) || strings.Contains(page, `placeholder="Ch 201"`) {
		t.Error("page 2 lists channels of another page")
	}
	if !strings.Contains(page, "101–200 of 250") {
		t.Error("paginator range missing")
	}
	// Actions return to the same page.
	if !strings.Contains(page, `name="return" value="/?page=2&amp;per=100&amp;show=all"`) {
		t.Error("return URL should keep the page")
	}

	// Past the end: the last page.
	page = e.do(http.MethodGet, "/?per=100&page=9", "", nil).Body.String()
	if !strings.Contains(page, "201–250 of 250") || !strings.Contains(page, `placeholder="Ch 250"`) {
		t.Error("a page past the end should show the last page")
	}
	// Default size is 100; bad values fall back to it; sizes are capped at 500.
	for _, q := range []string{"/", "/?per=abc&page=x", "/?per=-3"} {
		if p := e.do(http.MethodGet, q, "", nil).Body.String(); !strings.Contains(p, "1–100 of 250") {
			t.Errorf("%s: want the first 100 rows", q)
		}
	}
	if p := e.do(http.MethodGet, "/?per=100000", "", nil).Body.String(); !strings.Contains(p, "1–250 of 250") {
		t.Error("per above the cap should still list everything up to 500")
	}
}

func TestChannelsPageEmptyFilterHasNoRange(t *testing.T) {
	e := newEnv(t)
	e.manyChannels(3)
	page := e.do(http.MethodGet, "/?q=nothing-matches", "", nil).Body.String()
	if !strings.Contains(page, "0 of 3") || !strings.Contains(page, `class="empty"`) {
		t.Error("an empty result should say 0 of 3 and show the empty row")
	}
}

func TestTVInfoGivesVersionAndAdminQR(t *testing.T) {
	e := newEnv(t)
	e.srv.Cfg.AdminURL = "https://tvlive.example/"
	if rec := e.do(http.MethodGet, "/api/tv/info", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d", rec.Code)
	}
	token := e.pairTV()
	rec := e.do(http.MethodGet, "/api/tv/info", "", map[string]string{"Authorization": "Bearer " + token})
	var info struct{ ServerVersion, AdminURL, AdminQR string }
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("info = %d %s", rec.Code, rec.Body)
	}
	if info.ServerVersion != version.Version || info.AdminURL != "https://tvlive.example/" {
		t.Errorf("info = %+v", info)
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(info.AdminQR, prefix) {
		t.Fatalf("adminQr = %.40q", info.AdminQR)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(info.AdminQR, prefix))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() < 200 {
		t.Errorf("QR is not a usable PNG: %v %v", err, img)
	}
}

func TestTVInfoWithoutAdminURLPointsAtTheAddressTheTVUsed(t *testing.T) {
	e := newEnv(t)
	token := e.pairTV()
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:8080/api/tv/info", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	var info struct{ AdminURL, AdminQR string }
	json.Unmarshal(rec.Body.Bytes(), &info)
	if rec.Code != http.StatusOK || info.AdminURL != "http://192.168.1.10:8080/" || !strings.HasPrefix(info.AdminQR, "data:image/png") {
		t.Errorf("info = %d %+v", rec.Code, info.AdminURL)
	}
}

func TestAdminPagesShowTheServerVersion(t *testing.T) {
	e := newEnv(t)
	if page := e.do(http.MethodGet, "/tvs", "", nil).Body.String(); !strings.Contains(page, "tvlive "+version.Version) {
		t.Error("footer should show the server version")
	}
}

// fullData fills every page with every state, so each template branch renders.
func (e *env) fullData() {
	e.t.Helper()
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{
		{Key: "a", Name: "A", Group: "G", Kind: "camera", StreamRef: "a"},
		{Key: "b", Name: "B", Kind: "camera", StreamRef: "b", Duplicate: true},
		{Key: "c", Name: "C", Kind: "camera", StreamRef: "c"},
	})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{
		{Key: "a", Name: "A", Group: "G", Kind: "camera", StreamRef: "a"},
		{Key: "b", Name: "B", Kind: "camera", StreamRef: "b", Duplicate: true},
	}) // c goes missing
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m", Dedupe: true})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{{Key: "s", Name: "S", Kind: "stream", StreamRef: "http://s"}})
	chs := mustList(e.t, e.s)
	e.s.SetChannelsGroup([]int64{chs[0].ID}, "Favoritos")
	e.pairTV()
	tv, _ := e.s.CreateTV("old", "hash-old")
	e.s.RevokeTV(tv.ID)
	e.do(http.MethodPost, "/api/tv/pair", `{"label":"Samsung"}`, map[string]string{"Content-Type": "application/json"}) // pending
}

func TestAdminPagesHaveNoMissingTranslations(t *testing.T) {
	e := newEnv(t)
	e.fullData()
	for _, lang := range []string{"en", "pt-BR"} {
		for _, path := range []string{"/", "/?q=x&group=G&source=1", "/?q=nothing", "/sources", "/tvs"} {
			rec := e.do(http.MethodGet, path, "", map[string]string{"Accept-Language": lang})
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s = %d", lang, path, rec.Code)
			}
			if body := rec.Body.String(); strings.Contains(body, "[[missing:") {
				i := strings.Index(body, "[[missing:")
				t.Errorf("%s %s: %s", lang, path, body[i:i+40])
			}
		}
	}
}

func TestAdminPagesFollowTheBrowserLanguage(t *testing.T) {
	e := newEnv(t)
	e.fullData()
	pt := map[string]string{"Accept-Language": "pt-BR,pt;q=0.9"}
	for path, words := range map[string][]string{
		"/":        {`<html lang="pt-BR">`, "Canais", "Buscar nome, grupo ou chave", "Linhas por página", ">oculto<", ">duplicado<"},
		"/sources": {"Fontes", "Atualizar agora", "Só a melhor qualidade"},
		"/tvs":     {"TVs pareadas", "Aguardando aprovação", ">revogada<"},
	} {
		page := e.do(http.MethodGet, path, "", pt).Body.String()
		for _, w := range words {
			if !strings.Contains(page, w) {
				t.Errorf("%s in Portuguese misses %q", path, w)
			}
		}
	}
	if page := e.do(http.MethodGet, "/", "", nil).Body.String(); !strings.Contains(page, `<html lang="en">`) || !strings.Contains(page, "Channels") {
		t.Error("without a preference the pages are English")
	}
}

func TestLanguageSwitchRemembersTheChoiceAndGoesBack(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodGet, "/lang/pt-BR", "", map[string]string{"Referer": "http://example.com/sources?x=1"})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sources?x=1" {
		t.Fatalf("switch = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, "tvlive_lang=pt-BR") || !strings.Contains(cookie, "HttpOnly") {
		t.Errorf("cookie = %q", cookie)
	}
	page := e.do(http.MethodGet, "/tvs", "", map[string]string{"Cookie": "tvlive_lang=pt-BR", "Accept-Language": "en"}).Body.String()
	if !strings.Contains(page, "TVs pareadas") {
		t.Error("the cookie should win over the browser language")
	}
	// A referer from another site does not steer the redirect.
	rec = e.do(http.MethodGet, "/lang/en", "", map[string]string{"Referer": "https://evil.example/x"})
	if rec.Header().Get("Location") != "/" {
		t.Errorf("foreign referer → %q", rec.Header().Get("Location"))
	}
	rec = e.do(http.MethodGet, "/lang/klingon", "", nil)
	if rec.Code != http.StatusNotFound || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("unknown language = %d, cookie %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
}

func TestTVInfoOffersProbeTilesOnlyWhenConfigured(t *testing.T) {
	e := newEnv(t)
	token := e.pairTV()
	auth := map[string]string{"Authorization": "Bearer " + token}
	if body := e.do(http.MethodGet, "/api/tv/info", "", auth).Body.String(); strings.Contains(body, "probeTiles") {
		t.Errorf("no probe configured, got %s", body)
	}
	e.srv.Cfg.ProbeTiles = []string{"cam01_sd", "cam02_sd"}
	var info struct{ ProbeTiles []string }
	json.Unmarshal(e.do(http.MethodGet, "/api/tv/info", "", auth).Body.Bytes(), &info)
	if len(info.ProbeTiles) != 2 || !strings.HasPrefix(info.ProbeTiles[0], "wss://tvlive-lan.example:8443/api/ws?") ||
		!strings.Contains(info.ProbeTiles[0], "src=cam01_sd") || !strings.Contains(info.ProbeTiles[0], "token="+token) {
		t.Errorf("probe tiles = %v", info.ProbeTiles)
	}
}

func TestTVLogNeedsATokenAndAcceptsShortReports(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(http.MethodPost, "/api/tv/log", "hello", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	token := e.pairTV()
	auth := map[string]string{"Authorization": "Bearer " + token}
	if rec := e.do(http.MethodPost, "/api/tv/log", "probe tiles=4 frames=[10,10,9,0]", auth); rec.Code != http.StatusNoContent {
		t.Errorf("log = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/tv/log", strings.Repeat("x", 10000), auth); rec.Code != http.StatusNoContent {
		t.Errorf("long log = %d (should be cut, not refused)", rec.Code)
	}
}

// pairTVAs pairs a TV approved by an account (the e-mail the OAuth proxy forwards).
func (e *env) pairTVAs(owner, name string) string {
	e.t.Helper()
	rec := e.do(http.MethodPost, "/api/tv/pair", `{"label":"Samsung"}`, map[string]string{"Content-Type": "application/json"})
	var started struct{ Code string }
	json.Unmarshal(rec.Body.Bytes(), &started)
	approve := e.do(http.MethodPost, "/tvs/approve", url.Values{"code": {started.Code}, "name": {name}}.Encode(),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "X-Forwarded-User": owner})
	if approve.Code != http.StatusSeeOther {
		e.t.Fatalf("approve = %d", approve.Code)
	}
	var done struct{ Token string }
	json.Unmarshal(e.do(http.MethodGet, "/api/tv/pair/"+started.Code, "", nil).Body.Bytes(), &done)
	return done.Token
}

type tvChannel struct {
	ID       int64
	Number   int
	Name     string
	Favorite bool
}

func (e *env) tvList(token string) []tvChannel {
	e.t.Helper()
	var list []tvChannel
	json.Unmarshal(e.do(http.MethodGet, "/api/tv/channels", "", map[string]string{"Authorization": "Bearer " + token}).Body.Bytes(), &list)
	return list
}

func TestApprovalRecordsTheAccountAndAdminVisitsClaimOldTVs(t *testing.T) {
	e := newEnv(t)
	e.pairTVAs(" Ana@Example.com ", "Sala")
	old, _ := e.s.CreateTV("Quarto", "hash-old")
	e.do(http.MethodGet, "/tvs", "", map[string]string{"X-Forwarded-User": "bob@example.com"})
	tvs, _ := e.s.ListTVs()
	owners := map[string]string{}
	for _, tv := range tvs {
		owners[tv.Name] = tv.Owner
	}
	if owners["Sala"] != "ana@example.com" {
		t.Errorf("Sala owner = %q", owners["Sala"])
	}
	if owners["Quarto"] != "bob@example.com" {
		t.Errorf("unowned TV %d should be claimed by the first admin visit, owner = %q", old.ID, owners["Quarto"])
	}
}

func TestFavoritesAreSharedByTheTVsOfAnAccount(t *testing.T) {
	e := newEnv(t)
	_, ch := e.threeChannels()
	ana1 := e.pairTVAs("ana@example.com", "Sala")
	ana2 := e.pairTVAs("ana@example.com", "Quarto")
	bob := e.pairTVAs("bob@example.com", "Bob")

	list := e.tvList(ana1)
	if len(list) != 3 || list[0].ID != ch["a"].ID || list[0].Favorite {
		t.Fatalf("list = %+v", list)
	}
	star := func(token string, id int64, on bool) int {
		body := `{"id":` + itoa(id) + `,"favorite":` + strconv.FormatBool(on) + `}`
		return e.do(http.MethodPost, "/api/tv/favorite", body,
			map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"}).Code
	}
	if code := star(ana1, ch["b"].ID, true); code != http.StatusNoContent {
		t.Fatalf("star = %d", code)
	}
	if l := e.tvList(ana2); !l[1].Favorite || l[0].Favorite {
		t.Errorf("the account's other TV should see it: %+v", l)
	}
	if l := e.tvList(bob); l[1].Favorite {
		t.Error("another account must not see it")
	}
	star(ana2, ch["b"].ID, false)
	if l := e.tvList(ana1); l[1].Favorite {
		t.Error("unstarred on one TV, gone on the other")
	}
	if code := star("nope", ch["b"].ID, true); code != http.StatusUnauthorized {
		t.Errorf("no TV = %d", code)
	}
	if code := star(ana1, 9999, true); code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", code)
	}
	bad := e.do(http.MethodPost, "/api/tv/favorite", `{"id":"x"}`, map[string]string{"Authorization": "Bearer " + ana1, "Content-Type": "application/json"})
	if bad.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", bad.Code)
	}
}

func TestAdminStarsChannelsForTheLoggedInAccount(t *testing.T) {
	e := newEnv(t)
	_, ch := e.threeChannels()
	ana := map[string]string{"X-Forwarded-User": "ana@example.com", "Content-Type": "application/x-www-form-urlencoded"}
	rec := e.do(http.MethodPost, "/channels/"+itoa(ch["c"].ID)+"/favorite", url.Values{"favorite": {"1"}, "return": {"/?show=favorites"}}.Encode(), ana)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?show=favorites" {
		t.Fatalf("star = %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if fav, _ := e.s.Favorites("ana@example.com"); !fav[ch["c"].ID] {
		t.Error("not starred for ana")
	}
	page := e.do(http.MethodGet, "/?show=favorites", "", map[string]string{"X-Forwarded-User": "ana@example.com"}).Body.String()
	if !strings.Contains(page, `placeholder="Ch c"`) || strings.Contains(page, `placeholder="Ch a"`) {
		t.Error("the favorites filter should list only ana's favorites")
	}
	if !strings.Contains(page, `class="icon-btn fav on"`) {
		t.Error("a starred row shows a filled star")
	}
	if page := e.do(http.MethodGet, "/?show=favorites", "", map[string]string{"X-Forwarded-User": "bob@example.com"}).Body.String(); strings.Contains(page, `placeholder="Ch c"`) {
		t.Error("bob has no favorites")
	}
	if rec := e.do(http.MethodPost, "/channels/9999/favorite", "favorite=1", ana); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
}

const guideXML = `<tv>
  <channel id="globo"><display-name>São Paulo/SP  Globo HD</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="globo"><title>Mais Você</title><desc>Culinária</desc></programme>
  <programme start="20261126110000 +0000" stop="20261126120000 +0000" channel="globo"><title>Encontro</title></programme>
</tv>`

func (e *env) withGuide(xmlBody string, at time.Time) *httptest.Server {
	e.t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(xmlBody)) }))
	e.t.Cleanup(srv.Close)
	e.srv.EPG = &epg.Service{HTTP: srv.Client(), URL: func() string { v, _ := e.s.Setting("epg_url"); return v },
		Now: func() time.Time { return at }}
	e.srv.Now = func() time.Time { return at }
	return srv
}

func TestTVEPGGivesWhatIsOnForAMatchedChannel(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(guideXML, at)
	e.s.SetSetting("epg_url", srv.URL)
	if err := e.srv.EPG.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{
		{Key: "x1", Name: "GLOBO SP FHD", Kind: "stream", StreamRef: "http://s/1"},
		{Key: "x2", Name: "Record", Kind: "stream", StreamRef: "http://s/2"},
	})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID, chs[1].ID}, false)
	token := e.pairTV()
	auth := map[string]string{"Authorization": "Bearer " + token}

	var got struct {
		Programmes []struct {
			Start, Stop int64
			Title, Desc string
		}
	}
	rec := e.do(http.MethodGet, "/api/tv/epg?id="+itoa(chs[0].ID), "", auth)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got.Programmes) != 2 || got.Programmes[0].Title != "Mais Você" ||
		got.Programmes[0].Desc != "Culinária" || got.Programmes[0].Start != time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("epg = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/api/tv/epg?id="+itoa(chs[1].ID), "", auth)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"programmes":[]`) {
		t.Errorf("unmatched channel = %d %s", rec.Code, rec.Body)
	}
	var list []struct {
		ID  int64
		EPG bool
	}
	rec = e.do(http.MethodGet, "/api/tv/channels", "", auth)
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 2 || list[0].ID != chs[0].ID || !list[0].EPG || list[1].EPG || strings.Count(rec.Body.String(), `"epg":true`) != 1 {
		t.Errorf("channel list epg flags = %s", rec.Body)
	}
	if rec := e.do(http.MethodGet, "/api/tv/epg?id="+itoa(chs[0].ID), "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/epg?id=abc", "", auth); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/epg?id=9999", "", auth); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
}

func TestAdminSetsTheGuideURLAndShowsCoverage(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(guideXML, at)
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{
		{Key: "a", Name: "Globo", Kind: "camera", StreamRef: "a"}, // a camera has no guide, whatever its name
		{Key: "b", Name: "Jardim", Kind: "camera", StreamRef: "b"},
	})
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{{Key: "g", Name: "GLOBO RJ [FHD]", Kind: "stream", StreamRef: "http://s/g"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[2].ID}, false)
	rec := e.form("/epg", url.Values{"url": {" " + srv.URL + " "}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if v, _ := e.s.Setting("epg_url"); v != srv.URL {
		t.Errorf("saved url = %q", v)
	}
	for i := 0; i < 100 && e.srv.EPG.Guide() == nil; i++ {
		time.Sleep(10 * time.Millisecond) // the refresh runs in the background
	}
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if !strings.Contains(page, `>`+srv.URL+`</textarea>`) || !strings.Contains(page, "1 of 3 visible channels with programmes") {
		t.Errorf("EPG card missing url or coverage")
	}
	if rec := e.form("/epg/refresh", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("refresh = %d", rec.Code)
	}
}

func TestPairStartGivesAQRCodeOfTheApprovePage(t *testing.T) {
	e := newEnv(t)
	start := func() (out struct{ Code, ApproveURL, ApproveQR string }) {
		rec := e.do(http.MethodPost, "/api/tv/pair", `{"label":"Samsung"}`, map[string]string{"Content-Type": "application/json"})
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if got := start(); got.Code == "" || got.ApproveURL != "http://example.com/tvs?code="+got.Code || got.ApproveQR == "" {
		t.Errorf("without an admin address, the address the TV used = %+v", got.ApproveURL)
	}
	e.srv.Cfg.AdminURL = "https://tvlive.example/"
	got := start()
	if got.ApproveURL != "https://tvlive.example/tvs?code="+got.Code || !strings.HasPrefix(got.ApproveQR, "data:image/png;base64,") {
		t.Errorf("with an admin address = %+v", got.ApproveURL)
	}
}

func TestTypedCodeLinksTheTVToTheApprovingAccount(t *testing.T) {
	e := newEnv(t)
	rec := e.do(http.MethodPost, "/api/tv/pair", `{"label":"Samsung URU7100"}`, map[string]string{"Content-Type": "application/json"})
	var started struct{ Code string }
	json.Unmarshal(rec.Body.Bytes(), &started)
	ana := map[string]string{"X-Forwarded-User": "Ana@Example.com"}

	page := e.do(http.MethodGet, "/tvs?code="+started.Code[:3]+"%20"+started.Code[3:], "", ana).Body.String()
	if !strings.Contains(page, `name="code" value="`+started.Code+`"`) || !strings.Contains(page, "ana@example.com") {
		t.Errorf("the QR link fills in the code and names the account")
	}

	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "X-Forwarded-User": "Ana@Example.com"}
	bad := e.do(http.MethodPost, "/tvs/approve", url.Values{"code": {"000-000"}}.Encode(), form)
	if bad.Code != http.StatusSeeOther || bad.Header().Get("Location") != "/tvs?err=code&code=000000" {
		t.Fatalf("wrong code = %d %s", bad.Code, bad.Header().Get("Location"))
	}
	if page := e.do(http.MethodGet, "/tvs?err=code&code=000000", "", ana).Body.String(); !strings.Contains(page, "wrong or expired") {
		t.Error("a wrong code is explained")
	}

	typed := started.Code[:3] + " " + started.Code[3:]
	if ok := e.do(http.MethodPost, "/tvs/approve", url.Values{"code": {typed}, "name": {""}}.Encode(), form); ok.Code != http.StatusSeeOther {
		t.Fatalf("approve = %d", ok.Code)
	}
	tvs, _ := e.s.ListTVs()
	if len(tvs) != 1 || tvs[0].Name != "Samsung URU7100" || tvs[0].Owner != "ana@example.com" {
		t.Fatalf("tvs = %+v", tvs)
	}
	if page := e.do(http.MethodGet, "/tvs", "", ana).Body.String(); !strings.Contains(page, ">ana@example.com</td>") {
		t.Error("the paired TV shows its account")
	}
}

func TestTVInfoNamesTheTVAndSaysWhetherSubtitlesAreOn(t *testing.T) {
	e := newEnv(t)
	sala := e.pairTVAs("ana@example.com", "Sala")
	var info struct {
		TVName    string `json:"tvName"`
		Subtitles bool   `json:"subtitles"`
	}
	decodeJSON(t, e.tvGet(sala, "/api/tv/info", nil), &info)
	if info.TVName != "Sala" || info.Subtitles {
		t.Errorf("info = %+v (no subtitle finder here)", info)
	}
}
