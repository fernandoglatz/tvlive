package auth

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/store"
)

// reencodeSetting keeps the ids of the channels found with B-frames (comma separated).
const reencodeSetting = "reencode_channels"

// Inspector reads what go2rtc received for a running stream.
type Inspector interface {
	StreamSDP(ctx context.Context, name string) (string, error)
}

// Reencoder picks the channels go2rtc must re-encode. go2rtc's MSE output plays H.264
// with B-frames out of order (it looks like low fps; GLOBO RJ, 2026-12-05). A channel
// plays as a copy first; meanwhile its SPS is read from go2rtc. When the SPS says it
// reorders frames, the channel is remembered (in the settings) and from its next tune on
// it plays re-encoded with go2rtc's Input and Video templates (VAAPI on the server). The
// tune in progress keeps the copy: go2rtc neither swaps the source of a running stream
// nor drops its viewers.
type Reencoder struct {
	Store   *store.Store
	Inspect Inspector
	// Input and Video name templates of go2rtc's config (ChannelReencodeSource).
	Input, Video string
	// Wait bounds how long a tune is watched for its SDP (default 30 s); Every spaces
	// the looks (default 1 s).
	Wait, Every time.Duration

	mu      sync.Mutex
	loaded  bool
	flagged map[int64]bool
	looked  map[int64]bool // read (or being read) since the server started
	wg      sync.WaitGroup
}

// Has tells whether channel id plays re-encoded. False on a nil Reencoder.
func (r *Reencoder) Has(id int64) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	return r.flagged[id]
}

// Source is the go2rtc source of a channel Has re-encodes ("" when the URL or the
// templates do not allow it: it then plays as a copy).
func (r *Reencoder) Source(streamURL string) string {
	return channels.ChannelReencodeSource(streamURL, r.Input, r.Video)
}

// Watch reads, in the background, the SDP of the stream a channel is being tuned on and
// remembers the channel when it has B-frames. Once per channel and server run; a watch
// that saw nothing (the stream never started) lets the next tune look again. No-op on a
// nil Reencoder.
func (r *Reencoder) Watch(id int64, label string) {
	if r == nil || r.Inspect == nil {
		return
	}
	r.mu.Lock()
	r.load()
	if r.flagged[id] || r.looked[id] {
		r.mu.Unlock()
		return
	}
	r.looked[id] = true
	r.mu.Unlock()
	r.wg.Go(func() { r.watch(id, label) })
}

func (r *Reencoder) watch(id int64, label string) {
	wait, every := r.Wait, r.Every
	if wait <= 0 {
		wait = 30 * time.Second
	}
	if every <= 0 {
		every = time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	name := channels.ChannelStreamName(id)
	for {
		if sdp, err := r.Inspect.StreamSDP(ctx, name); err == nil && sdp != "" {
			if reorders, _ := channels.ReordersFrames(sdp); reorders {
				r.flag(id, label)
			}
			// Interlaced video (broadcast 1080i) can play slower than real time through
			// MSE: said in the log, so slow-motion reports can be matched to it.
			if interlaced, _ := channels.Interlaced(sdp); interlaced {
				log.Printf("info: channel %d %q is interlaced (fields): MSE may play it slower than real time", id, label)
			}
			return
		}
		select {
		case <-ctx.Done():
			r.mu.Lock()
			delete(r.looked, id) // nothing seen: look again next time
			r.mu.Unlock()
			return
		case <-time.After(every):
		}
	}
}

func (r *Reencoder) flag(id int64, label string) {
	r.mu.Lock()
	r.flagged[id] = true
	ids := make([]string, 0, len(r.flagged))
	for f := range r.flagged {
		ids = append(ids, strconv.FormatInt(f, 10))
	}
	r.mu.Unlock()
	slices.Sort(ids)
	if err := r.Store.SetSetting(reencodeSetting, strings.Join(ids, ",")); err != nil {
		log.Printf("error: channel %d has B-frames, but remembering it failed: %v", id, err)
		return
	}
	log.Printf("info: channel %d %q has B-frames: go2rtc re-encodes it from its next tune on", id, label)
}

// load reads the remembered channels once (r.mu held).
func (r *Reencoder) load() {
	if r.loaded {
		return
	}
	r.loaded = true
	r.flagged, r.looked = map[int64]bool{}, map[int64]bool{}
	v, err := r.Store.Setting(reencodeSetting)
	if err != nil {
		log.Printf("error: reading the re-encoded channels: %v", err)
		return
	}
	for s := range strings.SplitSeq(v, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && id > 0 {
			r.flagged[id] = true
		}
	}
}
