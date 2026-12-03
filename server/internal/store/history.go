package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// HistoryGap: an open session last confirmed longer ago than this belongs to a TV
	// that vanished (unplugged, network down); it ends at its last confirmation rather
	// than stretching to the TV's next contact.
	HistoryGap = 45 * time.Second
	// MinWatch: shorter sessions are channels zapped past; History, WatchTotals and
	// RecentChannels leave them out (the playing one always counts).
	MinWatch = 10 * time.Second
	// HistoryKeep: sessions that ended longer ago than this are deleted.
	HistoryKeep = 90 * 24 * time.Hour
)

// HistoryEntry is one stretch of a TV playing a channel.
type HistoryEntry struct {
	ChannelID int64
	Channel   string
	Start     time.Time
	End       time.Time // last known moment it played (for an open session: so far)
	Open      bool      // not ended yet: the TV may still be playing it
}

// Duration is how long the session lasted (so far).
func (e HistoryEntry) Duration() time.Duration { return e.End.Sub(e.Start) }

// ChannelTotal is the time a TV spent on one channel.
type ChannelTotal struct {
	ChannelID int64
	Channel   string
	Total     time.Duration
	Sessions  int
}

// counted: sessions long enough to be watched, or still open.
const counted = `(open=1 OR ended_at-started_at>=?)`

func minWatch() int64 { return int64(MinWatch / time.Second) }

// openSession is TV tvID's open session (ok false when none).
func openSession(tx *sql.Tx, tvID int64) (id, channelID, ended int64, ok bool, err error) {
	err = tx.QueryRow(`SELECT id, channel_id, ended_at FROM tv_history WHERE tv_id=? AND open=1 ORDER BY id DESC LIMIT 1`, tvID).
		Scan(&id, &channelID, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, 0, false, nil
	}
	return id, channelID, ended, err == nil, err
}

func fresh(ended int64, at time.Time) bool {
	return at.Unix()-ended <= int64(HistoryGap/time.Second)
}

// RecordPlay records that TV tvID plays channelID (named channel) from at; 0 means it
// stopped. Tuning the channel already playing continues its session.
func (s *Store) RecordPlay(tvID, channelID int64, channel string, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, cur, ended, ok, err := openSession(tx, tvID)
	if err != nil {
		return err
	}
	if ok {
		if fresh(ended, at) && cur == channelID {
			if _, err := tx.Exec(`UPDATE tv_history SET ended_at=MAX(ended_at, ?) WHERE id=?`, at.Unix(), id); err != nil {
				return err
			}
			return tx.Commit()
		}
		end := ended
		if fresh(ended, at) {
			end = max(ended, at.Unix())
		}
		if _, err := tx.Exec(`UPDATE tv_history SET open=0, ended_at=? WHERE id=?`, end, id); err != nil {
			return err
		}
	}
	if channelID != 0 {
		if _, err := tx.Exec(`INSERT INTO tv_history (tv_id, channel_id, channel, started_at, ended_at, open) VALUES (?, ?, ?, ?, ?, 1)`,
			tvID, channelID, channel, at.Unix(), at.Unix()); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM tv_history WHERE open=0 AND ended_at<?`, at.Add(-HistoryKeep).Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TouchPlay confirms that TV tvID still plays its open session's channel at at. A
// session not confirmed within HistoryGap is closed where it was last confirmed.
func (s *Store) TouchPlay(tvID int64, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, _, ended, ok, err := openSession(tx, tvID)
	if err != nil || !ok {
		return err
	}
	if fresh(ended, at) {
		_, err = tx.Exec(`UPDATE tv_history SET ended_at=MAX(ended_at, ?) WHERE id=?`, at.Unix(), id)
	} else {
		_, err = tx.Exec(`UPDATE tv_history SET open=0 WHERE id=?`, id)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// History is TV tvID's sessions that ran at or after since, newest first, at most limit.
func (s *Store) History(tvID int64, since time.Time, limit int) ([]HistoryEntry, error) {
	rows, err := s.db.Query(`SELECT channel_id, channel, started_at, ended_at, open FROM tv_history
		WHERE tv_id=? AND ended_at>=? AND `+counted+` ORDER BY started_at DESC, id DESC LIMIT ?`,
		tvID, unix(since), minWatch(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var e HistoryEntry
		var start, end int64
		if err := rows.Scan(&e.ChannelID, &e.Channel, &start, &end, &e.Open); err != nil {
			return nil, err
		}
		e.Start, e.End = time.Unix(start, 0), time.Unix(end, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// WatchTotals is the time TV tvID spent on each channel from since on (only the part of
// a session after since counts), most watched first.
func (s *Store) WatchTotals(tvID int64, since time.Time) ([]ChannelTotal, error) {
	from := unix(since)
	rows, err := s.db.Query(`SELECT channel_id,
			(SELECT h2.channel FROM tv_history h2 WHERE h2.tv_id=h.tv_id AND h2.channel_id=h.channel_id ORDER BY h2.id DESC LIMIT 1),
			SUM(ended_at-MAX(started_at, ?)), COUNT(*)
		FROM tv_history h WHERE tv_id=? AND ended_at>=? AND `+counted+`
		GROUP BY channel_id ORDER BY 3 DESC, 2`, from, tvID, from, minWatch())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChannelTotal{}
	for rows.Next() {
		var t ChannelTotal
		var secs int64
		if err := rows.Scan(&t.ChannelID, &t.Channel, &secs, &t.Sessions); err != nil {
			return nil, err
		}
		t.Total = time.Duration(secs) * time.Second
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecentChannels is the channels TV tvID played last, newest first, each once, at most n.
func (s *Store) RecentChannels(tvID int64, n int) ([]int64, error) {
	rows, err := s.db.Query(`SELECT channel_id FROM tv_history WHERE tv_id=? AND `+counted+`
		GROUP BY channel_id ORDER BY MAX(id) DESC LIMIT ?`, tvID, minWatch(), n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// What a TV is (TV.Kind).
const (
	KindTV      = "tv"
	KindBrowser = "browser" // a web browser linked from /watch
)

// SetTVKind records what a TV is (KindTV or KindBrowser).
func (s *Store) SetTVKind(id int64, kind string) error {
	if kind != KindTV && kind != KindBrowser {
		return fmt.Errorf("invalid TV kind %q", kind)
	}
	return affected(s.db.Exec(`UPDATE tvs SET kind=? WHERE id=?`, kind, id))
}

// ErrNotRevoked: only a revoked TV can be deleted.
var ErrNotRevoked = errors.New("the TV is not revoked")

// DeleteTV removes a revoked TV; its history and pairings go with it (ON DELETE CASCADE).
func (s *Store) DeleteTV(id int64) error {
	var revoked bool
	err := s.db.QueryRow(`SELECT revoked FROM tvs WHERE id=?`, id).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !revoked {
		return ErrNotRevoked
	}
	return affected(s.db.Exec(`DELETE FROM tvs WHERE id=? AND revoked=1`, id))
}

// RenameTV changes a TV's name.
func (s *Store) RenameTV(id int64, name string) error {
	return affected(s.db.Exec(`UPDATE tvs SET name=? WHERE id=?`, name, id))
}
