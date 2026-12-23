// Package rtsptunnel lets a TV play a go2rtc stream over RTSP through tvlive: what the TV
// sends is read one unit at a time (an interleaved "$" frame, or a request), and requests
// are pinned to the one stream the TV was allowed (any URL it names is replaced by it),
// limited to the methods that play (go2rtc's RTSP port also takes ANNOUNCE/RECORD, which
// publish a stream), and given go2rtc's credentials when it has some.
package rtsptunnel

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// allowed: the methods a player needs.
var allowed = map[string]bool{"OPTIONS": true, "DESCRIBE": true, "SETUP": true, "PLAY": true, "PAUSE": true,
	"TEARDOWN": true, "GET_PARAMETER": true}

const (
	maxHeader = 16 << 10 // a request's header block
	maxBody   = 64 << 10 // a request's body (GET_PARAMETER's, at most a few bytes)
)

// Rewriter rewrites what a TV sends towards go2rtc. Target is the authorized stream
// ("rtsp://go2rtc:8554/tvlive_ch_7"); User and Pass, when set, go2rtc's RTSP credentials.
type Rewriter struct {
	Target     string
	User, Pass string
}

// Next reads one unit from the TV: out is what goes to go2rtc (a frame byte-exact, or the
// rewritten request), deny the answer to send back to the TV instead (a refused method).
// err is io.EOF at a clean end.
func (rw *Rewriter) Next(r *bufio.Reader) (out, deny []byte, err error) {
	first, err := r.Peek(1)
	if err != nil {
		return nil, nil, err
	}
	if first[0] == '$' {
		head := make([]byte, 4)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, nil, unexpected(err)
		}
		n := int(head[2])<<8 | int(head[3])
		frame := make([]byte, 4+n)
		copy(frame, head)
		if _, err := io.ReadFull(r, frame[4:]); err != nil {
			return nil, nil, unexpected(err)
		}
		return frame, nil, nil
	}
	lines, err := readHeader(r)
	if err != nil {
		return nil, nil, err
	}
	parts := strings.Fields(lines[0])
	if len(parts) != 3 || !strings.HasPrefix(parts[2], "RTSP/") {
		return nil, nil, fmt.Errorf("rtsp: bad request line %q", lines[0])
	}
	method, uri := parts[0], parts[1]
	length, cseq := 0, ""
	var headers []string
	for _, l := range lines[1:] {
		name, value, _ := strings.Cut(l, ":")
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "content-length":
			if length, err = strconv.Atoi(value); err != nil || length < 0 || length > maxBody {
				return nil, nil, fmt.Errorf("rtsp: bad Content-Length %q", value)
			}
		case "cseq":
			cseq = value
		case "authorization", "proxy-authorization":
			continue // the TV's own never reaches go2rtc
		}
		headers = append(headers, l)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, nil, unexpected(err)
	}
	if !allowed[method] {
		return nil, []byte("RTSP/1.0 405 Method Not Allowed\r\nCSeq: " + cseq + "\r\nAllow: OPTIONS, DESCRIBE, SETUP, PLAY, PAUSE, TEARDOWN, GET_PARAMETER\r\n\r\n"), nil
	}
	var b bytes.Buffer
	b.WriteString(method + " " + rw.url(uri) + " " + parts[2] + "\r\n")
	for _, h := range headers {
		b.WriteString(h + "\r\n")
	}
	if rw.User != "" {
		b.WriteString("Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(rw.User+":"+rw.Pass)) + "\r\n")
	}
	b.WriteString("\r\n")
	b.Write(body)
	return b.Bytes(), nil, nil
}

// url is the authorized stream in place of uri, with uri's track suffix ("/trackID=1"); "*"
// stays.
func (rw *Rewriter) url(uri string) string {
	if uri == "*" {
		return uri
	}
	if i := strings.LastIndex(uri, "/"); i >= 0 && strings.HasPrefix(strings.ToLower(uri[i+1:]), "trackid=") {
		return rw.Target + uri[i:]
	}
	return rw.Target
}

// readHeader reads a request's lines up to the blank line (without line ends).
func readHeader(r *bufio.Reader) ([]string, error) {
	var lines []string
	total := 0
	for {
		// ReadSlice: a line longer than the reader's buffer is refused, never read whole.
		raw, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			return nil, errors.New("rtsp: header line too long")
		}
		total += len(raw)
		if total > maxHeader {
			return nil, errors.New("rtsp: header block too large")
		}
		if err != nil {
			if len(lines) == 0 && len(raw) == 0 {
				return nil, err
			}
			return nil, unexpected(err)
		}
		line := strings.TrimRight(string(raw), "\r\n")
		if line == "" {
			if len(lines) == 0 {
				continue // stray blank lines between requests
			}
			return lines, nil
		}
		lines = append(lines, line)
	}
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
