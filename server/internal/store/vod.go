package store

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// VODTitle is a movie or a series of the catalog.
type VODTitle struct {
	ID, SourceID int64
	Kind         string // "movie" | "series"
	Key          string
	Name         string
	Logo         string // poster (a series: its first episode's picture)
	URL          string // movies: the file; series: ""
	Codec        string // movies: the file's video codec ("h264", "hevc"…; "" until read)
	Length       float64
}

// VODCategory is one of the playlist's groups of a kind, with its titles in list order.
type VODCategory struct {
	Name string
	IDs  []int64
}

// VODEpisode is one episode of a series.
type VODEpisode struct {
	ID, TitleID     int64
	Key             string
	Season, Episode int
	Name            string // as listed
	Title           string // its own title, when the name has one
	Logo, URL       string
	Codec           string // the file's video codec ("" until read)
	Length          float64
}

// VODProgress is where an account stopped a movie or an episode (seconds).
type VODProgress struct {
	Kind               string // "movie" | "episode"
	ItemID             int64
	Position, Duration float64
	Updated            time.Time
}

// seriesKey identifies a series within its source: its name, case ignored.
func seriesKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// vodBatch is how many playlist entries one transaction of UpsertVOD stores: other
// requests (the TVs) get the database between batches.
var vodBatch = 20000

// UpsertVOD replaces a source's movies and series with what its playlist lists now:
// known titles and episodes keep their ids; ones no longer listed are marked missing;
// categories are rebuilt. It works in batches (the catalog may look partial for the few
// seconds it takes) and does not bump the channel list's version.
func (s *Store) UpsertVOD(sourceID int64, entries []VODEntry) error {
	err := s.inTx(func(tx *sql.Tx) error {
		for _, q := range []string{
			`UPDATE vod_titles SET missing=1 WHERE source_id=?`,
			`UPDATE vod_episodes SET missing=1 WHERE title_id IN (SELECT id FROM vod_titles WHERE source_id=?)`,
			`DELETE FROM vod_categories WHERE title_id IN (SELECT id FROM vod_titles WHERE source_id=?)`,
		} {
			if _, err := tx.Exec(q, sourceID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	ids := map[string]int64{}     // kind + key → title id
	episodes := map[string]bool{} // title + episode key already stored
	groupPos := map[string]int{}  // kind + group → its position among that kind's groups
	for from := 0; from < len(entries); from += vodBatch {
		to := min(from+vodBatch, len(entries))
		seen := s.now().Unix()
		err := s.inTx(func(tx *sql.Tx) error {
			return upsertVODBatch(tx, sourceID, entries, from, to, ids, episodes, groupPos, seen)
		})
		if err != nil {
			return err
		}
	}
	// A series' poster: the picture of its first episode (specials last); a series with
	// no episode left is gone.
	defer s.vodVersion.Add(1)
	return s.inTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE vod_titles SET
				logo = COALESCE((SELECT e.logo FROM vod_episodes e WHERE e.title_id = vod_titles.id AND e.missing = 0 AND e.logo != ''
					ORDER BY e.season = 0, e.season, e.episode LIMIT 1), ''),
				missing = NOT EXISTS (SELECT 1 FROM vod_episodes e WHERE e.title_id = vod_titles.id AND e.missing = 0)
			WHERE source_id = ? AND kind = 'series'`, sourceID)
		return err
	})
}

func (s *Store) inTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upsertVODBatch stores entries[from:to]; the maps carry over between batches. Rows it
// inserts are first seen at seen (unix seconds); updates keep their date.
func upsertVODBatch(tx *sql.Tx, sourceID int64, entries []VODEntry, from, to int,
	ids map[string]int64, episodes map[string]bool, groupPos map[string]int, seen int64) error {
	upTitle, err := tx.Prepare(`INSERT INTO vod_titles (source_id, kind, key, name, logo, url, position, missing, first_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(source_id, kind, key) DO UPDATE SET name=excluded.name, logo=excluded.logo, url=excluded.url,
			position=excluded.position, missing=0
		RETURNING id`)
	if err != nil {
		return err
	}
	defer upTitle.Close()
	upEpisode, err := tx.Prepare(`INSERT INTO vod_episodes (title_id, key, season, episode, name, title, logo, url, missing, first_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(title_id, key) DO UPDATE SET season=excluded.season, episode=excluded.episode, name=excluded.name,
			title=excluded.title, logo=excluded.logo, url=excluded.url, missing=0`)
	if err != nil {
		return err
	}
	defer upEpisode.Close()
	addCategory, err := tx.Prepare(`INSERT OR IGNORE INTO vod_categories (title_id, grp, grp_pos, ord) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer addCategory.Close()
	for i := from; i < to; i++ {
		e := entries[i]
		kind, key := e.Kind, e.Key
		if kind == "series" {
			key = seriesKey(e.Series)
		}
		if key == "" || (kind != "movie" && kind != "series") {
			continue
		}
		ref := kind + "\x00" + key
		id, ok := ids[ref]
		if !ok {
			name, url := e.Name, e.URL
			if kind == "series" {
				name, url = strings.TrimSpace(e.Series), ""
			}
			if err := upTitle.QueryRow(sourceID, kind, key, name, e.Logo, url, i, seen).Scan(&id); err != nil {
				return err
			}
			ids[ref] = id
		}
		if kind == "series" {
			epRef := ref + "\x00" + e.Key
			if !episodes[epRef] {
				episodes[epRef] = true
				if _, err := upEpisode.Exec(id, e.Key, e.Season, e.Episode, e.Name, e.Title, e.Logo, e.URL, seen); err != nil {
					return err
				}
			}
		}
		if e.Group != "" {
			gref := kind + "\x00" + e.Group
			pos, ok := groupPos[gref]
			if !ok {
				pos = len(groupPos)
				groupPos[gref] = pos
			}
			if _, err := addCategory.Exec(id, e.Group, pos, i); err != nil {
				return err
			}
		}
	}
	return nil
}

// VODVersion changes whenever a catalog of movies and series is stored (for caches).
func (s *Store) VODVersion() uint64 { return s.vodVersion.Load() }

// VODCatalog lists the present titles of a kind (list order) and its categories, each
// with its titles' ids in list order.
func (s *Store) VODCatalog(kind string) ([]VODTitle, []VODCategory, error) {
	rows, err := s.db.Query(`SELECT id, source_id, kind, key, name, logo, url FROM vod_titles
		WHERE kind = ? AND missing = 0 ORDER BY source_id, position, id`, kind)
	if err != nil {
		return nil, nil, err
	}
	var titles []VODTitle
	for rows.Next() {
		var t VODTitle
		if err := rows.Scan(&t.ID, &t.SourceID, &t.Kind, &t.Key, &t.Name, &t.Logo, &t.URL); err != nil {
			rows.Close()
			return nil, nil, err
		}
		titles = append(titles, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	crows, err := s.db.Query(`SELECT c.grp, c.title_id FROM vod_categories c JOIN vod_titles t ON t.id = c.title_id
		WHERE t.kind = ? AND t.missing = 0 ORDER BY t.source_id, c.grp_pos, c.ord`, kind)
	if err != nil {
		return nil, nil, err
	}
	defer crows.Close()
	var cats []VODCategory
	at := map[string]int{}
	for crows.Next() {
		var grp string
		var id int64
		if err := crows.Scan(&grp, &id); err != nil {
			return nil, nil, err
		}
		i, ok := at[grp]
		if !ok {
			i = len(cats)
			at[grp] = i
			cats = append(cats, VODCategory{Name: grp})
		}
		cats[i].IDs = append(cats[i].IDs, id)
	}
	return titles, cats, crows.Err()
}

// VODTitle returns a present movie or series (ErrNotFound otherwise).
func (s *Store) VODTitle(id int64) (VODTitle, error) {
	var t VODTitle
	err := s.db.QueryRow(`SELECT id, source_id, kind, key, name, logo, url, codec, length FROM vod_titles WHERE id = ? AND missing = 0`, id).
		Scan(&t.ID, &t.SourceID, &t.Kind, &t.Key, &t.Name, &t.Logo, &t.URL, &t.Codec, &t.Length)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

const episodeColumns = `id, title_id, key, season, episode, name, title, logo, url, codec, length`

func scanEpisode(sc interface{ Scan(...any) error }) (VODEpisode, error) {
	var e VODEpisode
	err := sc.Scan(&e.ID, &e.TitleID, &e.Key, &e.Season, &e.Episode, &e.Name, &e.Title, &e.Logo, &e.URL, &e.Codec, &e.Length)
	return e, err
}

// VODEpisodes lists a series' present episodes by season (specials, season 0, first)
// and episode.
func (s *Store) VODEpisodes(titleID int64) ([]VODEpisode, error) {
	rows, err := s.db.Query(`SELECT `+episodeColumns+` FROM vod_episodes WHERE title_id = ? AND missing = 0
		ORDER BY season, episode, id`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VODEpisode
	for rows.Next() {
		e, err := scanEpisode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// VODEpisode returns a present episode (ErrNotFound otherwise).
func (s *Store) VODEpisode(id int64) (VODEpisode, error) {
	e, err := scanEpisode(s.db.QueryRow(`SELECT `+episodeColumns+` FROM vod_episodes WHERE id = ? AND missing = 0`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

// SetVODMedia records what a movie's or episode's file is (kind "movie" | "episode").
func (s *Store) SetVODMedia(kind string, id int64, codec string, length float64) error {
	table := map[string]string{"movie": "vod_titles", "episode": "vod_episodes"}[kind]
	if table == "" {
		return fmt.Errorf("unknown kind %q", kind)
	}
	return affected(s.db.Exec(`UPDATE `+table+` SET codec=?, length=? WHERE id=?`, codec, length, id))
}

// VODDetails returns a title's cached details: data "" when the guide had none; ok
// false when it was never looked up.
func (s *Store) VODDetails(titleID int64) (data string, fetched time.Time, ok bool, err error) {
	var at int64
	err = s.db.QueryRow(`SELECT data, fetched_at FROM vod_details WHERE title_id = ?`, titleID).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, false, err
	}
	return data, time.Unix(at, 0), true, nil
}

// SetVODDetails keeps what the guide said about a title (found false: nothing).
func (s *Store) SetVODDetails(titleID int64, found bool, data string, at time.Time) error {
	if !found {
		data = ""
	}
	_, err := s.db.Exec(`INSERT INTO vod_details (title_id, fetched_at, found, data) VALUES (?, ?, ?, ?)
		ON CONFLICT(title_id) DO UPDATE SET fetched_at=excluded.fetched_at, found=excluded.found, data=excluded.data`,
		titleID, at.Unix(), found, data)
	return err
}

// SetVODProgress records where an account stopped a movie or an episode.
func (s *Store) SetVODProgress(owner string, p VODProgress) error {
	_, err := s.db.Exec(`INSERT INTO vod_progress (owner, kind, item_id, position, duration, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(owner, kind, item_id) DO UPDATE SET position=excluded.position, duration=excluded.duration,
			updated_at=excluded.updated_at`, owner, p.Kind, p.ItemID, p.Position, p.Duration, p.Updated.Unix())
	return err
}

// VODProgressOf returns an account's progress on movies or episodes (item id → it).
func (s *Store) VODProgressOf(owner, kind string) (map[int64]VODProgress, error) {
	rows, err := s.db.Query(`SELECT kind, item_id, position, duration, updated_at FROM vod_progress WHERE owner = ? AND kind = ?`,
		owner, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]VODProgress{}
	for rows.Next() {
		var p VODProgress
		var at int64
		if err := rows.Scan(&p.Kind, &p.ItemID, &p.Position, &p.Duration, &at); err != nil {
			return nil, err
		}
		p.Updated = time.Unix(at, 0)
		out[p.ItemID] = p
	}
	return out, rows.Err()
}

// LastEpisodes returns, per series, the episode an account watched last and where it
// stopped (series id → progress).
func (s *Store) LastEpisodes(owner string) (map[int64]VODProgress, error) {
	rows, err := s.db.Query(`SELECT e.title_id, p.item_id, p.position, p.duration, p.updated_at
		FROM vod_progress p JOIN vod_episodes e ON e.id = p.item_id
		WHERE p.owner = ? AND p.kind = 'episode' ORDER BY p.updated_at, p.item_id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]VODProgress{}
	for rows.Next() {
		var series int64
		var at int64
		p := VODProgress{Kind: "episode"}
		if err := rows.Scan(&series, &p.ItemID, &p.Position, &p.Duration, &at); err != nil {
			return nil, err
		}
		p.Updated = time.Unix(at, 0)
		out[series] = p // later ones win
	}
	return out, rows.Err()
}

// VODSeason is what was kept about a series season's episodes (TMDB's, as JSON) and when;
// ok false when nothing is kept.
func (s *Store) VODSeason(titleID int64, season int) (data string, fetched time.Time, ok bool, err error) {
	var at int64
	err = s.db.QueryRow(`SELECT data, fetched_at FROM vod_seasons WHERE title_id=? AND season=?`, titleID, season).Scan(&data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, false, err
	}
	return data, time.Unix(at, 0), true, nil
}

// SetVODSeason keeps a series season's episodes (JSON) fetched at at.
func (s *Store) SetVODSeason(titleID int64, season int, data string, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO vod_seasons (title_id, season, fetched_at, data) VALUES (?, ?, ?, ?)
		ON CONFLICT(title_id, season) DO UPDATE SET fetched_at=excluded.fetched_at, data=excluded.data`, titleID, season, at.Unix(), data)
	return err
}

// MovieTMDBIDs is each movie's TMDB id: the Xtream panel's, else its details' (learned
// when its page was opened); movies without one are left out.
func (s *Store) MovieTMDBIDs() (map[int64]int64, error) {
	rows, err := s.db.Query(`SELECT t.id, CASE WHEN t.tmdb_id > 0 THEN t.tmdb_id
		WHEN json_valid(d.data) THEN COALESCE(CAST(json_extract(d.data, '$.tmdbId') AS INTEGER), 0) ELSE 0 END
		FROM vod_titles t LEFT JOIN vod_details d ON d.title_id = t.id
		WHERE t.kind = 'movie' AND t.missing = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, tmdb int64
		if err := rows.Scan(&id, &tmdb); err != nil {
			return nil, err
		}
		if tmdb > 0 {
			out[id] = tmdb
		}
	}
	return out, rows.Err()
}

// SetVODCopyPick keeps the copy of a film (its key) an account plays.
func (s *Store) SetVODCopyPick(owner, film string, titleID int64) error {
	_, err := s.db.Exec(`INSERT INTO vod_copy_picks (owner, film, title_id) VALUES (?, ?, ?)
		ON CONFLICT(owner, film) DO UPDATE SET title_id=excluded.title_id`, owner, film, titleID)
	return err
}

// VODCopyPicks is an account's picks: film key → the copy's title id.
func (s *Store) VODCopyPicks(owner string) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT film, title_id FROM vod_copy_picks WHERE owner = ?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var film string
		var id int64
		if err := rows.Scan(&film, &id); err != nil {
			return nil, err
		}
		out[film] = id
	}
	return out, rows.Err()
}

// MovieDate is when a movie was uploaded to the provider (Unix seconds, 0 when not known)
// and the release year its details give (0 when none: not looked up, or no date).
type MovieDate struct {
	Added    int64
	Released int
}

var yearAtEnd = regexp.MustCompile(`((?:19|20)\d{2})\D*$`)

// MovieDates is each shown movie's upload time and release year (films lend a TMDB id
// by them: a copy uploaded around a film's release is one of its copies).
func (s *Store) MovieDates() (map[int64]MovieDate, error) {
	rows, err := s.db.Query(`SELECT t.id, t.added_at, CASE WHEN json_valid(d.data) THEN COALESCE(json_extract(d.data, '$.released'), '') ELSE '' END
		FROM vod_titles t LEFT JOIN vod_details d ON d.title_id = t.id
		WHERE t.kind = 'movie' AND t.missing = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]MovieDate{}
	for rows.Next() {
		var id, added int64
		var released string
		if err := rows.Scan(&id, &added, &released); err != nil {
			return nil, err
		}
		d := MovieDate{Added: added}
		if m := yearAtEnd.FindStringSubmatch(released); m != nil { // "29/05/2019", "21 de Outubro de 2021"
			d.Released, _ = strconv.Atoi(m[1])
		}
		if d.Added > 0 || d.Released > 0 {
			out[id] = d
		}
	}
	return out, rows.Err()
}
