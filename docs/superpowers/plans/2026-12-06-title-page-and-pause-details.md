# Title page, pause details, no signal over the bar — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Netflix-like title page before a movie/series plays, details over a paused file, and no "Sinal" panel over the position bar.

**Architecture:** The title page is a new full-screen layer (`#title`) drawn over the list, which stays open underneath (so Back returns to the exact row, search included); its state (`page`) sits beside `choice`/`exitChoice` in `app.js` and gets keys and pointer first. The pause details are a dimmed layer (`#pauseinfo`) under `#vodbar`, shown 3 s after a pause. Details come from the existing `detailsCache` / `api.vodDetails`; the server's play answer gains an episode's series data so the pause layer always knows the series.

**Tech Stack:** ES5 TV app (`tv/src`, `node --test`), Go server (`server/internal/web`, `go test`).

**Spec:** `docs/superpowers/specs/2026-12-06-title-page-and-pause-details-design.md`

## Global Constraints

- TV code stays ES5 (`tv/test/es5.test.js`); no libraries.
- Every new UI string in pt and en (`tv/src/i18n.js`).
- No `git commit` (user rule); stage nothing unless asked.
- Server version bump (`server/internal/version/version.go`) and TV app version (`tv/config.xml`) bumped for the deploy.

## Review Focus

- A second OK while the page's data loads opens one page (stale answers ignored) — Task 3 test.
- `vodPlay` / `vodSeries` failing: message, no page, list still there — Tasks 3, 4 tests.
- The list's idle timer firing while the page is up must not close the list under it — Task 3 test.
- A paused file whose details request fails still shows its name — Task 5 test.
- The menu opened over a paused file hides the pause details; closing it brings them back — Task 5 test.

---

### Task 1: Server — episode series data in the play answer

**Files:** Modify `server/internal/web/vod.go` (`vodItem`, `vodItemOf`, `tvVODPlay`); Test `server/internal/web/vod_test.go` (`TestVODSeriesPlayAndProgress`).

**Interfaces — Produces:** `/api/tv/vod/play?kind=episode` answer adds `series` (int64, the series title id), `seriesName` (string), `season` (int), `episode` (int), `title` (string, the episode's own title or ""). Movies unchanged.

- [ ] Extend the play struct in the test with `Series int64; SeriesName, Title string; Season, Episode int`; assert for ep1: `Series == dark`, `SeriesName == "Dark"`, `Season == 1`, `Episode == 1`; for ep2 `Title == "O Fim"`.
- [ ] Run `go test ./internal/web -run TestVODSeriesPlayAndProgress` → FAIL.
- [ ] Add `SeriesName, Title string; Season, Episode int` to `vodItem`, fill them in `vodItemOf`'s episode case, emit them in `tvVODPlay` only for episodes.
- [ ] Run `go test ./...` in `server/` → PASS.

### Task 2: TV — no signal panel over the position bar

**Files:** Modify `tv/src/app.js` (`showBar`, `hideBar`), `tv/src/ui.js` (drop `statsAboveBar`), `tv/src/ui.css` (drop `#stats.above-bar`); Test `tv/test/app.test.js`.

- [ ] In the test "shared: ←/→ move inside the buffer…", replace `assert.ok(h.ui.stats.length > 0, …)` with `assert.equal(h.ui.stats.length, 0, 'no signal panel over the bar')`; drop `statsAboveBar` from the harness ui.
- [ ] Run → FAIL.
- [ ] Remove the stats calls from `showBar`/`hideBar` (keep `hideStats` behaviour for the list as is), delete `statsAboveBar` and its CSS.
- [ ] Run `npm test` → PASS.

### Task 3: TV — the title page for movies

**Files:** Modify `tv/index.html` (new `#title` after `#list`), `tv/src/ui.css`, `tv/src/ui.js` (`showTitle`, `hideTitle`, pointer target `title`), `tv/src/i18n.js`, `tv/src/app.js`; Test `tv/test/app.test.js`, `tv/test/ui.test.js`.

**Interfaces — Produces:**
- `ui.showTitle(view, index)` with `view = {name, meta, synopsis, cast, image, loading, buttons: [label…]}`; `ui.hideTitle()`.
- `Ui.pointerTarget` returns `{target: 'title', index}` for `#title-buttons > li`; `#title` is a panel.
- `app.js`: `page = {kind, item, from, info|series, buttons: [{id, label}], index, view}`; `openTitle(kind, item)`, `titleKey(name)`, `closeTitle()`; `loadDetails(kind, id, done)` shared with `updateDetails`; `detailsView(d, name, logo)` → `{name, meta, synopsis, cast, image}`.
- i18n keys: `title.play` ("Assistir"/"Watch"), `title.back` ("Voltar"/"Back"), `title.episodes` ("Episódios"/"Episodes"), `title.continueEp` ("Continuar T{s} E{e}"/"Continue S{s} E{e}"), `title.playEp` ("Assistir T{s} E{e}"/"Watch S{s} E{e}"), `pause.watching` ("Você está assistindo"/"You're watching"), `pause.episode` ("T{s} · E{e}"/"S{s} · E{e}"). Existing `vod.resume` / `vod.start` label Continue / Start over.

Behaviour: OK on a movie row (any mode) → `api.vodPlay` → page with buttons `resume`(Continuar de X)/`start`(Do início)/`back` when `Vod.resumable`, else `play`(Assistir)/`back`. The list stays open under it; `idleId++` while the page shows, `armIdle()` when it closes. ←/→ (and ↑/↓) move with wrap, OK picks, Back = `back`, `Play` key picks the first button, other keys nothing. Picks close the page first, then `beginFile(kind, item, info, position, from, false)`. The movie already playing keeps "OK goes back to it".

- [ ] Tests (app): "OK on a movie opens its page; Assistir plays it from the start" (`ui.title.buttons` = `['Assistir','Voltar']`, no file until OK; then `player.files` `['http://h/2.mp4 @0']`, page hidden); "a started movie's page offers Continuar de 41:10 and Do início" (`movie 1`, position 2470 → `['Continuar de 41:10','Do início','Voltar']`, Do início → `@0`, Continuar → `@2470` in a second run); "Back on the page returns to the list on the same row" (list still open, row unchanged, page hidden); "the page shows the guide's details" (name with year, meta, synopsis after `vodDetails`); "the list's idle timer does not close the list under the page" (`runTimers(10000)` → list still open; after Back the timer is armed again); "a failed vodPlay shows the message and no page"; "two quick OKs open one page" ; "pointer: hovering a button highlights it, a click picks it" (`app.point('title', 1, false)` → index 1; `point('title', 0, true)` plays); "remote Play on the page plays".
- [ ] Test (ui): `pointerTarget` on a `#title-buttons` li → `{target:'title', index}`.
- [ ] Run → FAIL. Implement. Update the existing movie tests that pressed OK once to play (they now press OK twice: page, then Assistir/Continuar) and the old resume-dialog tests for movies.
- [ ] `npm test` → PASS.

### Task 4: TV — the title page for series

**Files:** `tv/src/app.js`, `tv/src/vod.js` (`episodeItems` rows gain `episode: ep.episode`); Test `tv/test/app.test.js`, `tv/test/vod.test.js`.

Behaviour: OK on a series row → `api.vodSeries` → page with `play` (label `title.continueEp` when any episode has progress > 0, else `title.playEp`, on the episode `Vod.resumeIndex` picks), `episodes`, `back`; no episodes → only `episodes`, `back`. `play` loads the series as `episodes` (as `openSeries` does) and `startFile('episode', row, 'episodes', true)`. `episodes` closes the page and shows the episode list from the loaded series (split `openSeries` into fetch + `showEpisodes(series, item)`). OK on an episode row is unchanged.

- [ ] Tests: "OK on a series opens its page: Assistir T1 E1, Episódios, Voltar"; "a series being watched offers Continuar on its episode and plays it where it stopped"; "Episódios on the page lists the episodes"; "a failed vodSeries shows the message". vod.test: rows carry `episode`.
- [ ] Run → FAIL; implement; update the existing tests that opened a series with one OK; `npm test` → PASS.

### Task 5: TV — details over a paused file

**Files:** `tv/index.html` (`#pauseinfo` before `#vodbar`), `tv/src/ui.css`, `tv/src/ui.js` (`showPauseInfo(v)`, `hidePauseInfo()`), `tv/src/app.js`; Test `tv/test/app.test.js`.

**Interfaces:** `ui.showPauseInfo({label, name, line, meta, synopsis})`. `file` keeps `series`, `seriesName`, `season`, `episode`, `title` from the play answer (falling back to `episodes.series` when the file came from the episode list). `PAUSE_INFO_MS = 3000`.

Behaviour: on pause (any way) a timer of 3 s; still paused, no menu, no page → show: label `pause.watching`; movie: name with year, meta `[genre, duration]`, synopsis; episode: series name with year, line `pause.episode` (+ " · title"), the series' meta and synopsis. Details missing → asked once, drawn when they come; failing → the name only. Hidden on resume (a shared one: as the resume starts), end/stop of the file, and while the menu is open; the menu closing over a still-paused file shows them again at once (if they had shown).

- [ ] Tests: "paused 3 s, a movie shows its details over the picture" (no `ui.pause` before 3 s, then `{label:'Você está assistindo', name:'Duna (2021)', …}`); "resuming hides them"; "an episode shows the series and T1 · E2"; "the menu over a paused movie hides them; closing it brings them back"; "details that fail still show the name".
- [ ] Run → FAIL; implement; `npm test` → PASS.

### Task 6: Release

- [ ] Bump `server/internal/version/version.go` (minor) and `tv/config.xml` (minor); `go test ./...`, `npm test`, `go vet ./...`.
- [ ] OCR review (delegation mode) of the changed files; fix High/Medium.
- [ ] Deploy the server (memory `tvlive-release`: uncommitted tree via `git ls-files -co --exclude-standard` minus `certificates/`, DB backup, build, restart) and install the TV app on `lg50un` (`TVLIVE_SERVER=https://tvlive.fernandoglatz.com local/build-tv-webos.sh`, `ares-install --device lg50un`).
