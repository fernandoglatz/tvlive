package mosaic

import (
	"bytes"
	"testing"
)

// small: a 3x2 grid of 4x2 tiles (canvas 12x4), yuv420p.
var small = Layout{Cols: 3, Rows: 2, TileW: 4, TileH: 2}

// tileFrame is a yuv420p tile frame with every Y byte y, U byte u, V byte v.
func tileFrame(l Layout, y, u, v byte) []byte {
	n := l.TileW * l.TileH
	f := bytes.Repeat([]byte{y}, n)
	f = append(f, bytes.Repeat([]byte{u}, n/4)...)
	return append(f, bytes.Repeat([]byte{v}, n/4)...)
}

func TestLayoutSizes(t *testing.T) {
	l := Layout{Cols: 3, Rows: 3, TileW: 640, TileH: 360}
	if w, h := l.Size(); w != 1920 || h != 1080 {
		t.Errorf("Size = %dx%d", w, h)
	}
	if l.TileBytes() != 640*360*3/2 || l.FrameBytes() != 1920*1080*3/2 {
		t.Errorf("TileBytes %d FrameBytes %d", l.TileBytes(), l.FrameBytes())
	}
	for _, bad := range []Layout{{0, 3, 640, 360}, {3, 3, 641, 360}, {3, 3, 640, 361}, {3, -1, 640, 360}} {
		if bad.Valid() {
			t.Errorf("%+v should be invalid (odd or empty)", bad)
		}
	}
}

func TestNewCanvasIsBlack(t *testing.T) {
	c := NewCanvas(small)
	f := c.Snapshot(nil)
	if len(f) != small.FrameBytes() {
		t.Fatalf("frame %d bytes", len(f))
	}
	for i, b := range f {
		want := byte(128) // U, V: no colour
		if i < 12*4 {
			want = 16 // Y: video-range black
		}
		if b != want {
			t.Fatalf("byte %d = %d, want %d", i, b, want)
		}
	}
}

func TestPutPlacesATileInItsCell(t *testing.T) {
	c := NewCanvas(small)
	if err := c.Put(4, tileFrame(small, 200, 50, 60)); err != nil { // row 1, column 1
		t.Fatal(err)
	}
	f := c.Snapshot(nil)
	y, u, v := f[:48], f[48:60], f[60:72]
	for row := range 4 {
		for col := range 12 {
			want := byte(16)
			if row >= 2 && col >= 4 && col < 8 {
				want = 200
			}
			if got := y[row*12+col]; got != want {
				t.Errorf("Y(%d,%d) = %d, want %d", col, row, got, want)
			}
		}
	}
	for row := range 2 { // chroma planes are 6x2
		for col := range 6 {
			wantU, wantV := byte(128), byte(128)
			if row == 1 && col >= 2 && col < 4 {
				wantU, wantV = 50, 60
			}
			if u[row*6+col] != wantU || v[row*6+col] != wantV {
				t.Errorf("UV(%d,%d) = %d,%d, want %d,%d", col, row, u[row*6+col], v[row*6+col], wantU, wantV)
			}
		}
	}
	c.Clear(4)
	if !bytes.Equal(c.Snapshot(nil), NewCanvas(small).Snapshot(nil)) {
		t.Error("Clear did not bring the tile back to black")
	}
}

func TestPutRefusesWrongTilesAndSizes(t *testing.T) {
	c := NewCanvas(small)
	if err := c.Put(6, tileFrame(small, 1, 2, 3)); err == nil {
		t.Error("tile 6 of 6 should be refused")
	}
	if err := c.Put(-1, tileFrame(small, 1, 2, 3)); err == nil {
		t.Error("tile -1 should be refused")
	}
	if err := c.Put(0, []byte{1, 2, 3}); err == nil {
		t.Error("a short frame should be refused")
	}
	c.Clear(9) // out of range: nothing happens
	if !bytes.Equal(c.Snapshot(nil), NewCanvas(small).Snapshot(nil)) {
		t.Error("refused input changed the canvas")
	}
}

func TestSnapshotReusesTheBufferAndIsACopy(t *testing.T) {
	c := NewCanvas(small)
	buf := make([]byte, small.FrameBytes())
	got := c.Snapshot(buf)
	if &got[0] != &buf[0] {
		t.Error("a buffer of the right size should be reused")
	}
	c.Put(0, tileFrame(small, 99, 99, 99))
	if got[0] != 16 {
		t.Error("a snapshot changed after a later Put")
	}
}
