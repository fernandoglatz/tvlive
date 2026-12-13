# Atores menu Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An "Atores" menu entry listing the actors of the kept casts, actor search in Buscar via TMDB, and Sobre without the in-between row.

**Architecture:** Two new TV endpoints in `server/internal/web/actors.go` (stored list from `vod_details` via a new store query; TMDB `/search/person` through the details finder). The TV app gets an `actors` list mode whose rows open the existing actor screen (`openPerson`), and Buscar appends actor rows.

**Tech Stack:** Go (gin, SQLite), ES5 TV app, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-13-actors-menu-design.md`

## Global Constraints

- English in code, comments, identifiers; pt-BR + English i18n strings.
- No commits (user rule): stage nothing, leave changes in the working tree.
- Every change ships with tests; run `go test ./...` in `server/` and `npm test` in `tv/`.

## Review Focus

- An actor in several titles with different photos/names → one row, the first non-empty photo.
- Kept details from before ids (`"people":[{"name"…`) or invalid JSON → skipped, no 500.
- A title blocked for this TV or `missing = 1` → its actors don't count.
- Buscar with TMDB off or failing → movies/series still show; actor group absent.
- Back from the actor screen opened from Atores/Buscar → the list on the same row.

---

### Task 1: Store — kept casts

**Files:** Modify `server/internal/store/vod.go`; Test `server/internal/store/store_test.go`

**Produces:** `type CastEntry struct { TitleID int64; Kind string; People string }` (raw JSON of `$.people`) and `func (s *Store) VODCasts() ([]CastEntry, error)` — every non-missing title with valid details JSON whose `people` is a non-empty array.

- [ ] Test `TestVODCastsListsKeptCastsOfPresentTitles`: two titles with details (one with people, one with `"people":[]`), one missing title with people, one invalid JSON → one entry, with `TitleID`, `Kind`, and `People` parsing back to the people.
- [ ] Run, see it fail; implement with `json_extract(d.data,'$.people')` guarded by `json_valid`; run, pass.

### Task 2: TMDB — person search

**Files:** Modify `server/internal/tmdb/tmdb.go`, `server/internal/details/details.go`; Test `server/internal/tmdb/tmdb_test.go`, `server/internal/details/details_test.go`

**Produces:** `type PersonHit struct { ID int64; Name, Photo string }`; `func (c *Client) SearchPerson(ctx, query string) ([]PersonHit, error)` (`/search/person`, `language=pt-BR`, `include_adult=false`, photo `w185`); `func (f *Finder) SearchPerson(ctx, query string) ([]tmdb.PersonHit, error)` (nil, nil when TMDB off).

- [ ] Tests: the request path/params and parsing (photo URL, empty profile → ""); finder with TMDB off returns no hits, no error.
- [ ] Implement; run `go test ./internal/tmdb ./internal/details`.

### Task 3: Web — `/api/tv/actors` and `/api/tv/actors/search`

**Files:** Create `server/internal/web/actors.go`, `server/internal/web/actors_test.go`; Modify `server/internal/web/router.go`

**Consumes:** `Store.VODCasts`, `blockedTitles`, `tmdbOn`, interface `PersonSearch { SearchPerson(ctx, q) ([]tmdb.PersonHit, error) }` on `s.VODInfo`.
**Produces:** JSON `{actors: [{id, name, photo, titles}]}` for both.

- [ ] Test `TestTVActorsListsTheKeptCastOnce`: two titles sharing an actor (titles 2), a blocked title's actor excluded, an actor without id excluded, sorted by folded name ("Álvaro" before "Bruno"); 401 unpaired; 404 TMDB off.
- [ ] Test `TestTVActorsSearchPutsKnownActorsFirst`: TMDB hits [unknown, known] → [known (titles 1), unknown (titles 0)]; empty q → `[]`; TMDB off → `[]`; TMDB error → 500; max 20.
- [ ] Implement, register routes next to `/person`; run `go test ./internal/web`.

### Task 4: TV — Atores list and Buscar group

**Files:** Modify `tv/src/api.js`, `tv/src/channels.js` (MENU: `actors` after `series`), `tv/src/app.js`, `tv/src/ui.js`, `tv/src/i18n.js`; Test `tv/test/app.test.js`, `tv/test/api.test.js`, `tv/test/listnav.test.js`

**Consumes:** Task 3 endpoints. **Produces:** `api.actors()`, `api.actorSearch(q)`; rows `{id, number, name, logo, group, actor: true, titles}`.

- [ ] Tests: menu order includes `actors` after `series`; hovering Atores loads `/api/tv/actors` and shows rows grouped by first letter (`#` for non-letters); the details panel shows the photo and "2 títulos"; OK opens the actor screen (`api.person(id)`); Back returns to the list with the same row; Buscar adds an "Atores" group after Filmes/Séries; a failed actor search leaves movies/series.
- [ ] Implement: `mode === 'actors'` in `modeRows`, `LIST_MODES`, list head, empty text ("Nenhum ator ainda: abra filmes e séries"), `ui` row class (`vod nostar`), `listKey` Enter → `openPerson(id, 'list')`; `searchVod` also asks `api.actorSearch`.
- [ ] Run `npm test` in `tv/`.

### Task 5: TV — Sobre without the in-between row

**Files:** Modify `tv/src/app.js` (hoverMenu skips `info`; drop `countRows`/`about.open` use), `tv/src/i18n.js`; Test `tv/test/app.test.js`

- [ ] Update tests: moving onto Sobre keeps the previous list mode; OK opens the screen; Back from the screen leaves the menu on Sobre with the previous list.
- [ ] Implement; run `npm test`.
