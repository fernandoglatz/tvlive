// Package alert tells when IPTV stops working and when it works again, as seen by tvlive:
// playlist channels failing to start on the TVs, and the playlist failing to load. One
// "down" message per outage, one "up" when a channel plays again (or the list loads
// again); they go to a webhook (an n8n workflow that posts them on Telegram).
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// Window: failures this recent count towards an outage.
	Window = 10 * time.Minute
	// MinFailures in Window, over at least two channels or two TVs, make an outage: one
	// channel failing on one TV (retrying every few seconds) is that channel, not IPTV.
	MinFailures = 3
	// HealthyAfter: a TV playing a playlist channel this long, with no failure of its own
	// for as long, means channels play again.
	HealthyAfter = time.Minute
	// maxReasons listed in a down message.
	maxReasons = 5
	maxReason  = 200
)

// Event is one message: Kind "down" or "up"; Text is Telegram HTML.
type Event struct {
	Kind    string    `json:"event"`
	Text    string    `json:"text"`
	Since   time.Time `json:"since"`             // down: the first failure; up: when it went down
	Reasons []string  `json:"reasons,omitempty"` // down: the latest failures
}

type failure struct {
	at      time.Time
	tv      string
	channel string
	reason  string
}

// Monitor keeps the recent failures and whether IPTV is down. Its methods are safe for
// concurrent use, and do nothing on a nil Monitor (no alerts configured).
type Monitor struct {
	Now    func() time.Time
	Notify func(Event) // called (synchronously) on every change; nil: none

	mu        sync.Mutex
	failures  []failure
	lastFail  map[string]time.Time // TV → its latest failure
	down      bool
	byList    string // the playlist whose failed refresh made the outage ("" for streams)
	downSince time.Time
}

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Down reports whether IPTV is down now.
func (m *Monitor) Down() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.down
}

// Failure records a playlist channel ("12 Canal X") failing to start on a TV.
func (m *Monitor) Failure(tv, channel, reason string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	now := m.now()
	if m.lastFail == nil {
		m.lastFail = map[string]time.Time{}
	}
	m.lastFail[tv] = now
	m.failures = append(m.failures, failure{at: now, tv: tv, channel: channel, reason: clip(reason)})
	kept := m.failures[:0]
	for _, f := range m.failures {
		if now.Sub(f.at) <= Window {
			kept = append(kept, f)
		}
	}
	m.failures = kept
	var ev *Event
	if !m.down && outage(m.failures) {
		m.down, m.byList, m.downSince = true, "", m.failures[0].at
		ev = m.streamsDown()
	}
	m.mu.Unlock()
	m.notify(ev)
}

// outage: enough failures, over two channels or two TVs.
func outage(fs []failure) bool {
	if len(fs) < MinFailures {
		return false
	}
	channels, tvs := map[string]bool{}, map[string]bool{}
	for _, f := range fs {
		channels[f.channel] = true
		tvs[f.tv] = true
	}
	return len(channels) > 1 || len(tvs) > 1
}

func (m *Monitor) streamsDown() *Event {
	fs := m.failures
	if len(fs) > maxReasons {
		fs = fs[len(fs)-maxReasons:]
	}
	var b strings.Builder
	b.WriteString("🔴 <b>IPTV DOWN</b> (tvlive)\nChannels fail to start on the TVs:")
	var reasons []string
	for _, f := range fs {
		r := fmt.Sprintf("%s %s · %s: %s", f.at.Local().Format("15:04"), f.tv, f.channel, f.reason)
		reasons = append(reasons, r)
		b.WriteString("\n• ")
		b.WriteString(html.EscapeString(r))
	}
	return &Event{Kind: "down", Text: b.String(), Since: m.downSince, Reasons: reasons}
}

// Playing records that a TV plays a playlist channel since `since`: once it has played
// HealthyAfter with no failure of that TV for as long, an outage of the streams is over.
func (m *Monitor) Playing(tv, channel string, since time.Time) {
	if m == nil {
		return
	}
	m.mu.Lock()
	now := m.now()
	var ev *Event
	if m.down && m.byList == "" && now.Sub(since) >= HealthyAfter && now.Sub(m.lastFail[tv]) >= HealthyAfter {
		ev = m.up(fmt.Sprintf("%s plays %s again", tv, channel), now)
	}
	m.mu.Unlock()
	m.notify(ev)
}

// Playlist records a refresh of a playlist: failed (reason) or loaded ("" reason). A
// failed one is an outage at once; it ends when that playlist loads again.
func (m *Monitor) Playlist(name, reason string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	now := m.now()
	var ev *Event
	switch {
	case reason != "" && !m.down:
		m.down, m.byList, m.downSince = true, name, now
		r := clip(reason)
		ev = &Event{Kind: "down", Since: now, Reasons: []string{r},
			Text: "🔴 <b>IPTV DOWN</b> (tvlive)\nThe playlist <b>" + html.EscapeString(name) + "</b> does not load:\n<i>" + html.EscapeString(r) + "</i>"}
	case reason == "" && m.down && m.byList == name:
		ev = m.up("the playlist "+name+" loads again", now)
	}
	m.mu.Unlock()
	m.notify(ev)
}

// up ends the outage (m.mu held).
func (m *Monitor) up(what string, now time.Time) *Event {
	since := m.downSince
	m.down, m.byList, m.failures = false, "", nil
	return &Event{Kind: "up", Since: since,
		Text: "✅ <b>IPTV back UP</b> (tvlive)\n" + html.EscapeString(what) + ", after " + Duration(now.Sub(since)) + "."}
}

func (m *Monitor) notify(ev *Event) {
	if ev != nil && m.Notify != nil {
		m.Notify(*ev)
	}
}

// Duration is "1d 2h 5m", "2h 0m" or "5m".
func Duration(d time.Duration) string {
	total := max(0, int(d.Round(time.Minute)/time.Minute))
	days, hours, mins := total/1440, total%1440/60, total%60
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if days > 0 || hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	return strings.Join(append(parts, fmt.Sprintf("%dm", mins)), " ")
}

func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ") // one line
	if r := []rune(s); len(r) > maxReason {
		s = string(r[:maxReason]) + "…"
	}
	return s
}

// TokenHeader carries Webhook.Token (n8n's Header Auth checks it).
const TokenHeader = "X-Tvlive-Token"

// Webhook posts events as JSON to URL.
type Webhook struct {
	URL   string
	Token string
	HTTP  *http.Client
	Tries int           // Deliver's attempts (default 3)
	Wait  time.Duration // between them (default 10 s)
}

// Send posts one event.
func (h *Webhook) Send(ctx context.Context, e Event) error {
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if h.Token != "" {
		req.Header.Set(TokenHeader, h.Token)
	}
	client := h.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("webhook: HTTP %d", resp.StatusCode)
	}
	return nil
}

// Deliver sends an event, trying again (Tries, Wait apart) while it fails.
func (h *Webhook) Deliver(e Event) error {
	tries, wait := h.Tries, h.Wait
	if tries <= 0 {
		tries = 3
	}
	if wait <= 0 {
		wait = 10 * time.Second
	}
	var err error
	for i := 0; i < tries; i++ {
		if i > 0 {
			time.Sleep(wait)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err = h.Send(ctx, e)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}
