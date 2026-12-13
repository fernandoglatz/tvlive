package mosaic

import (
	"fmt"
	"strconv"
	"strings"
)

// DecoderArgs are the ffmpeg arguments that turn one camera (an RTSP restream) into raw
// yuv420p tile frames on stdout, at the mosaic's rate and the tile's size.
func DecoderArgs(url string, l Layout, fps int) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-fflags", "nobuffer", "-flags", "low_delay", "-analyzeduration", "0", "-probesize", "32768",
		// One thread each: nine small pictures in nine processes; thread pools only add
		// overhead (measured 2026-12-05: ~1.5 cores with them).
		"-threads", "1", "-rtsp_transport", "tcp", "-i", url,
		"-an", "-filter_threads", "1",
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d,setsar=1", fps, l.TileW, l.TileH),
		"-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1",
	}
}

// EncoderArgs are the ffmpeg arguments that read the raw canvas on stdin and publish it
// as H.264 to out (go2rtc's {output}).
func EncoderArgs(l Layout, fps int, out string) []string {
	w, h := l.Size()
	return []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", fmt.Sprintf("%dx%d", w, h), "-r", strconv.Itoa(fps), "-i", "pipe:0",
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-g", strconv.Itoa(2 * fps),
		"-pix_fmt", "yuv420p",
		"-rtsp_transport", "tcp", "-f", "rtsp", out,
	}
}

// ParseSize reads "WxH" (both positive).
func ParseSize(s string) (w, h int, err error) {
	ws, hs, ok := strings.Cut(s, "x")
	if ok {
		w, err = strconv.Atoi(ws)
		if err == nil {
			h, err = strconv.Atoi(hs)
		}
	}
	if !ok || err != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("size %q: want WxH, e.g. 640x360", s)
	}
	return w, h, nil
}
