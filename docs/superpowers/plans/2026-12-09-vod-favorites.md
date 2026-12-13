# Favorite movies and series — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** star movies and series anywhere they show; Favoritos lists channels, then Filmes, then Séries.

**Architecture:** a per-account `vod_favorites` table and two TV endpoints; the TV keeps the
favorite titles beside the channels, marks every movie/series row and builds Favoritos from both.

**Tech Stack:** Go/gin + SQLite (server), ES5 TV app (node --test).

**Spec:** docs/superpowers/specs/2026-12-09-vod-favorites-design.md

## Global Constraints

- English in code; every change ships with tests; no git commit.
- TV code stays ES5 (test/es5.test.js).
- Endpoints under /api/tv/ are internet-reachable: TV token required, blocked titles never listed.

## Review Focus

- A favorite title later blocked for the TV, or gone from the catalog (missing=1): not listed.
- Starring fails (server down): the star flips back and a message shows.
- Unstarring in Favoritos removes the row and keeps the cursor on the next one.
- Sobre's count rows never get a star.
- OK on a movie/series row in Favoritos opens its page (not the channel player).

---

### Task 1: Server — table, store, endpoints

**Files:** `server/internal/store/migrations.go` (19), `server/internal/store/vodfav.go` (+test),
`server/internal/web/vodfav.go` (+test), `server/internal/web/router.go`.

**Interfaces — Produces:**
- `func (s *Store) SetVODFavorite(owner, kind string, id int64, on bool) error` — `ErrNotFound` when no
  title of that kind; bumps changes.
- `func (s *Store) VODFavorites(owner, kind string) ([]FavoriteTitle, error)` — present titles, by name.
- `POST /api/tv/vod/favorite {kind, id, favorite}` → 204 / 400 / 404; `GET /api/tv/vod/favorites` →
  `{movies: [vodTitleJSON], series: [vodTitleJSON]}` (progress filled, blocked left out).

- [ ] Tests first (store: set/unset/unknown/kind mismatch/missing hidden/by name/per owner; web: 401,
  400, 404, 204 then listed, blocked hidden); run red; implement; run green.

### Task 2: TV — API, rows, star, Favoritos

**Files:** `tv/src/api.js`, `tv/src/app.js`, `tv/src/channels.js`, `tv/src/ui.js`, `tv/src/ui.css`,
`tv/src/i18n.js`, tests in `tv/test/{api,app,listnav,ui}.test.js`.

**Interfaces — Consumes:** Task 1's endpoints. **Produces:** `api.vodFavorite(kind, id, on)`,
`api.vodFavorites()`.

- [ ] Tests first: star shown/reachable on movie/series rows (not Sobre's); OK on it toggles and
  calls the API; failure reverts + message; Favoritos = channels then Filmes then Séries groups;
  unstar there drops the row; OK opens the page; favorites reload with the channel list;
  Outras TVs star works. Run red; implement; run green; bump tv/config.xml.

### Task 3: Deploy

- [ ] Server version bump, full tree deploy with DB backup (migration 19), verify the TV loads the
  new interface.
