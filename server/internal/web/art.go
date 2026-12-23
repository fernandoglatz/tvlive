package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// --- Pictures for the home's cards ---

// artLookups: titles without kept details looked up per request (TMDB, the guide); the rest
// come on the next request (the TV asks again for the cards still without a picture).
const artLookups = 4

// artMax: titles one request may ask about.
const artMax = 30

type artJSON struct {
	Poster string `json:"poster,omitempty"` // w185
	Card   string `json:"card,omitempty"`   // the backdrop, w300
	Screen string `json:"screen,omitempty"` // the backdrop, w1280
}

// tmdbSize turns a TMDB picture's address into another size ("" stays "").
func tmdbSize(u, size string) string {
	i := strings.Index(u, "/t/p/w")
	if i < 0 {
		return u
	}
	j := strings.Index(u[i+5:], "/")
	if j < 0 {
		return u
	}
	return u[:i+5] + size + u[i+5+j:]
}

// tvVODArt is the pictures of playlist titles (?kind=movie|series&ids=1,2,…): each one's
// poster and backdrop from its details (TMDB's), {"<id>": {poster, card, screen}}; titles
// whose details were never asked are looked up, artLookups at a time; blocked titles and
// titles without pictures are left out.
func (s *Server) tvVODArt(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	kind, ok := vodKind(c)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want ?kind=movie|series&ids=1,2"})
		return
	}
	out := map[string]artJSON{}
	lookups := 0
	for i, raw := range strings.Split(c.Query("ids"), ",") {
		if i >= artMax {
			break
		}
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		t, err := s.Store.VODTitle(id)
		if err != nil || t.Kind != kind || s.titleBlocked(tv, kind, id) {
			continue
		}
		_, _, kept, err := s.Store.VODDetails(id)
		if err != nil {
			continue
		}
		lookup := !kept && lookups < artLookups
		if lookup {
			lookups++
		}
		if !kept && !lookup {
			continue // next time
		}
		data, err := s.titleDetails(c.Request.Context(), kind, t, lookup)
		if err != nil || data == "" {
			continue
		}
		var d struct {
			Image, Backdrop string
		}
		_ = json.Unmarshal([]byte(data), &d)
		a := artJSON{Poster: tmdbSize(d.Image, "w185"), Card: tmdbSize(d.Backdrop, "w300"), Screen: d.Backdrop}
		if a.Poster != "" || a.Card != "" {
			out[itoa(id)] = a
		}
	}
	c.JSON(http.StatusOK, out)
}

// --- Camera frames: a still of a camera's stream for its card ---

const frameKeep = 30 * time.Second

// frameOld: a frame kept longer than this (the night's, seen at noon) waits up to
// frameFreshWait for a fresh one before it answers (2026-12-23).
const frameOld = 10 * time.Minute

var frameFreshWait = 3 * time.Second

type frameCache struct {
	mu   sync.Mutex
	m    map[int64]frameEntry
	busy map[int64]chan struct{} // a fresh frame being asked for (in the background): closed when done
}

type frameEntry struct {
	at   time.Time
	data []byte
}

// tvFrame is a camera's frame (/api/tv/frame/<id>.jpg?token=): go2rtc's still of its
// stream; only cameras this TV may see. Frames are kept in memory and on disk (ImageDir/
// frames): a kept one answers at once, even when older than frameKeep, and a fresh one is
// asked for behind it (2026-12-23: a card waiting ~10 s for go2rtc showed the picture of
// whatever card was drawn there before). Only a camera never seen waits for go2rtc.
func (s *Server) tvFrame(c *gin.Context) {
	tv, ok := s.tvFromRequestOrQuery(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	id, err := strconv.ParseInt(strings.TrimSuffix(c.Param("file"), ".jpg"), 10, 64)
	if err != nil || s.Cfg.Go2rtcURL == "" {
		c.Status(http.StatusNotFound)
		return
	}
	chs, err := s.Store.ListChannels(true)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	ref := ""
	for _, ch := range chs {
		if ch.ID == id && ch.Kind == "camera" && !ch.Hidden && !s.channelBlockedFor(tv, ch) {
			ref = ch.StreamRef
		}
	}
	if ref == "" {
		c.Status(http.StatusNotFound)
		return
	}
	kept, has := s.keptFrame(id)
	if !has {
		data, err := s.cameraFrame(c.Request.Context(), ref)
		if err != nil {
			c.Status(http.StatusBadGateway)
			return
		}
		kept = s.storeFrame(id, data)
	} else if age := s.now().Sub(kept.at); age >= frameKeep {
		done := s.refreshFrame(id, ref)
		if age >= frameOld {
			select {
			case <-done:
				if fresh, ok := s.keptFrame(id); ok {
					kept = fresh
				}
			case <-time.After(frameFreshWait):
			case <-c.Request.Context().Done():
			}
		}
	}
	c.Header("Cache-Control", "max-age=30")
	c.Data(http.StatusOK, "image/jpeg", kept.data)
}

// frameDir: where frames are kept on disk ("" : memory only).
func (s *Server) frameDir() string {
	if s.Cfg.ImageDir == "" {
		return ""
	}
	return filepath.Join(s.Cfg.ImageDir, "frames")
}

// keptFrame is a camera's last frame: in memory, else on disk (as old as its file).
func (s *Server) keptFrame(id int64) (frameEntry, bool) {
	fc := &s.frames
	fc.mu.Lock()
	e, ok := fc.m[id]
	fc.mu.Unlock()
	if ok {
		return e, true
	}
	dir := s.frameDir()
	if dir == "" {
		return frameEntry{}, false
	}
	path := filepath.Join(dir, strconv.FormatInt(id, 10)+".jpg")
	info, err := os.Stat(path)
	if err != nil {
		return frameEntry{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return frameEntry{}, false
	}
	e = frameEntry{at: info.ModTime(), data: data}
	fc.mu.Lock()
	if fc.m == nil {
		fc.m = map[int64]frameEntry{}
	}
	fc.m[id] = e
	fc.mu.Unlock()
	return e, true
}

// storeFrame keeps a fresh frame in memory and on disk (best effort: a failed write leaves
// the memory's).
func (s *Server) storeFrame(id int64, data []byte) frameEntry {
	e := frameEntry{at: s.now(), data: data}
	fc := &s.frames
	fc.mu.Lock()
	if fc.m == nil {
		fc.m = map[int64]frameEntry{}
	}
	fc.m[id] = e
	fc.mu.Unlock()
	if dir := s.frameDir(); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			path := filepath.Join(dir, strconv.FormatInt(id, 10)+".jpg")
			// A temporary file of its own: two first asks for a camera may store at once.
			if f, err := os.CreateTemp(dir, "frame-*.tmp"); err == nil {
				_, werr := f.Write(data)
				cerr := f.Close()
				if werr == nil && cerr == nil {
					_ = os.Chmod(f.Name(), 0o644)
					_ = os.Rename(f.Name(), path)
				} else {
					_ = os.Remove(f.Name())
				}
			}
		}
	}
	return e
}

// refreshFrame asks go2rtc for a camera's fresh frame in the background, once at a time;
// the channel closes when it is done (kept, or not).
func (s *Server) refreshFrame(id int64, ref string) <-chan struct{} {
	fc := &s.frames
	fc.mu.Lock()
	if done, ok := fc.busy[id]; ok {
		fc.mu.Unlock()
		return done
	}
	if fc.busy == nil {
		fc.busy = map[int64]chan struct{}{}
	}
	done := make(chan struct{})
	fc.busy[id] = done
	fc.mu.Unlock()
	go func() {
		defer func() {
			fc.mu.Lock()
			delete(fc.busy, id)
			fc.mu.Unlock()
			close(done)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		data, err := s.cameraFrame(ctx, ref)
		if err != nil {
			return
		}
		if old, ok := s.keptFrame(id); ok && isDark(data) && !isDark(old.data) {
			// Dark now (night, a stream still starting): the picture kept stays, asked
			// again in frameKeep.
			fc.mu.Lock()
			fc.m[id] = frameEntry{at: s.now(), data: old.data}
			fc.mu.Unlock()
			return
		}
		s.storeFrame(id, data)
	}()
	return done
}

// frameRetries / frameRetryWait: a black frame is asked again, this many times, this far
// apart (2026-12-14: go2rtc starts the stream for the frame, and Mosaico's cameras come a few
// seconds after its first, black, frames). A camera dark for good is shown after them.
var (
	frameRetries   = 4
	frameRetryWait = 2 * time.Second
)

// cameraFrame is a still of the stream, past a black start. While it is dark the stream
// is kept open (a viewer reading and dropping it): go2rtc starts a stream for each frame
// and stops it after, so every retry of a slow starter (Mosaico, nine cameras composed)
// got its black start again (2026-12-23).
func (s *Server) cameraFrame(ctx context.Context, ref string) ([]byte, error) {
	data, err := s.go2rtcFrame(ctx, ref)
	if err == nil && isDark(data) {
		warm, stop := context.WithCancel(ctx)
		defer stop()
		go s.keepStreamOpen(warm, ref)
	}
	for i := 0; err == nil && i < frameRetries && isDark(data); i++ {
		select {
		case <-ctx.Done():
			return data, nil
		case <-time.After(frameRetryWait):
		}
		next, nerr := s.go2rtcFrame(ctx, ref)
		if nerr != nil {
			break
		}
		data = next
	}
	return data, err
}

// isDark tells a (nearly) black JPEG: its average brightness, over a sample of its pixels,
// under 12 of 255. Unreadable data is not dark (it is shown as it is).
func isDark(data []byte) bool {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := img.Bounds()
	var sum, n uint64
	stepX := b.Dx()/40 + 1
	stepY := b.Dy()/24 + 1
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			sum += uint64((299*r + 587*g + 114*bl) / 1000 >> 8)
			n++
		}
	}
	return n > 0 && sum/n < 12
}

// keepStreamOpen watches a stream (go2rtc's MP4 of it, read and dropped) until ctx ends.
func (s *Server) keepStreamOpen(ctx context.Context, ref string) {
	u := strings.TrimRight(s.Cfg.Go2rtcURL, "/") + "/api/stream.mp4?" + url.Values{"src": {ref}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return
	}
	if s.Cfg.Go2rtcUser != "" {
		req.SetBasicAuth(s.Cfg.Go2rtcUser, s.Cfg.Go2rtcPass)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
}

// go2rtcFrame asks go2rtc for a still of a stream.
func (s *Server) go2rtcFrame(ctx context.Context, ref string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := strings.TrimRight(s.Cfg.Go2rtcURL, "/") + "/api/frame.jpeg?" + url.Values{"src": {ref}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if s.Cfg.Go2rtcUser != "" {
		req.SetBasicAuth(s.Cfg.Go2rtcUser, s.Cfg.Go2rtcPass)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &frameError{resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

type frameError struct{ status int }

func (e *frameError) Error() string { return "go2rtc frame: HTTP " + strconv.Itoa(e.status) }
