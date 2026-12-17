package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"
)

// twoSources: an m3u list and a go2rtc source, and the guide address set.
func twoSources(t *testing.T) (e *env, iptv, cams store.Source) {
	e = newEnv(t)
	iptv, _ = e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://m/list.m3u", RefreshHours: 6, MaxStreams: 1})
	cams, _ = e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: "http://g:1984", RefreshHours: 6})
	e.s.SetSetting("epg_url", "http://epg/one.xml")
	return e, iptv, cams
}

// saveAll is the Sources page's one form, with every source's fields and the guide's.
func saveAll(iptv, cams store.Source, change func(url.Values)) url.Values {
	v := url.Values{}
	for _, s := range []store.Source{iptv, cams} {
		p := "src-" + itoa(s.ID) + "-"
		v.Add("id", itoa(s.ID))
		v.Set(p+"kind", s.Kind)
		v.Set(p+"name", s.Name)
		v.Set(p+"url", s.URL)
		v.Set(p+"refresh_hours", "6")
		if s.Kind == "m3u" {
			v.Set(p+"max_streams", "1")
		}
	}
	v.Set("epg_url", "http://epg/one.xml")
	v.Set("epg_refresh_hours", "12")
	if change != nil {
		change(v)
	}
	return v
}

func TestSaveAllSavesEverySourceAndTheGuideAtOnce(t *testing.T) {
	e, iptv, cams := twoSources(t)
	rec := e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) {
		v.Set("src-"+itoa(iptv.ID)+"-name", "IPTV")
		v.Set("src-"+itoa(iptv.ID)+"-include_groups", "News")
		v.Set("src-"+itoa(iptv.ID)+"-dedupe", "1")
		v.Set("src-"+itoa(iptv.ID)+"-max_streams", "2")
		v.Set("src-"+itoa(cams.ID)+"-name", "Câmeras")
		v.Set("epg_refresh_hours", "24")
	}))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sources?saved=1" {
		t.Fatalf("save = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	a, _ := e.s.GetSource(iptv.ID)
	b, _ := e.s.GetSource(cams.ID)
	if a.Name != "IPTV" || a.IncludeGroups != "News" || !a.Dedupe || a.MaxStreams != 2 || a.Kind != "m3u" {
		t.Errorf("iptv = %+v", a)
	}
	if b.Name != "Câmeras" || b.Kind != "go2rtc" {
		t.Errorf("cams = %+v", b)
	}
	if h, _ := e.s.Setting(epgHoursKey); h != "24" {
		t.Errorf("guide hours = %q", h)
	}
	if !strings.Contains(e.do(http.MethodGet, "/sources?saved=1", "", nil).Body.String(), `class="saved"`) {
		t.Error("the page says it saved")
	}
}

func TestSaveAllRejectsAnInvalidSourceAndSavesNothing(t *testing.T) {
	e, iptv, cams := twoSources(t)
	rec := e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) {
		v.Set("src-"+itoa(iptv.ID)+"-name", "Renamed")
		v.Set("src-"+itoa(cams.ID)+"-url", "") // invalid
		v.Set("epg_url", "http://epg/two.xml")
	}))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "cams") {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if a, _ := e.s.GetSource(iptv.ID); a.Name != "iptv" {
		t.Error("nothing is saved when one source is invalid")
	}
	if u, _ := e.s.Setting("epg_url"); u != "http://epg/one.xml" {
		t.Error("the guide is not saved either")
	}
	if rec := e.form("/sources/save", url.Values{"id": {"999"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("a source that is gone = %d", rec.Code)
	}
	if rec := e.form("/sources/save", url.Values{"id": {"x"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad id = %d", rec.Code)
	}
}

func TestSaveAllReloadsTheGuideOnlyWhenItsAddressChanged(t *testing.T) {
	e, iptv, cams := twoSources(t)
	var fetched atomic.Int32
	guide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched.Add(1)
		w.Write([]byte(`<tv><channel id="g"><display-name>Globo</display-name></channel></tv>`))
	}))
	defer guide.Close()
	e.s.SetSetting("epg_url", guide.URL)
	e.srv.EPG = &epg.Service{HTTP: guide.Client(), URL: func() string { v, _ := e.s.Setting("epg_url"); return v }, Now: e.srv.now}
	e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) { v.Set("epg_url", guide.URL) }))
	if waitFor(func() bool { return fetched.Load() > 0 }) {
		t.Fatal("the same address: no reload")
	}
	e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) { v.Set("epg_url", guide.URL+"/new.xml") }))
	if !waitFor(func() bool { return fetched.Load() > 0 }) {
		t.Fatal("a new address reloads the guide")
	}
}

// fakeRefresher.Test answers with testEntries / testErr.
func TestSourceTestReportsWhatTheSourceHasWithoutSaving(t *testing.T) {
	e, iptv, _ := twoSources(t)
	e.ref.testEntries = []store.ChannelEntry{
		{Name: "Globo", Group: "Abertos"}, {Name: "SBT", Group: "Abertos"},
		{Name: "Globo News", Group: "Notícias"}, {Name: "Globo FHD", Group: "Abertos", Duplicate: true},
	}
	form := url.Values{"kind": {"m3u"}, "url": {"http://m/other.m3u"}, "include_groups": {"Abertos"}, "dedupe": {"1"}}
	rec := e.form("/sources/test", form)
	var got struct {
		OK                           bool
		Channels, Duplicates, Groups int
		Sample                       []string
		Error                        string
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || !got.OK || got.Channels != 3 || got.Duplicates != 1 || got.Groups != 2 ||
		strings.Join(got.Sample, ",") != "Globo,SBT,Globo News" {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	if s := e.ref.tested; s.URL != "http://m/other.m3u" || s.IncludeGroups != "Abertos" || !s.Dedupe || s.Kind != "m3u" {
		t.Errorf("tested with %+v", s)
	}
	if a, _ := e.s.GetSource(iptv.ID); a.URL != "http://m/list.m3u" {
		t.Error("a test saves nothing")
	}

	e.ref.testErr = errors.New(`Get "http://joe:s3cret@iptv.example/get.php?password=s3cret": EOF`)
	rec = e.form("/sources/test", form)
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got.OK || !strings.Contains(got.Error, "EOF") || strings.Contains(got.Error, "s3cret") {
		t.Errorf("failure = %s", rec.Body)
	}
	if rec := e.form("/sources/test", url.Values{"kind": {"ftp"}, "url": {"x"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad kind = %d", rec.Code)
	}
}

func TestGuideTestReportsEachAddress(t *testing.T) {
	e := newEnv(t)
	guide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down.xml" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`<tv><channel id="a"><display-name>A</display-name></channel><channel id="b"><display-name>B</display-name></channel>
<programme start="20261126100000 +0000" stop="20261126110000 +0000" channel="a"><title>x</title></programme></tv>`))
	}))
	defer guide.Close()
	e.srv.EPG = &epg.Service{HTTP: guide.Client(), URL: func() string { return "" }, Now: e.srv.now}
	rec := e.form("/epg/test", url.Values{"url": {guide.URL + "/ok.xml\n" + guide.URL + "/down.xml"}})
	var got struct {
		Results []struct {
			URL      string
			Channels int
			Error    string
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || len(got.Results) != 2 {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	if got.Results[0].Error != "" || got.Results[0].URL != guide.URL+"/ok.xml" {
		t.Errorf("ok = %+v", got.Results[0])
	}
	if got.Results[1].Error == "" {
		t.Errorf("down = %+v", got.Results[1])
	}
	json.Unmarshal(e.form("/epg/test", url.Values{"url": {"  "}}).Body.Bytes(), &got)
	if len(got.Results) != 0 {
		t.Errorf("no address = %+v", got.Results)
	}
}

func TestSourcesPageHasOneSaveAndATestPerSource(t *testing.T) {
	e, iptv, cams := twoSources(t)
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if strings.Count(page, `action="/sources/save"`) != 1 {
		t.Error("one form saves the page")
	}
	for _, s := range []store.Source{iptv, cams} {
		if !strings.Contains(page, `data-test="src-`+itoa(s.ID)+`-"`) {
			t.Errorf("no test button for %s", s.Name)
		}
		if strings.Contains(page, `action="/sources/`+itoa(s.ID)+`"`) {
			t.Errorf("%s still has its own save form", s.Name)
		}
		if !strings.Contains(page, `name="src-`+itoa(s.ID)+`-name" value="`+s.Name+`"`) {
			t.Errorf("%s's fields are in the page form", s.Name)
		}
	}
	if !strings.Contains(page, `data-test-guide`) || !strings.Contains(page, `name="epg_url"`) {
		t.Error("the guide has a test button and its fields in the form")
	}
	if strings.Count(page, `class="filled" type="submit"`) != 1 {
		t.Error("one save button")
	}
}

// waitFor polls cond for up to a second; false when it never holds.
func waitFor(cond func() bool) bool {
	for i := 0; i < 50; i++ {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

func TestSourcesSavesTrendingProvidersInPageOrder(t *testing.T) {
	e, iptv, cams := twoSources(t)
	rec := e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) {
		v.Set("trending_form", "1")
		v["trending_provider"] = []string{"119", "x", "8", "-3"}
	}))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if v, _ := e.s.Setting(trendingProvidersKey); v != "119,8" {
		t.Errorf("providers = %q", v)
	}
	// None checked: none kept.
	e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) { v.Set("trending_form", "1") }))
	if v, _ := e.s.Setting(trendingProvidersKey); v != "" {
		t.Errorf("providers = %q, want none", v)
	}
	// A form without the section (an older page) leaves them as they are.
	e.s.SetSetting(trendingProvidersKey, "8")
	e.form("/sources/save", saveAll(iptv, cams, nil))
	if v, _ := e.s.Setting(trendingProvidersKey); v != "8" {
		t.Errorf("providers = %q, want 8 kept", v)
	}
}

func TestSourcesPageListsTheServicesWithThePickedOnesChecked(t *testing.T) {
	e, _, _ := twoSources(t)
	f := newTrendingInfo()
	f.providers = []tmdb.Provider{{ID: 8, Name: "Netflix"}, {ID: 119, Name: "Amazon Prime Video"}}
	e.srv.VODInfo = f
	e.s.SetSetting(trendingProvidersKey, "119")
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if !strings.Contains(page, `name="trending_form"`) || !strings.Contains(page, `value="8"`) || !strings.Contains(page, ">Netflix<") {
		t.Fatalf("no services in the page")
	}
	if !strings.Contains(page, `name="trending_provider" value="119" checked`) || strings.Contains(page, `value="8" checked`) {
		t.Error("Prime Video checked, Netflix not")
	}
}

func TestSourcesPageKeepsThePickedServicesWhenTMDBFails(t *testing.T) {
	e, _, _ := twoSources(t)
	f := newTrendingInfo()
	f.fail = true
	e.srv.VODInfo = f
	e.s.SetSetting(trendingProvidersKey, "119")
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if !strings.Contains(page, `name="trending_provider" value="119" checked`) {
		t.Error("the picked service stays checked")
	}
	if !strings.Contains(page, "trending-unavailable") {
		t.Error("the page says the list could not be loaded")
	}
}

func TestSourcesPageWithoutTMDBHasNoServices(t *testing.T) {
	e, _, _ := twoSources(t)
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if strings.Contains(page, `name="trending_form"`) {
		t.Error("no services without TMDB")
	}
}

// "Agrupar canais por categoria" is saved per playlist, and the page shows it.
func TestSaveAllSavesSmartGroups(t *testing.T) {
	e, iptv, cams := twoSources(t)
	rec := e.form("/sources/save", saveAll(iptv, cams, func(v url.Values) {
		v.Set("src-"+itoa(iptv.ID)+"-smart_groups", "1")
	}))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save = %d", rec.Code)
	}
	if a, _ := e.s.GetSource(iptv.ID); !a.SmartGroups {
		t.Error("smart groups not saved")
	}
	page := e.do(http.MethodGet, "/sources", "", nil).Body.String()
	if !strings.Contains(page, `name="src-`+itoa(iptv.ID)+`-smart_groups" value="1" checked`) {
		t.Error("the page shows the box checked")
	}
	if !strings.Contains(page, "Agrupar canais por categoria") && !strings.Contains(page, "Group channels by category") {
		t.Error("the box is named")
	}
	e.form("/sources/save", saveAll(iptv, cams, nil))
	if a, _ := e.s.GetSource(iptv.ID); a.SmartGroups {
		t.Error("unchecked: off again")
	}
}
