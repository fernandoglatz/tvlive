// Package mosaic composes camera streams into one grid picture that starts at once:
// every camera is decoded on its own and drawn into its cell whenever it has a frame,
// while the grid goes out at a fixed rate, black where a camera has nothing yet. (An
// ffmpeg xstack waits for every input before its first frame, and one stalled camera
// stops the whole grid.)
package mosaic

import (
	"fmt"
	"sync"
)

// Layout is a grid of Cols x Rows cells of TileW x TileH pixels (both even: yuv420p).
type Layout struct {
	Cols, Rows, TileW, TileH int
}

// Valid tells whether the layout can hold yuv420p tiles.
func (l Layout) Valid() bool {
	return l.Cols > 0 && l.Rows > 0 && l.TileW > 0 && l.TileH > 0 && l.TileW%2 == 0 && l.TileH%2 == 0
}

// Size is the whole picture, in pixels.
func (l Layout) Size() (w, h int) { return l.Cols * l.TileW, l.Rows * l.TileH }

// Tiles is the number of cells.
func (l Layout) Tiles() int { return l.Cols * l.Rows }

// TileBytes is one yuv420p tile frame.
func (l Layout) TileBytes() int { return l.TileW * l.TileH * 3 / 2 }

// FrameBytes is one yuv420p picture.
func (l Layout) FrameBytes() int {
	w, h := l.Size()
	return w * h * 3 / 2
}

// Canvas is the grid picture (yuv420p: Y plane, then U, then V), safe for concurrent use.
type Canvas struct {
	l   Layout
	mu  sync.Mutex
	buf []byte
}

// Video-range black: no light, no colour.
const (
	blackY  = 16
	neutral = 128
)

// NewCanvas returns a black canvas for the layout (which must be Valid).
func NewCanvas(l Layout) *Canvas {
	c := &Canvas{l: l, buf: make([]byte, l.FrameBytes())}
	for i := range c.buf {
		c.buf[i] = neutral
	}
	w, h := l.Size()
	for i := range w * h {
		c.buf[i] = blackY
	}
	return c
}

// Put draws a yuv420p tile frame (Layout.TileBytes) into cell tile (0 = top left,
// row by row).
func (c *Canvas) Put(tile int, frame []byte) error {
	if tile < 0 || tile >= c.l.Tiles() {
		return fmt.Errorf("mosaic: no tile %d in %d", tile, c.l.Tiles())
	}
	if len(frame) != c.l.TileBytes() {
		return fmt.Errorf("mosaic: tile frame of %d bytes, want %d", len(frame), c.l.TileBytes())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.each(tile, func(dst []byte, plane, row int) {
		w := c.l.TileW >> min(plane, 1)
		src := c.planeStart(plane)
		copy(dst, frame[src+row*w:src+(row+1)*w])
	})
	return nil
}

// Clear paints cell tile black again (out of range: nothing).
func (c *Canvas) Clear(tile int) {
	if tile < 0 || tile >= c.l.Tiles() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.each(tile, func(dst []byte, plane, _ int) {
		v := byte(neutral)
		if plane == 0 {
			v = blackY
		}
		for i := range dst {
			dst[i] = v
		}
	})
}

// Snapshot copies the picture into buf (reused when it has the right size).
func (c *Canvas) Snapshot(buf []byte) []byte {
	if len(buf) != len(c.buf) {
		buf = make([]byte, len(c.buf))
	}
	c.mu.Lock()
	copy(buf, c.buf)
	c.mu.Unlock()
	return buf
}

// planeStart is where plane 0 (Y), 1 (U) or 2 (V) starts in a tile frame.
func (c *Canvas) planeStart(plane int) int {
	y := c.l.TileW * c.l.TileH
	return [3]int{0, y, y + y/4}[plane]
}

// each calls fn with the canvas bytes of every row of the cell, plane by plane.
func (c *Canvas) each(tile int, fn func(dst []byte, plane, row int)) {
	w, h := c.l.Size()
	col, row := tile%c.l.Cols, tile/c.l.Cols
	planeAt := [3]int{0, w * h, w*h + w*h/4}
	for plane := range 3 {
		shift := min(plane, 1) // chroma is half size both ways
		stride, tw, th := w>>shift, c.l.TileW>>shift, c.l.TileH>>shift
		x0, y0 := col*tw, row*th
		for r := range th {
			at := planeAt[plane] + (y0+r)*stride + x0
			fn(c.buf[at:at+tw], plane, r)
		}
	}
}
