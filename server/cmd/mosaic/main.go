// Command mosaic composes camera streams into one grid and publishes it, for go2rtc's
// exec: source (exec:mosaic -out {output} -in <rtsp> ...). The grid starts black at once
// and each camera appears as soon as it has a frame; a camera that stalls only blacks
// its own cell. Each camera has its own ffmpeg decoder, one ffmpeg encodes the grid.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"fernandoglatz/tvlive/internal/mosaic"
)

type config struct {
	out, ffmpeg      string
	inputs           []string
	layout           mosaic.Layout
	fps              int
	firstWait, stale time.Duration
}

func parseArgs(args []string) (config, error) {
	var c config
	fs := flag.NewFlagSet("mosaic", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&c.out, "out", "", "where to publish the grid (go2rtc's {output})")
	fs.Func("in", "a camera stream, once per cell, left to right, top to bottom", func(s string) error {
		c.inputs = append(c.inputs, s)
		return nil
	})
	cols := fs.Int("cols", 3, "cells per row")
	tile := fs.String("tile", "640x360", "cell size")
	fs.IntVar(&c.fps, "fps", 10, "frames per second")
	fs.StringVar(&c.ffmpeg, "ffmpeg", "ffmpeg", "ffmpeg binary")
	fs.DurationVar(&c.firstWait, "first", 15*time.Second, "wait for a camera's first frame")
	fs.DurationVar(&c.stale, "stale", 5*time.Second, "wait for each later frame")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	w, h, err := mosaic.ParseSize(*tile)
	switch {
	case err != nil:
		return c, err
	case fs.NArg() > 0:
		return c, fmt.Errorf("unexpected arguments %q", fs.Args())
	case c.out == "":
		return c, errors.New("-out is required")
	case len(c.inputs) == 0:
		return c, errors.New("at least one -in is required")
	case *cols <= 0 || c.fps <= 0 || c.firstWait <= 0 || c.stale <= 0:
		return c, errors.New("-cols, -fps, -first and -stale must be positive")
	}
	c.layout = mosaic.Layout{Cols: *cols, Rows: (len(c.inputs) + *cols - 1) / *cols, TileW: w, TileH: h}
	if !c.layout.Valid() {
		return c, fmt.Errorf("tile %dx%d: width and height must be even", w, h)
	}
	return c, nil
}

func main() {
	log.SetFlags(0)
	c, err := parseArgs(os.Args[1:])
	if err != nil {
		log.Fatalf("mosaic: %v", err)
	}
	// go2rtc stops an exec source with a signal when nobody watches.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, c); err != nil {
		log.Fatalf("mosaic: %v", err)
	}
}

// run publishes the grid until ctx ends (nil) or the encoder fails.
func run(ctx context.Context, c config) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	enc := exec.Command(c.ffmpeg, mosaic.EncoderArgs(c.layout, c.fps, c.out)...)
	enc.Stderr, enc.SysProcAttr = os.Stderr, dieWithParent()
	in, err := enc.StdinPipe()
	if err != nil {
		return err
	}
	if err := enc.Start(); err != nil {
		return fmt.Errorf("encoder: %w", err)
	}
	canvas := mosaic.NewCanvas(c.layout)
	opts := mosaic.TileOptions{Start: decoder(c), FrameBytes: c.layout.TileBytes(),
		FirstWait: c.firstWait, Stale: c.stale, Backoff: 2 * time.Second}
	var tiles sync.WaitGroup
	for i, url := range c.inputs {
		tiles.Go(func() { mosaic.RunTile(ctx, i, url, canvas, opts) })
	}
	err = mosaic.Compose(ctx, canvas, in, c.fps)
	cancel() // stops the decoders
	in.Close()
	tiles.Wait()
	done := make(chan error, 1)
	go func() { done <- enc.Wait() }()
	select {
	case werr := <-done:
		if err == nil && ctx.Err() == nil {
			err = werr
		}
	case <-time.After(3 * time.Second):
		enc.Process.Kill()
		<-done
	}
	if err != nil {
		return fmt.Errorf("encoder: %w", err)
	}
	return nil
}

// decoder starts one ffmpeg per camera; ending its context (or Close) kills it.
func decoder(c config) func(ctx context.Context, url string) (io.ReadCloser, error) {
	return func(ctx context.Context, url string) (io.ReadCloser, error) {
		cmd := exec.CommandContext(ctx, c.ffmpeg, mosaic.DecoderArgs(url, c.layout, c.fps)...)
		cmd.Stderr, cmd.SysProcAttr = os.Stderr, dieWithParent()
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return &process{ReadCloser: out, cmd: cmd}, nil
	}
}

// process is a decoder's stdout; Close kills the decoder and reaps it.
type process struct {
	io.ReadCloser
	cmd  *exec.Cmd
	once sync.Once
}

func (p *process) Close() error {
	p.once.Do(func() {
		p.cmd.Process.Kill()
		p.cmd.Wait()
	})
	return nil
}
