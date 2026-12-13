package store

import (
	"database/sql"
	"strconv"
	"strings"
)

// Blocks is what a TV may not see: channel groups (as the TVs name them), single
// channels or cameras (ids), and movie and series categories (the playlist's groups).
type Blocks struct {
	Groups   map[string]bool
	Channels map[int64]bool
	Movies   map[string]bool
	Series   map[string]bool
}

// Empty tells whether nothing is blocked.
func (b Blocks) Empty() bool {
	return len(b.Groups) == 0 && len(b.Channels) == 0 && len(b.Movies) == 0 && len(b.Series) == 0
}

// TVBlocks returns what a TV may not see.
func (s *Store) TVBlocks(tvID int64) (Blocks, error) {
	b := Blocks{Groups: map[string]bool{}, Channels: map[int64]bool{}, Movies: map[string]bool{}, Series: map[string]bool{}}
	rows, err := s.db.Query(`SELECT kind, ref FROM tv_blocks WHERE tv_id=?`, tvID)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, ref string
		if err := rows.Scan(&kind, &ref); err != nil {
			return b, err
		}
		switch kind {
		case "group":
			b.Groups[ref] = true
		case "channel":
			if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
				b.Channels[id] = true
			}
		case "movies":
			b.Movies[ref] = true
		case "series":
			b.Series[ref] = true
		}
	}
	return b, rows.Err()
}

// SetTVBlocks replaces what a TV may not see; the TVs reload their lists.
func (s *Store) SetTVBlocks(tvID int64, b Blocks) error {
	err := s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM tv_blocks WHERE tv_id=?`, tvID); err != nil {
			return err
		}
		add := func(kind, ref string) error {
			_, err := tx.Exec(`INSERT OR IGNORE INTO tv_blocks (tv_id, kind, ref) VALUES (?, ?, ?)`, tvID, kind, ref)
			return err
		}
		for g, on := range b.Groups {
			if on {
				if err := add("group", g); err != nil {
					return err
				}
			}
		}
		for id, on := range b.Channels {
			if on {
				if err := add("channel", strconv.FormatInt(id, 10)); err != nil {
					return err
				}
			}
		}
		for g, on := range b.Movies {
			if on {
				if err := add("movies", g); err != nil {
					return err
				}
			}
		}
		for g, on := range b.Series {
			if on {
				if err := add("series", g); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.bump()
	return nil
}

// VODTitlesIn returns the titles of a kind listed in any of the categories (ids).
func (s *Store) VODTitlesIn(kind string, categories []string) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(categories) == 0 {
		return out, nil
	}
	args := []any{kind}
	for _, c := range categories {
		args = append(args, c)
	}
	rows, err := s.db.Query(`SELECT DISTINCT c.title_id FROM vod_categories c JOIN vod_titles t ON t.id = c.title_id
		WHERE t.kind = ? AND c.grp IN (?`+strings.Repeat(", ?", len(categories)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// VODTitleIn tells whether a title is listed in any of the categories.
func (s *Store) VODTitleIn(titleID int64, categories []string) (bool, error) {
	if len(categories) == 0 {
		return false, nil
	}
	args := []any{titleID}
	for _, c := range categories {
		args = append(args, c)
	}
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM vod_categories WHERE title_id = ? AND grp IN (?`+
		strings.Repeat(", ?", len(categories)-1)+`)`, args...).Scan(&n)
	return n > 0, err
}

// VODCategoryNames lists a kind's categories (the playlist's groups) in list order.
func (s *Store) VODCategoryNames(kind string) ([]string, error) {
	rows, err := s.db.Query(`SELECT c.grp FROM vod_categories c JOIN vod_titles t ON t.id = c.title_id
		WHERE t.kind = ? AND t.missing = 0 GROUP BY c.grp ORDER BY MIN(t.source_id), MIN(c.grp_pos)`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// VODEpisodeCounts returns how many present episodes each series has (series id → n).
func (s *Store) VODEpisodeCounts() (map[int64]int, error) {
	rows, err := s.db.Query(`SELECT title_id, COUNT(*) FROM vod_episodes WHERE missing = 0 GROUP BY title_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
