// Package presence keeps, in memory, which TVs are online and what each one is playing,
// so a playlist's limit of channels at once (the provider's) can be shared: TVs on the
// same channel share one connection; a TV that takes the last free channel away from
// another is told so.
package presence

import (
	"context"
	"sort"
	"sync"
	"time"
)

// A TV is online while it holds its long-poll open (/api/tv/changes, answered every
// ~10 s and opened again at once), and for Grace after its last request: a TV that
// powers off with the remote says so at once; one unplugged stops polling and is offline
// within the poll's hold plus Grace.
const Grace = 5 * time.Second

// StaleAfter is kept for callers: the longest a vanished TV can still look online
// besides its open poll.
const StaleAfter = Grace

// PreviewMax is how long a preview (a channel playing behind the TV's home) holds its
// place against other previews: a TV that never said it stopped blocks nothing after it.
const PreviewMax = 5 * time.Minute

// Playing is what a TV plays.
type Playing struct {
	ChannelID int64     `json:"channelId"`
	SourceID  int64     `json:"-"`
	Kind      string    `json:"-"` // "camera" | "stream"
	Name      string    `json:"channel"`
	Since     time.Time `json:"-"` // set by Play when the channel changes
	// StreamID is the copy of the channel that plays (its account's pick); 0: the
	// channel itself. TVs share a provider connection only on the same stream.
	StreamID int64 `json:"-"`
	// A movie or episode (ChannelID negative): its kind ("movie" | "episode") and id,
	// so a TV told to follow can open it.
	VODKind string `json:"-"`
	VODID   int64  `json:"-"`
	// Preview: the channel plays behind the TV's home while the cursor rests on it. It
	// holds a place against other previews only: real viewing never waits for it, and
	// nobody else sees it playing (Watching, NowPlaying, States).
	Preview bool `json:"-"`
}

// Stream is the stream that plays: the picked copy, else the channel.
func (p Playing) Stream() int64 {
	if p.StreamID != 0 {
		return p.StreamID
	}
	return p.ChannelID
}

// State is one TV for the admin: online or not, and what it plays.
type State struct {
	Online  bool
	Playing Playing
	// LastSeen is its last request since the server started (zero: none yet).
	LastSeen time.Time
}

// Watch is one online TV and what it plays.
type Watch struct {
	TVID    int64  `json:"-"`
	TV      string `json:"tv"`
	Playing        // ChannelID 0 while playing nothing
}

// Notice tells a TV that another one took its channel's place, or, with Follow, that a
// TV it shared the channel with changed it and this one follows, or, with Remote, that
// someone in the admin (By) changed its channel; Force then takes the playlist's place
// from other TVs, as the admin confirmed.
type Notice struct {
	By        string `json:"by"`
	ChannelID int64  `json:"channelId"`
	Channel   string `json:"channel"`
	Follow    bool   `json:"follow,omitempty"`
	Remote    bool   `json:"remote,omitempty"`
	Force     bool   `json:"force,omitempty"`
	// A shared movie or episode moved (someone jumped): VODKind/VODID and the stream's
	// new start (Position, seconds); the TV joins it again.
	VODKind  string  `json:"vodKind,omitempty"`
	VODID    int64   `json:"vodId,omitempty"`
	Position float64 `json:"position,omitempty"`
	Moved    bool    `json:"moved,omitempty"` // a jump on a shared movie (not a follow nor a take-over)
	// EndPreview: the TV's preview (ChannelID) gives its place to another TV's viewing.
	EndPreview bool `json:"endPreview,omitempty"`
}

type entry struct {
	name    string
	playing Playing
	seen    time.Time
	polls   int // long-polls open now
	notice  *Notice
	wake    chan struct{} // closed when a notice arrives
}

// Board is the in-memory state; safe for concurrent use.
type Board struct {
	Now func() time.Time

	mu  sync.Mutex
	tvs map[int64]*entry
}

func (b *Board) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *Board) get(id int64, name string) *entry {
	if b.tvs == nil {
		b.tvs = map[int64]*entry{}
	}
	e := b.tvs[id]
	if e == nil {
		e = &entry{wake: make(chan struct{})}
		b.tvs[id] = e
	}
	if name != "" {
		e.name = name
	}
	e.seen = b.now()
	return e
}

// Seen marks a TV online.
func (b *Board) Seen(id int64, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.get(id, name)
}

// Play records what a TV plays now (a zero Playing: nothing).
func (b *Board) Play(id int64, name string, p Playing) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.get(id, name)
	if p.ChannelID == e.playing.ChannelID && p.ChannelID != 0 && p.Preview == e.playing.Preview {
		p.Since = e.playing.Since
	} else if p.ChannelID != 0 {
		p.Since = b.now()
	}
	e.playing = p
}

// PollStart / PollEnd bracket a TV's open long-poll: it is online meanwhile.
func (b *Board) PollStart(id int64, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.get(id, name).polls++
}

func (b *Board) PollEnd(id int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.get(id, "")
	if e.polls > 0 {
		e.polls--
	}
}

func (b *Board) online(e *entry) bool { return e.polls > 0 || b.now().Sub(e.seen) < Grace }

// States is every known TV's state, by TV id (for the admin).
func (b *Board) States() map[int64]State {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[int64]State, len(b.tvs))
	for id, e := range b.tvs {
		st := State{Online: b.online(e), LastSeen: e.seen}
		if st.Online && !e.playing.Preview {
			st.Playing = e.playing
		}
		out[id] = st
	}
	return out
}

// Watching lists the online TVs other than id that play something (not a preview), by
// TV name.
func (b *Board) Watching(id int64) []Watch {
	return b.watching(id, false)
}

// watching is Watching, with the previews too when previews.
func (b *Board) watching(id int64, previews bool) []Watch {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Watch
	for tv, e := range b.tvs {
		if tv != id && e.playing.ChannelID != 0 && b.online(e) && (previews || !e.playing.Preview) {
			out = append(out, Watch{TVID: tv, TV: e.name, Playing: e.playing})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TV < out[j].TV })
	return out
}

// NowPlaying is what a TV plays (zero when nothing, or offline).
func (b *Board) NowPlaying(id int64) Playing {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.tvs[id]; e != nil && b.online(e) && !e.playing.Preview {
		return e.playing
	}
	return Playing{}
}

// Conflict lists the TVs that stop TV id from playing p within limit channels of p's
// playlist at once: other channels of that playlist already use every place. Joining a
// channel another TV plays is never a conflict (they share the connection). Previews
// count only against another preview (p.Preview), and not once older than PreviewMax.
func (b *Board) Conflict(id int64, p Playing, limit int) []Watch {
	return b.conflict(id, p, limit, nil)
}

// conflict is Conflict as if the TVs in moving played p too.
func (b *Board) conflict(id int64, p Playing, limit int, moving map[int64]bool) []Watch {
	if limit <= 0 || p.Kind != "stream" {
		return nil
	}
	others := map[int64][]Watch{} // stream → TVs on it
	for _, w := range b.watching(id, p.Preview) {
		if moving[w.TVID] || w.Kind != "stream" || w.SourceID != p.SourceID {
			continue
		}
		if w.Preview && b.now().Sub(w.Since) > PreviewMax {
			continue
		}
		if w.Stream() == p.Stream() {
			return nil
		}
		others[w.Stream()] = append(others[w.Stream()], w)
	}
	if len(others) < limit {
		return nil
	}
	var out []Watch
	for _, ws := range others {
		out = append(out, ws...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TV < out[j].TV })
	return out
}

// Crowding lists the previews (of TVs other than id) that must stop for TV id to play
// p within limit streams of p's playlist at once: as few as free the places needed,
// taken from the streams that only previews hold (a preview on a stream someone watches
// takes no place). Nil when there is room, or no limit.
func (b *Board) Crowding(id int64, p Playing, limit int) []Watch {
	if limit <= 0 || p.Kind != "stream" {
		return nil
	}
	real := map[int64]bool{p.Stream(): true} // streams someone watches
	previewed := map[int64][]Watch{}         // stream → the previews on it
	for _, w := range b.watching(id, true) {
		if w.Kind != "stream" || w.SourceID != p.SourceID {
			continue
		}
		if w.Preview {
			previewed[w.Stream()] = append(previewed[w.Stream()], w)
		} else {
			real[w.Stream()] = true
		}
	}
	var only []int64 // streams only previews hold
	for st := range previewed {
		if !real[st] {
			only = append(only, st)
		}
	}
	excess := len(real) + len(only) - limit
	if excess <= 0 || len(only) == 0 {
		return nil
	}
	sort.Slice(only, func(i, j int) bool { return only[i] < only[j] })
	var out []Watch
	for i := 0; i < excess && i < len(only); i++ {
		out = append(out, previewed[only[i]]...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TV < out[j].TV })
	return out
}

// EndPreview clears what TV id plays when it is a preview (its stop; real viewing that
// overtook it stays). True when there was one.
func (b *Board) EndPreview(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.tvs[id]
	if e == nil || !e.playing.Preview {
		return false
	}
	e.playing = Playing{}
	return true
}

// Followers lists the TVs that share TV id's channel and must change with it for TV id
// to play p: with them moved along to p, the playlist has a place; without, it has not.
// Nil when TV id can play p without them (they stay), or when moving them is not enough
// (a conflict, as before).
func (b *Board) Followers(id int64, p Playing, limit int) []Watch {
	cur := b.NowPlaying(id)
	if cur.Kind != "stream" || cur.SourceID != p.SourceID || cur.Stream() == p.Stream() {
		return nil
	}
	var along []Watch
	moving := map[int64]bool{}
	for _, w := range b.Watching(id) {
		if w.Kind == "stream" && w.Stream() == cur.Stream() {
			along = append(along, w)
			moving[w.TVID] = true
		}
	}
	if len(along) == 0 || b.conflict(id, p, limit, nil) == nil || b.conflict(id, p, limit, moving) != nil {
		return nil
	}
	return along
}

// TakeOver tells each TV in victims that TV `by` took its place to play p, then waits
// (until ctx ends) for them to stop playing what they played, so the provider's
// connection is free. Victims that do not answer are given up on when ctx ends.
func (b *Board) TakeOver(ctx context.Context, by string, p Playing, victims []Watch) {
	b.tell(ctx, by, p, victims, false)
}

// Follow tells each TV in followers that TV `by`, whose channel they shared, changed to
// p, so they change too; then waits (until ctx ends) for them to leave the old channel.
func (b *Board) Follow(ctx context.Context, by string, p Playing, followers []Watch) {
	b.tell(ctx, by, p, followers, true)
}

func (b *Board) tell(ctx context.Context, by string, p Playing, victims []Watch, follow bool) {
	b.notify(victims, func(Watch) Notice {
		return Notice{By: by, ChannelID: p.ChannelID, Channel: p.Name, Follow: follow, VODKind: p.VODKind, VODID: p.VODID}
	})
	b.waitReleased(ctx, victims)
}

// EndPreviews tells each previewing TV in victims to stop its preview (another TV's
// viewing needs the place), then waits (until ctx ends) for them to stop.
func (b *Board) EndPreviews(ctx context.Context, victims []Watch) {
	b.notify(victims, func(v Watch) Notice {
		return Notice{ChannelID: v.ChannelID, Channel: v.Name, EndPreview: true}
	})
	b.waitReleased(ctx, victims)
}

// notify gives each TV in victims its notice and wakes its long-poll.
func (b *Board) notify(victims []Watch, notice func(Watch) Notice) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, v := range victims {
		e := b.tvs[v.TVID]
		if e == nil {
			continue
		}
		n := notice(v)
		e.notice = &n
		close(e.wake)
		e.wake = make(chan struct{})
	}
}

// waitReleased waits until no TV in victims plays what it played, or ctx ends.
func (b *Board) waitReleased(ctx context.Context, victims []Watch) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if b.released(victims) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (b *Board) released(victims []Watch) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, v := range victims {
		if e := b.tvs[v.TVID]; e != nil && b.online(e) && e.playing.ChannelID == v.ChannelID {
			return false
		}
	}
	return true
}

// Send gives TV id a notice and wakes its long-poll (no waiting, unlike TakeOver).
func (b *Board) Send(id int64, n Notice) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tvs == nil {
		b.tvs = map[int64]*entry{}
	}
	e := b.tvs[id]
	if e == nil { // kept for its next poll, without marking it online
		e = &entry{wake: make(chan struct{})}
		b.tvs[id] = e
	}
	e.notice = &n
	close(e.wake)
	e.wake = make(chan struct{})
}

// Forget drops a TV (deleted from the admin).
func (b *Board) Forget(id int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.tvs, id)
}

// Wake is closed when a notice for TV id arrives (for its long-poll).
func (b *Board) Wake(id int64) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.get(id, "").wake
}

// TakeNotice returns TV id's pending notice once (nil when none).
func (b *Board) TakeNotice(id int64) *Notice {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.tvs[id]
	if e == nil {
		return nil
	}
	n := e.notice
	e.notice = nil
	return n
}
