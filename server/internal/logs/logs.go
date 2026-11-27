// Package logs keeps the latest log entries of the server and of the TVs in memory, for
// the admin's Logs page. Server code logs with the standard log package; a line starting
// "error: " or "warn: " has that level, any other is info. TVs send their own lines.
package logs

import (
	"io"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Levels, least to most severe.
const (
	Info  = "info"
	Warn  = "warn"
	Error = "error"
)

// ServerSource, as a filter, picks the server's own entries (their Source is "").
const ServerSource = "-"

// MaxMessage is the longest message kept, in bytes (longer ones are cut to it, ending "…").
const MaxMessage = 2000

const maxSource = 64

// Entry is one log line.
type Entry struct {
	ID      int64     `json:"id"`
	Time    time.Time `json:"-"`
	Unix    int64     `json:"time"` // ms
	Level   string    `json:"level"`
	Source  string    `json:"source"` // "" for the server, else the TV's name
	Message string    `json:"message"`
}

// Filter narrows List: the least severe level shown (all when ""), one source
// (ServerSource for the server), text anywhere in the message (any case), how many.
type Filter struct {
	Level  string
	Source string
	Query  string
	Limit  int
}

// Book is the in-memory log; safe for concurrent use.
type Book struct {
	Now func() time.Time

	mu      sync.Mutex
	max     int
	entries []Entry // oldest first; at most max
	next    int64
	out     *log.Logger
}

// New keeps the latest max entries; Add also prints each line to out (stderr in the
// server, so `docker logs` keeps showing everything).
func New(max int, out io.Writer) *Book {
	if max <= 0 {
		max = 1
	}
	return &Book{max: max, out: log.New(out, "", log.LstdFlags)}
}

func (b *Book) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// Add records an entry and prints it ("<level> <source>: <message>").
func (b *Book) Add(level, source, message string) {
	e := b.add(level, source, message)
	who := e.Source
	if who == "" {
		who = "server"
	}
	b.out.Printf("%s %s: %s", e.Level, who, e.Message)
}

func (b *Book) add(level, source, message string) Entry {
	level = LevelOf(level)
	source = cut(strings.TrimSpace(source), maxSource)
	message = cut(Redact(strings.TrimSpace(message)), MaxMessage)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	at := b.now()
	e := Entry{ID: b.next, Time: at, Unix: at.UnixMilli(), Level: level, Source: source, Message: message}
	b.entries = append(b.entries, e)
	if over := len(b.entries) - b.max; over > 0 {
		b.entries = append(b.entries[:0:0], b.entries[over:]...)
	}
	return e
}

// List is the entries that pass f, newest first.
func (b *Book) List(f Filter) []Entry {
	min := rank(LevelOf(f.Level))
	if f.Level == "" {
		min = 0
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Entry{}
	for i := len(b.entries) - 1; i >= 0; i-- {
		e := b.entries[i]
		if rank(e.Level) < min {
			continue
		}
		if f.Source == ServerSource && e.Source != "" || f.Source != "" && f.Source != ServerSource && e.Source != f.Source {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Message), q) {
			continue
		}
		out = append(out, e)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out
}

// Sources is the TVs that have entries, by name.
func (b *Book) Sources() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, e := range b.entries {
		if e.Source != "" && !seen[e.Source] {
			seen[e.Source] = true
			out = append(out, e.Source)
		}
	}
	sort.Strings(out)
	return out
}

// Capture is a writer for log.SetOutput (next to stderr): each line becomes a server
// entry, its level read from an "error: " / "warn: " prefix. It prints nothing itself.
func (b *Book) Capture() io.Writer { return capture{b} }

type capture struct{ b *Book }

// The standard logger's date and time prefix (log.LstdFlags, optionally with µs).
var stamp = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(\.\d+)? `)

func (c capture) Write(p []byte) (int, error) {
	text := stamp.ReplaceAllString(strings.TrimRight(string(p), "\n"), "")
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		level := Info
		for _, l := range []string{Error, Warn} {
			if strings.HasPrefix(line, l+": ") {
				level, line = l, strings.TrimPrefix(line, l+": ")
				break
			}
		}
		c.b.add(level, "", line)
	}
	return len(p), nil
}

// LevelOf names a level from what a TV sent: error, warn (or warning), else info.
func LevelOf(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case Error:
		return Error
	case Warn, "warning":
		return Warn
	}
	return Info
}

func rank(level string) int {
	switch level {
	case Error:
		return 2
	case Warn:
		return 1
	}
	return 0
}

// An address with a user (and maybe a password) or a query: playlist addresses often
// carry the account's credentials in either, stream addresses (ws/wss) the TV token.
var secretURL = regexp.MustCompile(`((?:https?|wss?)://)([^\s/"'@]+@)?([^\s/"'?#]+)([^\s"'?#]*)(\?[^\s"'#]*)?`)

// Redact hides the user and password, and the query, of the addresses in s.
func Redact(s string) string {
	return secretURL.ReplaceAllStringFunc(s, func(u string) string {
		m := secretURL.FindStringSubmatch(u)
		out := m[1]
		if m[2] != "" {
			out += "…@"
		}
		out += m[3] + m[4]
		if m[5] != "" {
			out += "?…"
		}
		return out
	})
}

// cut keeps s within n bytes, ending a cut one with "…" (counted in n).
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
