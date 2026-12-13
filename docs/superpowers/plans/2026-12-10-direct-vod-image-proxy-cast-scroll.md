# Direct movies, TMDB images through the server, scrolling cast — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** TMDB pictures load on every TV through tvlive, the cast row scrolls past 6 people, and movies/series play directly (configuration).

**Architecture:** A new `internal/images` disk cache fetches `image.tmdb.org` files on demand; `GET /api/tv/img/:size/:file` serves them (TV token in header or `?token=`). The TV's `api.js` rewrites TMDB links in every JSON answer to that route, so no screen changes. The cast row keeps up to 20 people and shows a window of 6 with ‹ / › marks.

**Tech Stack:** Go 1.26 + Gin (server, `go test`), ES5 TV app (`node --test`).

**Spec:** `docs/superpowers/specs/2026-12-10-direct-vod-image-proxy-cast-scroll-design.md`

## Global Constraints

- Sizes allowed: `w185`, `w300`, `w500`, `w1280`. File names: `^[A-Za-z0-9_-]+\.(jpg|png)$`.
- Upstream only `https://image.tmdb.org/t/p/` (the TMDB client's `DefaultImageBase`); never an open proxy.
- Cast: at most 20 people, 6 visible.
- Repository rules: English in code; no `git commit` (stage nothing unless asked); every change with tests.

## Review Focus

- Two TVs ask the same uncached picture at once → one upstream fetch (test in Task 1).
- Upstream answers 404 / non-image / huge body → 502, nothing kept, next ask retries (Task 1).
- A TMDB link inside nested arrays/objects (credits, people, episodes) → rewritten; non-TMDB links (provider posters, `data:` QR) untouched (Task 3).
- Cast cursor at person 20 → no further move; a title with ≤6 people shows no marks (Task 4).
- Cast list shrinking on redraw (details reloaded) while the window is scrolled → window clamps, no blank slots (Task 4).

---

### Task 1: `internal/images` cache

**Files:** Create `server/internal/images/images.go`, `server/internal/images/images_test.go`

**Interfaces — Produces:**
- `func ValidSize(size string) bool`, `func ValidFile(file string) bool`
- `type Cache struct { Dir string; Base string /* default tmdb.DefaultImageBase */; HTTP *http.Client; MaxBytes int64 /* per file, default 5<<20 */ }`
- `func (c *Cache) Get(ctx context.Context, size, file string) (path string, err error)` — `Dir/<size>/<file>` when kept; else fetches `Base+size+"/"+file`, writes via temp file + rename; concurrent asks for one key share a fetch; non-200, non-`image/*` content type, or body over MaxBytes → error, nothing kept.

- [ ] Tests (httptest upstream): `TestGetFetchesOnceThenServesTheCopy` (2 Gets → 1 upstream hit, same bytes on disk), `TestConcurrentGetsShareOneFetch` (10 goroutines, upstream blocks until all started → 1 hit), `TestUpstreamFailuresAreNotKept` (404, `text/html`, body > MaxBytes → error, no file, a later good answer is fetched), `TestValidSizeAndFile` (w185 ok, w92/original/`../x` no; `abc.jpg` ok, `a/b.jpg`, `x.gif`, `` no).
- [ ] Run red: `cd server && go test ./internal/images/` → compile failure.
- [ ] Implement; run green.

### Task 2: `GET /api/tv/img/:size/:file`

**Files:** Create `server/internal/web/images.go`, `server/internal/web/images_test.go`; modify `server/internal/web/router.go` (field `Images *images.Cache`, route), `server/internal/config/config.go` + test (`ImageDir`, `TVLIVE_IMAGE_DIR`, default `images` beside the database), `server/main.go` (wire `&images.Cache{Dir: cfg.ImageDir, HTTP: &http.Client{Timeout: 15 * time.Second}}`), `README.md` env table, `deploy/.env.example`.

**Interfaces — Consumes:** Task 1. Uses `s.tvFromRequestOrQuery(c)` like `tvTrailer`.

- [ ] Tests: `TestTVImageServesTMDBPictures` (no token → 401; `?token=` → 200, body = upstream bytes, `Content-Type` image/jpeg, `Cache-Control: public, max-age=2592000`; second ask no upstream hit), `TestTVImageRejectsOtherSizesAndNames` (`/w92/a.jpg`, `/w185/a.gif` → 404), `TestTVImageUpstreamFailure` (→ 502), `TestTVImageWithoutCache` (nil → 404); config default `/data/images` and override.
- [ ] Run red; implement; run `go vet ./... && go test ./...` green.

### Task 3: TV rewrites TMDB links

**Files:** Modify `tv/src/api.js`; test `tv/test/api.test.js`.

**Interfaces — Produces:** `api.imageUrl(url) -> string` (exported for tests/other callers); `request` passes parsed JSON through `localImages(data)` before resolving.

- `imageUrl`: `https://image.tmdb.org/t/p/<size>/<file>` (http or https) → `base + '/api/tv/img/<size>/<file>?token=' + encodeURIComponent(token)`; anything else unchanged.
- `localImages`: walks arrays/objects in place, replacing strings via `imageUrl`.

- [ ] Tests: `imageUrl rewrites TMDB pictures to the server and leaves other links alone` (tmdb w185 → `https://srv.test/api/tv/img/w185/abc.jpg?token=tok-1`; provider `http://iptv/x.png`, `data:` unchanged); `answers carry TMDB pictures through the server` (vod details with `people[].photo`, `poster`, `backdrop`, nested `credits[].poster` → rewritten).
- [ ] Run red (`cd tv && node --test test/api.test.js`); implement; run `npm test` green.

### Task 4: Scrolling cast row

**Files:** Modify `tv/src/app.js` (`castOf`, `pauseCast`, `castKey`, `drawCastPick`/`castPickKey`, `point`), `tv/src/ui.js` (`showPauseInfo`: `v.castMore {left,right}` toggles `#cast-left`/`#cast-right`; `pointerTarget`: those ids → `{target:'cast-more', index: -1|1}`), `tv/app.html` + `tv/index.html` if it has the pause markup (marks around `#pause-cast`), `tv/src/ui.css`; tests `tv/test/app.test.js`, `tv/test/ui.test.js`.

**Interfaces:** constants `CAST_MAX = 20`, `CAST_SHOWN = 6`; helper `castWindow(cast, at, top) -> {top, people, more:{left,right}}` — `top` moves only when `at` leaves `[top, top+6)`, clamped to `[0, max(0, n-6)]`. Both the pause screen (`f.castTop`) and the Elenco picker (`castPick.top`) keep a `top` and pass `people` (the 6 shown, the cursor's marked `selected`) and `castMore` to `ui.showPauseInfo`. `point('cast-more', dir, true)` acts like ←/→ on the cast row that is open.

- [ ] Tests (app): `the cast keeps up to 20 people and shows 6 at a time` (25 people → picker shows 6, castMore right only); `→ past the sixth slides the row by one; ← back at the first slides back`; `OK after sliding opens the actor under the cursor` (8th → its id); `a cast of 6 or fewer shows no marks`; pause-screen variant of the slide; `a click on › slides`. (ui): `showPauseInfo shows the ‹ › marks from castMore`; `pointerTarget maps the marks to cast-more`.
- [ ] Run red; implement; `npm test` green.

### Task 5: Movies direct (config) — regression test + deploy note

**Files:** Test `server/internal/web/vodshare_test.go`.

- [ ] Test `TestWithoutVODTemplatesH264FilesPlayDirectly`: Authz with Channels registrar but `VODInput == ""`; start an H.264 movie → answer has direct `url`, no `mse`; registrar saw nothing. Expected to pass at once (behaviour exists); confirm it fails if `vodSharing()` ignored `VODInput` (temporarily, then revert).
- [ ] Deploy (when the user is back): back up tvlive `.env`, remove `TVLIVE_GO2RTC_VOD_INPUT`, bump versions, deploy server (interface included).
