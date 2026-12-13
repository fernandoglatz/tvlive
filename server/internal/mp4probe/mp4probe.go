// Package mp4probe reads what a movie file is (video codec, picture size, length) from
// its MP4 index (the moov box), with one or two small Range requests: enough to decide
// how to play it without opening it as a stream.
package mp4probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Info is what the index says. Codec: "h264", "hevc", or the sample entry's fourcc.
type Info struct {
	Codec         string
	Width, Height int
	Length        float64 // seconds
}

// ErrUnknown: the file is not an MP4 this package can read (an MKV, AVI…).
var ErrUnknown = errors.New("mp4probe: not a readable MP4")

const (
	headBytes  = 512 << 10 // the first read
	indexBytes = 8 << 20   // the most read of an index found after the media
)

// Probe reads url's MP4 index: the head of the file, and, when the index comes after the
// media, the index itself. Network failures and refusals are errors (worth retrying);
// ErrUnknown means the file is not an MP4.
func Probe(ctx context.Context, client *http.Client, url string) (Info, error) {
	head, total, err := fetch(ctx, client, url, 0, headBytes)
	if err != nil {
		return Info{}, err
	}
	at := 0
	for at+8 <= len(head) {
		size, typ, hdr := boxHeader(head[at:])
		if size == 0 && typ == "" {
			break
		}
		if at == 0 && typ != "ftyp" && typ != "moov" && typ != "free" && typ != "mdat" {
			return Info{}, ErrUnknown
		}
		if typ == "moov" {
			end := at + size
			if size == 0 || end > len(head) {
				end = len(head) // a long index cut by the read: its start is what matters
			}
			return parseMoov(head[at+hdr : end])
		}
		if size == 0 { // to the end of the file
			break
		}
		if at+size > len(head) {
			// The index lies after this box (the media): read it from there.
			off := int64(at) + int64(size)
			if total > 0 && off >= total {
				break
			}
			tail, _, err := fetch(ctx, client, url, off, indexBytes)
			if err != nil {
				return Info{}, err
			}
			return findMoov(tail)
		}
		at += size
	}
	return Info{}, ErrUnknown
}

// findMoov parses the first moov among the boxes of buf.
func findMoov(buf []byte) (Info, error) {
	at := 0
	for at+8 <= len(buf) {
		size, typ, hdr := boxHeader(buf[at:])
		if typ == "moov" {
			end := at + size
			if size == 0 || end > len(buf) {
				end = len(buf)
			}
			return parseMoov(buf[at+hdr : end])
		}
		if size <= 0 {
			break
		}
		at += size
	}
	return Info{}, ErrUnknown
}

// boxHeader reads a box's size (0: to the end), type and header length (8 or 16).
func boxHeader(b []byte) (int, string, int) {
	if len(b) < 8 {
		return 0, "", 0
	}
	size := int(binary.BigEndian.Uint32(b))
	typ := string(b[4:8])
	if size == 1 && len(b) >= 16 {
		big := binary.BigEndian.Uint64(b[8:16])
		if big > 1<<40 {
			return 0, typ, 16
		}
		return int(big), typ, 16
	}
	if size != 0 && size < 8 {
		return 0, "", 0
	}
	return size, typ, 8
}

// children calls fn for each box inside b (stops at a truncated one).
func children(b []byte, fn func(typ string, body []byte)) {
	at := 0
	for at+8 <= len(b) {
		size, typ, hdr := boxHeader(b[at:])
		if typ == "" {
			return
		}
		end := at + size
		if size == 0 || end > len(b) {
			end = len(b)
		}
		fn(typ, b[at+hdr:end])
		if size == 0 || at+size > len(b) {
			return
		}
		at += size
	}
}

func parseMoov(moov []byte) (Info, error) {
	var info Info
	found := false
	children(moov, func(typ string, body []byte) {
		switch typ {
		case "mvhd":
			info.Length = mvhdLength(body)
		case "trak":
			if found {
				return
			}
			if codec, w, h, ok := videoTrak(body); ok {
				info.Codec, info.Width, info.Height, found = codec, w, h, true
			}
		}
	})
	if !found {
		return Info{}, ErrUnknown
	}
	return info, nil
}

func mvhdLength(b []byte) float64 {
	if len(b) < 4 {
		return 0
	}
	if b[0] == 1 && len(b) >= 32 { // version 1: 64-bit times
		scale := binary.BigEndian.Uint32(b[20:24])
		dur := binary.BigEndian.Uint64(b[24:32])
		if scale > 0 {
			return float64(dur) / float64(scale)
		}
		return 0
	}
	if len(b) < 20 {
		return 0
	}
	scale := binary.BigEndian.Uint32(b[12:16])
	dur := binary.BigEndian.Uint32(b[16:20])
	if scale == 0 {
		return 0
	}
	return float64(dur) / float64(scale)
}

// videoTrak reads a trak: its first sample entry when the track is video.
func videoTrak(trak []byte) (string, int, int, bool) {
	var codec string
	var w, h int
	video := false
	children(trak, func(typ string, mdia []byte) {
		if typ != "mdia" {
			return
		}
		children(mdia, func(typ string, body []byte) {
			switch typ {
			case "hdlr":
				video = len(body) >= 12 && string(body[8:12]) == "vide"
			case "minf":
				children(body, func(typ string, stbl []byte) {
					if typ != "stbl" {
						return
					}
					children(stbl, func(typ string, stsd []byte) {
						if typ != "stsd" || len(stsd) < 8+8 {
							return
						}
						size, entry, _ := boxHeader(stsd[8:])
						if entry == "" || size < 8 {
							return
						}
						codec = entry
						e := stsd[16:]
						if len(e) >= 28 {
							w = int(binary.BigEndian.Uint16(e[24:26]))
							h = int(binary.BigEndian.Uint16(e[26:28]))
						}
					})
				})
			}
		})
	})
	if !video || codec == "" {
		return "", 0, 0, false
	}
	switch codec {
	case "avc1", "avc3":
		codec = "h264"
	case "hvc1", "hev1":
		codec = "hevc"
	}
	return codec, w, h, true
}

// fetch reads up to n bytes of url from off (a Range request); total is the file's size
// when the server says it (-1 otherwise). A server that ignores Range still answers its
// first n bytes, which only works for off 0.
func fetch(ctx context.Context, client *http.Client, url string, off int64, n int) ([]byte, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(off+int64(n)-1, 10))
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent:
	case resp.StatusCode == http.StatusOK && off == 0:
	default:
		return nil, 0, fmt.Errorf("mp4probe: HTTP %d", resp.StatusCode)
	}
	total := int64(-1)
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if i := strings.LastIndex(cr, "/"); i >= 0 {
			if v, err := strconv.ParseInt(cr[i+1:], 10, 64); err == nil {
				total = v
			}
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(n)))
	if err != nil && len(body) == 0 {
		return nil, 0, err
	}
	return body, total, nil
}
