package store

// migrations run in order; each entry is applied once and recorded in PRAGMA user_version.
var migrations = []string{
	`CREATE TABLE sources (
		id             INTEGER PRIMARY KEY,
		kind           TEXT    NOT NULL CHECK (kind IN ('go2rtc', 'm3u')),
		name           TEXT    NOT NULL,
		url            TEXT    NOT NULL,
		include_groups TEXT    NOT NULL DEFAULT '',
		exclude_names  TEXT    NOT NULL DEFAULT '',
		refresh_hours  INTEGER NOT NULL DEFAULT 6,
		last_refresh   INTEGER NOT NULL DEFAULT 0,
		last_error     TEXT    NOT NULL DEFAULT ''
	);
	CREATE TABLE channels (
		id          INTEGER PRIMARY KEY,
		source_id   INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
		key         TEXT    NOT NULL,
		name        TEXT    NOT NULL,
		name_custom TEXT    NOT NULL DEFAULT '',
		logo        TEXT    NOT NULL DEFAULT '',
		grp         TEXT    NOT NULL DEFAULT '',
		kind        TEXT    NOT NULL CHECK (kind IN ('camera', 'stream')),
		stream_ref  TEXT    NOT NULL,
		position    INTEGER NOT NULL,
		hidden      INTEGER NOT NULL DEFAULT 0,
		missing     INTEGER NOT NULL DEFAULT 0,
		UNIQUE (source_id, key)
	);
	CREATE INDEX channels_position ON channels(position);
	CREATE TABLE tvs (
		id         INTEGER PRIMARY KEY,
		name       TEXT    NOT NULL,
		token_hash TEXT    NOT NULL UNIQUE,
		created_at INTEGER NOT NULL,
		last_seen  INTEGER NOT NULL DEFAULT 0,
		revoked    INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE pairings (
		code       TEXT    PRIMARY KEY,
		label      TEXT    NOT NULL,
		expires_at INTEGER NOT NULL,
		tv_id      INTEGER REFERENCES tvs(id) ON DELETE CASCADE,
		token      TEXT    NOT NULL DEFAULT ''
	);`,
	// 2: per-source option to keep only the best-quality copy of duplicated channels.
	`ALTER TABLE sources ADD COLUMN dedupe INTEGER NOT NULL DEFAULT 0;`,
	// 3: admin-set group that source refreshes leave alone; lower-quality copies kept by dedupe.
	`ALTER TABLE channels ADD COLUMN grp_custom TEXT NOT NULL DEFAULT '';
	ALTER TABLE channels ADD COLUMN duplicate INTEGER NOT NULL DEFAULT 0;`,
	// 4: TVs belong to the account (e-mail) that approved them; favorites are per account.
	`ALTER TABLE tvs ADD COLUMN owner TEXT NOT NULL DEFAULT '';
	CREATE TABLE favorites (
		owner      TEXT    NOT NULL,
		channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
		PRIMARY KEY (owner, channel_id)
	);`,
	// 5: server settings edited in the admin (the program guide address).
	`CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
	// 6: built-in accounts (TVLIVE_AUTH=local): users, login sessions, one-time recovery codes.
	`CREATE TABLE users (
		email         TEXT    PRIMARY KEY,
		password_hash TEXT    NOT NULL,
		must_change   INTEGER NOT NULL DEFAULT 0,
		created_at    INTEGER NOT NULL
	);
	CREATE TABLE sessions (
		token_hash TEXT    PRIMARY KEY,
		email      TEXT    NOT NULL REFERENCES users(email) ON DELETE CASCADE,
		expires_at INTEGER NOT NULL
	);
	CREATE TABLE recovery_codes (
		email     TEXT NOT NULL REFERENCES users(email) ON DELETE CASCADE,
		code_hash TEXT NOT NULL,
		PRIMARY KEY (email, code_hash)
	);`,
	// 7: how many channels of a playlist may play at once (the provider's limit; 0 = no limit).
	`ALTER TABLE sources ADD COLUMN max_streams INTEGER NOT NULL DEFAULT 0;`,
	// 8: what each TV reports about itself (app version, model, network), as JSON, and when.
	`ALTER TABLE tvs ADD COLUMN device TEXT NOT NULL DEFAULT '';
	ALTER TABLE tvs ADD COLUMN device_at INTEGER NOT NULL DEFAULT 0;`,
	// 9: the channel each TV played last (shown on the other TVs while it is off).
	`ALTER TABLE tvs ADD COLUMN last_channel INTEGER NOT NULL DEFAULT 0;`,
	// 10: what each TV played and for how long (TVs page history, the TV's Recents).
	// The channel's name is kept so the history outlives the channel.
	`CREATE TABLE tv_history (
		id         INTEGER PRIMARY KEY,
		tv_id      INTEGER NOT NULL REFERENCES tvs(id) ON DELETE CASCADE,
		channel_id INTEGER NOT NULL,
		channel    TEXT    NOT NULL,
		started_at INTEGER NOT NULL,
		ended_at   INTEGER NOT NULL,
		open       INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX tv_history_tv ON tv_history(tv_id, ended_at);
	CREATE INDEX tv_history_ended ON tv_history(ended_at);`,
	// 11: what a TV is: a television ('tv') or a web browser linked from /watch ('browser').
	`ALTER TABLE tvs ADD COLUMN kind TEXT NOT NULL DEFAULT 'tv';`,
}
