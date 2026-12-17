package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/tmdb"

	"golang.org/x/crypto/bcrypt"
)

// lockedEnv: ana's TVs Sala (Duna's category "Filmes | Ação" and the series' "Series |
// Netflix" blocked) and Quarto (the same blocks), ana's PIN 4321; a clock the test moves.
type lockedEnv struct {
	*env
	sala, quarto string
	duna, dark   int64
	ep1, ep2     int64
	now          time.Time
}

func newLockedEnv(t *testing.T) *lockedEnv {
	e := newEnv(t)
	e.vodCatalog("http://files")
	l := &lockedEnv{env: e, now: time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)}
	e.srv.Now = func() time.Time { return l.now }
	l.sala = e.pairTVAs("ana@example.com", "Sala")
	l.quarto = e.pairTVAs("ana@example.com", "Quarto")
	movies, _, _ := e.s.VODCatalog("movie")
	l.duna = movies[1].ID
	series, _, _ := e.s.VODCatalog("series")
	l.dark = series[0].ID
	eps, err := e.s.VODEpisodes(l.dark)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range eps {
		if ep.Season == 1 && ep.Episode == 1 {
			l.ep1 = ep.ID
		}
		if ep.Season == 1 && ep.Episode == 2 {
			l.ep2 = ep.ID
		}
	}
	for _, name := range []string{"Sala", "Quarto"} {
		b, _ := e.s.TVBlocks(tvID(t, e, name))
		b.Movies["Filmes | Ação"] = true
		b.Series["Series | Netflix"] = true
		e.s.SetTVBlocks(tvID(t, e, name), b)
	}
	if err := e.srv.setPin("ana@example.com", "4321"); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lockedEnv) unlock(token, kind string, id int64, pin string) *httpResult {
	rec := l.tvPost(token, "/api/tv/unlock", `{"kind":"`+kind+`","id":`+itoa(id)+`,"pin":"`+pin+`"}`)
	return &httpResult{code: rec.Code, body: rec.Body.String()}
}

type httpResult struct {
	code int
	body string
}

// opens tells whether every route that plays a movie answers for this TV.
func (l *lockedEnv) movieOpens(t *testing.T, token string, id int64) map[string]int {
	t.Helper()
	got := map[string]int{
		"details": l.tvGet(token, "/api/tv/vod/details?kind=movie&id="+itoa(id), nil).Code,
		"play":    l.tvGet(token, "/api/tv/vod/play?kind=movie&id="+itoa(id), nil).Code,
		"copies":  l.tvGet(token, "/api/tv/vod/copies?id="+itoa(id), nil).Code,
		"start":   l.tvPost(token, "/api/tv/vod/start", `{"kind":"movie","id":`+itoa(id)+`,"position":0}`).Code,
		"stream":  l.do(http.MethodGet, "/api/tv/vod/stream/movie/"+itoa(id)+"?token="+token, "", nil).Code,
	}
	return got
}

func allAre(m map[string]int, code int) bool {
	for _, c := range m {
		if c != code {
			return false
		}
	}
	return true
}

func noneAre(m map[string]int, code int) bool {
	for _, c := range m {
		if c == code {
			return false
		}
	}
	return true
}

func TestUnlockOpensEveryRouteForThatTVOnly(t *testing.T) {
	l := newLockedEnv(t)
	if got := l.movieOpens(t, l.sala, l.duna); !allAre(got, http.StatusNotFound) {
		t.Fatalf("before the PIN = %v; all refused", got)
	}
	if r := l.unlock(l.sala, "movie", l.duna, "4321"); r.code != http.StatusOK {
		t.Fatalf("unlock = %d %s", r.code, r.body)
	}
	if got := l.movieOpens(t, l.sala, l.duna); !noneAre(got, http.StatusNotFound) {
		t.Errorf("after the PIN on Sala = %v", got)
	}
	if got := l.movieOpens(t, l.quarto, l.duna); !allAre(got, http.StatusNotFound) {
		t.Errorf("Quarto = %v; the unlock is Sala's", got)
	}
	var cat catalogJSON
	decodeJSON(t, l.tvGet(l.sala, "/api/tv/vod/catalog?kind=movie", nil), &cat)
	for _, ti := range cat.Titles {
		if ti.ID == l.duna {
			t.Error("Filmes still hides the unlocked title")
		}
	}
}

func TestUnlockedSeriesPlaysEpisodeAfterEpisode(t *testing.T) {
	l := newLockedEnv(t)
	if code := l.tvGet(l.sala, "/api/tv/vod/series/"+itoa(l.dark), nil).Code; code != http.StatusNotFound {
		t.Fatalf("series before = %d", code)
	}
	if r := l.unlock(l.sala, "series", l.dark, "4321"); r.code != http.StatusOK {
		t.Fatalf("unlock = %d %s", r.code, r.body)
	}
	if code := l.tvGet(l.sala, "/api/tv/vod/series/"+itoa(l.dark), nil).Code; code != http.StatusOK {
		t.Errorf("series after = %d", code)
	}
	for _, ep := range []int64{l.ep1, l.ep2} {
		if code := l.tvPost(l.sala, "/api/tv/tune", `{"vod":{"kind":"episode","id":`+itoa(ep)+`}}`).Code; code != http.StatusOK {
			t.Errorf("tune episode %d = %d", ep, code)
		}
		if code := l.tvPost(l.sala, "/api/tv/vod/start", `{"kind":"episode","id":`+itoa(ep)+`,"position":0}`).Code; code != http.StatusOK {
			t.Errorf("start episode %d = %d", ep, code)
		}
		l.now = l.now.Add(9 * time.Minute)
		if code := l.tvPost(l.sala, "/api/tv/vod/progress", `{"kind":"episode","id":`+itoa(ep)+`,"position":500,"duration":3000}`).Code; code != http.StatusNoContent {
			t.Errorf("progress episode %d = %d", ep, code)
		}
	}
}

func TestUnlockEndsOnAChannel(t *testing.T) {
	l := newLockedEnv(t)
	l.unlock(l.sala, "movie", l.duna, "4321")
	l.tvPost(l.sala, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(l.duna)+`}}`)
	l.tvPost(l.sala, "/api/tv/tune", `{"channelId":0}`)
	if got := l.movieOpens(t, l.sala, l.duna); !allAre(got, http.StatusNotFound) {
		t.Errorf("after tuning away = %v", got)
	}
}

func TestUnlockEndsOnAnotherTitle(t *testing.T) {
	l := newLockedEnv(t)
	movies, _, _ := l.s.VODCatalog("movie")
	other := movies[0].ID // Terra Revolta: not blocked
	l.unlock(l.sala, "movie", l.duna, "4321")
	if code := l.tvPost(l.sala, "/api/tv/vod/start", `{"kind":"movie","id":`+itoa(other)+`,"position":0}`).Code; code != http.StatusOK {
		t.Fatalf("start other = %d", code)
	}
	if got := l.movieOpens(t, l.sala, l.duna); !allAre(got, http.StatusNotFound) {
		t.Errorf("after another title = %v", got)
	}
}

func TestUnlockEndsAfterTenMinutesWithoutProgress(t *testing.T) {
	l := newLockedEnv(t)
	l.unlock(l.sala, "movie", l.duna, "4321")
	l.now = l.now.Add(9 * time.Minute)
	if code := l.tvPost(l.sala, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(l.duna)+`,"position":60,"duration":9000}`).Code; code != http.StatusNoContent {
		t.Fatalf("progress at 9 min = %d", code)
	}
	l.now = l.now.Add(9 * time.Minute)
	if code := l.tvGet(l.sala, "/api/tv/vod/play?kind=movie&id="+itoa(l.duna), nil).Code; code != http.StatusOK {
		t.Errorf("9 min after the last progress = %d", code)
	}
	l.now = l.now.Add(10*time.Minute + time.Second)
	if code := l.tvGet(l.sala, "/api/tv/vod/play?kind=movie&id="+itoa(l.duna), nil).Code; code != http.StatusNotFound {
		t.Errorf("10 min without progress = %d", code)
	}
}

func TestWrongPinFiveTimesWaitsFifteenMinutes(t *testing.T) {
	l := newLockedEnv(t)
	for i := 4; i >= 0; i-- {
		r := l.unlock(l.sala, "movie", l.duna, "1111")
		if r.code != http.StatusForbidden || !strings.Contains(r.body, `"left":`+itoa(int64(i))) {
			t.Fatalf("wrong try = %d %s; want 403 with %d left", r.code, r.body, i)
		}
	}
	if r := l.unlock(l.sala, "movie", l.duna, "4321"); r.code != http.StatusTooManyRequests || !strings.Contains(r.body, `"wait":900`) {
		t.Fatalf("sixth = %d %s; want 429 wait 900", r.code, r.body)
	}
	if r := l.unlock(l.quarto, "movie", l.duna, "4321"); r.code != http.StatusOK {
		t.Errorf("Quarto = %d; the wait is Sala's", r.code)
	}
	l.now = l.now.Add(15 * time.Minute)
	if r := l.unlock(l.sala, "movie", l.duna, "4321"); r.code != http.StatusOK {
		t.Errorf("after 15 min = %d %s", r.code, r.body)
	}
	if r := l.unlock(l.sala, "movie", l.duna, "1111"); !strings.Contains(r.body, `"left":4`) {
		t.Errorf("a right PIN resets the tries: %s", r.body)
	}
}

func TestUnlockWithoutPinOrTitleIs404(t *testing.T) {
	l := newLockedEnv(t)
	if r := l.unlock(l.sala, "movie", 999999, "4321"); r.code != http.StatusNotFound {
		t.Errorf("no such title = %d", r.code)
	}
	if err := l.srv.setPin("ana@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if r := l.unlock(l.sala, "movie", l.duna, "4321"); r.code != http.StatusNotFound {
		t.Errorf("no PIN = %d", r.code)
	}
	if r := l.unlock(l.sala, "episode", l.ep1, "4321"); r.code != http.StatusBadRequest {
		t.Errorf("an episode = %d; a series is unlocked whole", r.code)
	}
	if rec := l.do(http.MethodPost, "/api/tv/unlock", `{"kind":"movie","id":1,"pin":"4321"}`, map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

func TestPinNeverLogged(t *testing.T) {
	l := newLockedEnv(t)
	l.unlock(l.sala, "movie", l.duna, "1111")
	l.unlock(l.sala, "movie", l.duna, "4321")
	hash, _ := l.s.Setting("tv_pin:ana@example.com")
	var text []string
	for _, line := range l.srv.Logs.List(logs.Filter{}) {
		text = append(text, line.Message)
	}
	all := strings.Join(text, "\n")
	if strings.Contains(all, "4321") || strings.Contains(all, "1111") || strings.Contains(all, hash) {
		t.Errorf("logs carry the PIN: %s", all)
	}
	if !strings.Contains(all, "Sala") || !strings.Contains(all, "Duna") {
		t.Errorf("logs say which TV unlocked what: %s", all)
	}
}

func TestMatcherMarksBlockedTitlesLockedOnlyWithAPin(t *testing.T) {
	l := newLockedEnv(t)
	l.srv.VODInfo = &fakeInfo{tmdbOn: true, actor: tmdb.Actor{ID: 7, Name: "A", Credits: []tmdb.Credit{
		{Kind: "movie", TMDBID: 438631, Title: "Duna", Year: 2021}}}}
	var got personJSON
	decodeJSON(t, l.tvGet(l.sala, "/api/tv/person?id=7", nil), &got)
	if p := got.Credits[0].Play; p == nil || p.ID != l.duna || !strings.Contains(l.tvGet(l.sala, "/api/tv/person?id=7", nil).Body.String(), `"locked":true`) {
		t.Errorf("with a PIN: play = %+v; locked", p)
	}
	l.srv.setPin("ana@example.com", "")
	got = personJSON{}
	decodeJSON(t, l.tvGet(l.sala, "/api/tv/person?id=7", nil), &got)
	if got.Credits[0].Play != nil {
		t.Errorf("without a PIN: play = %+v; info only", got.Credits[0].Play)
	}
}

func TestAdminSetsAndRemovesThePin(t *testing.T) {
	e := newEnv(t)
	as := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "X-Forwarded-User": "ana@example.com"}
	if rec := e.do(http.MethodPost, "/tvs/pin", url.Values{"pin": {"3a12"}}.Encode(), as); rec.Code != http.StatusBadRequest {
		t.Errorf("3a12 = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/tvs/pin", url.Values{"pin": {"12345"}}.Encode(), as); rec.Code != http.StatusBadRequest {
		t.Errorf("12345 = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/tvs/pin", url.Values{"pin": {"0420"}}.Encode(), as); rec.Code != http.StatusSeeOther {
		t.Fatalf("0420 = %d %s", rec.Code, rec.Body)
	}
	hash, _ := e.s.Setting("tv_pin:ana@example.com")
	if hash == "" || hash == "0420" || bcrypt.CompareHashAndPassword([]byte(hash), []byte("0420")) != nil {
		t.Fatalf("stored %q; want a bcrypt hash of 0420", hash)
	}
	if !strings.Contains(e.do(http.MethodGet, "/tvs", "", map[string]string{"X-Forwarded-User": "ana@example.com"}).Body.String(), `action="/tvs/pin"`) {
		t.Error("the TVs page has the PIN form")
	}
	if rec := e.do(http.MethodPost, "/tvs/pin", url.Values{"remove": {"1"}}.Encode(), as); rec.Code != http.StatusSeeOther {
		t.Fatalf("remove = %d", rec.Code)
	}
	if hash, _ := e.s.Setting("tv_pin:ana@example.com"); hash != "" {
		t.Errorf("after remove: %q", hash)
	}
}

var _ = store.ErrNotFound

// 2026-12-13 review: the file playing behind the menu posts its progress (every 30 s, and
// once more when the new title starts): that must not end the new title's unlock.
func TestProgressOfAnotherFileKeepsTheUnlock(t *testing.T) {
	l := newLockedEnv(t)
	movies, _, _ := l.s.VODCatalog("movie")
	other := movies[0].ID // Terra Revolta: playing before
	l.unlock(l.sala, "movie", l.duna, "4321")
	l.tvPost(l.sala, "/api/tv/tune", `{"vod":{"kind":"movie","id":`+itoa(l.duna)+`}}`)
	l.tvPost(l.sala, "/api/tv/vod/start", `{"kind":"movie","id":`+itoa(l.duna)+`,"position":0}`)
	if code := l.tvPost(l.sala, "/api/tv/vod/progress", `{"kind":"movie","id":`+itoa(other)+`,"position":900,"duration":6000}`).Code; code != http.StatusNoContent {
		t.Fatalf("progress of the other = %d", code)
	}
	if got := l.movieOpens(t, l.sala, l.duna); !noneAre(got, http.StatusNotFound) {
		t.Errorf("after the other file's progress = %v; still unlocked", got)
	}
}

// 2026-12-13 review: wrong PINs sent at once must not slip past the 5-try limit.
func TestPinTriesAtOnceStillCountFive(t *testing.T) {
	l := newLockedEnv(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wrong := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pin := fmt.Sprintf("%04d", 5000+i)
			if r := l.unlock(l.sala, "movie", l.duna, pin); r.code == http.StatusForbidden {
				mu.Lock()
				wrong++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 10; i++ {
		if r := l.unlock(l.sala, "movie", l.duna, fmt.Sprintf("%04d", 6000+i)); r.code == http.StatusForbidden {
			wrong++
		}
	}
	if wrong > pinTries {
		t.Errorf("%d wrong PINs checked; at most %d before the wait", wrong, pinTries)
	}
}
