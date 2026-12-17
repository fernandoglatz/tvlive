package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/store"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// The admin PIN: a TV blocked from a title it reached on a TMDB page (Em alta, an actor,
// a film series) may play it after the account's PIN. The unlock is that TV's, for that
// title (a series: all its episodes), until playback stops: another channel or title,
// nothing playing, or unlockIdle without a word about it. It lives in memory.
const (
	pinKeyPrefix = "tv_pin:" // + the account's e-mail: the PIN's bcrypt hash
	unlockIdle   = 10 * time.Minute
	pinTries     = 5
	pinWait      = 15 * time.Minute
)

type unlockState struct {
	kind  string // "movie" | "series"
	title int64
	last  time.Time // the unlock, or the latest start, tune or progress of that title
}

type pinTriesState struct {
	wrong    int
	until    time.Time // no tries before this (zero: none)
	checking bool      // a PIN of this TV is being checked: another waits (so tries at once still count)
}

// unlocks are the TVs' open unlocks and their wrong tries, by TV id.
type unlocks struct {
	mu    sync.Mutex
	open  map[int64]unlockState
	tries map[int64]pinTriesState
}

// setPin keeps the account's PIN (4 digits) as a bcrypt hash; "" removes it.
func (s *Server) setPin(owner, pin string) error {
	if pin == "" {
		return s.Store.SetSetting(pinKeyPrefix+owner, "")
	}
	if !validPin(pin) {
		return errors.New("the PIN is 4 digits")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.Store.SetSetting(pinKeyPrefix+owner, string(hash))
}

// hasPin tells whether the account has a PIN.
func (s *Server) hasPin(owner string) bool {
	if owner == "" {
		return false
	}
	h, _ := s.Store.Setting(pinKeyPrefix + owner)
	return h != ""
}

func validPin(pin string) bool {
	if len(pin) != 4 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// unlocked tells whether the TV may play a blocked title now (kind "movie" | "series").
func (s *Server) unlocked(tv store.TV, kind string, title int64) bool {
	u := &s.unlocks
	u.mu.Lock()
	defer u.mu.Unlock()
	st, ok := u.open[tv.ID]
	if !ok {
		return false
	}
	if s.now().Sub(st.last) > unlockIdle {
		delete(u.open, tv.ID)
		return false
	}
	return st.kind == kind && st.title == title
}

// titleRefused: a title the TV may not open or play now (blocked, and not unlocked).
func (s *Server) titleRefused(tv store.TV, kind string, title int64) bool {
	return s.titleBlocked(tv, kind, title) && !s.unlocked(tv, kind, title)
}

// sawPlaying tells the unlock what the TV plays now: the same title keeps it alive;
// with end, anything else (another title; kind "" a channel or nothing) ends it.
func (s *Server) sawPlaying(tv store.TV, kind string, title int64, end bool) {
	u := &s.unlocks
	u.mu.Lock()
	defer u.mu.Unlock()
	st, ok := u.open[tv.ID]
	if !ok {
		return
	}
	if st.kind == kind && st.title == title && s.now().Sub(st.last) <= unlockIdle {
		st.last = s.now()
		u.open[tv.ID] = st
		return
	}
	if end {
		delete(u.open, tv.ID)
	}
}

// hasUnlock tells whether the TV has an open unlock (so a playing item is worth looking up).
func (s *Server) hasUnlock(tv store.TV) bool {
	u := &s.unlocks
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.open[tv.ID]
	return ok
}

// sawItem is sawPlaying for a movie or an episode (by its series); with end, an unknown
// item ends the unlock. A tune or a start says what plays now (end); a progress report may
// come from the file before (2026-12-13: its last report ended the new title's unlock), so
// it only keeps a matching unlock alive.
func (s *Server) sawItem(tv store.TV, kind string, id int64, end bool) {
	if !s.hasUnlock(tv) {
		return
	}
	it, err := s.vodItemOf(kind, id)
	if err != nil {
		s.sawPlaying(tv, "", 0, end)
		return
	}
	if it.Kind == "episode" {
		s.sawPlaying(tv, "series", it.TitleID, end)
		return
	}
	s.sawPlaying(tv, "movie", it.ID, end)
}

// tvUnlock checks the account's PIN for a title ({kind: movie|series, id, pin}) and opens
// it for this TV: 200; 403 {left} when wrong; 429 {wait} (seconds) after pinTries wrong
// ones; 404 when the account has no PIN or there is no such title.
func (s *Server) tvUnlock(c *gin.Context) {
	tv, _, ok := s.tvFromRequest(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unpaired"})
		return
	}
	var body struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
		Pin  string `json:"pin"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.Kind != "movie" && body.Kind != "series") || body.ID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "want {kind: movie|series, id, pin}"})
		return
	}
	hash, _ := s.Store.Setting(pinKeyPrefix + tv.Owner)
	t, err := s.Store.VODTitle(body.ID)
	if tv.Owner == "" || hash == "" || err != nil || t.Kind != body.Kind {
		c.JSON(http.StatusNotFound, gin.H{"error": "no PIN or no such title"})
		return
	}
	u := &s.unlocks
	now := s.now()
	u.mu.Lock()
	if u.tries == nil {
		u.tries = map[int64]pinTriesState{}
		u.open = map[int64]unlockState{}
	}
	tries := u.tries[tv.ID]
	if now.Before(tries.until) {
		u.mu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many tries", "wait": int(tries.until.Sub(now).Round(time.Second).Seconds())})
		return
	}
	if tries.checking { // one PIN at a time per TV: tries sent at once cannot pass the limit
		u.mu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "a PIN is being checked", "wait": 1})
		return
	}
	tries.checking = true
	u.tries[tv.ID] = tries
	u.mu.Unlock()
	right := bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Pin)) == nil
	u.mu.Lock()
	if !right {
		tries = u.tries[tv.ID]
		tries.checking = false
		tries.wrong++
		left := pinTries - tries.wrong
		if left <= 0 {
			tries = pinTriesState{until: now.Add(pinWait)}
			left = 0
		}
		u.tries[tv.ID] = tries
		u.mu.Unlock()
		s.Logs.Add(logs.Warn, "", fmt.Sprintf("TV %q: wrong PIN for %q", tv.Name, t.Name))
		c.JSON(http.StatusForbidden, gin.H{"error": "wrong pin", "left": left})
		return
	}
	delete(u.tries, tv.ID)
	u.open[tv.ID] = unlockState{kind: body.Kind, title: body.ID, last: now}
	u.mu.Unlock()
	s.Logs.Add(logs.Info, "", fmt.Sprintf("TV %q unlocked %q with the PIN", tv.Name, t.Name))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// tvPinSave sets (pin: 4 digits) or removes (remove=1) the signed-in account's PIN.
func (s *Server) tvPinSave(c *gin.Context) {
	owner := userOf(c)
	pin := strings.TrimSpace(c.PostForm("pin"))
	if c.PostForm("remove") == "1" {
		pin = ""
	} else if !validPin(pin) {
		c.String(http.StatusBadRequest, "the PIN is 4 digits")
		return
	}
	if err := s.setPin(owner, pin); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	what := "set"
	if pin == "" {
		what = "removed"
	}
	s.Logs.Add(logs.Info, "", fmt.Sprintf("%s %s the TVs' PIN", owner, what))
	redirect(c, "/tvs")
}
