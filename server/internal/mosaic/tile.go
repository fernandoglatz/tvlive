package mosaic

import (
	"context"
	"io"
	"log"
	"time"
)

// Cell is where a tile's frames go (a Canvas).
type Cell interface {
	Put(tile int, frame []byte) error
	Clear(tile int)
}

// TileOptions drive one tile's decoder.
type TileOptions struct {
	// Start runs a decoder for url that writes raw tile frames to the returned reader;
	// ending ctx must stop it (and its reader).
	Start func(ctx context.Context, url string) (io.ReadCloser, error)
	// FrameBytes is one tile frame (Layout.TileBytes).
	FrameBytes int
	// FirstWait bounds the wait for a decoder's first frame (camera connection and a
	// keyframe); Stale, the wait for every later one. Past them the decoder is killed,
	// the tile goes black and a new decoder starts after Backoff.
	FirstWait, Stale, Backoff time.Duration
}

// RunTile keeps cell tile showing the camera at url until ctx ends: it starts a decoder,
// puts each frame it reads, and starts a new one when the decoder ends or stalls (the
// tile black meanwhile).
func RunTile(ctx context.Context, tile int, url string, cell Cell, o TileOptions) {
	for ctx.Err() == nil {
		err := runDecoder(ctx, tile, url, cell, o)
		cell.Clear(tile)
		if ctx.Err() != nil {
			return
		}
		log.Printf("mosaic: tile %d (%s): %v; starting it again", tile, url, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(o.Backoff):
		}
	}
}

// runDecoder runs one decoder until it ends, stalls or ctx ends; it says why it stopped.
func runDecoder(ctx context.Context, tile int, url string, cell Cell, o TileOptions) error {
	dctx, kill := context.WithCancel(ctx)
	defer kill()
	r, err := o.Start(dctx, url)
	if err != nil {
		return err
	}
	defer r.Close()

	frames, failed := make(chan []byte), make(chan error, 1)
	go func() {
		// Two buffers in turn: the channel is unbuffered, so while one frame is being
		// put the next is read into the other (no garbage: 90 frames of 345 KB a second).
		bufs := [2][]byte{make([]byte, o.FrameBytes), make([]byte, o.FrameBytes)}
		for n := 0; ; n++ {
			f := bufs[n%2]
			if _, err := io.ReadFull(r, f); err != nil {
				failed <- err
				return
			}
			select {
			case frames <- f:
			case <-dctx.Done():
				return
			}
		}
	}()

	wait := time.NewTimer(o.FirstWait)
	defer wait.Stop()
	for {
		select {
		case f := <-frames:
			if err := cell.Put(tile, f); err != nil {
				return err
			}
			wait.Reset(o.Stale)
		case err := <-failed:
			return err
		case <-wait.C:
			return errStalled
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type stalledError struct{}

func (stalledError) Error() string { return "no frame in time (stalled)" }

var errStalled error = stalledError{}
