package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// clocked: twoTVs with a clock the test moves, and long-polls that answer at once.
func clocked(t *testing.T) (e *env, clock *time.Time, sala, quarto string, globo, sbt, cam int64) {
	e, sala, quarto, globo, sbt, cam = twoTVs(t)
	at := time.Now().Truncate(time.Second)
	clock = &at
	e.srv.Now = func() time.Time { return *clock }
	e.srv.ChangesWait = time.Millisecond
	return
}

// poll is one long-poll of a TV (what keeps it online and its history running).
func poll(e *env, token string) *httptest.ResponseRecorder {
	return e.do(http.MethodGet, "/api/tv/changes?since="+itoa(int64(e.s.Version())), "", map[string]string{"Authorization": "Bearer " + token})
}

// watchFor: the TV keeps polling for d, the clock moving 10 s per poll.
func watchFor(e *env, clock *time.Time, token string, d time.Duration) {
	for end := clock.Add(d); clock.Before(end); {
		*clock = clock.Add(10 * time.Second)
		poll(e, token)
	}
}

func tvID(t *testing.T, e *env, name string) int64 {
	t.Helper()
	tvs, _ := e.s.ListTVs()
	for _, tv := range tvs {
		if tv.Name == name {
			return tv.ID
		}
	}
	t.Fatalf("no TV %q", name)
	return 0
}

type historyJSON struct {
	Sessions []struct {
		ChannelID int64  `json:"channelId"`
		Channel   string `json:"channel"`
		Number    int    `json:"number"`
		Start     int64  `json:"start"`
		When      string `json:"when"`
		Seconds   int64  `json:"seconds"`
		Now       bool   `json:"now"`
	} `json:"sessions"`
	Totals []struct {
		ChannelID int64  `json:"channelId"`
		Channel   string `json:"channel"`
		Seconds   int64  `json:"seconds"`
		Sessions  int    `json:"sessions"`
	} `json:"totals"`
}

func TestTVsHistoryShowsWhatATVPlayedAndForHowLong(t *testing.T) {
	e, clock, sala, _, globo, sbt, _ := clocked(t)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, 20*time.Minute)
	tune(e, sala, sbt, false)
	watchFor(e, clock, sala, 5*time.Minute)

	rec := e.do(http.MethodGet, "/tvs/"+itoa(tvID(t, e, "Sala"))+"/history?days=1", "", nil)
	var got historyJSON
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got.Sessions) != 2 || len(got.Totals) != 2 {
		t.Fatalf("history = %d %s", rec.Code, rec.Body)
	}
	if s := got.Sessions[0]; s.ChannelID != sbt || s.Channel != "SBT" || s.Seconds != 300 || !s.Now || s.Number == 0 ||
		s.When != time.Unix(s.Start, 0).Format("2006-01-02 15:04") {
		t.Errorf("latest = %+v", s)
	}
	if s := got.Sessions[1]; s.ChannelID != globo || s.Seconds != 1200 || s.Now {
		t.Errorf("first = %+v", s)
	}
	if tot := got.Totals[0]; tot.ChannelID != globo || tot.Seconds != 1200 || tot.Sessions != 1 {
		t.Errorf("totals = %+v", got.Totals)
	}
}

func TestTVsHistoryIsEmptyForAnIdleTVAndRejectsBadRequests(t *testing.T) {
	e, _, _, _, _, _, _ := clocked(t)
	rec := e.do(http.MethodGet, "/tvs/"+itoa(tvID(t, e, "Quarto"))+"/history", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sessions":[]`) || !strings.Contains(rec.Body.String(), `"totals":[]`) {
		t.Errorf("idle TV = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/tvs/9999/history", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown TV = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/tvs/x/history", "", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
}

func TestTVsHistoryPeriodLimitsTheTotals(t *testing.T) {
	e, clock, sala, _, globo, _, _ := clocked(t)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, 10*time.Minute)
	tune(e, sala, 0, false)
	*clock = clock.Add(3 * 24 * time.Hour)
	id := itoa(tvID(t, e, "Sala"))
	var day, week historyJSON
	json.Unmarshal(e.do(http.MethodGet, "/tvs/"+id+"/history?days=1", "", nil).Body.Bytes(), &day)
	json.Unmarshal(e.do(http.MethodGet, "/tvs/"+id+"/history?days=7", "", nil).Body.Bytes(), &week)
	if len(day.Totals) != 0 || len(week.Totals) != 1 {
		t.Errorf("day = %+v, week = %+v", day, week)
	}
	// Any other period is the default week.
	var odd historyJSON
	json.Unmarshal(e.do(http.MethodGet, "/tvs/"+id+"/history?days=-3", "", nil).Body.Bytes(), &odd)
	if len(odd.Totals) != 1 {
		t.Errorf("odd period = %+v", odd)
	}
}

func TestRenameTV(t *testing.T) {
	e, _, sala, quarto, globo, _, _ := clocked(t)
	tune(e, sala, globo, false)
	id := itoa(tvID(t, e, "Sala"))
	if rec := e.form("/tvs/"+id+"/rename", url.Values{"name": {"  Sala de estar  "}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body)
	}
	tvs, _ := e.s.ListTVs()
	if tvs[0].Name != "Sala de estar" {
		t.Fatalf("name = %q", tvs[0].Name)
	}
	// The other TVs see the new name at once.
	rec := e.do(http.MethodGet, "/api/tv/others", "", map[string]string{"Authorization": "Bearer " + quarto})
	if !strings.Contains(rec.Body.String(), `"tv":"Sala de estar"`) {
		t.Errorf("others = %s", rec.Body)
	}
	if rec := e.form("/tvs/"+id+"/rename", url.Values{"name": {"   "}}); rec.Code != http.StatusBadRequest {
		t.Errorf("blank name = %d", rec.Code)
	}
	if rec := e.form("/tvs/9999/rename", url.Values{"name": {"x"}}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown TV = %d", rec.Code)
	}
	long := strings.Repeat("é", 100)
	e.form("/tvs/"+id+"/rename", url.Values{"name": {long}})
	tvs, _ = e.s.ListTVs()
	if n := len([]rune(tvs[0].Name)); n != maxTVName {
		t.Errorf("long name kept %d runes", n)
	}
}

func remote(e *env, tvID, channelID int64, force bool) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"channelId": channelID, "force": force})
	return e.do(http.MethodPost, "/tvs/"+itoa(tvID)+"/tune", string(body), map[string]string{"Content-Type": "application/json"})
}

type noticeJSON struct {
	Notice *struct {
		By        string `json:"by"`
		ChannelID int64  `json:"channelId"`
		Channel   string `json:"channel"`
		Remote    bool   `json:"remote"`
		Force     bool   `json:"force"`
	} `json:"notice"`
}

func TestRemoteTuneTellsTheTVToChangeChannel(t *testing.T) {
	e, _, sala, _, globo, sbt, _ := clocked(t)
	tune(e, sala, globo, false)
	if rec := remote(e, tvID(t, e, "Sala"), sbt, false); rec.Code != http.StatusAccepted {
		t.Fatalf("remote = %d %s", rec.Code, rec.Body)
	}
	var got noticeJSON
	json.Unmarshal(poll(e, sala).Body.Bytes(), &got)
	if n := got.Notice; n == nil || !n.Remote || n.Force || n.ChannelID != sbt || n.Channel != "SBT" || n.By != defaultUser {
		t.Fatalf("notice = %+v", got.Notice)
	}
}

func TestRemoteTuneAsksBeforeTakingAPlaylistPlace(t *testing.T) {
	e, _, sala, quarto, globo, sbt, _ := clocked(t)
	tune(e, quarto, globo, false) // the playlist's only place
	tune(e, sala, 0, false)       // Sala is on, playing nothing
	id := tvID(t, e, "Sala")
	rec := remote(e, id, sbt, false)
	var conflict struct {
		Conflict []struct{ TV, Channel string }
	}
	json.Unmarshal(rec.Body.Bytes(), &conflict)
	if rec.Code != http.StatusConflict || len(conflict.Conflict) != 1 || conflict.Conflict[0].TV != "Quarto" {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body)
	}
	var got noticeJSON
	json.Unmarshal(poll(e, sala).Body.Bytes(), &got)
	if got.Notice != nil {
		t.Fatalf("no notice before the admin confirms: %+v", got.Notice)
	}
	if rec := remote(e, id, sbt, true); rec.Code != http.StatusAccepted {
		t.Fatalf("forced = %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(poll(e, sala).Body.Bytes(), &got)
	if got.Notice == nil || !got.Notice.Force {
		t.Fatalf("forced notice = %+v", got.Notice)
	}
	// Joining the channel another TV plays never conflicts.
	if rec := remote(e, id, globo, false); rec.Code != http.StatusAccepted {
		t.Errorf("join = %d %s", rec.Code, rec.Body)
	}
}

func TestRemoteTuneRefusesOfflineTVsAndUnknownChannels(t *testing.T) {
	e, clock, sala, _, globo, _, cam := clocked(t)
	quartoID := tvID(t, e, "Quarto")
	if rec := remote(e, quartoID, cam, false); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "offline") {
		t.Errorf("never seen = %d %s", rec.Code, rec.Body)
	}
	tune(e, sala, globo, false)
	salaID := tvID(t, e, "Sala")
	if rec := remote(e, salaID, 9999, false); rec.Code != http.StatusNotFound {
		t.Errorf("unknown channel = %d", rec.Code)
	}
	e.s.SetChannelsHidden([]int64{cam}, true)
	if rec := remote(e, salaID, cam, false); rec.Code != http.StatusNotFound {
		t.Errorf("hidden channel = %d", rec.Code)
	}
	if rec := remote(e, 9999, globo, false); rec.Code != http.StatusNotFound {
		t.Errorf("unknown TV = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/tvs/"+itoa(salaID)+"/tune", "nope", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body = %d", rec.Code)
	}
	e.form("/tvs/"+itoa(salaID)+"/revoke", nil)
	if rec := remote(e, salaID, globo, false); rec.Code != http.StatusNotFound {
		t.Errorf("revoked TV = %d", rec.Code)
	}
	_ = clock
}

type pickerJSON struct {
	Channels []struct {
		ID       int64  `json:"id"`
		Number   int    `json:"number"`
		Name     string `json:"name"`
		Camera   bool   `json:"camera"`
		Favorite bool   `json:"favorite"`
	} `json:"channels"`
	Recent []int64 `json:"recent"`
	News   []int64 `json:"news"`
	Others []struct {
		TV        string `json:"tv"`
		ChannelID int64  `json:"channelId"`
	} `json:"others"`
}

func TestTVsChannelsGivesThePickerTheTVsMenu(t *testing.T) {
	e, clock, sala, quarto, globo, sbt, cam := clocked(t)
	salaID := tvID(t, e, "Sala")
	e.s.SetFavorite("ana@example.com", sbt, true)
	tune(e, sala, cam, false)
	watchFor(e, clock, sala, time.Minute)
	tune(e, sala, globo, false) // Sala on Globo now: Jardim, then Globo, are its recent ones
	watchFor(e, clock, sala, time.Minute)
	tune(e, quarto, globo, false) // Quarto watches Globo too
	poll(e, quarto)
	rec := e.do(http.MethodGet, "/tvs/"+itoa(salaID)+"/channels", "", nil)
	var got pickerJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("picker = %d %s", rec.Code, rec.Body)
	}
	if len(got.Channels) != 3 || got.Channels[0].ID != globo || got.Channels[0].Number != 1 {
		t.Fatalf("channels = %+v", got.Channels)
	}
	fav := map[int64]bool{}
	for _, c := range got.Channels {
		fav[c.ID] = c.Favorite
	}
	if !fav[sbt] || fav[globo] {
		t.Errorf("favorites = %v (the TV's account's)", fav)
	}
	if len(got.Recent) != 2 || got.Recent[0] != globo || got.Recent[1] != cam {
		t.Errorf("recent = %v, want the last first", got.Recent)
	}
	if got.News == nil {
		t.Error("news must be a list, maybe empty")
	}
	if len(got.Others) != 1 || got.Others[0].TV != "Quarto" || got.Others[0].ChannelID != globo {
		t.Errorf("others = %+v (the other TVs, not this one)", got.Others)
	}
	if strings.Contains(rec.Body.String(), "http://iptv") {
		t.Errorf("stream addresses must not reach the page: %s", rec.Body)
	}
	e.s.SetTVBlocks(salaID, store.Blocks{Channels: map[int64]bool{cam: true}})
	got = pickerJSON{}
	json.Unmarshal(e.do(http.MethodGet, "/tvs/"+itoa(salaID)+"/channels", "", nil).Body.Bytes(), &got)
	if len(got.Channels) != 2 {
		t.Errorf("a channel blocked on this TV is not offered: %+v", got.Channels)
	}
	if rec := e.do(http.MethodGet, "/tvs/99999/channels", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown TV = %d", rec.Code)
	}
}

func TestTVRecentListsTheChannelsItPlayedLast(t *testing.T) {
	e, clock, sala, quarto, globo, sbt, cam := clocked(t)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, time.Minute)
	tune(e, sala, cam, false)
	watchFor(e, clock, sala, time.Minute)
	tune(e, sala, sbt, false) // on now

	recent := func(token string) []int64 {
		rec := e.do(http.MethodGet, "/api/tv/recent", "", map[string]string{"Authorization": "Bearer " + token})
		if rec.Code != http.StatusOK {
			t.Fatalf("recent = %d %s", rec.Code, rec.Body)
		}
		var ids []int64
		json.Unmarshal(rec.Body.Bytes(), &ids)
		return ids
	}
	if got := recent(sala); len(got) != 3 || got[0] != sbt || got[1] != cam || got[2] != globo {
		t.Errorf("recent = %v", got)
	}
	// A channel hidden since leaves the list.
	e.s.SetChannelsHidden([]int64{cam}, true)
	if got := recent(sala); len(got) != 2 || got[1] != globo {
		t.Errorf("recent without the hidden one = %v", got)
	}
	if got := recent(quarto); len(got) != 0 {
		t.Errorf("another TV's recent = %v", got)
	}
	if rec := e.do(http.MethodGet, "/api/tv/recent", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestTVRecentKeepsTenAtMost(t *testing.T) {
	e, clock, sala, _, _, _, _ := clocked(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "more", URL: "http://more"})
	var entries []store.ChannelEntry
	for i := range 12 {
		k := string(rune('a' + i))
		entries = append(entries, store.ChannelEntry{Key: k, Name: "ch " + k, Kind: "stream", StreamRef: "http://more/" + k})
	}
	e.s.UpsertChannels(src.ID, entries)
	var ids []int64
	for _, c := range mustList(t, e.s) {
		if c.SourceID == src.ID {
			ids = append(ids, c.ID)
		}
	}
	e.s.SetChannelsHidden(ids, false)
	for _, id := range ids {
		tune(e, sala, id, false)
		watchFor(e, clock, sala, 20*time.Second)
	}
	rec := e.do(http.MethodGet, "/api/tv/recent", "", map[string]string{"Authorization": "Bearer " + sala})
	var got []int64
	json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got) != 10 || got[0] != ids[11] {
		t.Errorf("recent = %v", got)
	}
}

func TestTVsHistoryEndsWhenTheTVStopsPlaying(t *testing.T) {
	e, clock, sala, _, globo, _, _ := clocked(t)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, 5*time.Minute)
	tune(e, sala, 0, false)                 // stopped (turned off, or a take-over)
	watchFor(e, clock, sala, 5*time.Minute) // still polling, playing nothing
	var got historyJSON
	json.Unmarshal(e.do(http.MethodGet, "/tvs/"+itoa(tvID(t, e, "Sala"))+"/history", "", nil).Body.Bytes(), &got)
	if len(got.Sessions) != 1 || got.Sessions[0].Seconds != 300 || got.Sessions[0].Now {
		t.Fatalf("history = %+v", got.Sessions)
	}
}

func TestTVsPageOffersRenameChangeChannelAndHistory(t *testing.T) {
	e, _, sala, _, globo, _, _ := clocked(t)
	tune(e, sala, globo, false) // Sala on, Quarto off
	salaID, quartoID := itoa(tvID(t, e, "Sala")), itoa(tvID(t, e, "Quarto"))
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	for _, want := range []string{
		`action="/tvs/` + salaID + `/rename"`,
		`data-tv="` + salaID + `" data-name="Sala" data-playing="` + itoa(globo) + `"`,
		`id="picker"`, `id="history"`, `fetch('/tvs/' + tv.id + '/channels'`, `'/history?days='`, `data-sec-favorites="Favorites"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	// The change-channel button is off for a TV that is off.
	row := page[strings.Index(page, `data-tv="`+quartoID+`"`):]
	row = row[:strings.Index(row, "</tr>")]
	if !strings.Contains(row, `class="icon-btn tune"`) || !strings.Contains(row, "disabled") {
		t.Errorf("offline row = %s", row)
	}
	row = page[strings.Index(page, `data-tv="`+salaID+`"`):]
	row = row[:strings.Index(row, "</tr>")]
	if strings.Contains(row, "disabled") {
		t.Errorf("online row has a disabled button: %s", row)
	}
}

// The home's Continuar assistindo (?full=1) holds up to 40; the old Recentes keeps 10.
func TestTVRecentFullKeepsFortyAtMost(t *testing.T) {
	e, clock, sala, _, _, _, _ := clocked(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "more", URL: "http://more"})
	var entries []store.ChannelEntry
	for i := range 45 {
		k := "k" + itoa(int64(i))
		entries = append(entries, store.ChannelEntry{Key: k, Name: "ch " + k, Kind: "stream", StreamRef: "http://more/" + k})
	}
	e.s.UpsertChannels(src.ID, entries)
	var ids []int64
	for _, c := range mustList(t, e.s) {
		if c.SourceID == src.ID {
			ids = append(ids, c.ID)
		}
	}
	e.s.SetChannelsHidden(ids, false)
	for _, id := range ids {
		tune(e, sala, id, false)
		watchFor(e, clock, sala, 20*time.Second)
	}
	var full []struct{ ID int64 }
	decodeJSON(t, e.tvGet(sala, "/api/tv/recent?full=1", nil), &full)
	if len(full) != 40 || full[0].ID != ids[44] {
		t.Errorf("full recent = %d items (first %v), want 40 from the last played", len(full), full)
	}
	var plain []int64
	decodeJSON(t, e.tvGet(sala, "/api/tv/recent", nil), &plain)
	if len(plain) != 10 {
		t.Errorf("plain recent = %d, want 10", len(plain))
	}
}

// 2026-12-23: the history also says what was on: the programme at each session's start,
// and what is on now for the session still playing.
func TestTVsHistoryTellsTheProgrammeOfEachSession(t *testing.T) {
	e, clock, sala, _, globo, sbt, _ := clocked(t)
	start := *clock
	f := func(t time.Time) string { return t.UTC().Format("20060102150405") + " +0000" }
	xml := `<tv><channel id="globo"><display-name>Globo</display-name></channel>
<programme start="` + f(start.Add(-10*time.Minute)) + `" stop="` + f(start.Add(15*time.Minute)) + `" channel="globo"><title>Jornal Hoje</title></programme>
<programme start="` + f(start.Add(15*time.Minute)) + `" stop="` + f(start.Add(2*time.Hour)) + `" channel="globo"><title>Sessão da Tarde</title></programme>
</tv>`
	srv := e.withGuide(xml, start)
	e.s.SetSetting("epg_url", srv.URL)
	if err := e.srv.EPG.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.srv.Now = func() time.Time { return *clock }

	tune(e, sala, globo, false)
	watchFor(e, clock, sala, 20*time.Minute)
	tune(e, sala, sbt, false)
	watchFor(e, clock, sala, 5*time.Minute)
	tune(e, sala, globo, false)
	watchFor(e, clock, sala, time.Minute)

	var got struct {
		Sessions []struct {
			Channel   string `json:"channel"`
			Programme string `json:"programme"`
			Now       bool   `json:"now"`
		} `json:"sessions"`
	}
	rec := e.do(http.MethodGet, "/tvs/"+itoa(tvID(t, e, "Sala"))+"/history?days=1", "", nil)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got.Sessions) != 3 {
		t.Fatalf("history = %d %s", rec.Code, rec.Body)
	}
	want := []string{"Sessão da Tarde", "", "Jornal Hoje"} // now; SBT has no guide; at the first start
	for i, s := range got.Sessions {
		if s.Programme != want[i] {
			t.Errorf("session %d (%s, now=%v) programme = %q, want %q", i, s.Channel, s.Now, s.Programme, want[i])
		}
	}
}
