// Package store keeps sources, the shared channel list, TVs and pairings in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, keeps the binary static
)

// ErrNotFound is returned when a looked-up row does not exist.
var ErrNotFound = errors.New("not found")

// Source is where channels come from: a go2rtc instance or an M3U playlist.
type Source struct {
	ID            int64
	Kind          string // "go2rtc" | "m3u"
	Name          string
	URL           string
	IncludeGroups string // comma-separated exact group-title values; empty = all
	ExcludeNames  string // Go regexp on the channel name; empty = none
	RefreshHours  int
	Dedupe        bool // keep only the best-quality copy of channels listed more than once
	MaxStreams    int  // channels that may play at once on all TVs (the provider's limit); 0 = no limit
	LastRefresh   time.Time
	LastError     string
}

// ChannelEntry is one channel as a source reports it.
type ChannelEntry struct {
	Key, Name, Logo, Group, Kind, StreamRef string
	// Duplicate marks a lower-quality copy of another entry (source dedupe); a new
	// duplicate arrives hidden.
	Duplicate bool
}

// Channel is an entry of the shared list.
type Channel struct {
	ID, SourceID  int64
	Key           string
	Name          string // effective name: the custom one when set
	OriginalName  string // name as the source reports it
	CustomName    string
	Logo          string
	Group         string // effective group: the custom one when set
	OriginalGroup string // group as the source reports it
	CustomGroup   string
	Kind          string // "camera" | "stream"
	StreamRef     string // go2rtc stream name, or the stream URL
	Position      int
	Hidden        bool
	Missing       bool // no longer reported by its source
	Duplicate     bool // a lower-quality copy of another channel of its source
}

// TV is a paired television.
type TV struct {
	ID        int64
	Name      string
	TokenHash string
	CreatedAt time.Time
	LastSeen  time.Time
	Revoked   bool
	Owner     string // e-mail of the account that approved it ("" until claimed)
	Device    Device // what the TV last reported about itself
	// LastChannelID is the channel it played last (0: none yet).
	LastChannelID int64
	Kind          string // KindTV or KindBrowser
}

// Device is what a TV reports about itself when the app starts (for the TVs page).
type Device struct {
	App        string    `json:"app,omitempty"`       // tvlive app version
	Model      string    `json:"model,omitempty"`     // e.g. UN50DU8000GXZD
	ModelCode  string    `json:"modelCode,omitempty"` // Samsung's internal model code
	Firmware   string    `json:"firmware,omitempty"`
	Platform   string    `json:"platform,omitempty"` // Tizen version
	DUID       string    `json:"duid,omitempty"`
	IP         string    `json:"ip,omitempty"`
	MAC        string    `json:"mac,omitempty"`
	Network    string    `json:"network,omitempty"` // Wi-Fi | Ethernet
	SSID       string    `json:"ssid,omitempty"`
	Gateway    string    `json:"gateway,omitempty"`
	DNS        string    `json:"dns,omitempty"`
	Panel      string    `json:"panel,omitempty"` // 8K | 4K | Full HD
	Language   string    `json:"language,omitempty"`
	ReportedAt time.Time `json:"-"`
}

// Pairing is a code shown on a TV waiting for approval. Token holds the plain
// token between approval and the TV's next poll, then the pairing is deleted.
type Pairing struct {
	Code      string
	Label     string
	ExpiresAt time.Time
	TVID      *int64
	Token     string
}

// Store wraps the SQLite database. It also keeps a change version: every change to
// channels or sources bumps it, and WaitChange lets TVs long-poll for the next one.
type Store struct {
	db *sql.DB

	mu      sync.Mutex
	version uint64
	changed chan struct{} // closed and replaced on every bump
}

// Open opens (creating if needed) the database and applies pending migrations.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; avoids SQLITE_BUSY between pooled connections
	// Start from the clock so a restarted server never reuses a version a TV already saw.
	s := &Store{db: db, version: uint64(time.Now().UnixNano()), changed: make(chan struct{})}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Version is the current change version.
func (s *Store) Version() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

func (s *Store) bump() {
	s.mu.Lock()
	s.version++
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
}

// WaitChange returns the current version as soon as it differs from since (at once if it
// already does, e.g. after a server restart), or when max elapses or ctx ends.
func (s *Store) WaitChange(ctx context.Context, since uint64, max time.Duration) uint64 {
	s.mu.Lock()
	v, ch := s.version, s.changed
	s.mu.Unlock()
	if v != since {
		return v
	}
	timer := time.NewTimer(max)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	case <-ctx.Done():
	}
	return s.Version()
}

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

// --- sources ---------------------------------------------------------------

// CreateSource inserts a source and returns it with its ID.
func (s *Store) CreateSource(src Source) (Source, error) {
	if src.RefreshHours <= 0 {
		src.RefreshHours = 6
	}
	res, err := s.db.Exec(`INSERT INTO sources (kind, name, url, include_groups, exclude_names, refresh_hours, dedupe, max_streams)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, src.Kind, src.Name, src.URL, src.IncludeGroups, src.ExcludeNames, src.RefreshHours, src.Dedupe,
		max(src.MaxStreams, 0))
	if err != nil {
		return src, err
	}
	src.ID, err = res.LastInsertId()
	return src, err
}

// UpdateSource saves every field of a source.
func (s *Store) UpdateSource(src Source) error {
	res, err := s.db.Exec(`UPDATE sources SET kind=?, name=?, url=?, include_groups=?, exclude_names=?,
		refresh_hours=?, dedupe=?, max_streams=?, last_refresh=?, last_error=? WHERE id=?`,
		src.Kind, src.Name, src.URL, src.IncludeGroups, src.ExcludeNames, src.RefreshHours, src.Dedupe,
		max(src.MaxStreams, 0), unix(src.LastRefresh), src.LastError, src.ID)
	if err := affected(res, err); err != nil {
		return err
	}
	s.bump() // source names are the TVs' fallback group names
	return nil
}

// DeleteSource removes a source and, through the foreign key, its channels.
func (s *Store) DeleteSource(id int64) error {
	res, err := s.db.Exec(`DELETE FROM sources WHERE id=?`, id)
	if err := affected(res, err); err != nil {
		return err
	}
	return s.renumber()
}

// GetSource returns one source.
func (s *Store) GetSource(id int64) (Source, error) {
	srcs, err := s.querySources(`WHERE id=?`, id)
	if err != nil {
		return Source{}, err
	}
	if len(srcs) == 0 {
		return Source{}, ErrNotFound
	}
	return srcs[0], nil
}

// ListSources returns all sources by ID.
func (s *Store) ListSources() ([]Source, error) { return s.querySources(`ORDER BY id`) }

func (s *Store) querySources(where string, args ...any) ([]Source, error) {
	rows, err := s.db.Query(`SELECT id, kind, name, url, include_groups, exclude_names, refresh_hours,
		dedupe, max_streams, last_refresh, last_error FROM sources `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var src Source
		var last int64
		if err := rows.Scan(&src.ID, &src.Kind, &src.Name, &src.URL, &src.IncludeGroups, &src.ExcludeNames,
			&src.RefreshHours, &src.Dedupe, &src.MaxStreams, &last, &src.LastError); err != nil {
			return nil, err
		}
		src.LastRefresh = fromUnix(last)
		out = append(out, src)
	}
	return out, rows.Err()
}

// --- channels --------------------------------------------------------------

// UpsertChannels merges what a source reports into the list: known keys keep
// their position, custom name and hidden flag; new keys are appended (hidden
// for m3u sources); keys no longer reported are marked missing.
func (s *Store) UpsertChannels(sourceID int64, entries []ChannelEntry) error {
	src, err := s.GetSource(sourceID)
	if err != nil {
		return err
	}
	newHidden := src.Kind == "m3u"

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var maxPos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), 0) FROM channels`).Scan(&maxPos); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE channels SET missing=1 WHERE source_id=?`, sourceID); err != nil {
		return err
	}
	update, err := tx.Prepare(`UPDATE channels SET name=?, logo=?, grp=?, kind=?, stream_ref=?, duplicate=?, missing=0
		WHERE source_id=? AND key=?`)
	if err != nil {
		return err
	}
	defer update.Close()
	insert, err := tx.Prepare(`INSERT INTO channels (source_id, key, name, logo, grp, kind, stream_ref, position, hidden, duplicate)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer insert.Close()

	seen := map[string]bool{}
	for _, e := range entries {
		if e.Key == "" || seen[e.Key] {
			continue
		}
		seen[e.Key] = true
		res, err := update.Exec(e.Name, e.Logo, e.Group, e.Kind, e.StreamRef, e.Duplicate, sourceID, e.Key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			continue
		}
		maxPos++
		if _, err := insert.Exec(sourceID, e.Key, e.Name, e.Logo, e.Group, e.Kind, e.StreamRef, maxPos,
			newHidden || e.Duplicate, e.Duplicate); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.bump()
	return nil
}

// ListChannels returns the list ordered by position; visibleOnly drops hidden and missing ones.
func (s *Store) ListChannels(visibleOnly bool) ([]Channel, error) {
	where := ""
	if visibleOnly {
		where = `WHERE hidden=0 AND missing=0`
	}
	rows, err := s.db.Query(`SELECT id, source_id, key, name, name_custom, logo, grp, grp_custom, kind, stream_ref,
		position, hidden, missing, duplicate FROM channels ` + where + ` ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.SourceID, &c.Key, &c.OriginalName, &c.CustomName, &c.Logo, &c.OriginalGroup,
			&c.CustomGroup, &c.Kind, &c.StreamRef, &c.Position, &c.Hidden, &c.Missing, &c.Duplicate); err != nil {
			return nil, err
		}
		c.Name = c.OriginalName
		if c.CustomName != "" {
			c.Name = c.CustomName
		}
		c.Group = c.OriginalGroup
		if c.CustomGroup != "" {
			c.Group = c.CustomGroup
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateChannel sets the custom name ("" restores the source's name) and the hidden flag.
func (s *Store) UpdateChannel(id int64, customName string, hidden bool) error {
	res, err := s.db.Exec(`UPDATE channels SET name_custom=?, hidden=? WHERE id=?`, customName, hidden, id)
	if err := affected(res, err); err != nil {
		return err
	}
	s.bump()
	return nil
}

// MoveChannel puts a channel at newPosition (1-based, clamped) and renumbers the list 1..n.
func (s *Store) MoveChannel(id int64, newPosition int) error {
	return s.MoveChannels([]int64{id}, newPosition)
}

// MoveChannels takes the given channels out of the list and puts them back as one
// block, in their current list order, with the first at newPosition (1-based, clamped).
// The list is renumbered 1..n. Unknown IDs are ignored; ErrNotFound when none is known.
func (s *Store) MoveChannels(ids []int64, newPosition int) error {
	chs, err := s.ListChannels(false)
	if err != nil {
		return err
	}
	want := make(map[int64]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var moved, rest []Channel
	for _, c := range chs {
		if want[c.ID] {
			moved = append(moved, c)
		} else {
			rest = append(rest, c)
		}
	}
	if len(moved) == 0 {
		return ErrNotFound
	}
	to := min(max(newPosition-1, 0), len(rest))
	out := make([]Channel, 0, len(chs))
	out = append(out, rest[:to]...)
	out = append(out, moved...)
	out = append(out, rest[to:]...)
	return s.writePositions(out)
}

func (s *Store) renumber() error {
	chs, err := s.ListChannels(false)
	if err != nil {
		return err
	}
	return s.writePositions(chs)
}

func (s *Store) writePositions(chs []Channel) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, c := range chs {
		if _, err := tx.Exec(`UPDATE channels SET position=? WHERE id=?`, i+1, c.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.bump()
	return nil
}

// --- TVs -------------------------------------------------------------------

// CreateTV registers a TV with the hash of its token.
func (s *Store) CreateTV(name, tokenHash string) (TV, error) {
	now := time.Now()
	res, err := s.db.Exec(`INSERT INTO tvs (name, token_hash, created_at) VALUES (?, ?, ?)`, name, tokenHash, now.Unix())
	if err != nil {
		return TV{}, err
	}
	id, err := res.LastInsertId()
	return TV{ID: id, Name: name, TokenHash: tokenHash, CreatedAt: time.Unix(now.Unix(), 0)}, err
}

// FindTVByTokenHash returns the TV owning a token hash (revoked ones included).
func (s *Store) FindTVByTokenHash(hash string) (TV, error) {
	tvs, err := s.queryTVs(`WHERE token_hash=?`, hash)
	if err != nil {
		return TV{}, err
	}
	if len(tvs) == 0 {
		return TV{}, ErrNotFound
	}
	return tvs[0], nil
}

// TouchTV records when a TV was last seen.
func (s *Store) TouchTV(id int64, at time.Time) error {
	res, err := s.db.Exec(`UPDATE tvs SET last_seen=? WHERE id=?`, at.Unix(), id)
	return affected(res, err)
}

// SetTVDevice records what a TV reported about itself, and when.
func (s *Store) SetTVDevice(id int64, d Device, at time.Time) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE tvs SET device=?, device_at=? WHERE id=?`, string(raw), at.Unix(), id)
	return affected(res, err)
}

// SetTVLastChannel keeps the channel a TV plays as its last one (0 is ignored: stopping
// keeps what it played).
func (s *Store) SetTVLastChannel(id, channelID int64) error {
	if channelID == 0 {
		return nil
	}
	res, err := s.db.Exec(`UPDATE tvs SET last_channel=? WHERE id=?`, channelID, id)
	return affected(res, err)
}

// RevokeTV disables a TV's token.
func (s *Store) RevokeTV(id int64) error {
	res, err := s.db.Exec(`UPDATE tvs SET revoked=1 WHERE id=?`, id)
	return affected(res, err)
}

// ListTVs returns all TVs by ID.
func (s *Store) ListTVs() ([]TV, error) { return s.queryTVs(`ORDER BY id`) }

func (s *Store) queryTVs(where string, args ...any) ([]TV, error) {
	rows, err := s.db.Query(`SELECT id, name, token_hash, created_at, last_seen, revoked, owner, device, device_at, last_channel, kind FROM tvs `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TV
	for rows.Next() {
		var tv TV
		var created, seen, reported int64
		var device string
		if err := rows.Scan(&tv.ID, &tv.Name, &tv.TokenHash, &created, &seen, &tv.Revoked, &tv.Owner, &device, &reported, &tv.LastChannelID, &tv.Kind); err != nil {
			return nil, err
		}
		tv.CreatedAt, tv.LastSeen = fromUnix(created), fromUnix(seen)
		if device != "" {
			// A report that no longer parses is shown as none, not an error for the list.
			if json.Unmarshal([]byte(device), &tv.Device) == nil {
				tv.Device.ReportedAt = fromUnix(reported)
			} else {
				tv.Device = Device{}
			}
		}
		out = append(out, tv)
	}
	return out, rows.Err()
}

// --- pairings --------------------------------------------------------------

// CreatePairing stores a new pairing code.
func (s *Store) CreatePairing(p Pairing) error {
	_, err := s.db.Exec(`INSERT INTO pairings (code, label, expires_at) VALUES (?, ?, ?)`, p.Code, p.Label, p.ExpiresAt.Unix())
	return err
}

// GetPairing returns a pairing by code.
func (s *Store) GetPairing(code string) (Pairing, error) {
	ps, err := s.queryPairings(`WHERE code=?`, code)
	if err != nil {
		return Pairing{}, err
	}
	if len(ps) == 0 {
		return Pairing{}, ErrNotFound
	}
	return ps[0], nil
}

// ListPendingPairings returns unexpired, unapproved pairings.
func (s *Store) ListPendingPairings(now time.Time) ([]Pairing, error) {
	return s.queryPairings(`WHERE tv_id IS NULL AND expires_at > ? ORDER BY expires_at`, now.Unix())
}

// ApprovePairing links a pairing to the TV created for it and keeps its plain token for one poll.
func (s *Store) ApprovePairing(code string, tvID int64, token string) error {
	res, err := s.db.Exec(`UPDATE pairings SET tv_id=?, token=? WHERE code=? AND tv_id IS NULL`, tvID, token, code)
	return affected(res, err)
}

// DeletePairing removes a pairing.
func (s *Store) DeletePairing(code string) error {
	_, err := s.db.Exec(`DELETE FROM pairings WHERE code=?`, code)
	return err
}

func (s *Store) queryPairings(where string, args ...any) ([]Pairing, error) {
	rows, err := s.db.Query(`SELECT code, label, expires_at, tv_id, token FROM pairings `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pairing
	for rows.Next() {
		var p Pairing
		var exp int64
		var tvID sql.NullInt64
		if err := rows.Scan(&p.Code, &p.Label, &exp, &tvID, &p.Token); err != nil {
			return nil, err
		}
		p.ExpiresAt = fromUnix(exp)
		if tvID.Valid {
			id := tvID.Int64
			p.TVID = &id
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetChannelsHidden sets the hidden flag on the given channels in one transaction
// and returns how many rows changed.
func (s *Store) SetChannelsHidden(ids []int64, hidden bool) (int, error) {
	return s.updateEach(`UPDATE channels SET hidden=? WHERE id=?`, hidden, ids)
}

// SetChannelsGroup gives the channels a group that source refreshes keep ("" goes
// back to the source's group) and returns how many rows changed.
func (s *Store) SetChannelsGroup(ids []int64, group string) (int, error) {
	return s.updateEach(`UPDATE channels SET grp_custom=? WHERE id=?`, group, ids)
}

// updateEach runs query(value, id) for every id in one transaction.
func (s *Store) updateEach(query string, value any, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(query)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	total := 0
	for _, id := range ids {
		res, err := stmt.Exec(value, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.bump()
	return total, nil
}

// SetTVOwner records the account a TV belongs to.
func (s *Store) SetTVOwner(id int64, owner string) error {
	return affected(s.db.Exec(`UPDATE tvs SET owner=? WHERE id=?`, owner, id))
}

// ClaimUnownedTVs gives every TV without an owner (paired before accounts existed) to
// owner and returns how many it took.
func (s *Store) ClaimUnownedTVs(owner string) (int, error) {
	if owner == "" {
		return 0, nil
	}
	res, err := s.db.Exec(`UPDATE tvs SET owner=? WHERE owner=''`, owner)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// SetFavorite stars (on) or unstars a channel for an account; TVs reload either way.
func (s *Store) SetFavorite(owner string, channelID int64, on bool) error {
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM channels WHERE id=?`, channelID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	var err error
	if on {
		_, err = s.db.Exec(`INSERT OR IGNORE INTO favorites (owner, channel_id) VALUES (?, ?)`, owner, channelID)
	} else {
		_, err = s.db.Exec(`DELETE FROM favorites WHERE owner=? AND channel_id=?`, owner, channelID)
	}
	if err != nil {
		return err
	}
	s.bump()
	return nil
}

// Favorites returns the channel IDs an account starred.
func (s *Store) Favorites(owner string) (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT channel_id FROM favorites WHERE owner=?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Setting returns a server setting ("" when unset).
func (s *Store) Setting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetSetting stores a server setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
