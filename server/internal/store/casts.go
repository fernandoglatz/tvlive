package store

import "database/sql"

// CastEntry is the cast kept in a title's details: People is the raw JSON array of
// {id, name, character, photo} (vodinfo.Person).
type CastEntry struct {
	TitleID int64
	Kind    string
	People  string
}

// VODCasts lists the kept casts of the titles still in the playlist; titles whose details
// are not JSON (nothing found), have no cast or an empty one are left out.
func (s *Store) VODCasts() ([]CastEntry, error) {
	// json_valid guards json_extract in the same expression: a WHERE on it would not keep
	// SQLite from extracting from a row that is not JSON first.
	rows, err := s.db.Query(`SELECT t.id, t.kind,
		CASE WHEN json_valid(d.data) THEN json_extract(d.data, '$.people') END
		FROM vod_titles t JOIN vod_details d ON d.title_id = t.id
		WHERE t.missing = 0 ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CastEntry{}
	for rows.Next() {
		var e CastEntry
		var people sql.NullString
		if err := rows.Scan(&e.TitleID, &e.Kind, &people); err != nil {
			return nil, err
		}
		if !people.Valid || len(people.String) < 3 || people.String[0] != '[' { // null, "[]" or not a list
			continue
		}
		e.People = people.String
		out = append(out, e)
	}
	return out, rows.Err()
}
