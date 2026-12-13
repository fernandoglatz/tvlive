package mosaic

import (
	"strings"
	"testing"
)

var grid = Layout{Cols: 3, Rows: 3, TileW: 640, TileH: 360}

func TestDecoderArgsOutputRawTilesAtTheMosaicRate(t *testing.T) {
	got := strings.Join(DecoderArgs("rtsp://127.0.0.1:8554/cam01_sd?video", grid, 10), " ")
	for _, want := range []string{
		"-threads 1 -rtsp_transport tcp -i rtsp://127.0.0.1:8554/cam01_sd?video", // small pictures: no thread pools
		"-an",
		"-filter_threads 1",
		"-vf fps=10,scale=640:360,setsar=1",
		"-pix_fmt yuv420p -f rawvideo pipe:1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("decoder args %q lack %q", got, want)
		}
	}
}

func TestEncoderArgsReadTheCanvasAndPublishToGo2rtc(t *testing.T) {
	args := EncoderArgs(grid, 10, "rtsp://127.0.0.1:8554/abc")
	got := strings.Join(args, " ")
	for _, want := range []string{
		"-f rawvideo -pix_fmt yuv420p -s 1920x1080 -r 10 -i pipe:0",
		"-c:v libx264 -preset ultrafast -tune zerolatency -g 20",
		"-rtsp_transport tcp -f rtsp rtsp://127.0.0.1:8554/abc",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("encoder args %q lack %q", got, want)
		}
	}
	if args[len(args)-1] != "rtsp://127.0.0.1:8554/abc" {
		t.Errorf("the output must come last: %q", args)
	}
}

func TestParseSize(t *testing.T) {
	if w, h, err := ParseSize("640x360"); err != nil || w != 640 || h != 360 {
		t.Errorf("640x360 = %d %d %v", w, h, err)
	}
	for _, bad := range []string{"", "640", "x360", "640x", "axb", "0x360", "-2x4"} {
		if _, _, err := ParseSize(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}
