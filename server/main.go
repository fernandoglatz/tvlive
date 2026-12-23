// Command tvlive serves the shared TV channel list, TV pairing, the admin pages
// and the camera streams.
//
//	tvlive                          run the server
//	tvlive reset-password <e-mail>  give a built-in account a temporary password
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"fernandoglatz/tvlive/internal/alert"
	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/details"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/images"
	"fernandoglatz/tvlive/internal/introdb"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/sources"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/subtitles"
	"fernandoglatz/tvlive/internal/tmdb"
	"fernandoglatz/tvlive/internal/trailers"
	"fernandoglatz/tvlive/internal/vodinfo"
	"fernandoglatz/tvlive/internal/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()
	accounts := &auth.Accounts{Store: st, Now: time.Now}

	if len(os.Args) > 1 {
		os.Exit(command(accounts, os.Args[1:]))
	}

	// Everything logged also goes to the Logs page (the latest lines, in memory).
	book := logs.New(2000, os.Stderr)
	log.SetOutput(io.MultiWriter(os.Stderr, book.Capture()))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	guide := &epg.Service{HTTP: &http.Client{Timeout: 5 * time.Minute}, Now: time.Now,
		URL:   func() string { v, _ := st.Setting("epg_url"); return v },
		Every: func() time.Duration { return web.EPGEvery(st) }}
	go guide.Run(ctx)

	alerts := newAlerts(cfg, book)
	refresher := &sources.Refresher{Store: st, HTTP: &http.Client{Timeout: 60 * time.Second}, Cfg: cfg, Now: time.Now,
		OnResult: func(src store.Source, err error) {
			if src.Kind != "m3u" {
				return // cameras are not IPTV
			}
			reason := ""
			if err != nil {
				reason = err.Error()
			}
			alerts.Playlist(src.Name, reason)
		}}
	go refresher.Run(ctx)

	authz := &auth.StreamAuthorizer{Store: st, Extra: cfg.ProbeTiles, Input: cfg.Go2rtcInput}
	if cfg.Go2rtcURL != "" {
		// Channels also play through go2rtc, so TVs can rewind them.
		g2 := &sources.Go2rtc{HTTP: &http.Client{Timeout: 10 * time.Second},
			BaseURL: cfg.Go2rtcURL, User: cfg.Go2rtcUser, Pass: cfg.Go2rtcPass}
		authz.Channels = g2
		if cfg.Go2rtcReencodeInput != "" && cfg.Go2rtcReencodeVideo != "" {
			// Channels with B-frames: re-encoded by go2rtc (its MSE plays them out of order).
			authz.Reencode = &auth.Reencoder{Store: st, Inspect: g2,
				Input: cfg.Go2rtcReencodeInput, Video: cfg.Go2rtcReencodeVideo}
		}
		if cfg.Go2rtcVODInput != "" && cfg.Go2rtcReencodeVideo != "" {
			// H.264 movies and episodes: one go2rtc stream per title and minute, shared.
			authz.VODInput, authz.VODVideo = cfg.Go2rtcVODInput, cfg.Go2rtcReencodeVideo
		}
	}
	srv := &http.Server{
		Addr: cfg.Listen,
		Handler: web.NewRouter(&web.Server{
			Store:           st,
			Pairings:        &auth.Pairings{Store: st, Now: time.Now},
			Accounts:        accounts,
			Authz:           authz,
			Refresher:       refresher,
			Cfg:             cfg,
			EPG:             guide,
			Logs:            book,
			Alerts:          alerts,
			VODInfo:         vodInfo(cfg),
			Subtitles:       subtitleFinder(cfg),
			Intros:          &introdb.Client{HTTP: &http.Client{Timeout: 10 * time.Second}},
			Trailers:        trailerCache(cfg),
			ChannelTrailers: channelTrailers(cfg, st, func(msg string) { book.Add(logs.Warn, "", msg) }),
			Images:          &images.Cache{Dir: cfg.ImageDir, HTTP: &http.Client{Timeout: 15 * time.Second}},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("tvlive listening on %s (db %s, sign-in: %s)", cfg.Listen, cfg.DBPath, cfg.Auth)
	if need, _ := accounts.NeedsSetup(); need && cfg.Auth == "local" {
		log.Printf("warn: no accounts yet: open the admin pages to create the first one")
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http: %v", err)
	}
}

// newAlerts watches for IPTV outages: each change goes to the Logs page and, with
// TVLIVE_ALERT_URL set, to that webhook (n8n → Telegram), retried in the background.
func newAlerts(cfg config.Config, book *logs.Book) *alert.Monitor {
	return newAlertsWith(cfg, book, 10*time.Second)
}

// newAlertsWith is newAlerts with the wait between webhook tries.
func newAlertsWith(cfg config.Config, book *logs.Book, wait time.Duration) *alert.Monitor {
	var hook *alert.Webhook
	if cfg.AlertURL != "" {
		hook = &alert.Webhook{URL: cfg.AlertURL, Token: cfg.AlertToken, HTTP: &http.Client{Timeout: 15 * time.Second}, Wait: wait}
	}
	// One sender, in order: a "down" still being retried is never overtaken by its "up".
	var queue chan alert.Event
	if hook != nil {
		queue = make(chan alert.Event, 32)
		go func() {
			for e := range queue {
				if err := hook.Deliver(e); err != nil {
					book.Add(logs.Warn, "", fmt.Sprintf("alert webhook: %v", err))
				}
			}
		}()
	}
	return &alert.Monitor{Now: time.Now, Notify: func(e alert.Event) {
		if e.Kind == "down" {
			book.Add(logs.Warn, "", "IPTV down: "+strings.Join(e.Reasons, "; "))
		} else {
			book.Add(logs.Info, "", "IPTV back up, after "+alert.Duration(time.Since(e.Since)))
		}
		if queue == nil {
			return
		}
		select {
		case queue <- e:
		default: // the webhook is far behind: the log keeps it
			book.Add(logs.Warn, "", "alert webhook: queue full, "+e.Kind+" not sent")
		}
	}}
}

// command runs a maintenance command and returns the exit code.
func command(accounts *auth.Accounts, args []string) int {
	switch {
	case len(args) == 2 && args[0] == "reset-password":
		temp, err := accounts.ResetPassword(args[1])
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "no account %q\n", args[1])
			return 1
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "reset-password: %v\n", err)
			return 1
		}
		fmt.Printf("temporary password for %s: %s\n(it must be changed at the next sign-in)\n", args[1], temp)
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: tvlive [reset-password <e-mail>]")
		return 2
	}
}

// subtitleFinder searches SubDL for subtitles (nil: no key, no subtitles).
func subtitleFinder(cfg config.Config) web.SubtitleFinder {
	if cfg.SubDLKey == "" {
		return nil
	}
	return &subtitles.Client{HTTP: &http.Client{Timeout: 20 * time.Second}, Key: cfg.SubDLKey}
}

// vodInfo finds movie and series details: TMDB (with a key) by the IPTV panel's TMDB id or
// by name, the content guide as the fallback (nil: neither).
func vodInfo(cfg config.Config) web.VODInfoLookup {
	f := &details.Finder{}
	if cfg.VODInfoURL != "" {
		f.Guide = &vodinfo.Client{HTTP: &http.Client{Timeout: 15 * time.Second}, Base: cfg.VODInfoURL}
	}
	if cfg.TMDBKey != "" {
		f.TMDB = &tmdb.Client{HTTP: &http.Client{Timeout: 15 * time.Second}, Key: cfg.TMDBKey}
		panel := &http.Client{Timeout: 10 * time.Second}
		f.MovieID = func(ctx context.Context, movieURL string) int64 {
			a, ok := sources.XtreamAccountOf(movieURL)
			if !ok {
				return 0
			}
			return sources.MovieTMDBID(ctx, panel, a, store.StreamID(movieURL))
		}
	}
	if f.Guide == nil && f.TMDB == nil {
		return nil
	}
	return f
}

// trailerCache keeps the trailers fetched with yt-dlp (nil when TVLIVE_YTDLP=off).
func trailerCache(cfg config.Config) *trailers.Cache {
	if cfg.YTDLP == "" {
		return nil
	}
	return &trailers.Cache{Dir: cfg.TrailerDir, MaxBytes: int64(cfg.TrailerMaxMB) << 20,
		Fetcher: trailers.YTDLP{Path: cfg.YTDLP, Proxy: cfg.YTDLPProxy}}
}

// channelTrailers finds the trailer channel's trailers of movies with yt-dlp (nil when
// TVLIVE_YTDLP or TVLIVE_TRAILER_CHANNEL is off).
func channelTrailers(cfg config.Config, st *store.Store, log func(string)) web.ChannelTrailerFinder {
	if cfg.YTDLP == "" || cfg.TrailerChannel == "" {
		return nil
	}
	return &trailers.Channel{Handle: cfg.TrailerChannel, Search: trailers.YTDLP{Path: cfg.YTDLP, Proxy: cfg.YTDLPProxy},
		Store: st, Log: log}
}
