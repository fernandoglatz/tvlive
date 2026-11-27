package epg

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

// RefreshEvery is how often Run reloads the guide when Every does not say.
const RefreshEvery = 12 * time.Hour

// ErrNoService is returned by a nil *Service.
var ErrNoService = errors.New("epg: no guide service")

// Service keeps the current guide, loaded from URL() (the admin's setting: one or
// more addresses, separated by spaces, commas or new lines, merged in that order).
type Service struct {
	HTTP *http.Client
	URL  func() string
	Now  func() time.Time
	// Every is how often to reload (the admin's setting); nil or ≤ 0: RefreshEvery.
	Every func() time.Duration

	mu      sync.Mutex
	guide   *Guide
	fetched time.Time
	tried   time.Time // last attempt, loaded or not
	err     string
}

// Status is what the admin shows about the guide.
type Status struct {
	Channels int
	Fetched  time.Time
	Err      string
	Next     time.Time // the next reload
}

// Guide is the last guide loaded (nil before the first one).
func (s *Service) Guide() *Guide {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.guide
}

// Status reports the last load.
func (s *Service) Status() Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Channels: s.guide.Channels(), Fetched: s.fetched, Err: s.err}
	if !s.tried.IsZero() {
		st.Next = s.tried.Add(s.Interval())
	}
	return st
}

// URLs splits a guide setting into its addresses.
func URLs(setting string) []string {
	return strings.FieldsFunc(setting, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// Refresh loads the guides from URL(); without one it does nothing. The guides that
// load are merged and used; a failed one is reported in Status, and when every one
// fails the previous guide stays.
func (s *Service) Refresh(ctx context.Context) error {
	if s == nil {
		return ErrNoService
	}
	urls := URLs(s.URL())
	if len(urls) == 0 {
		return nil
	}
	s.mu.Lock()
	s.tried = s.Now()
	s.mu.Unlock()
	var loaded []*Guide
	var failed []string
	for _, url := range urls {
		g, err := Fetch(ctx, s.HTTP, url)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", url, err))
			continue
		}
		loaded = append(loaded, g)
	}
	var err error
	if len(failed) > 0 {
		err = errors.New(strings.Join(failed, "; "))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(loaded) == 0 {
		s.err = err.Error()
		log.Printf("error: guide: %v", err)
		return err
	}
	s.guide = Merge(loaded...)
	s.fetched = s.Now()
	s.err = ""
	if err != nil {
		s.err = err.Error()
		log.Printf("warn: guide: loaded %d channels, but %v", s.guide.Channels(), err)
		return err
	}
	log.Printf("guide loaded: %d channels", s.guide.Channels())
	return nil
}

// Interval is how often the guide reloads.
func (s *Service) Interval() time.Duration {
	if s != nil && s.Every != nil {
		if d := s.Every(); d > 0 {
			return d
		}
	}
	return RefreshEvery
}

// Due reports whether the guide should reload now: never tried, or the interval has
// passed since the last attempt (a changed interval counts at once).
func (s *Service) Due() bool {
	s.mu.Lock()
	tried := s.tried
	s.mu.Unlock()
	return tried.IsZero() || s.Now().Sub(tried) >= s.Interval()
}

// Run loads the guide now and then whenever it is due, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		if s.Due() {
			load, cancel := context.WithTimeout(ctx, 5*time.Minute)
			_ = s.Refresh(load)
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}
