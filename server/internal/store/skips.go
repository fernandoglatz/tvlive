package store

import (
	"database/sql"
	"errors"
	"time"
)

// VODSkips is where a movie's or episode's segments were found (JSON), when; ok false
// when nothing is kept for it, or what is kept was for another item of that id (name).
func (s *Store) VODSkips(kind string, itemID int64, name string) (data string, fetched time.Time, ok bool, err error) {
	var kept string
	var at int64
	err = s.db.QueryRow(`SELECT name, data, fetched_at FROM vod_skips WHERE kind = ? AND item_id = ?`, kind, itemID).
		Scan(&kept, &data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil || kept != name {
		return "", time.Time{}, false, err
	}
	return data, time.Unix(at, 0), true, nil
}

// SetVODSkips keeps (or replaces) where an item's segments are.
func (s *Store) SetVODSkips(kind string, itemID int64, name, data string, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO vod_skips (kind, item_id, name, data, fetched_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(kind, item_id) DO UPDATE SET name=excluded.name, data=excluded.data, fetched_at=excluded.fetched_at`,
		kind, itemID, name, data, at.Unix())
	return err
}
