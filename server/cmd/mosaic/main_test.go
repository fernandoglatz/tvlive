package main

import (
	"strings"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/mosaic"
)

func cams(n int) []string {
	var args []string
	for i := range n {
		args = append(args, "-in", "rtsp://127.0.0.1:8554/cam0"+string(rune('1'+i))+"_sd?video")
	}
	return args
}

func TestParseArgsDefaultsToA3x3GridOf640x360At10fps(t *testing.T) {
	c, err := parseArgs(append(cams(9), "-out", "rtsp://127.0.0.1:8554/x"))
	if err != nil {
		t.Fatal(err)
	}
	if c.layout != (mosaic.Layout{Cols: 3, Rows: 3, TileW: 640, TileH: 360}) || c.fps != 10 || c.ffmpeg != "ffmpeg" ||
		c.out != "rtsp://127.0.0.1:8554/x" || len(c.inputs) != 9 || c.inputs[8] != "rtsp://127.0.0.1:8554/cam09_sd?video" ||
		c.firstWait != 15*time.Second || c.stale != 5*time.Second {
		t.Errorf("config = %+v", c)
	}
}

func TestParseArgsSizesTheGridToTheCameras(t *testing.T) {
	c, err := parseArgs(append(cams(4), "-out", "o", "-cols", "2", "-tile", "320x180", "-fps", "5", "-stale", "2s"))
	if err != nil {
		t.Fatal(err)
	}
	if c.layout != (mosaic.Layout{Cols: 2, Rows: 2, TileW: 320, TileH: 180}) || c.fps != 5 || c.stale != 2*time.Second {
		t.Errorf("config = %+v", c)
	}
	c, _ = parseArgs(append(cams(4), "-out", "o")) // 4 cameras in 3 columns: 2 rows
	if c.layout.Rows != 2 {
		t.Errorf("rows = %d", c.layout.Rows)
	}
}

func TestParseArgsRefusesWhatCannotWork(t *testing.T) {
	cases := map[string][]string{
		"no output":    cams(9),
		"no camera":    {"-out", "o"},
		"odd tile":     append(cams(9), "-out", "o", "-tile", "641x360"),
		"bad tile":     append(cams(9), "-out", "o", "-tile", "big"),
		"no fps":       append(cams(9), "-out", "o", "-fps", "0"),
		"no columns":   append(cams(9), "-out", "o", "-cols", "0"),
		"no stale":     append(cams(9), "-out", "o", "-stale", "0s"),
		"stray words":  append(cams(9), "-out", "o", "extra"),
		"unknown flag": append(cams(9), "-out", "o", "-what"),
	}
	for name, args := range cases {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("%s: %q accepted", name, strings.Join(args, " "))
		}
	}
}
