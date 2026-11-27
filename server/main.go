// Command tvlive serves the shared TV channel list, TV pairing, the admin pages
// and the camera streams.
//
//	tvlive                          run the server
//	tvlive reset-password <e-mail>  give a built-in account a temporary password
package main

import (
	"context"
	"errors"
	"fernandoglatz/tvlive/internal/logs"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/sources"
	"fernandoglatz/tvlive/internal/store"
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

	refresher := &sources.Refresher{Store: st, HTTP: &http.Client{Timeout: 60 * time.Second}, Cfg: cfg, Now: time.Now}
	go refresher.Run(ctx)

	authz := &auth.StreamAuthorizer{Store: st, Extra: cfg.ProbeTiles, Input: cfg.Go2rtcInput}
	if cfg.Go2rtcURL != "" {
		// Channels also play through go2rtc, so TVs can rewind them.
		authz.Channels = &sources.Go2rtc{HTTP: &http.Client{Timeout: 10 * time.Second},
			BaseURL: cfg.Go2rtcURL, User: cfg.Go2rtcUser, Pass: cfg.Go2rtcPass}
	}
	srv := &http.Server{
		Addr: cfg.Listen,
		Handler: web.NewRouter(&web.Server{
			Store:     st,
			Pairings:  &auth.Pairings{Store: st, Now: time.Now},
			Accounts:  accounts,
			Authz:     authz,
			Refresher: refresher,
			Cfg:       cfg,
			EPG:       guide,
			Logs:      book,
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
