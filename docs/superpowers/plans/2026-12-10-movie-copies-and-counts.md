# One row per film, best copy first, Sobre counts once — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Movie lists show one row per film (per category); the film's page plays its best copy (4K dubbed → HD dubbed → 4K subtitled → HD subtitled), lets the account pick another, and falls back on failure; Sobre counts channels, movies and series once; server and app ship as 0.57.0.

**Architecture:** A new `server/internal/films` package keys films (TMDB id, else clean name + year) and ranks copies. Lists collapse copies server-side; a new `GET /api/tv/vod/copies?id=` gives a film's ranked copies with the account's pick and each copy's progress; `POST /api/tv/vod/copy` saves a pick. The TV's movie page asks for copies and drives Assistir/Continuar, the Qualidade dialog and the fallback.

**Tech Stack:** Go + Gin + SQLite (`go test`), ES5 TV app (`node --test`).

**Spec:** `docs/superpowers/specs/2026-12-10-movie-copies-and-counts-design.md`

## Global Constraints

- Rank: not [L] before [L]; then 4K/UHD before the rest; then list order. Film key `t:<tmdb>` / `n:<fold(clean name)>|<year>`; a titled id never joins a name key.
- TMDB id of a movie = `vod_titles.tmdb_id` (panel) else its details' `tmdbId`.
- Skip a failed copy 30 min on that TV; the saved pick never changes on a fallback.
- ES5 in `tv/src`; strings pt+en; no `git commit`; server version = interface version = 0.57.0.

## Review Focus

- A film whose only copies are [L] still plays (the first [L]).
- Favorites/Recentes rows of a non-best copy open the same film page with the same copies.
- Category with two copies of one film lists it once; a film in two categories shows in both.
- The Xtream list without `tmdb` → name keys only, nothing breaks.
- Counts: a channel linked in two groups counts once; hidden dedupe copies never counted.

---

### Task 1: Store — TMDB ids and copy picks
**Files:** `server/internal/store/migrations.go` (21: `ALTER TABLE vod_titles ADD COLUMN tmdb_id INTEGER NOT NULL DEFAULT 0; CREATE TABLE vod_copy_picks (owner TEXT NOT NULL, film TEXT NOT NULL, title_id INTEGER NOT NULL, PRIMARY KEY (owner, film))`), `store/news.go` (`ProviderDates.MovieTMDB map[string]int64` applied to `tmdb_id`), `store/vod.go` (`MovieTMDBIDs() (map[int64]int64, error)`, `SetVODCopyPick(owner, film string, titleID int64) error`, `VODCopyPicks(owner string) (map[string]int64, error)`); tests in `store`.
- [ ] Tests `TestProviderTMDBIDsAreStoredOnMovies`, `TestMovieTMDBIDsFallBackToDetails`, `TestCopyPicksPerAccountAndFilm`. Red; implement; green.

### Task 2: Xtream sync reads `tmdb`
**Files:** `server/internal/sources/xtream.go` (`xtreamItem.TMDB flexInt json:"tmdb"`, `TMDBID flexInt json:"tmdb_id"`; movies fill `MovieTMDB`; one log line "N of M movies with a TMDB id"); test `xtream_test.go`.
- [ ] Test `TestProviderDatesCarryMovieTMDBIDs` (both field names, string and number). Red; implement; green.

### Task 3: `internal/films`
**Files:** create `server/internal/films/films.go`, `films_test.go`.
**Produces:** `type Copy struct{ UHD, HDR, Subtitled bool }`; `func Parse(name string) Copy`; `func Key(name string, tmdb int64) string`; `func Group(titles []store.VODTitle, tmdb map[int64]int64) (keyOf map[int64]string, copies map[string][]store.VODTitle)` (copies ranked).
- [ ] Tests: Parse ("Oppenheimer 4K [HDR]", "[L]", "UHD"), Key (tags/year/accents; id wins), Group ranking (4K dub, HD dub, 4K [L], HD [L]), id-known never merged with name-only. Red; implement; green.

### Task 4: Server answers
**Files:** `server/internal/web/vod.go` (catalog + search collapse per film; categories map copies → the film's row once), `news.go` (movies once per film), new `server/internal/web/copies_vod.go` (`GET /api/tv/vod/copies?id=` → `{copies:[{id, uhd, hdr, subtitled, progress}], copy}`; `POST /api/tv/vod/copy {id, copyId}`), `blocks.go` (counts deduped), `router.go`; tests.
- Row id = the film's best copy; row progress = the newest-updated progress among its copies.
- `copy` = the account's pick if still a copy, else the copy with unfinished progress updated last, else the first.
- [ ] Tests: `TestCatalogShowsAFilmOncePerCategory`, `TestSearchAndNewsShowAFilmOnce`, `TestVODCopiesRankedWithPickAndProgress`, `TestVODCopyPickSavedPerFilm` (foreign id → 404), `TestInfoCountsCountEachOnce`. Red; implement; `go test ./...` green.

### Task 5: TV — film page copies, Qualidade, fallback
**Files:** `tv/src/api.js` (`vodCopies(id)`, `vodCopy(id, copyId)`), `tv/src/app.js` (movie page asks copies; Assistir/Continuar play `copy`; button `quality` → dialog like `pickCopy`; file error on a movie with more copies → next copy from the position, `brief` notice; 30-min skip), `tv/src/i18n.js` (labels: `copy.dubbed` Dublado/Dubbed, `copy.subtitled` Legendado/Subtitled, `title.qualityButton` Qualidade/Quality, `msg.copyFallback` "{from} indisponível — assistindo em {to}" / "{from} unavailable — watching in {to}"); tests.
- [ ] Tests: `the movie page plays its best copy`, `Qualidade lists the copies, a pick is saved and plays`, `a copy that fails falls to the next one from where it was`, api tests. Red; implement; `npm test` green.

### Task 6: One version + deploy
**Files:** `tv/test/notes.test.js` (+ test: `config.xml` version equals `server/internal/version` Version), `tv/src/notes.js` (0.57.0), versions 0.57.0 both.
- [ ] Red (0.48.0 vs 0.56.0) → bump both → green; full suites; deploy (backup `bak-2026-12-10-0.56.0`, migration 21); verify; check the log for the TMDB-id line after the next refresh.
