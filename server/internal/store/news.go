package store

import (
	"database/sql"
	"errors"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Novidades: what reached the playlists lately. A row's date is the provider's
// (added_at, from an Xtream panel) when known, else when tvlive first stored it
// (first_seen); 0 is never new.

// SetClock sets when rows are first stored (tests).
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// ProviderDates are an Xtream panel's dates, by the stream id in each address
// ("433151" → unix time): live channels, movies and episodes; and its movies' TMDB ids
// (MovieTMDB, "449740" → 438631), which tell a film's copies apart.
type ProviderDates struct {
	Live, Movies, Episodes map[string]int64
	MovieTMDB              map[string]int64
}

// StreamID is the provider's id in a stream address: its last path segment without the
// extension, when it is all digits ("…/movie/u/p/449740.mp4" → "449740"); else "".
func StreamID(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	base := path.Base(u)
	if ext := path.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" || base == "." || base == "/" {
		return ""
	}
	for _, r := range base {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return base
}

// SetProviderDates stores a source's provider dates on its channels, movies and
// episodes, matched by the stream id of their addresses; ids it does not give keep
// their date.
func (s *Store) SetProviderDates(sourceID int64, d ProviderDates) error {
	return s.inTx(func(tx *sql.Tx) error {
		sets := []struct {
			dates      map[string]int64
			query, upd string
		}{
			{d.Live, `SELECT id, stream_ref FROM channels WHERE source_id=?`, `UPDATE channels SET added_at=? WHERE id=?`},
			{d.Movies, `SELECT id, url FROM vod_titles WHERE source_id=? AND kind='movie'`, `UPDATE vod_titles SET added_at=? WHERE id=?`},
			{d.Episodes, `SELECT e.id, e.url FROM vod_episodes e JOIN vod_titles t ON t.id = e.title_id WHERE t.source_id=?`,
				`UPDATE vod_episodes SET added_at=? WHERE id=?`},
			{d.MovieTMDB, `SELECT id, url FROM vod_titles WHERE source_id=? AND kind='movie'`, `UPDATE vod_titles SET tmdb_id=? WHERE id=?`},
		}
		for _, set := range sets {
			if len(set.dates) == 0 {
				continue
			}
			type hit struct{ id, at int64 }
			var hits []hit
			rows, err := tx.Query(set.query, sourceID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id int64
				var u string
				if err := rows.Scan(&id, &u); err != nil {
					rows.Close()
					return err
				}
				if at, ok := set.dates[StreamID(u)]; ok && at > 0 {
					hits = append(hits, hit{id, at})
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			upd, err := tx.Prepare(set.upd)
			if err != nil {
				return err
			}
			for _, h := range hits {
				if _, err := upd.Exec(h.at, h.id); err != nil {
					upd.Close()
					return err
				}
			}
			upd.Close()
		}
		return nil
	})
}

// newsDaysKey holds how many days Novidades looks back.
const newsDaysKey = "news_days"

// NewsDays is how many days Novidades looks back: the admin's setting, 14 when not set,
// within 1..90.
func (s *Store) NewsDays() int {
	v, _ := s.Setting(newsDaysKey)
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 14
	}
	return max(1, min(90, n))
}

// dated is a row's Novidades date: the provider's when known, else when first stored.
const dated = `(CASE WHEN added_at > 0 THEN added_at ELSE first_seen END)`

// recent matches rows dated at or after a time (the indexes on both columns serve it).
const recent = `(added_at >= ? OR (added_at = 0 AND first_seen >= ?))`

// NewChannel is a channel that arrived lately (unix time).
type NewChannel struct {
	ID    int64
	Added int64
}

// NewTitle is a movie or series that arrived lately (unix time).
type NewTitle struct {
	ID         int64
	Name, Logo string
	Added      int64
}

// NewSeries is a series with something new: NewEpisodes 0 when the series itself is new
// (Added: its first episode's date); else how many episodes arrived, the latest one's
// season and episode, and Added the newest of them.
type NewSeries struct {
	NewTitle
	NewEpisodes, Season, Episode int
}

// NewChannels lists the channels dated since (unix time), newest first; hidden ones too
// (what a TV may see is the caller's).
func (s *Store) NewChannels(since int64) ([]NewChannel, error) {
	rows, err := s.db.Query(`SELECT id, `+dated+` FROM channels WHERE missing = 0 AND `+recent+`
		ORDER BY 2 DESC, id`, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NewChannel
	for rows.Next() {
		var c NewChannel
		if err := rows.Scan(&c.ID, &c.Added); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// NewMovies lists the movies dated since (unix time), newest first.
func (s *Store) NewMovies(since int64) ([]NewTitle, error) {
	rows, err := s.db.Query(`SELECT id, name, logo, `+dated+` FROM vod_titles
		WHERE kind = 'movie' AND missing = 0 AND `+recent+` ORDER BY 4 DESC, name`, since, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NewTitle
	for rows.Next() {
		var m NewTitle
		if err := rows.Scan(&m.ID, &m.Name, &m.Logo, &m.Added); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// NewSeries lists the series with episodes dated since (unix time), newest first: a
// series is new when every episode is dated and the oldest is recent; otherwise it has
// new episodes.
func (s *Store) NewSeries(since int64) ([]NewSeries, error) {
	rows, err := s.db.Query(`SELECT t.id, t.name, t.logo,
			COALESCE(MIN(CASE WHEN e.d > 0 THEN e.d END), 0), SUM(e.d = 0), SUM(e.d >= ?), MAX(e.d)
		FROM vod_titles t
		JOIN (SELECT title_id, `+dated+` AS d FROM vod_episodes WHERE missing = 0) e ON e.title_id = t.id
		WHERE t.kind = 'series' AND t.missing = 0 AND t.id IN (SELECT title_id FROM vod_episodes WHERE missing = 0 AND `+recent+`)
		GROUP BY t.id`, since, since, since)
	if err != nil {
		return nil, err
	}
	var out []NewSeries
	for rows.Next() {
		var n NewSeries
		var oldest, newest int64
		var undated, fresh int
		if err := rows.Scan(&n.ID, &n.Name, &n.Logo, &oldest, &undated, &fresh, &newest); err != nil {
			rows.Close()
			return nil, err
		}
		if undated == 0 && oldest >= since {
			n.Added = oldest
		} else {
			n.Added, n.NewEpisodes = newest, fresh
		}
		out = append(out, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].NewEpisodes == 0 {
			continue
		}
		err := s.db.QueryRow(`SELECT season, episode FROM vod_episodes WHERE title_id = ? AND missing = 0 AND `+recent+`
			ORDER BY season DESC, episode DESC LIMIT 1`, out[i].ID, since, since).Scan(&out[i].Season, &out[i].Episode)
		if err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Added != out[j].Added {
			return out[i].Added > out[j].Added
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// VODMovieURL is the address of one of a source's movies ("" when it has none): an
// Xtream panel's carries the account its API answers to.
func (s *Store) VODMovieURL(sourceID int64) (string, error) {
	var u string
	err := s.db.QueryRow(`SELECT url FROM vod_titles WHERE source_id = ? AND kind = 'movie' AND missing = 0 AND url != ''
		ORDER BY id LIMIT 1`, sourceID).Scan(&u)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return u, err
}
