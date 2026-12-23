package web

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/vodinfo"
)

// --- Camera frames: a still of the camera's stream (go2rtc's frame.jpeg) for its card ---

func frameEnv(t *testing.T) (*env, int64, *int32, string) {
	e := newEnv(t)
	var asked int32
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/frame.jpeg" || r.URL.Query().Get("src") != "Mosaico" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		atomic.AddInt32(&asked, 1)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("JPEGDATA"))
	}))
	t.Cleanup(g.Close)
	e.srv.Cfg.Go2rtcURL = g.URL
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "Mosaico", Name: "Mosaico", Kind: "camera", StreamRef: "Mosaico"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
	return e, chs[0].ID, &asked, e.pairTV()
}

func TestCameraFrameIsAStillOfItsStreamKeptHalfAMinute(t *testing.T) {
	e, id, asked, token := frameEnv(t)
	now := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	path := "/api/tv/frame/" + itoa(id) + ".jpg?token=" + token
	for i := 0; i < 2; i++ {
		rec := e.do(http.MethodGet, path, "", nil)
		if rec.Code != http.StatusOK || rec.Body.String() != "JPEGDATA" || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("frame = %d %q %s", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
		}
	}
	if *asked != 1 {
		t.Errorf("go2rtc asked %d times within 30 s", *asked)
	}
	now = now.Add(31 * time.Second)
	e.do(http.MethodGet, path, "", nil)
	if !eventually(func() bool { return atomic.LoadInt32(asked) == 2 }) {
		t.Errorf("asked %d times; again after 30 s (in the background)", atomic.LoadInt32(asked))
	}
}

// eventually: cond becomes true within a second (work done in the background).
func eventually(cond func() bool) bool {
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

// 2026-12-23: Mosaico's card showed a radio's logo for as long as go2rtc took to answer (a
// black start asked again: ~10 s). A kept frame answers at once, even an old one, and a
// fresh one is asked behind it.
func TestCameraFrameOldIsAnsweredAtOnceAndRefreshedBehind(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	var asked int32
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&asked, 1)
		if n == 2 {
			<-release // go2rtc slow to give the second frame
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("FRAME" + itoa(int64(n))))
	}))
	t.Cleanup(g.Close)
	t.Cleanup(func() { close(release) })
	e.srv.Cfg.Go2rtcURL = g.URL
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "mosaic", Name: "Mosaico", Kind: "camera", StreamRef: "mosaic"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
	token := e.pairTV()
	now := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	path := "/api/tv/frame/" + itoa(chs[0].ID) + ".jpg?token=" + token
	if rec := e.do(http.MethodGet, path, "", nil); rec.Body.String() != "FRAME1" {
		t.Fatalf("first = %q", rec.Body)
	}
	now = now.Add(time.Minute)
	done := make(chan string, 1)
	go func() { done <- e.do(http.MethodGet, path, "", nil).Body.String() }()
	select {
	case got := <-done:
		if got != "FRAME1" {
			t.Fatalf("old frame = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("waited for go2rtc: the kept frame must answer at once")
	}
	release <- struct{}{}
	if !eventually(func() bool { return e.do(http.MethodGet, path, "", nil).Body.String() == "FRAME2" }) {
		t.Error("the fresh frame never replaced the old one")
	}
}

// Frames are kept on disk (beside TMDB's pictures): after a restart, with go2rtc down, a
// camera's card still has its last frame.
func TestCameraFrameIsStoredAndOutlivesARestart(t *testing.T) {
	e, id, _, token := frameEnv(t)
	e.srv.Cfg.ImageDir = t.TempDir()
	path := "/api/tv/frame/" + itoa(id) + ".jpg?token=" + token
	if rec := e.do(http.MethodGet, path, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("first = %d", rec.Code)
	}
	if !eventually(func() bool {
		b, err := os.ReadFile(filepath.Join(e.srv.Cfg.ImageDir, "frames", itoa(id)+".jpg"))
		return err == nil && string(b) == "JPEGDATA"
	}) {
		t.Fatal("the frame was not stored")
	}
	e.srv.frames = frameCache{}                // a restart: nothing in memory
	e.srv.Cfg.Go2rtcURL = "http://127.0.0.1:1" // and go2rtc down
	rec := e.do(http.MethodGet, path, "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "JPEGDATA" {
		t.Errorf("after a restart = %d %q", rec.Code, rec.Body)
	}
}

func TestCameraFrameOnlyForCamerasThisTVMaySee(t *testing.T) {
	e, id, _, token := frameEnv(t)
	if rec := e.do(http.MethodGet, "/api/tv/frame/"+itoa(id)+".jpg", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/tv/frame/999999.jpg?token="+token, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no such camera = %d", rec.Code)
	}
	b, _ := e.s.TVBlocks(tvID(t, e, "Office"))
	b.Channels[id] = true
	e.s.SetTVBlocks(tvID(t, e, "Office"), b)
	if rec := e.do(http.MethodGet, "/api/tv/frame/"+itoa(id)+".jpg?token="+token, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("blocked camera = %d", rec.Code)
	}
}

// --- Pictures for the home's cards: TMDB's poster and backdrop of playlist titles ---

func TestVODArtGivesEachTitlesPicturesLookingUpAFewAtATime(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "s", Source: "tmdb-pt-BR", TMDBID: 1,
		Image: "https://image.tmdb.org/t/p/w500/p.jpg", Backdrop: "https://image.tmdb.org/t/p/w1280/b.jpg",
		People: []vodinfo.Person{}, Trailers: []string{}, Years: "2021"}}
	e.srv.VODInfo = info
	token := e.pairTV()
	movies, _, _ := e.s.VODCatalog("movie")
	ids := itoa(movies[0].ID) + "," + itoa(movies[1].ID)
	var got map[string]struct{ Poster, Card, Screen string }
	decodeJSON(t, e.tvGet(token, "/api/tv/vod/art?kind=movie&ids="+ids, nil), &got)
	a := got[itoa(movies[0].ID)]
	if a.Poster != "https://image.tmdb.org/t/p/w185/p.jpg" || a.Card != "https://image.tmdb.org/t/p/w300/b.jpg" ||
		a.Screen != "https://image.tmdb.org/t/p/w1280/b.jpg" {
		t.Errorf("art = %+v (sizes the image proxy serves)", a)
	}
	if len(info.calls) != 2 {
		t.Fatalf("looked up %d titles", len(info.calls))
	}
	decodeJSON(t, e.tvGet(token, "/api/tv/vod/art?kind=movie&ids="+ids, nil), &got)
	if len(info.calls) != 2 {
		t.Errorf("looked up again: %d; kept details answer", len(info.calls))
	}
}

func TestVODArtCapsTheLookupsOfOneRequest(t *testing.T) {
	e := newEnv(t)
	src, _ := e.s.CreateSource(store.Source{Kind: "m3u", Name: "iptv", URL: "http://x"})
	var entries []store.VODEntry
	for i := 0; i < 12; i++ {
		entries = append(entries, store.VODEntry{Kind: "movie", Key: itoa(int64(i)), Name: "F" + itoa(int64(i)), Group: "G", URL: "http://f/" + itoa(int64(i))})
	}
	e.s.UpsertVOD(src.ID, entries)
	info := &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Synopsis: "s", Source: "tmdb-pt-BR", Image: "https://image.tmdb.org/t/p/w500/p.jpg"}}
	e.srv.VODInfo = info
	token := e.pairTV()
	movies, _, _ := e.s.VODCatalog("movie")
	var ids []string
	for _, m := range movies {
		ids = append(ids, itoa(m.ID))
	}
	var got map[string]struct{ Poster string }
	decodeJSON(t, e.tvGet(token, "/api/tv/vod/art?kind=movie&ids="+strings.Join(ids, ","), nil), &got)
	if len(info.calls) != artLookups || len(got) != artLookups {
		t.Errorf("looked up %d, answered %d; at most %d per request (the rest next time)", len(info.calls), len(got), artLookups)
	}
}

func TestVODArtLeavesOutBlockedTitlesAndNeedsTheToken(t *testing.T) {
	e := newEnv(t)
	e.vodCatalog("http://files")
	e.srv.VODInfo = &fakeInfo{tmdbOn: true, found: true, details: vodinfo.Details{Image: "https://image.tmdb.org/t/p/w500/p.jpg", Source: "tmdb-pt-BR"}}
	token := e.pairTV()
	movies, _, _ := e.s.VODCatalog("movie")
	b, _ := e.s.TVBlocks(tvID(t, e, "Office"))
	b.Movies["Filmes | Ação"] = true
	e.s.SetTVBlocks(tvID(t, e, "Office"), b)
	var got map[string]struct{ Poster string }
	decodeJSON(t, e.tvGet(token, "/api/tv/vod/art?kind=movie&ids="+itoa(movies[1].ID), nil), &got)
	if len(got) != 0 {
		t.Errorf("a blocked title: %v", got)
	}
	if rec := e.do(http.MethodGet, "/api/tv/vod/art?kind=movie&ids=1", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

// jpegOf is a 64×36 JPEG of one grey level (0: black).
func jpegOf(t *testing.T, level uint8) []byte {
	img := image.NewGray(image.Rect(0, 0, 64, 36))
	for i := range img.Pix {
		img.Pix[i] = level
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// 2026-12-14: Mosaico's card was black: go2rtc starts the stream for the frame, and its
// cameras come a few seconds later. A black frame is asked again.
func TestCameraFrameWaitsForTheCamerasPastABlackStart(t *testing.T) {
	e := newEnv(t)
	var asked int32
	black, picture := jpegOf(t, 0), jpegOf(t, 120)
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/stream.mp4" { // the stream kept open while dark
			<-r.Context().Done()
			return
		}
		n := atomic.AddInt32(&asked, 1)
		w.Header().Set("Content-Type", "image/jpeg")
		if n <= 2 {
			w.Write(black)
			return
		}
		w.Write(picture)
	}))
	t.Cleanup(g.Close)
	old := frameRetryWait
	frameRetryWait = time.Millisecond
	t.Cleanup(func() { frameRetryWait = old })
	e.srv.Cfg.Go2rtcURL = g.URL
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "mosaic", Name: "Mosaico", Kind: "camera", StreamRef: "mosaic"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
	token := e.pairTV()
	rec := e.do(http.MethodGet, "/api/tv/frame/"+itoa(chs[0].ID)+".jpg?token="+token, "", nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), picture) || asked != 3 {
		t.Errorf("frame = %d, %d bytes, asked %d; want the picture after two black ones", rec.Code, rec.Body.Len(), asked)
	}
}

func TestCameraFrameDarkForGoodIsStillShown(t *testing.T) {
	if !isDark(jpegOf(t, 0)) || isDark(jpegOf(t, 120)) || isDark([]byte("not a jpeg")) {
		t.Error("isDark: black yes, grey no, unreadable no")
	}
}

// 2026-12-23: Mosaico's card stayed black: go2rtc starts the composed stream for each frame
// and lets it stop, so every retry got its black start again. A dark start keeps the stream
// open while the frame is asked again.
func TestCameraFrameKeepsAStreamOpenPastItsDarkStart(t *testing.T) {
	e := newEnv(t)
	black, picture := jpegOf(t, 0), jpegOf(t, 120)
	var watching int32
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/stream.mp4": // a viewer keeps the stream running
			atomic.AddInt32(&watching, 1)
			defer atomic.AddInt32(&watching, -1)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/api/frame.jpeg":
			w.Header().Set("Content-Type", "image/jpeg")
			if atomic.LoadInt32(&watching) > 0 {
				w.Write(picture)
				return
			}
			w.Write(black) // started for this frame alone: always its black start
		}
	}))
	t.Cleanup(g.Close)
	old := frameRetryWait
	frameRetryWait = 20 * time.Millisecond
	t.Cleanup(func() { frameRetryWait = old })
	e.srv.Cfg.Go2rtcURL = g.URL
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "mosaic", Name: "Mosaico", Kind: "camera", StreamRef: "mosaic"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
	rec := e.do(http.MethodGet, "/api/tv/frame/"+itoa(chs[0].ID)+".jpg?token="+e.pairTV(), "", nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), picture) {
		t.Fatalf("frame = %d, %d bytes: want the picture past the dark start", rec.Code, rec.Body.Len())
	}
	if !eventually(func() bool { return atomic.LoadInt32(&watching) == 0 }) {
		t.Error("the stream was left open")
	}
}

// A dark frame (a camera at night, a stream still starting) never replaces a picture kept.
func TestCameraFrameDarkDoesNotReplaceAPicture(t *testing.T) {
	e := newEnv(t)
	black, picture := jpegOf(t, 0), jpegOf(t, 120)
	var asked int32
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/stream.mp4" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		if atomic.AddInt32(&asked, 1) == 1 {
			w.Write(picture)
			return
		}
		w.Write(black)
	}))
	t.Cleanup(g.Close)
	old := frameRetryWait
	frameRetryWait = time.Millisecond
	t.Cleanup(func() { frameRetryWait = old })
	e.srv.Cfg.Go2rtcURL = g.URL
	src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
	e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "c", Name: "Jardim", Kind: "camera", StreamRef: "c"}})
	chs := mustList(t, e.s)
	e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
	now := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	e.srv.Now = func() time.Time { return now }
	path := "/api/tv/frame/" + itoa(chs[0].ID) + ".jpg?token=" + e.pairTV()
	e.do(http.MethodGet, path, "", nil)
	now = now.Add(time.Minute)
	e.do(http.MethodGet, path, "", nil) // old: refreshed behind, and the refresh is dark
	if !eventually(func() bool { return atomic.LoadInt32(&asked) >= 6 }) {
		t.Fatal("the refresh did not run")
	}
	time.Sleep(50 * time.Millisecond)
	if rec := e.do(http.MethodGet, path, "", nil); !bytes.Equal(rec.Body.Bytes(), picture) {
		t.Error("a dark refresh replaced the picture")
	}
}

// 2026-12-23: opened at noon, the cards showed the night's frames until their next redraw.
// A frame kept longer than frameOld waits a little for a fresh one; go2rtc slow, the kept
// one still answers.
func TestCameraFrameLongKeptWaitsBrieflyForAFreshOne(t *testing.T) {
	for _, slow := range []bool{false, true} {
		e := newEnv(t)
		release := make(chan struct{})
		var asked int32
		g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := atomic.AddInt32(&asked, 1)
			if n == 2 && slow {
				<-release
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("FRAME" + itoa(int64(n))))
		}))
		oldWait := frameFreshWait
		frameFreshWait = 200 * time.Millisecond
		e.srv.Cfg.Go2rtcURL = g.URL
		src, _ := e.s.CreateSource(store.Source{Kind: "go2rtc", Name: "cams", URL: g.URL})
		e.s.UpsertChannels(src.ID, []store.ChannelEntry{{Key: "c", Name: "Jardim", Kind: "camera", StreamRef: "c"}})
		chs := mustList(t, e.s)
		e.s.SetChannelsHidden([]int64{chs[0].ID}, false)
		now := time.Date(2026, 12, 23, 4, 50, 0, 0, time.UTC)
		e.srv.Now = func() time.Time { return now }
		path := "/api/tv/frame/" + itoa(chs[0].ID) + ".jpg?token=" + e.pairTV()
		e.do(http.MethodGet, path, "", nil)
		now = now.Add(7 * time.Hour)
		started := time.Now()
		got := e.do(http.MethodGet, path, "", nil).Body.String()
		took := time.Since(started)
		want := "FRAME2"
		if slow {
			want = "FRAME1"
		}
		if got != want || took > time.Second {
			t.Errorf("slow=%v: %q after %v, want %q at once or within the wait", slow, got, took, want)
		}
		close(release)
		g.Close()
		frameFreshWait = oldWait
	}
}
