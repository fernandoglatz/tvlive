# Novidades Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A "Novidades" menu entry listing the channels, radios, movies, new series and series with new episodes of the last N days (admin setting, default 14).

**Architecture:** Migration 17 gives channels, titles and episodes a provider date (`added_at`) and a first-seen date (`first_seen`); the upserts stamp first-seen on insert; after an m3u refresh a background job reads the Xtream API's dates. `GET /api/tv/news` answers what is new for this TV; the TV app gets a `news` list mode grouped by type.

**Tech Stack:** Go server (`server/`, `go test`), ES5 TV app (`tv/`, `node --test`).

**Spec:** `docs/superpowers/specs/2026-12-09-novidades-design.md`

## Global Constraints

- Migration number 17 (16 is subtitles, by the other session).
- Rows existing at migration time: `first_seen = 0` (never new).
- A row's date = `added_at` if > 0, else `first_seen`; 0 is never new.
- Window: setting `news_days`, default **14**, accepted 1–90.
- Provider credentials never in logs or errors (strip the URL from `*url.Error`).
- The API job never fails nor delays the refresh: runs after it, in the background.
- TV code ES5; strings in pt and en; messages via `flash`/`say`/`inform` (not `ui.message`).
- No `git commit`; no deploy without the user's go-ahead. Versions: server 0.43.0, TV 0.34.0.

## Review Focus

- The API is down / answers HTML / times out → refresh still OK, warning logged without the password — Task 3 test.
- A hidden channel (m3u channels start hidden) or one blocked for this TV is never listed — Task 4 test.
- A series whose old episodes have no date and one new episode → "Novos episódios", not "Nova série" — Task 2 test.
- Setting out of range (0, 500, "abc") → stored value unchanged / default 14 — Task 4 test.
- The menu shifts by one entry: every test that walks the menu by count still lands where it meant — Task 5 (suite).

---

### Task 1: Store — dates on every row

**Files:** `server/internal/store/migrations.go` (17), `store.go` (Store clock, `UpsertChannels`), `vod.go` (`upsertVODBatch`), new `news.go`; tests `news_test.go`.

**Interfaces — Produces:**
- `func (s *Store) SetClock(now func() time.Time)` (default `time.Now`).
- Inserts stamp `first_seen = now().Unix()` in `UpsertChannels` and in `upsertVODBatch` (titles and episodes); updates never touch it.
- `type ProviderDates struct { Live, Movies, Episodes map[string]int64 }` — stream id ("433151") → unix time.
- `func (s *Store) SetProviderDates(sourceID int64, d ProviderDates) error` — matches channels by the stream id of `stream_ref`, movies by `url`, episodes by `url` (of that source's titles), sets `added_at`; ids not given are left as they are.
- `func StreamID(url string) string` — last path segment without extension, only when all digits; else "".
- `func (s *Store) NewsDays() int` — `news_days` setting, default 14, clamped to 1..90.

- [ ] Tests: `TestFirstSeenIsStampedOnInsertOnly` (insert at t1, refresh at t2: first_seen stays t1; a new key at t2 gets t2; rows from before migration stay 0); `TestSetProviderDatesMatchesByStreamID` (channel `http://h/u/p/433151`, movie `http://h/movie/u/p/449740.mp4`, episode `http://h/series/u/p/9001.mkv` get their dates; a non-Xtream URL is untouched); `TestStreamID` (`.../449740.mp4`→"449740", `.../433151`→"433151", `.../abc.mp4`→"", ""→""); `TestNewsDaysDefaultsAndClamps` ("", "0", "500", "abc" → 14 / 1 / 90 / 14; "7" → 7).
- [ ] Run `go test ./internal/store` → FAIL; implement; → PASS.

### Task 2: Store — what is new

**Files:** `server/internal/store/news.go`; test `news_test.go`.

**Interfaces — Produces:**
- `type NewChannel struct { ID int64; Added int64 }`
- `type NewTitle struct { ID int64; Name, Logo string; Added int64 }`
- `type NewSeries struct { NewTitle; NewEpisodes, Season, Episode int }` — NewEpisodes 0: a new series; else how many episodes arrived, and the latest one's season/episode.
- `func (s *Store) NewChannels(since int64) ([]NewChannel, error)` — not missing, date ≥ since, newest first (hidden filtering is the web layer's).
- `func (s *Store) NewMovies(since int64) ([]NewTitle, error)` — not missing, newest first.
- `func (s *Store) NewSeries(since int64) ([]NewSeries, error)` — over episodes not missing: a series is new when its oldest dated episode is ≥ since **and it has no undated episode**; otherwise, when it has episodes ≥ since, it has new episodes (Added = the newest of them). Newest first.

- [ ] Tests: `TestNewChannelsAndMoviesNewestFirst` (provider date beats first_seen; 0 never new; missing excluded); `TestNewSeriesTellsNewFromNewEpisodes` (all episodes recent → NewEpisodes 0; old undated episodes + 2 recent → NewEpisodes 2, Season/Episode of the latest; provider-dated old episodes + 1 recent → 1).
- [ ] Run → FAIL; implement; → PASS.

### Task 3: Sources — the Xtream dates after a refresh

**Files:** new `server/internal/sources/xtream.go`, `refresh.go`; test `xtream_test.go`.

**Interfaces — Produces:**
- `type XtreamAccount struct { Base, User, Pass string }`; `func XtreamAccountOf(movieURL string) (XtreamAccount, bool)` — from `<base>/movie/<user>/<pass>/<id>.<ext>`.
- `func FetchProviderDates(ctx context.Context, hc *http.Client, a XtreamAccount, since time.Time, pause time.Duration) (store.ProviderDates, error)` — `get_live_streams` (`stream_id`, `added`), `get_vod_streams` (same), `get_series` (`series_id`, `last_modified`), then `get_series_info&series_id=` for series modified ≥ since (`episodes` map of season → list of `{id, added}`). Numbers may come as strings or numbers. Errors never carry the URL.
- `Refresher.Background func(func())` (nil: `go fn()`); after a successful m3u refresh, `RefreshSource` hands the job to it: find a movie URL of the source (`store.VODMovieURL(sourceID) (string, error)`), `FetchProviderDates` with since = now − NewsDays − 1 day, a 20-minute context and a 300 ms pause, then `SetProviderDates`; failure → `log.Printf("warning: playlist %q: provider dates: %v", …)`.

- [ ] Tests (httptest server playing `player_api.php`): `TestXtreamAccountOf` (ok and non-Xtream); `TestFetchProviderDatesReadsEveryKind` (string and numeric `added`; only series modified since are asked their info); `TestFetchProviderDatesErrorsHideTheCredentials` (server closed → error string has neither user nor password; HTML answer → error); `TestRefreshStoresProviderDatesAfterTheRefresh` (Background runs inline; dates land; an API failure leaves the refresh OK and `LastError` empty).
- [ ] Run `go test ./internal/sources` → FAIL; implement; → PASS.

### Task 4: Web — `/api/tv/news` and the admin setting

**Files:** new `server/internal/web/news.go`, `router.go` (`tv.GET("/news", s.tvNews)`), `sources.go` (save `news_days`), `admin.go` (page data `NewsDays`), `templates/sources.html` (field), `internal/i18n/catalog.go` (`src.newsDays`); test `news_test.go`.

**Interfaces — Produces:** `GET /api/tv/news` → `{"days":14,"channels":[ids],"movies":[{"id","name","logo","added","progress"}],"series":[{"id","name","logo","added","newEpisodes","latest":{"season","episode"}}]}`; channels limited to `visibleChannels` minus this TV's blocks (extract `func (s *Server) tvChannels(tv store.TV) (map[int64]channels.TVChannel, error)` from `tvRecent` and use it in both); titles minus `titleBlocked`; `progress` as Recentes does.

- [ ] Tests: `TestTVNewsListsWhatIsNew` (visible new channel listed, hidden one and blocked one not; movie with progress; new series and series with new episodes shaped as above; no token → 401); `TestSourcesFormSavesTheNewsWindow` ("7" stored; "0", "500", "abc" leave it unchanged; page shows the value).
- [ ] Run `go test ./internal/web` → FAIL; implement; → PASS; `go vet ./...`, `go test ./...`.

### Task 5: TV — the Novidades list

**Files:** `tv/src/channels.js` (MENU: `'news'` after `'recent'`), `tv/src/api.js` (`news()`), `tv/src/app.js` (mode `news`, `loadNews`, rows, LIST_MODES), `tv/src/ui.js` (MENU_LABELS, empty text with days), `tv/src/i18n.js`; tests `app.test.js`, `listnav.test.js`, `api.test.js`.

**Interfaces:** `api.news()` → the server answer. Rows: channels/radios are copies of the channel with `group` = `t('list.channelsGroup')` ("Canais") or `t('list.radios')`; movies `{id, number: 3000000 + i, name, logo, group: t('list.movies'), vod: 'movie', progress}`; series `{…, vod: 'series', name: "Dark · Novos episódios · T2 E5" | "Dark · Nova série", title: 'Dark'}`; the title page uses `item.title || item.name`. Groups in the order Canais, Rádios, Filmes, Séries, only those with rows. Strings: `menu.news` Novidades/New, `list.news`, `news.newSeries` "Nova série"/"New series", `news.newEpisodes` "Novos episódios · T{s} E{e}"/"New episodes · S{s} E{e}", `list.noNews` "Nada novo nos últimos {days} dias"/"Nothing new in the last {days} days", `list.channelsGroup` Canais/Channels.

- [ ] Tests: `Novidades lists what is new by type, newest first` (groups, row names, OK on a channel plays it, OK on a movie opens its page, OK on a series opens its page titled "Dark"); `Novidades with nothing new says so with the window`; `a failed news answer keeps the list and flashes nothing` (list stays, no crash); listnav menu order test updated; tests that walk the menu by count shifted by one (toMovies 5→6, toSeries 6→7 and the like).
- [ ] Run `npm test` → FAIL; implement; → PASS.

### Task 6: Release prep

- [ ] Bump server 0.43.0, `tv/config.xml` 0.34.0; `go vet ./...`, `go test ./...`, `npm test`.
- [ ] OCR review (delegation) of the changed files; fix High/Medium.
- [ ] Do not deploy: report to the user, who approves the deploy (server overlay or full tree, migration 17, TV app on lg50un).
