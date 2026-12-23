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
	// 12: copies of a channel (source dedupe) name its best copy's key; each account may
	// pick which copy of a channel its TVs play.
	`ALTER TABLE channels ADD COLUMN copy_of TEXT NOT NULL DEFAULT '';
	CREATE TABLE channel_copies (
		owner      TEXT    NOT NULL,
		channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
		copy_id    INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
		PRIMARY KEY (owner, channel_id)
	);`,
	// 13: movies and series of the playlists (their own catalog, not channels), details
	// from the content guide, and where each account stopped watching.
	`CREATE TABLE vod_titles (
		id        INTEGER PRIMARY KEY,
		source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
		kind      TEXT    NOT NULL CHECK (kind IN ('movie', 'series')),
		key       TEXT    NOT NULL,
		name      TEXT    NOT NULL,
		logo      TEXT    NOT NULL DEFAULT '',
		url       TEXT    NOT NULL DEFAULT '',
		position  INTEGER NOT NULL DEFAULT 0,
		missing   INTEGER NOT NULL DEFAULT 0,
		UNIQUE (source_id, kind, key)
	);
	CREATE TABLE vod_categories (
		title_id INTEGER NOT NULL REFERENCES vod_titles(id) ON DELETE CASCADE,
		grp      TEXT    NOT NULL,
		grp_pos  INTEGER NOT NULL,
		ord      INTEGER NOT NULL,
		PRIMARY KEY (title_id, grp)
	);
	CREATE TABLE vod_episodes (
		id       INTEGER PRIMARY KEY,
		title_id INTEGER NOT NULL REFERENCES vod_titles(id) ON DELETE CASCADE,
		key      TEXT    NOT NULL,
		season   INTEGER NOT NULL,
		episode  INTEGER NOT NULL,
		name     TEXT    NOT NULL,
		title    TEXT    NOT NULL DEFAULT '',
		logo     TEXT    NOT NULL DEFAULT '',
		url      TEXT    NOT NULL,
		missing  INTEGER NOT NULL DEFAULT 0,
		UNIQUE (title_id, key)
	);
	CREATE INDEX vod_episodes_order ON vod_episodes(title_id, season, episode);
	CREATE TABLE vod_details (
		title_id   INTEGER PRIMARY KEY REFERENCES vod_titles(id) ON DELETE CASCADE,
		fetched_at INTEGER NOT NULL,
		found      INTEGER NOT NULL,
		data       TEXT    NOT NULL DEFAULT ''
	);
	CREATE TABLE vod_progress (
		owner      TEXT    NOT NULL,
		kind       TEXT    NOT NULL CHECK (kind IN ('movie', 'episode')),
		item_id    INTEGER NOT NULL,
		position   REAL    NOT NULL,
		duration   REAL    NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (owner, kind, item_id)
	);`,
	// 14: what each movie and episode file is (video codec, length), read once from its
	// MP4 index: H.264 files play through go2rtc, shared between TVs.
	`ALTER TABLE vod_titles ADD COLUMN codec TEXT NOT NULL DEFAULT '';
	ALTER TABLE vod_titles ADD COLUMN length REAL NOT NULL DEFAULT 0;
	ALTER TABLE vod_episodes ADD COLUMN codec TEXT NOT NULL DEFAULT '';
	ALTER TABLE vod_episodes ADD COLUMN length REAL NOT NULL DEFAULT 0;`,
	// 15: what each TV may not see: channel groups, single channels or cameras, movie
	// and series categories (kind 'group' | 'channel' | 'movies' | 'series').
	`CREATE TABLE tv_blocks (
		tv_id INTEGER NOT NULL REFERENCES tvs(id) ON DELETE CASCADE,
		kind  TEXT    NOT NULL CHECK (kind IN ('group', 'channel', 'movies', 'series')),
		ref   TEXT    NOT NULL,
		PRIMARY KEY (tv_id, kind, ref)
	);`,
	// 16: subtitles downloaded for movies and episodes, kept so each is fetched once
	// (SubDL's daily limit); name is the title they were fetched for.
	`CREATE TABLE vod_subtitles (
		kind       TEXT    NOT NULL CHECK (kind IN ('movie', 'episode')),
		item_id    INTEGER NOT NULL,
		lang       TEXT    NOT NULL,
		name       TEXT    NOT NULL,
		release    TEXT    NOT NULL DEFAULT '',
		cues       TEXT    NOT NULL,
		fetched_at INTEGER NOT NULL,
		PRIMARY KEY (kind, item_id, lang)
	);`,
	// 17: when each channel, title and episode arrived, for Novidades: the provider's date
	// (an Xtream panel's "added") and when tvlive first stored it. Rows from before stay 0
	// (unknown: never new).
	`ALTER TABLE channels ADD COLUMN added_at INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE channels ADD COLUMN first_seen INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE vod_titles ADD COLUMN added_at INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE vod_titles ADD COLUMN first_seen INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE vod_episodes ADD COLUMN added_at INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE vod_episodes ADD COLUMN first_seen INTEGER NOT NULL DEFAULT 0;
	CREATE INDEX vod_episodes_added ON vod_episodes(added_at);
	CREATE INDEX vod_episodes_first_seen ON vod_episodes(first_seen);`,
	// 18: a series season's episodes as TMDB tells them (names, synopses, stills), kept so
	// each season is asked once in a while.
	`CREATE TABLE vod_seasons (
		title_id   INTEGER NOT NULL REFERENCES vod_titles(id) ON DELETE CASCADE,
		season     INTEGER NOT NULL,
		fetched_at INTEGER NOT NULL,
		data       TEXT    NOT NULL,
		PRIMARY KEY (title_id, season)
	);`,
	// 19: movies and series an account starred, listed in Favoritos after the channels. A
	// title that leaves the playlist keeps its row (missing=1 hides it) and shows again when
	// it comes back.
	`CREATE TABLE vod_favorites (
		owner    TEXT    NOT NULL,
		kind     TEXT    NOT NULL CHECK (kind IN ('movie', 'series')),
		title_id INTEGER NOT NULL REFERENCES vod_titles(id) ON DELETE CASCADE,
		added_at INTEGER NOT NULL,
		PRIMARY KEY (owner, kind, title_id)
	);`,
	// 20: a channel the admin marked as not the same channel as others of the same name
	// (qualities are linked by name across groups; this one stays apart).
	`ALTER TABLE channels ADD COLUMN no_link INTEGER NOT NULL DEFAULT 0;`,
	// 21: a movie's TMDB id as the Xtream panel gives it (one film's copies share it), and
	// the copy of a film each account picked (film: its key, see internal/films).
	`ALTER TABLE vod_titles ADD COLUMN tmdb_id INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE vod_copy_picks (
		owner    TEXT    NOT NULL,
		film     TEXT    NOT NULL,
		title_id INTEGER NOT NULL,
		PRIMARY KEY (owner, film)
	);`,
	// 22: where a movie's or episode's intro, recap and credits are (TheIntroDB, else its
	// subtitle), kept so each is worked out once in a while; name is the item it was for.
	`CREATE TABLE vod_skips (
		kind       TEXT    NOT NULL CHECK (kind IN ('movie', 'episode')),
		item_id    INTEGER NOT NULL,
		name       TEXT    NOT NULL,
		data       TEXT    NOT NULL,
		fetched_at INTEGER NOT NULL,
		PRIMARY KEY (kind, item_id)
	);`,
	// 23: a playlist whose channels the TVs see grouped by what they are (Esportes,
	// Abertos, Notícias…) instead of its own groups.
	`ALTER TABLE sources ADD COLUMN smart_groups INTEGER NOT NULL DEFAULT 0;`,
	// 24: the trailers a YouTube channel (@ingresso-com) had for a movie, kept so it is
	// searched once in a while: key is channel|name words|year, keys its video ids
	// (comma-separated, best first; "" when it had none).
	`CREATE TABLE channel_trailers (
		key        TEXT    PRIMARY KEY,
		keys       TEXT    NOT NULL,
		checked_at INTEGER NOT NULL
	);`,
}
