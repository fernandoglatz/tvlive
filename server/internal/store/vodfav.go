package store

import "time"

// FavoriteTitle is a movie or series an account starred.
type FavoriteTitle struct {
	ID   int64
	Name string
	Logo string
}

// SetVODFavorite stars (on) or unstars a movie or series (kind "movie" | "series") for an
// account; ErrNotFound when no present title of that kind has the id. The account's TVs
// reload, as with channel favorites.
func (s *Store) SetVODFavorite(owner, kind string, id int64, on bool) error {
	if kind != "movie" && kind != "series" {
		return ErrNotFound
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM vod_titles WHERE id = ? AND kind = ? AND missing = 0`, id, kind).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	var err error
	if on {
		_, err = s.db.Exec(`INSERT OR IGNORE INTO vod_favorites (owner, kind, title_id, added_at) VALUES (?, ?, ?, ?)`,
			owner, kind, id, time.Now().Unix())
	} else {
		_, err = s.db.Exec(`DELETE FROM vod_favorites WHERE owner = ? AND kind = ? AND title_id = ?`, owner, kind, id)
	}
	if err != nil {
		return err
	}
	s.bump()
	return nil
}

// VODFavorites lists the present movies or series an account starred, by name.
func (s *Store) VODFavorites(owner, kind string) ([]FavoriteTitle, error) {
	rows, err := s.db.Query(`SELECT t.id, t.name, t.logo FROM vod_favorites f JOIN vod_titles t ON t.id = f.title_id
		WHERE f.owner = ? AND f.kind = ? AND t.missing = 0 ORDER BY t.name COLLATE NOCASE, t.id`, owner, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FavoriteTitle{}
	for rows.Next() {
		var f FavoriteTitle
		if err := rows.Scan(&f.ID, &f.Name, &f.Logo); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// VODTMDBIDs maps each kind ("movie" | "series") to the TMDB ids known for present titles
// (from their kept details) and the title that has it.
func (s *Store) VODTMDBIDs() (map[string]map[int64]int64, error) {
	rows, err := s.db.Query(`SELECT t.kind, t.id, CAST(json_extract(d.data, '$.tmdbId') AS INTEGER) FROM vod_details d
		JOIN vod_titles t ON t.id = d.title_id
		WHERE t.missing = 0 AND d.data LIKE '%"tmdbId":%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[int64]int64{"movie": {}, "series": {}}
	for rows.Next() {
		var kind string
		var id, tmdbID int64
		if err := rows.Scan(&kind, &id, &tmdbID); err != nil {
			return nil, err
		}
		if m := out[kind]; m != nil && tmdbID > 0 {
			if _, dup := m[tmdbID]; !dup {
				m[tmdbID] = id
			}
		}
	}
	return out, rows.Err()
}
