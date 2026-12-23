package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ChannelTrailers is what a YouTube channel had for a title (key: channel, name, year):
// its trailers best first (none: it had none), and when it was asked; ok false when it
// was never asked.
func (s *Store) ChannelTrailers(key string) (keys []string, at time.Time, ok bool, err error) {
	var raw string
	var when int64
	err = s.db.QueryRow(`SELECT keys, checked_at FROM channel_trailers WHERE key = ?`, key).Scan(&raw, &when)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if raw != "" {
		keys = strings.Split(raw, ",")
	}
	return keys, time.Unix(when, 0), true, nil
}

// SetChannelTrailers keeps (or replaces) what a channel had for a title.
func (s *Store) SetChannelTrailers(key string, keys []string, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO channel_trailers (key, keys, checked_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET keys=excluded.keys, checked_at=excluded.checked_at`,
		key, strings.Join(keys, ","), at.Unix())
	return err
}
