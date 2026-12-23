package rtsptunnel

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"io"
	"strings"
	"testing"
)

const target = "rtsp://go2rtc:8554/tvlive_ch_7"

func next(t *testing.T, rw *Rewriter, in string) (string, string) {
	t.Helper()
	out, deny, err := rw.Next(bufio.NewReader(strings.NewReader(in)))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return string(out), string(deny)
}

func TestDescribeForAnotherStreamIsPinnedToTheAuthorizedOne(t *testing.T) {
	rw := &Rewriter{Target: target}
	out, deny := next(t, rw, "DESCRIBE rtsp://127.0.0.1:40123/live RTSP/1.0\r\nCSeq: 2\r\nAccept: application/sdp\r\n\r\n")
	if deny != "" {
		t.Fatalf("denied: %q", deny)
	}
	if !strings.HasPrefix(out, "DESCRIBE "+target+" RTSP/1.0\r\n") || !strings.Contains(out, "CSeq: 2\r\n") || !strings.HasSuffix(out, "\r\n\r\n") {
		t.Fatalf("out = %q", out)
	}
	out, _ = next(t, rw, "DESCRIBE rtsp://go2rtc:8554/cam01_sd RTSP/1.0\r\nCSeq: 3\r\n\r\n")
	if !strings.HasPrefix(out, "DESCRIBE "+target+" ") {
		t.Fatalf("another stream reached go2rtc: %q", out)
	}
}

func TestSetupKeepsTheTrackSuffix(t *testing.T) {
	rw := &Rewriter{Target: target}
	out, _ := next(t, rw, "SETUP rtsp://127.0.0.1:40123/live/trackID=1 RTSP/1.0\r\nCSeq: 4\r\nTransport: RTP/AVP/TCP;unicast;interleaved=2-3\r\n\r\n")
	if !strings.HasPrefix(out, "SETUP "+target+"/trackID=1 RTSP/1.0\r\n") || !strings.Contains(out, "interleaved=2-3") {
		t.Fatalf("out = %q", out)
	}
	out, _ = next(t, rw, "OPTIONS * RTSP/1.0\r\nCSeq: 1\r\n\r\n")
	if !strings.HasPrefix(out, "OPTIONS * RTSP/1.0\r\n") {
		t.Fatalf("out = %q", out)
	}
}

func TestPublishingAndOtherMethodsAreRefused(t *testing.T) {
	for _, m := range []string{"ANNOUNCE", "RECORD", "SET_PARAMETER", "REDIRECT", "FOO"} {
		rw := &Rewriter{Target: target}
		out, deny := next(t, rw, m+" rtsp://x/y RTSP/1.0\r\nCSeq: 9\r\nContent-Length: 3\r\n\r\nabc")
		if out != "" || !strings.HasPrefix(deny, "RTSP/1.0 405 Method Not Allowed\r\n") || !strings.Contains(deny, "CSeq: 9\r\n") {
			t.Fatalf("%s: out=%q deny=%q", m, out, deny)
		}
	}
}

func TestInterleavedFramesAndBodiesPassByteExact(t *testing.T) {
	frame := []byte{'$', 1, 0, 4, 0xde, 0xad, 0xbe, 0xef}
	req := "GET_PARAMETER rtsp://127.0.0.1:1/live RTSP/1.0\r\nCSeq: 5\r\nContent-Length: 6\r\n\r\nping\r\n"
	r := bufio.NewReader(io.MultiReader(bytes.NewReader(frame), strings.NewReader(req), bytes.NewReader(frame)))
	rw := &Rewriter{Target: target}
	out, _, err := rw.Next(r)
	if err != nil || !bytes.Equal(out, frame) {
		t.Fatalf("frame: %v %x", err, out)
	}
	out, _, err = rw.Next(r)
	if err != nil || !strings.HasSuffix(string(out), "\r\n\r\nping\r\n") {
		t.Fatalf("body: %v %q", err, out)
	}
	out, _, err = rw.Next(r)
	if err != nil || !bytes.Equal(out, frame) {
		t.Fatalf("frame after body: %v %x", err, out)
	}
	if _, _, err = rw.Next(r); err != io.EOF {
		t.Fatalf("end: %v", err)
	}
}

func TestCredentialsAreAddedOnlyWhenSet(t *testing.T) {
	out, _ := next(t, &Rewriter{Target: target}, "PLAY rtsp://a/live RTSP/1.0\r\nCSeq: 6\r\nAuthorization: Basic Zm9vOmJhcg==\r\n\r\n")
	if strings.Contains(out, "Authorization") {
		t.Fatalf("the TV's own Authorization must not pass: %q", out)
	}
	out, _ = next(t, &Rewriter{Target: target, User: "u", Pass: "p"}, "PLAY rtsp://a/live RTSP/1.0\r\nCSeq: 6\r\n\r\n")
	if !strings.Contains(out, "Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte("u:p"))+"\r\n") {
		t.Fatalf("out = %q", out)
	}
}

func TestOversizedOrBrokenRequestsFail(t *testing.T) {
	rw := &Rewriter{Target: target}
	if _, _, err := rw.Next(bufio.NewReader(strings.NewReader("DESCRIBE\r\n\r\n"))); err == nil {
		t.Fatal("a request line without URL and version must fail")
	}
	if _, _, err := rw.Next(bufio.NewReader(strings.NewReader("PLAY rtsp://a/b RTSP/1.0\r\nContent-Length: 99999999\r\n\r\n"))); err == nil {
		t.Fatal("a huge body must fail")
	}
	if _, _, err := rw.Next(bufio.NewReader(strings.NewReader("PLAY rtsp://a/b RTSP/1.0\r\n" + strings.Repeat("X-Pad: aaaaaaaaaa\r\n", 2000) + "\r\n"))); err == nil {
		t.Fatal("a huge header block must fail")
	}
	// One endless line: refused once it outgrows the reader's buffer, not read whole first.
	long := &endless{}
	if _, _, err := rw.Next(bufio.NewReaderSize(long, 4096)); err == nil {
		t.Fatal("an endless header line must fail")
	}
	if long.read > 64<<10 {
		t.Fatalf("read %d bytes of one line before refusing it", long.read)
	}
}

// endless is a request line that never ends.
type endless struct{ read int }

func (e *endless) Read(b []byte) (int, error) {
	if e.read == 0 && len(b) > 5 {
		e.read = copy(b, "PLAY ")
		return e.read, nil
	}
	for i := range b {
		b[i] = 'a'
	}
	e.read += len(b)
	return len(b), nil
}
