package mosaic

import (
	"context"
	"io"
	"time"
)

// Compose writes the canvas to out (the encoder's input) fps times a second, the first
// time at once, so the grid starts before any camera has a frame. It returns when ctx
// ends (nil) or a write fails (the encoder is gone).
func Compose(ctx context.Context, c *Canvas, out io.Writer, fps int) error {
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()
	var frame []byte
	for {
		frame = c.Snapshot(frame)
		if _, err := out.Write(frame); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
