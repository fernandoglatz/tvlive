package store

import (
	"database/sql"
	"errors"
	"time"
)

// VODSubtitle is a movie's or an episode's subtitle in one language, kept once
// downloaded: the title's name when it was fetched, the release it came from and its
// cues (JSON).
type VODSubtitle struct {
	Name    string
	Release string
	Cues    string
	Fetched time.Time
}

// VODSubtitle returns the subtitle kept for an item in lang, when it was fetched for
// the same title (name): ids of a refreshed playlist may name another title.
func (s *Store) VODSubtitle(kind string, itemID int64, lang, name string) (VODSubtitle, bool, error) {
	var v VODSubtitle
	var at int64
	err := s.db.QueryRow(`SELECT name, release, cues, fetched_at FROM vod_subtitles WHERE kind = ? AND item_id = ? AND lang = ?`,
		kind, itemID, lang).Scan(&v.Name, &v.Release, &v.Cues, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return VODSubtitle{}, false, nil
	}
	if err != nil {
		return VODSubtitle{}, false, err
	}
	if v.Name != name {
		return VODSubtitle{}, false, nil
	}
	v.Fetched = time.Unix(at, 0)
	return v, true, nil
}

// SetVODSubtitle keeps (or replaces) an item's subtitle in lang.
func (s *Store) SetVODSubtitle(kind string, itemID int64, lang string, v VODSubtitle) error {
	_, err := s.db.Exec(`INSERT INTO vod_subtitles (kind, item_id, lang, name, release, cues, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(kind, item_id, lang) DO UPDATE SET name=excluded.name, release=excluded.release, cues=excluded.cues,
			fetched_at=excluded.fetched_at`, kind, itemID, lang, v.Name, v.Release, v.Cues, v.Fetched.Unix())
	return err
}
