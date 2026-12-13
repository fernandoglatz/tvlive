package sources

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/store"
)

const defaultRefreshHours = 6

// Refresher pulls sources into the channel list.
type Refresher struct {
	Store *store.Store
	HTTP  *http.Client
	Cfg   config.Config
	Now   func() time.Time
	// OnResult, when set, hears every refresh: err nil when the source loaded.
	OnResult func(src store.Source, err error)
	// Background runs the work that follows a refresh (the provider's dates); nil: a
	// goroutine. Tests run it inline.
	Background func(func())
}

// Provider dates: how long the job may take, and the pause between series.
const (
	providerDatesTimeout = 20 * time.Minute
	providerDatesPause   = 300 * time.Millisecond
)

// syncProviderDates reads an Xtream panel's dates for a refreshed playlist (when its
// movies are a panel's) and stores them; a failure is only a warning: Novidades keeps
// tvlive's own dates.
func (r *Refresher) syncProviderDates(src store.Source) {
	u, err := r.Store.VODMovieURL(src.ID)
	if err != nil || u == "" {
		return
	}
	a, ok := XtreamAccountOf(u)
	if !ok {
		return
	}
	since := r.Now().AddDate(0, 0, -(r.Store.NewsDays() + 1))
	job := func() {
		ctx, cancel := context.WithTimeout(context.Background(), providerDatesTimeout)
		defer cancel()
		d, err := FetchProviderDates(ctx, r.HTTP, a, since, providerDatesPause)
		if err == nil {
			err = r.Store.SetProviderDates(src.ID, d)
		}
		if err != nil {
			log.Printf("warning: playlist %q: provider dates: %v", src.Name, err)
			return
		}
		log.Printf("playlist %q: provider dates for %d channels, %d movies, %d episodes; %d of %d movies with a TMDB id", src.Name,
			len(d.Live), len(d.Movies), len(d.Episodes), len(d.MovieTMDB), len(d.Movies))
	}
	if r.Background != nil {
		r.Background(job)
		return
	}
	go job()
}

// RefreshSource reloads one source. On failure the existing channels stay as they
// are and the error is recorded on the source.
func (r *Refresher) RefreshSource(ctx context.Context, id int64) error {
	src, err := r.Store.GetSource(id)
	if err != nil {
		return err
	}
	entries, vod, err := r.fetch(ctx, src)
	if err == nil {
		err = r.Store.UpsertChannels(src.ID, entries)
	}
	if err == nil && src.Kind == "m3u" {
		start := time.Now()
		if err = r.Store.UpsertVOD(src.ID, vod); err == nil && len(vod) > 0 {
			log.Printf("playlist %q: %d movies and episodes stored in %v", src.Name, len(vod), time.Since(start).Round(time.Millisecond))
		}
	}
	if err != nil {
		log.Printf("error: playlist %q: %v", src.Name, err)
	} else {
		log.Printf("playlist %q refreshed: %d channels", src.Name, len(entries))
	}
	src.LastRefresh = r.Now()
	src.LastError = ""
	if err != nil {
		src.LastError = err.Error()
	}
	if uerr := r.Store.UpdateSource(src); uerr != nil && err == nil {
		err = uerr
	}
	if r.OnResult != nil {
		r.OnResult(src, err)
	}
	if err == nil && src.Kind == "m3u" {
		r.syncProviderDates(src)
	}
	return err
}

// Test fetches what a source (saved or not) would bring, with its filters and dedupe,
// without storing anything: the Sources page's Test button.
func (r *Refresher) Test(ctx context.Context, src store.Source) ([]store.ChannelEntry, error) {
	entries, _, err := r.fetch(ctx, src)
	return entries, err
}

// fetch reads a source: its live channels and, for a playlist, its movies and series.
func (r *Refresher) fetch(ctx context.Context, src store.Source) ([]store.ChannelEntry, []store.VODEntry, error) {
	switch src.Kind {
	case "go2rtc":
		entries, err := ListGo2rtc(ctx, r.HTTP, src.URL, r.Cfg.Go2rtcUser, r.Cfg.Go2rtcPass)
		return entries, nil, err
	case "m3u":
		keep, err := KeepFunc(src.IncludeGroups, src.ExcludeNames)
		if err != nil {
			return nil, nil, fmt.Errorf("exclude rule: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
		if err != nil {
			return nil, nil, err
		}
		resp, err := r.HTTP.Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, nil, fmt.Errorf("playlist: HTTP %d", resp.StatusCode)
		}
		entries, vod, err := ParsePlaylist(resp.Body, keep)
		if err != nil {
			return nil, nil, err
		}
		if src.Dedupe {
			entries = Dedupe(entries)
		}
		return entries, vod, nil
	default:
		return nil, nil, fmt.Errorf("unknown source kind %q", src.Kind)
	}
}

// dueSources returns the IDs whose refresh interval has passed.
func dueSources(srcs []store.Source, now time.Time) []int64 {
	var due []int64
	for _, s := range srcs {
		hours := s.RefreshHours
		if hours <= 0 {
			hours = defaultRefreshHours
		}
		if s.LastRefresh.IsZero() || now.Sub(s.LastRefresh) >= time.Duration(hours)*time.Hour {
			due = append(due, s.ID)
		}
	}
	return due
}

// Run refreshes due sources every 5 minutes until ctx ends.
func (r *Refresher) Run(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		srcs, err := r.Store.ListSources()
		if err != nil {
			log.Printf("error: refresh: list sources: %v", err)
		}
		for _, id := range dueSources(srcs, r.Now()) {
			_ = r.RefreshSource(ctx, id) // it logs what happened
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
