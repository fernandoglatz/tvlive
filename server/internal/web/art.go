package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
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

type frameCache struct {
	mu sync.Mutex
	m  map[int64]frameEntry
}

type frameEntry struct {
	at   time.Time
	data []byte
}

// tvFrame is a camera's frame (/api/tv/frame/<id>.jpg?token=): go2rtc's still of its
// stream, kept frameKeep; only cameras this TV may see.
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
	fc := &s.frames
	fc.mu.Lock()
	kept, has := fc.m[id]
	fc.mu.Unlock()
	if !has || s.now().Sub(kept.at) >= frameKeep {
		data, err := s.cameraFrame(c.Request.Context(), ref)
		if err != nil {
			if !has {
				c.Status(http.StatusBadGateway)
				return
			}
		} else {
			kept = frameEntry{at: s.now(), data: data}
			fc.mu.Lock()
			if fc.m == nil {
				fc.m = map[int64]frameEntry{}
			}
			fc.m[id] = kept
			fc.mu.Unlock()
		}
	}
	c.Header("Cache-Control", "max-age=30")
	c.Data(http.StatusOK, "image/jpeg", kept.data)
}

// frameRetries / frameRetryWait: a black frame is asked again, this many times, this far
// apart (2026-12-14: go2rtc starts the stream for the frame, and Mosaico's cameras come a few
// seconds after its first, black, frames). A camera dark for good is shown after them.
var (
	frameRetries   = 4
	frameRetryWait = 2 * time.Second
)

// cameraFrame is a still of the stream, past a black start.
func (s *Server) cameraFrame(ctx context.Context, ref string) ([]byte, error) {
	data, err := s.go2rtcFrame(ctx, ref)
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
