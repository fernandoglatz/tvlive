package web

import (
	"sync"
	"time"
)

// Pairing is open to anyone who reaches /api/tv/pair (an unpaired TV has nothing else),
// including on the public address for TVs away from home. pairLimit caps it for the
// whole server (behind the CDN a client address is not reliable): new codes per
// window, and polls for codes that do not exist. Past that budget every poll is turned
// away until the window ends, the real ones too, so a guess that hits tells nothing;
// the TV app keeps polling its code after a 429.
const (
	pairWindow          = time.Minute
	pairStartsPerWindow = 20
	pairMissesPerWindow = 20
)

type pairLimit struct {
	mu             sync.Mutex
	since          time.Time
	starts, misses int
}

// roll starts a new window when the current one is over (mu held).
func (l *pairLimit) roll(now time.Time) {
	if now.Sub(l.since) >= pairWindow || now.Before(l.since) {
		l.since, l.starts, l.misses = now, 0, 0
	}
}

// allowStart counts a new code; false past the budget.
func (l *pairLimit) allowStart(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll(now)
	if l.starts >= pairStartsPerWindow {
		return false
	}
	l.starts++
	return true
}

// pollsBlocked: too many polls asked for codes that do not exist in this window.
func (l *pairLimit) pollsBlocked(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll(now)
	return l.misses >= pairMissesPerWindow
}

// miss counts a poll for a code that does not exist.
func (l *pairLimit) miss(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll(now)
	l.misses++
}
