package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// twoTVs: a playlist allowing one channel at once, two channels and a camera, two TVs.
func twoTVs(t *testing.T) (e *env, sala, quarto string, globo, sbt, cam int64) {
	e = newEnv(t)
	e.srv.TakeOverWait = 2 * time.Second
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m", MaxStreams: 1})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "g", Name: "Globo", Kind: "stream", StreamRef: "http://iptv/1"},
		{Key: "s", Name: "SBT", Kind: "stream", StreamRef: "http://iptv/2"},
	})
	cams, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g"})
	e.s.UpsertChannels(cams.ID, []store.ChannelEntry{{Key: "c", Name: "Jardim", Kind: "camera", StreamRef: "cam01"}})
	chs := mustList(t, e.s)
	ids := map[string]int64{}
	for _, c := range chs {
		ids[c.Name] = c.ID
	}
	e.s.SetChannelsHidden([]int64{ids["Globo"], ids["SBT"]}, false)
	return e, e.pairTVAs("ana@example.com", "Sala"), e.pairTVAs("ana@example.com", "Quarto"), ids["Globo"], ids["SBT"], ids["Jardim"]
}

func tune(e *env, token string, id int64, force bool) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"channelId": id, "force": force})
	return e.do(http.MethodPost, "/api/tv/tune", string(body), map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json"})
}

func TestTuneSharesASameChannelAndReportsAConflictForAnother(t *testing.T) {
	e, sala, quarto, globo, sbt, cam := twoTVs(t)
	if rec := tune(e, sala, globo, false); rec.Code != http.StatusOK {
		t.Fatalf("first tune = %d %s", rec.Code, rec.Body)
	}
	if rec := tune(e, quarto, globo, false); rec.Code != http.StatusOK {
		t.Errorf("the same channel = %d", rec.Code)
	}
	tune(e, quarto, 0, false)
	rec := tune(e, quarto, sbt, false)
	var got struct {
		Conflict []struct {
			TV, Channel string
			ChannelID   int64
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusConflict || len(got.Conflict) != 1 || got.Conflict[0].TV != "Sala" ||
		got.Conflict[0].Channel != "Globo" || got.Conflict[0].ChannelID != globo {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body)
	}
	if rec := tune(e, quarto, cam, false); rec.Code != http.StatusOK {
		t.Errorf("cameras never conflict = %d", rec.Code)
	}
	if rec := tune(e, quarto, 9999, false); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/tv/tune", `{"channelId":1}`, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/tv/tune", `nope`, map[string]string{"Authorization": "Bearer " + quarto}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", rec.Code)
	}
}

func TestTakingAChannelPlaceTellsTheOtherTVAndWaitsForIt(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	tune(e, sala, globo, false)

	// Sala long-polls; Quarto takes the place: Sala's poll ends at once with a notice.
	polled := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		polled <- e.do(http.MethodGet, "/api/tv/changes?since="+itoa(int64(e.s.Version())), "", map[string]string{"Authorization": "Bearer " + sala})
	}()
	time.Sleep(50 * time.Millisecond)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- tune(e, quarto, sbt, true) }()

	var rec *httptest.ResponseRecorder
	select {
	case rec = <-polled:
	case <-time.After(2 * time.Second):
		t.Fatal("the other TV was not woken")
	}
	var notice struct {
		Version string
		Notice  struct {
			By, Channel string
			ChannelID   int64
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &notice)
	if notice.Notice.By != "Quarto" || notice.Notice.Channel != "SBT" || notice.Notice.ChannelID != sbt || notice.Version == "" {
		t.Fatalf("notice = %s", rec.Body)
	}
	select {
	case <-done:
		t.Fatal("the take-over must wait for the other TV to stop")
	case <-time.After(100 * time.Millisecond):
	}
	tune(e, sala, 0, false) // Sala stops
	select {
	case rec = <-done:
		if rec.Code != http.StatusOK {
			t.Errorf("take over = %d", rec.Code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("take over did not finish")
	}

	var watching []map[string]any
	json.Unmarshal(e.do(http.MethodGet, "/api/tv/watching", "", map[string]string{"Authorization": "Bearer " + sala}).Body.Bytes(), &watching)
	if len(watching) != 1 || watching[0]["tv"] != "Quarto" || watching[0]["channel"] != "SBT" {
		t.Errorf("watching = %v", watching)
	}
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if !strings.Contains(page, `<span class="ch">2 · SBT</span>`) {
		t.Error("the TVs page shows what each TV watches")
	}
}

func TestTakeOverGoesOnWhenTheOtherTVDoesNotAnswer(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	e.srv.TakeOverWait = 200 * time.Millisecond
	tune(e, sala, globo, false)
	start := time.Now()
	if rec := tune(e, quarto, sbt, true); rec.Code != http.StatusOK || time.Since(start) > time.Second {
		t.Errorf("take over = %d after %v", rec.Code, time.Since(start))
	}
}

func TestSourcesFormSavesTheChannelLimit(t *testing.T) {
	e := newEnv(t)
	rec := e.form("/sources", url.Values{"kind": {"m3u"}, "name": {"iptv"}, "url": {"http://m"}, "max_streams": {"2"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create = %d", rec.Code)
	}
	srcs, _ := e.s.ListSources()
	if srcs[0].MaxStreams != 2 {
		t.Errorf("max streams = %d", srcs[0].MaxStreams)
	}
	if !strings.Contains(e.do(http.MethodGet, "/sources", "", nil).Body.String(), `name="src-`+itoa(srcs[0].ID)+`-max_streams" value="2"`) {
		t.Error("the Sources page shows the limit")
	}
}

func TestTVsStatusIsLive(t *testing.T) {
	e, sala, quarto, globo, _, cam := twoTVs(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(`<tv><channel id="g"><display-name>Globo</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="g"><title>Mais Você</title></programme></tv>`, at)
	e.s.SetSetting("epg_url", srv.URL)
	e.srv.EPG.Refresh(t.Context())
	e.srv.Presence.Now = e.srv.Now
	tune(e, sala, globo, false)
	tune(e, quarto, cam, false)

	// Sala holds its long-poll open: online for as long as it lasts.
	e.srv.ChangesWait = 300 * time.Millisecond
	go e.do(http.MethodGet, "/api/tv/changes?since="+itoa(int64(e.s.Version())), "", map[string]string{"Authorization": "Bearer " + sala})
	time.Sleep(50 * time.Millisecond)

	var got []struct {
		ID                 int64
		Online, Camera     bool
		Number             int
		Channel, Programme string
		Since              int64
	}
	rec := e.do(http.MethodGet, "/tvs/status", "", nil)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got) != 2 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	s, q := got[0], got[1]
	if !s.Online || s.Number != 1 || s.Channel != "Globo" || s.Programme != "Mais Você" || s.Since != at.Unix() {
		t.Errorf("sala = %+v", s)
	}
	if !q.Online || !q.Camera || q.Channel != "Jardim" {
		t.Errorf("quarto = %+v", q)
	}
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if !strings.Contains(page, `class="dot on"`) || !strings.Contains(page, "Mais Você") || !strings.Contains(page, "fetch('/tvs/status'") {
		t.Error("the page starts with the live state and refreshes it")
	}
}

func TestChannelsPageShowsTheGuideAndTheFullSchedule(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(`<tv><channel id="g"><display-name>Globo</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="g"><title>Mais Você</title><desc>Culinária</desc></programme>
  <programme start="20261126110000 +0000" stop="20261126120000 +0000" channel="g"><title>Encontro</title></programme></tv>`, at)
	e.s.SetSetting("epg_url", srv.URL)
	e.srv.EPG.Refresh(t.Context())
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "g", Name: "GLOBO SP [FHD]", Kind: "stream", StreamRef: "http://iptv/1"},
		{Key: "x", Name: "Nada", Kind: "stream", StreamRef: "http://iptv/2"},
	})
	chs := mustList(t, e.s)
	page := e.do(http.MethodGet, "/", "", nil).Body.String()
	for _, want := range []string{"Mais Você", "Encontro", `style="width:50%"`, `data-id="` + itoa(chs[0].ID) + `"`} {
		if !strings.Contains(page, want) {
			t.Errorf("channels page lacks %q", want)
		}
	}
	var got struct {
		Name       string
		Programmes []struct{ Title, Desc, Start, Stop string }
	}
	rec := e.do(http.MethodGet, "/channels/"+itoa(chs[0].ID)+"/guide", "", nil)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.Name != "GLOBO SP [FHD]" || len(got.Programmes) != 2 || got.Programmes[0].Desc != "Culinária" ||
		got.Programmes[0].Start != at.Add(-30*time.Minute).Local().Format("15:04") {
		t.Errorf("schedule = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/channels/"+itoa(chs[1].ID)+"/guide", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"programmes":[]`) {
		t.Errorf("no guide = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/channels/9999/guide", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
}

func TestTVInfoGivesTheServerTimeAndZone(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return at }
	token := e.pairTV()
	var info struct {
		Time      int64
		UTCOffset int
	}
	json.Unmarshal(e.do(http.MethodGet, "/api/tv/info", "", map[string]string{"Authorization": "Bearer " + token}).Body.Bytes(), &info)
	_, offset := at.In(time.Local).Zone()
	if info.Time != at.UnixMilli() || info.UTCOffset != offset {
		t.Errorf("info = %+v", info)
	}
}

func TestGuideIntervalIsSavedAndShown(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(guideXML, at)
	if rec := e.form("/epg", url.Values{"url": {srv.URL}, "refresh_hours": {"3"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d", rec.Code)
	}
	if v, _ := e.s.Setting("epg_refresh_hours"); v != "3" || EPGEvery(e.s) != 3*time.Hour {
		t.Errorf("hours = %q %v", v, EPGEvery(e.s))
	}
	e.form("/epg", url.Values{"url": {srv.URL}, "refresh_hours": {"0"}})
	if v, _ := e.s.Setting("epg_refresh_hours"); v != "3" {
		t.Errorf("an invalid interval is ignored: %q", v)
	}
	if !strings.Contains(e.do(http.MethodGet, "/sources", "", nil).Body.String(), `name="epg_refresh_hours" value="3"`) {
		t.Error("the Sources page shows the guide interval")
	}
	e.s.SetSetting("epg_refresh_hours", "")
	if EPGEvery(e.s) != 12*time.Hour {
		t.Errorf("default = %v", EPGEvery(e.s))
	}
}

func TestGuideColumnSaysWhyAChannelHasNoGuide(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	srv := e.withGuide(`<tv><channel id="g"><display-name>Globo</display-name></channel>
  <channel id="r"><display-name>Record</display-name></channel>
  <programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="g"><title>Mais Você</title></programme></tv>`, at)
	e.s.SetSetting("epg_url", srv.URL)
	e.srv.EPG.Refresh(t.Context())
	iptv, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m"})
	e.s.UpsertChannels(iptv.ID, []store.ChannelEntry{
		{Key: "g", Name: "Globo", Kind: "stream", StreamRef: "http://iptv/1"},
		{Key: "r", Name: "Record", Kind: "stream", StreamRef: "http://iptv/2"},
		{Key: "x", Name: "Canal Local", Kind: "stream", StreamRef: "http://iptv/3"},
	})
	page := e.do(http.MethodGet, "/", "", nil).Body.String()
	for _, want := range []string{"Mais Você", "Guide has no programmes", "Not in the guide"} {
		if !strings.Contains(page, want) {
			t.Errorf("channels page lacks %q", want)
		}
	}
}

func TestSwitchingASharedChannelTakesTheOtherTVAlong(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	tune(e, sala, globo, false)
	tune(e, quarto, globo, false)

	polled := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		polled <- e.do(http.MethodGet, "/api/tv/changes?since="+itoa(int64(e.s.Version())), "", map[string]string{"Authorization": "Bearer " + sala})
	}()
	time.Sleep(50 * time.Millisecond)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- tune(e, quarto, sbt, false) }() // no force: no conflict dialog

	var rec *httptest.ResponseRecorder
	select {
	case rec = <-polled:
	case <-time.After(2 * time.Second):
		t.Fatal("the other TV was not woken")
	}
	var got struct {
		Notice struct {
			By, Channel string
			ChannelID   int64
			Follow      bool
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if !got.Notice.Follow || got.Notice.By != "Quarto" || got.Notice.Channel != "SBT" || got.Notice.ChannelID != sbt {
		t.Fatalf("notice = %s", rec.Body)
	}
	// Sala follows: joining the channel Quarto now plays is no conflict.
	if rec := tune(e, sala, sbt, false); rec.Code != http.StatusOK {
		t.Fatalf("follow = %d %s", rec.Code, rec.Body)
	}
	select {
	case rec = <-done:
		if rec.Code != http.StatusOK {
			t.Errorf("switch = %d %s", rec.Code, rec.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the switch did not finish")
	}
}

func TestTVReportsItsDeviceAndTheTVsPageShowsIt(t *testing.T) {
	e, sala, _, _, _, _ := twoTVs(t)
	auth := map[string]string{"Authorization": "Bearer " + sala, "Content-Type": "application/json"}
	long := strings.Repeat("x", 500)
	body := `{"app":"0.16.0","model":"UN50DU8000GXZD","firmware":"T-NKLDUABC-0090","platform":"9.0",` +
		`"ip":"192.168.1.21","mac":"00:11:22:33:44:55","network":"wifi","ssid":"<b>casa</b>","duid":"` + long + `"}`
	if rec := e.do(http.MethodPost, "/api/tv/device", body, auth); rec.Code != http.StatusNoContent {
		t.Fatalf("report = %d %s", rec.Code, rec.Body)
	}
	tvs, _ := e.s.ListTVs()
	var d store.Device
	for _, tv := range tvs {
		if tv.Name == "Sala" {
			d = tv.Device
		}
	}
	if d.App != "0.16.0" || d.IP != "192.168.1.21" || d.ReportedAt.IsZero() {
		t.Errorf("stored = %+v", d)
	}
	if len(d.DUID) > 100 {
		t.Errorf("a field is cut to 100 characters, got %d", len(d.DUID))
	}

	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	for _, want := range []string{"0.16.0", "192.168.1.21", "00:11:22:33:44:55", "UN50DU8000GXZD", "T-NKLDUABC-0090", `id="tv-info-`} {
		if !strings.Contains(page, want) {
			t.Errorf("the TVs page lacks %q", want)
		}
	}
	if strings.Contains(page, "<b>casa</b>") {
		t.Error("reported text must be escaped")
	}

	if rec := e.do(http.MethodPost, "/api/tv/device", body, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/tv/device", `nope`, auth); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", rec.Code)
	}
}

func TestTheTVsPageShowsWhenEachTVWasLastSeen(t *testing.T) {
	e, _, _, _, _, _ := twoTVs(t)
	tvs, _ := e.s.ListTVs()
	at := time.Date(2026, 11, 27, 9, 41, 7, 0, time.Local)
	e.s.TouchTV(tvs[0].ID, at)
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if !strings.Contains(page, `">2026-11-27 09:41</td>`) {
		t.Error("the table shows the date and time")
	}
	if !strings.Contains(page, "<dd>2026-11-27 09:41:07</dd>") {
		t.Error("the details show it to the second")
	}
	if !strings.Contains(page, `<span class="muted">—</span></td>`) {
		t.Error("a TV never seen shows a dash")
	}
}

func TestOtherTVsIncludeTheOffOnesWithTheirLastChannel(t *testing.T) {
	e, sala, quarto, globo, sbt, _ := twoTVs(t)
	cozinha := e.pairTVAs("ana@example.com", "Cozinha")
	e.srv.Presence.Now = func() time.Time { return time.Now() }
	tune(e, quarto, sbt, false)
	tune(e, quarto, 0, false) // stopped: SBT stays its last channel
	tune(e, cozinha, globo, false)

	type other struct {
		TV, Channel     string
		Online, Playing bool
		ChannelID       int64
	}
	get := func() []other {
		var out []other
		rec := e.do(http.MethodGet, "/api/tv/others", "", map[string]string{"Authorization": "Bearer " + sala})
		if rec.Code != http.StatusOK {
			t.Fatalf("others = %d", rec.Code)
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	got := get()
	want := []other{
		{TV: "Cozinha", Channel: "Globo", Online: true, Playing: true, ChannelID: globo},
		{TV: "Quarto", Channel: "SBT", Online: true, ChannelID: sbt},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("others = %+v", got)
	}

	// Off (no request for longer than the grace): still listed, with the last channel.
	e.srv.Presence.Now = func() time.Time { return time.Now().Add(time.Minute) }
	got = get()
	if got[0].TV != "Cozinha" || got[0].Online || got[0].Playing || got[0].ChannelID != globo {
		t.Errorf("an off TV = %+v", got[0])
	}
	// A TV that never played anything shows no channel; a revoked one is not listed.
	e.pairTVAs("ana@example.com", "Varanda")
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == "Quarto" {
			e.s.RevokeTV(tv.ID)
		}
	}
	got = get()
	names := map[string]other{}
	for _, o := range got {
		names[o.TV] = o
	}
	if _, ok := names["Quarto"]; ok {
		t.Error("a revoked TV is not listed")
	}
	if v, ok := names["Varanda"]; !ok || v.ChannelID != 0 || v.Channel != "" {
		t.Errorf("a TV that played nothing = %+v (listed %v)", v, ok)
	}
	if rec := e.do(http.MethodGet, "/api/tv/others", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

// Outras TVs says for how long a TV has played what it plays, and when an off one was last
// seen.
func TestOtherTVsSayHowLongAndWhenLastSeen(t *testing.T) {
	e, sala, quarto, _, sbt, _ := twoTVs(t)
	start := time.Now()
	e.srv.Presence.Now = func() time.Time { return start }
	tune(e, quarto, sbt, false)
	type other struct {
		TV        string
		Online    bool
		Since     int64
		LastSeen  int64
		ChannelID int64
	}
	get := func() other {
		var out []other
		rec := e.do(http.MethodGet, "/api/tv/others", "", map[string]string{"Authorization": "Bearer " + sala})
		json.Unmarshal(rec.Body.Bytes(), &out)
		for _, o := range out {
			if o.TV == "Quarto" {
				return o
			}
		}
		t.Fatalf("no Quarto in %s", rec.Body)
		return other{}
	}
	e.srv.Presence.Now = func() time.Time { return start.Add(25 * time.Minute) }
	e.srv.Presence.Seen(quartoID(t, e), "Quarto") // still asking: online
	got := get()
	if !got.Online || got.Since != start.Unix() {
		t.Errorf("playing since = %+v, want %d", got, start.Unix())
	}
	e.srv.Presence.Now = func() time.Time { return start.Add(3 * time.Hour) } // off for long
	got = get()
	if got.Online || got.Since != 0 || got.LastSeen <= 0 {
		t.Errorf("an off TV = %+v (no since, its last seen)", got)
	}
}

func quartoID(t *testing.T, e *env) int64 {
	t.Helper()
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == "Quarto" {
			return tv.ID
		}
	}
	t.Fatal("no Quarto")
	return 0
}
