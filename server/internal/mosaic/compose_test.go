package mosaic

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// frameWriter counts the whole frames written to it and keeps the last one.
type frameWriter struct {
	mu     sync.Mutex
	size   int
	frames int
	last   []byte
	fail   error
	first  chan struct{}
}

func (w *frameWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail != nil {
		return 0, w.fail
	}
	if len(p) != w.size {
		return 0, errors.New("not one whole frame per write")
	}
	w.frames++
	w.last = append(w.last[:0], p...)
	if w.frames == 1 {
		close(w.first)
	}
	return len(p), nil
}

func (w *frameWriter) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frames
}

func TestComposeStartsAtOnceWithABlackCanvas(t *testing.T) {
	c := NewCanvas(small)
	w := &frameWriter{size: small.FrameBytes(), first: make(chan struct{})}
	ctx := t.Context()
	go Compose(ctx, c, w, 10)
	select {
	case <-w.first:
	case <-time.After(50 * time.Millisecond):
		t.Fatal("no frame at once: the mosaic must not wait for its cameras")
	}
	w.mu.Lock()
	black := slices.Equal(w.last, NewCanvas(small).Snapshot(nil))
	w.mu.Unlock()
	if !black {
		t.Error("the first frame should be the black canvas")
	}
}

func TestComposeKeepsTheFrameRateAndShowsNewTiles(t *testing.T) {
	c := NewCanvas(small)
	w := &frameWriter{size: small.FrameBytes(), first: make(chan struct{})}
	ctx := t.Context()
	go Compose(ctx, c, w, 50) // every 20 ms
	<-w.first
	c.Put(0, tileFrame(small, 200, 128, 128))
	time.Sleep(210 * time.Millisecond)
	n := w.count()
	if n < 7 || n > 13 {
		t.Errorf("%d frames in ~210 ms at 50 fps", n)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last[0] != 200 {
		t.Error("a tile put meanwhile is not in the latest frame")
	}
}

func TestComposeEndsWhenTheEncoderGoesAway(t *testing.T) {
	c := NewCanvas(small)
	w := &frameWriter{size: small.FrameBytes(), first: make(chan struct{}), fail: errors.New("broken pipe")}
	err := Compose(context.Background(), c, w, 10)
	if err == nil {
		t.Error("a failed write must end the mosaic (go2rtc starts it again on demand)")
	}
}

func TestComposeEndsWithItsContext(t *testing.T) {
	c := NewCanvas(small)
	w := &frameWriter{size: small.FrameBytes(), first: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- Compose(ctx, c, w, 10) }()
	<-w.first
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("err = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Compose kept running after its context ended")
	}
}
