package mosaic

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

// fakeDecoders hands out one io.Pipe per start; the test writes frames into it.
type fakeDecoders struct {
	mu     sync.Mutex
	starts []string
	pipes  chan *io.PipeWriter
	fail   error
}

func newFakeDecoders() *fakeDecoders { return &fakeDecoders{pipes: make(chan *io.PipeWriter, 16)} }

func (f *fakeDecoders) start(ctx context.Context, url string) (io.ReadCloser, error) {
	f.mu.Lock()
	f.starts = append(f.starts, url)
	fail := f.fail
	f.mu.Unlock()
	if fail != nil {
		return nil, fail
	}
	r, w := io.Pipe()
	go func() { <-ctx.Done(); w.CloseWithError(ctx.Err()) }() // a killed decoder stops writing
	f.pipes <- w
	return r, nil
}

func (f *fakeDecoders) startCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

func (f *fakeDecoders) next(t *testing.T) *io.PipeWriter {
	t.Helper()
	select {
	case w := <-f.pipes:
		return w
	case <-time.After(2 * time.Second):
		t.Fatal("the decoder was not (re)started")
		return nil
	}
}

// recorder notes what a tile loop did to its cell.
type recorder struct {
	mu     sync.Mutex
	events []string
	put    chan []byte
}

func newRecorder() *recorder { return &recorder{put: make(chan []byte, 16)} }

func (r *recorder) Put(tile int, frame []byte) error {
	r.mu.Lock()
	r.events = append(r.events, "put")
	r.mu.Unlock()
	r.put <- append([]byte(nil), frame...)
	return nil
}

func (r *recorder) Clear(tile int) {
	r.mu.Lock()
	r.events = append(r.events, "clear")
	r.mu.Unlock()
}

func (r *recorder) cleared() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.events {
		if e == "clear" {
			n++
		}
	}
	return n
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(time.Millisecond)
	}
}

func tileOpts(f *fakeDecoders) TileOptions {
	return TileOptions{Start: f.start, FrameBytes: 4, FirstWait: time.Second, Stale: 50 * time.Millisecond, Backoff: time.Millisecond}
}

func TestTilePutsEveryWholeFrame(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	ctx := t.Context()
	go RunTile(ctx, 2, "rtsp://cam", rec, tileOpts(dec))

	w := dec.next(t)
	w.Write([]byte{1, 2})       // half a frame: nothing yet
	w.Write([]byte{3, 4, 5, 6}) // completes frame 1, starts frame 2
	if got := <-rec.put; string(got) != string([]byte{1, 2, 3, 4}) {
		t.Errorf("frame 1 = %v", got)
	}
	w.Write([]byte{7, 8})
	if got := <-rec.put; string(got) != string([]byte{5, 6, 7, 8}) {
		t.Errorf("frame 2 = %v", got)
	}
}

func TestTileRestartsADecoderThatEnds(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	ctx := t.Context()
	go RunTile(ctx, 0, "rtsp://cam", rec, tileOpts(dec))

	w := dec.next(t)
	w.Write([]byte{1, 2, 3, 4})
	<-rec.put
	w.Close() // the camera went away
	w = dec.next(t)
	if rec.cleared() < 1 {
		t.Error("the tile should go black while its camera is away")
	}
	w.Write([]byte{9, 9, 9, 9})
	if got := <-rec.put; got[0] != 9 {
		t.Errorf("after the restart = %v", got)
	}
}

func TestTileKillsADecoderThatStalls(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	ctx := t.Context()
	go RunTile(ctx, 0, "rtsp://cam", rec, tileOpts(dec))

	w := dec.next(t)
	w.Write([]byte{1, 2, 3, 4})
	<-rec.put
	// No frame for longer than Stale (50 ms): killed, black, started again.
	dec.next(t)
	if rec.cleared() < 1 || dec.startCount() != 2 {
		t.Errorf("cleared %d, starts %d", rec.cleared(), dec.startCount())
	}
}

func TestTileWaitsLongerForTheFirstFrame(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	ctx := t.Context()
	opts := tileOpts(dec)
	opts.FirstWait = 300 * time.Millisecond // a DVR connection + a keyframe take a while
	go RunTile(ctx, 0, "rtsp://cam", rec, opts)

	w := dec.next(t)
	time.Sleep(120 * time.Millisecond) // past Stale, within FirstWait
	w.Write([]byte{1, 2, 3, 4})
	<-rec.put
	if dec.startCount() != 1 {
		t.Errorf("starts %d: a slow first frame is not a stall", dec.startCount())
	}
}

func TestTileRetriesADecoderThatCannotStart(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	dec.fail = errors.New("no ffmpeg")
	ctx := t.Context()
	go RunTile(ctx, 0, "rtsp://cam", rec, tileOpts(dec))
	waitFor(t, "retries", func() bool { return dec.startCount() >= 3 })
}

func TestTileStopsWithItsContext(t *testing.T) {
	dec, rec := newFakeDecoders(), newRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { RunTile(ctx, 0, "rtsp://cam", rec, tileOpts(dec)); close(done) }()
	dec.next(t)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunTile kept running after its context ended")
	}
}
