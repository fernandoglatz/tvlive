# The TV interface from the server — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The installed TV app becomes a loader that runs the interface the server serves (the packaged copy as fallback), and offers newer interfaces in a dialog.

**Architecture:** `tv/index.html` becomes the loader page (`src/loader.js`); today's page moves to `tv/app.html`. The server serves the interface (from the image's `/watch/`) under `/api/tv/app/…` with the TV's token; the web player keeps serving the interface page (now `app.html`). The running interface reports its version and asks the server's manifest to offer updates.

**Tech Stack:** Go (`server/`), ES5 (`tv/`), `node --test`, `go test`.

**Spec:** `docs/superpowers/specs/2026-12-09-remote-interface-design.md`

## Global Constraints

- The token on every `/api/tv/app/…` call: `Authorization: Bearer` (XHR) or `?token=` (links, scripts).
- Unpaired TV, no manifest, `shell` above the loader's (`SHELL = 1`), a file failing, or no start in 20 s → `app.html`.
- Manifest timeout 5 s; start timeout 20 s; update check at start, every 30 min and on each changes bump.
- The dialog never over a file playing or paused; "Depois" holds for that version until restart; TVs only (not the web player).
- ES5; pt + en strings; no commits; deploy and installs only when the user says.

## Review Focus

- A TV paired after start: next start loads the server's interface (no token at start → packaged) — Task 2 test.
- The server's `config.js` never replaces the loader's (the built-in server address) — Task 1 test (excluded from the manifest).
- A version other than the current one asked (a deploy between manifest and files) → 404 → fallback — Task 1 + Task 2 tests.
- The web player still loads (now from `app.html`) — Task 1 test.
- The dialog does not come back after "Depois" when the changes poll bumps again — Task 3 test.

---

### Task 1: Server — `/api/tv/app/…` and the web player on `app.html`

**Files:** new `server/internal/web/tvapp.go` (+ `tvapp_test.go`), `router.go` (routes), `watch.go` (reads `app.html`), `tvapi.go` (`tvFromRequest` also takes `?token=` — only used by the app files; or a helper `tvFromRequestOrQuery`), `server/Dockerfile` (`COPY tv/index.html tv/app.html tv/config.xml tv/icon.png /watch/`).

**Produces:** `GET /api/tv/app/manifest` → `{"version":"0.38.0","shell":1,"files":{"css":["src/ui.css"],"js":["src/i18n.js",…,"src/main.js"]}}` (from `app.html`'s `<link rel="stylesheet" href>` and `<script src>`, without `$WEBAPIS…` and `src/config.js`; version from `/watch/config.xml`'s `version="…"`); `GET /api/tv/app/:version/body.html` (between `<body>` and the first `<script`); `GET /api/tv/app/:version/src/*path` (files under `/watch/src`, no `..`); 401 without a token, 404 for another version, `Cache-Control: no-cache` on the manifest, `max-age=86400` on versioned files.

- [ ] Tests (temp WatchDir with `app.html`, `config.xml`, `src/a.js`, `src/ui.css`): manifest content and order, config.js left out; body cut; file served with `?token=` and with the header; 401/404 (wrong version, `..`, missing); web player page still served from `app.html`.
- [ ] Implement; `go vet ./... && go test ./...`.

### Task 2: TV — the loader

**Files:** new `tv/src/loader.js` (+ `tv/test/loader.test.js`), `tv/index.html` (loader page: webapis, config.js, loader.js), new `tv/app.html` (today's `index.html`), `tv/scripts/package-wgt.sh` + `package-webos.sh` (ship `app.html`), `tv/src/main.js` (`root.TvLiveStarted && root.TvLiveStarted()` after `app.start()`), `tv/src/platform.js` (appVersion prefers `TvLive.Running.version`).

**Produces:** `TvLive.Loader.run(deps)` with deps `{storage, xhr(method, url, headers, timeoutMs) → Promise<{status, text}>, server, shell, doc, setTimeout, go(url)}`; on success `root.TvLive.Running = {version, remote: true}`; packaged: `{version: Config.version, remote: false}`.

- [ ] Tests: no token → `go('app.html')` without asking; manifest 401/500/timeout/bad JSON → app.html; `shell: 2` → app.html; success → body set from body.html, css link then scripts appended in order with `?token=`, each after the previous loads; a script error → app.html; `TvLiveStarted` within 20 s → stays (and clears the timer); no start → app.html.
- [ ] Implement; `npm test`.

### Task 3: TV — the update dialog

**Files:** `tv/src/api.js` (`appManifest()`), `tv/src/app.js` (check at start, every 30 min, on changes bump; dialog via `openChoice`; reload via `deps.reload`), `tv/src/main.js` (deps.reload = `location.reload`, `deps.runningVersion`), `tv/src/i18n.js`.

- [ ] Tests: newer version on a channel → dialog "Nova versão do tvlive disponível (0.38.0). Atualizar agora?" [Atualizar agora, Depois]; Atualizar → reload; Depois → not asked again for that version (changes bump, 30-min check); a movie playing or paused → waits, shows when the file ends / the menu opens; same or older version → nothing; the web player → never.
- [ ] Implement; `npm test`.

### Task 4: Release prep

- [ ] Versions: server 0.46.0, TV 0.38.0; full suites; build the packages (Samsung `.wgt`, webOS `.ipk` LAN and public); a render check of the loader page is not needed (no visible UI).
- [ ] Report; deploy and install only when the user says.
