package mp4probe

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func box(typ string, payload ...[]byte) []byte {
	n := 8
	for _, p := range payload {
		n += len(p)
	}
	out := make([]byte, 8, n)
	binary.BigEndian.PutUint32(out, uint32(n))
	copy(out[4:], typ)
	for _, p := range payload {
		out = append(out, p...)
	}
	return out
}

func u32(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
func u16(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }

// mvhd version 0: flags, times, timescale, duration.
func mvhd(timescale, duration uint32) []byte {
	return box("mvhd", u32(0), u32(0), u32(0), u32(timescale), u32(duration), make([]byte, 80))
}

func trak(handler, entry string, w, h uint16) []byte {
	hdlr := box("hdlr", u32(0), u32(0), []byte(handler), make([]byte, 12), []byte{0})
	var stsdEntry []byte
	if handler == "vide" {
		stsdEntry = box(entry, make([]byte, 6), u16(1), make([]byte, 16), u16(w), u16(h), make([]byte, 50))
	} else {
		stsdEntry = box(entry, make([]byte, 6), u16(1), make([]byte, 20))
	}
	stsd := box("stsd", u32(0), u32(1), stsdEntry)
	stbl := box("stbl", stsd, box("stts", u32(0), u32(0)))
	return box("trak", box("tkhd", make([]byte, 84)), box("mdia", box("mdhd", make([]byte, 24)), hdlr, box("minf", stbl)))
}

func movie(codec string, w, h uint16, moovFirst bool, mdatSize int) []byte {
	moov := box("moov", mvhd(1000, 4580000), trak("soun", "mp4a", 0, 0), trak("vide", codec, w, h))
	mdat := box("mdat", make([]byte, mdatSize))
	ftyp := box("ftyp", []byte("isom"), u32(0x200), []byte("isomiso2avc1mp41"))
	if moovFirst {
		return append(append(ftyp, moov...), mdat...)
	}
	return append(append(ftyp, mdat...), moov...)
}

// serve answers Range requests like a provider, counting them.
func serve(t *testing.T, body []byte, ranges *[]string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rg := r.Header.Get("Range")
		*ranges = append(*ranges, rg)
		var from, to int
		if _, err := fmt.Sscanf(rg, "bytes=%d-%d", &from, &to); err != nil {
			w.Write(body)
			return
		}
		if to >= len(body) {
			to = len(body) - 1
		}
		w.Header().Set("Content-Range", "bytes "+strconv.Itoa(from)+"-"+strconv.Itoa(to)+"/"+strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(body[from : to+1])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProbeReadsCodecSizeAndLengthWithTheIndexFirst(t *testing.T) {
	var ranges []string
	srv := serve(t, movie("avc1", 1920, 1080, true, 3<<20), &ranges)
	got, err := Probe(context.Background(), srv.Client(), srv.URL+"/movie.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if got != (Info{Codec: "h264", Width: 1920, Height: 1080, Length: 4580}) {
		t.Errorf("info = %+v", got)
	}
	if len(ranges) != 1 {
		t.Errorf("requests = %q, want one small read", ranges)
	}
}

func TestProbeFindsTheIndexAfterTheMedia(t *testing.T) {
	var ranges []string
	srv := serve(t, movie("hvc1", 3840, 2160, false, 5<<20), &ranges)
	got, err := Probe(context.Background(), srv.Client(), srv.URL+"/m.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if got.Codec != "hevc" || got.Width != 3840 || got.Length != 4580 {
		t.Errorf("info = %+v", got)
	}
	if len(ranges) != 2 || !strings.HasPrefix(ranges[1], "bytes=5") {
		t.Errorf("requests = %q, want the head, then the index after the media", ranges)
	}
}

func TestProbeTellsUnknownFiles(t *testing.T) {
	var ranges []string
	mkv := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, make([]byte, 2000)...)
	srv := serve(t, mkv, &ranges)
	if _, err := Probe(context.Background(), srv.Client(), srv.URL+"/m.mkv"); err != ErrUnknown {
		t.Errorf("mkv = %v, want ErrUnknown", err)
	}
	fake := movie("xyz1", 640, 360, true, 10)
	srv2 := serve(t, fake, &ranges)
	got, err := Probe(context.Background(), srv2.Client(), srv2.URL+"/m.mp4")
	if err != nil || got.Codec != "xyz1" {
		t.Errorf("other codec = %+v %v (named by its fourcc)", got, err)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 503) }))
	defer down.Close()
	if _, err := Probe(context.Background(), down.Client(), down.URL+"/m.mp4"); err == nil || err == ErrUnknown {
		t.Errorf("a failing provider = %v, want an error (not ErrUnknown: try again later)", err)
	}
}
