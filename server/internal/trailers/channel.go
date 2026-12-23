package trailers

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// A YouTube channel's own trailers (by default @ingresso-com: Brazilian releases, dubbed
// and subtitled) go before TMDB's for movies: searched by the movie's Portuguese name,
// the videos named "<title> | Trailer Oficial Dublado" kept.

// Video is one of a channel's videos as its search lists it (Duration in seconds, 0 when
// not known).
type Video struct {
	ID, Title string
	Duration  float64
}

// Searcher searches a channel's videos (channel: its handle, "@ingresso-com").
type Searcher interface {
	Search(ctx context.Context, channel, query string) ([]Video, error)
}

// ChannelStore keeps what a channel answered for a title (key), so a restart does not
// search again.
type ChannelStore interface {
	ChannelTrailers(key string) (keys []string, at time.Time, ok bool, err error)
	SetChannelTrailers(key string, keys []string, at time.Time) error
}

const (
	// ChannelKeep: a title the channel has trailers for is searched again after this long
	// (a dubbed or final trailer may come later); ChannelMissKeep: one it had none for.
	ChannelKeep     = 30 * 24 * time.Hour
	ChannelMissKeep = 7 * 24 * time.Hour
	// channelRetry: a search that failed (YouTube refusing, no network) is not tried
	// again for this long; nothing is kept for it.
	channelRetry = 10 * time.Minute
	// channelSince: films before this year are not searched: the channel's trailer of the
	// same name would be a remake's.
	channelSince = 2010
	// channelSearches: searches running at once (a row of cards asks for many titles).
	channelSearches = 2
	// channelMax: trailers taken from the channel for a title, best first.
	channelMax = 3
	// trailerMaxSeconds: longer videos are not trailers.
	trailerMaxSeconds = 300
)

// Channel finds a channel's trailers for movies (nil: none).
type Channel struct {
	Handle string
	Search Searcher
	Store  ChannelStore
	Now    func() time.Time // the clock (time.Now when nil)
	Log    func(msg string) // where failed searches are told (none when nil)

	mu       sync.Mutex
	inflight map[string]chan struct{}
	failedAt map[string]time.Time
	slots    chan struct{}
}

func (c *Channel) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Trailers is the channel's trailers for a movie (its Portuguese name; year 0 when not
// known), best first; nil when it has none, or they are not known within wait: the
// search goes on, and a later ask gets its answer.
func (c *Channel) Trailers(ctx context.Context, name string, year int, wait time.Duration) []string {
	if c == nil || c.Search == nil || c.Store == nil || (year > 0 && year < channelSince) || len(words(name)) == 0 {
		return nil
	}
	key := c.Handle + "|" + strings.Join(words(name), " ") + "|" + strconv.Itoa(year)
	keys, at, ok, err := c.Store.ChannelTrailers(key)
	if err == nil && ok {
		keep := ChannelKeep
		if len(keys) == 0 {
			keep = ChannelMissKeep
		}
		if c.now().Sub(at) < keep {
			return keys
		}
	}
	c.mu.Lock()
	if f, failed := c.failedAt[key]; failed && c.now().Sub(f) < channelRetry {
		c.mu.Unlock()
		return keys // what was kept, if anything
	}
	if c.inflight == nil {
		c.inflight, c.failedAt = map[string]chan struct{}{}, map[string]time.Time{}
		c.slots = make(chan struct{}, channelSearches)
	}
	done := c.inflight[key]
	if done == nil {
		done = make(chan struct{})
		c.inflight[key] = done
		go c.run(key, name, done)
	}
	c.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		return keys
	case <-ctx.Done():
		return keys
	}
	if fresh, _, ok, err := c.Store.ChannelTrailers(key); err == nil && ok {
		return fresh
	}
	return keys
}

// run searches the channel (not tied to the asking request) and keeps the answer.
func (c *Channel) run(key, name string, done chan struct{}) {
	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(done)
	}()
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	videos, err := c.Search.Search(ctx, c.Handle, name)
	if err == nil {
		err = c.Store.SetChannelTrailers(key, PickChannelTrailers(videos, name), c.now())
	}
	if err != nil {
		c.mu.Lock()
		c.failedAt[key] = c.now()
		c.mu.Unlock()
		if c.Log != nil {
			c.Log(fmt.Sprintf("trailers on %s for %q: %v", c.Handle, name, err))
		}
	}
}

// PickChannelTrailers keeps the videos that are trailers of the title (named "<title> |
// …"), best first, at most channelMax: trailers before teasers; dubbed, then subtitled,
// then the rest; the newest trailer ("Final", "Trailer 2") before older ones; else the
// search's order.
func PickChannelTrailers(videos []Video, name string) []string {
	want := words(name)
	if len(want) == 0 {
		return nil
	}
	type pick struct {
		id         string
		rank, num  int
		searchedAt int
	}
	var picks []pick
	for i, v := range videos {
		title, what, ok := strings.Cut(v.Title, " | ")
		if !ok || !ValidKey(v.ID) || v.Duration > trailerMaxSeconds || !sameTitle(words(title), want) {
			continue
		}
		rank, num, ok := trailerKind(words(what))
		if !ok {
			continue
		}
		picks = append(picks, pick{v.ID, rank, num, i})
	}
	sort.SliceStable(picks, func(i, j int) bool {
		if picks[i].rank != picks[j].rank {
			return picks[i].rank < picks[j].rank
		}
		return picks[i].num > picks[j].num
	})
	var out []string
	seen := map[string]bool{}
	for _, p := range picks {
		if !seen[p.id] && len(out) < channelMax {
			seen[p.id] = true
			out = append(out, p.id)
		}
	}
	return out
}

// notTrailer: words of what a video is that make it something else (a special teaser,
// a TV spot, a scene, an interview…).
var notTrailer = map[string]bool{"especial": true, "spot": true, "comercial": true, "cena": true, "cenas": true,
	"clipe": true, "featurette": true, "bastidores": true, "entrevista": true, "making": true, "reacao": true,
	"critica": true, "review": true}

// trailerKind ranks what a video is (the words after its title): 0–2 trailers, 3–5
// teasers, dubbed before subtitled before neither; num is its number ("Trailer 2": 2,
// "Final": high, else 1). ok false: not a trailer.
func trailerKind(what []string) (rank, num int, ok bool) {
	trailer, teaser, lang := false, false, 2
	num = 1
	for i, w := range what {
		switch {
		case notTrailer[w]:
			return 0, 0, false
		case w == "teaser":
			teaser = true
		case w == "trailer":
			trailer = true
			if i+1 < len(what) {
				if n, err := strconv.Atoi(what[i+1]); err == nil && n > 0 && n < 20 {
					num = n
				}
			}
		case w == "final":
			num = 100
		case w == "dublado":
			lang = 0
		case w == "legendado":
			lang = 1
		}
	}
	switch {
	case teaser:
		return 3 + lang, num, true
	case trailer:
		return lang, num, true
	}
	return 0, 0, false
}

// sameTitle tells whether a video's title words name the movie: the same words, or the
// same with one number added before more words ("Avatar 3 - Fogo e Cinzas" for "Avatar:
// Fogo e Cinzas"; a number at the end is a sequel: "Divertida Mente 2").
func sameTitle(video, want []string) bool {
	if equalWords(video, want) {
		return true
	}
	if len(video) != len(want)+1 {
		return false
	}
	for i := 0; i < len(video)-1; i++ {
		if isNumber(video[i]) && equalWords(append(append([]string{}, video[:i]...), video[i+1:]...), want) {
			return true
		}
	}
	return false
}

func equalWords(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isNumber(w string) bool {
	_, err := strconv.Atoi(w)
	return err == nil
}

// numberWords: TMDB writes "Duna: Parte Dois" where the channel writes "Duna: Parte 2".
var numberWords = map[string]string{"dois": "2", "tres": "3", "quatro": "4", "cinco": "5", "seis": "6",
	"sete": "7", "oito": "8", "nove": "9", "dez": "10", "ii": "2", "iii": "3", "iv": "4"}

// words is a name for comparing: lowercase words without accents or punctuation, number
// words as digits.
func words(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	ws := strings.Fields(b.String())
	for i, w := range ws {
		if d, ok := numberWords[w]; ok {
			ws[i] = d
		}
	}
	return ws
}

// MergeTrailers puts the channel's trailers before TMDB's, each once.
func MergeTrailers(channel, tmdb []string) []string {
	out := make([]string, 0, len(channel)+len(tmdb))
	seen := map[string]bool{}
	for _, k := range append(append([]string{}, channel...), tmdb...) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
