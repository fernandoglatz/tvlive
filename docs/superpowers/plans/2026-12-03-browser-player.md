# Web Player Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Watch tvlive in a browser (desktop and mobile) at `/watch/`, running the TV app with a new "browser" platform; the browser links itself as a TV of the signed-in account.

**Architecture:** The Go server serves `tv/index.html` (rewritten on the fly) and `tv/src` from `TVLIVE_WATCH_DIR` behind admin sign-in, links browsers as TVs of kind `browser`, and builds their stream URLs on the address they used. The ES5 TV app gains a browser platform, a browser-only helper module (screen fit, touch gestures, sound button, no-direct engine), and injectable MediaSource attach for iPhone's ManagedMediaSource.

**Tech Stack:** Go 1.26 + Gin + SQLite (modernc); ES5 TV app tested with `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-03-browser-player-design.md`

**Repository rule:** never run `git commit` (the user's standing instruction). Each task ends with staging only: `git add <files>`.

## Global Constraints

- TV app code stays ES5 (`tv/test/es5.test.js` checks every file in `tv/src`).
- All identifiers, comments, logs and tests in English; UI strings in both `en` and `pt` catalogs (server `i18n/catalog.go`, TV `src/i18n.js`).
- Every change ships with tests; run `cd server && go vet ./... && go test ./...` and `cd tv && npm test`.
- Browser TV names are cut to 40 characters (`maxTVName` in `server/internal/web/tvs.go`).
- Video is never transcoded; go2rtc source stays `ffmpeg:<url>#video=copy#audio=aac`.
- `/watch` is in the admin route group (sign-in, OAuth in proxy mode); `/api/tv/*` and `/api/ws` stay token-authenticated.
- The 1920×1080 canvas is scaled with `min(w/1920, h/1080)`.

## Review Focus

1. A tab whose stored token was revoked: shows "This browser was unlinked. Reload the page to link it again.", never the pairing code, and does not loop requests. → Task 6 test `unlinked browser shows the message and stops`.
2. Page opened through the HTTPS proxy while `TVLIVE_LAN_BASE_URL` is a LAN `http` address: a browser's `mse`/camera URLs must be `wss://<proxy host>/api/ws…`, never the LAN address. → Task 3 test `TestBrowserStreamsUseTheAddressItUsed`.
3. Typing `f` or `g` in the search box must not toggle full screen or open the guide. → Task 7 test `browser keys ignore events from inputs`.
4. A phone held upright (390×844): the canvas scales to 390/1920 and stays centered, nothing cut off. → Task 7 test `fitScale letterboxes portrait phones`.
5. A playlist channel whose go2rtc start fails transiently (provider resets ffmpeg, `exec: timeout`; 13 times in 7 days in production): the browser keeps retrying through go2rtc instead of declaring the channel unplayable. → Task 7 test `codec mismatch is told apart from other go2rtc errors`.
6. Requests for files outside the app (`/watch/src/../../server/go.mod`, `/watch/config.xml`) are refused. → Task 2 test `TestWatchServesOnlyTheApp`.

---

### Task 1: TV kind in the store

**Files:**
- Modify: `server/internal/store/migrations.go` (append migration 11)
- Modify: `server/internal/store/store.go` (`TV` struct, `queryTVs`)
- Modify: `server/internal/store/history.go` (add `SetTVKind` next to `RenameTV`)
- Test: `server/internal/store/history_test.go`

**Interfaces:**
- Produces: `store.TV.Kind string` (`"tv"` default, `"browser"`); `const store.KindTV = "tv"`, `const store.KindBrowser = "browser"`; `func (s *Store) SetTVKind(id int64, kind string) error` (unknown kind → error `invalid TV kind`, unknown id → `ErrNotFound`).

- [ ] **Step 1: Write the failing test** `TestTVKindDefaultsToTVAndCanBeBrowser`: a new TV lists with `Kind == "tv"`; after `SetTVKind(id, KindBrowser)` it lists `"browser"`; `SetTVKind(id, "phone")` errors; `SetTVKind(9999, KindBrowser)` is `ErrNotFound`.
- [ ] **Step 2: Run** `cd server && go test ./internal/store/ -run TVKind` → FAIL (undefined).
- [ ] **Step 3: Implement** migration 11 `ALTER TABLE tvs ADD COLUMN kind TEXT NOT NULL DEFAULT 'tv';`, scan `kind` in `queryTVs`, `SetTVKind`.
- [ ] **Step 4: Run** `go test ./internal/store/` → PASS.
- [ ] **Step 5: Stage** `git add server/internal/store/`.

### Task 2: Serve the app at /watch/

**Files:**
- Modify: `server/internal/config/config.go` (+ test `config_test.go`)
- Create: `server/internal/web/watch.go`
- Modify: `server/internal/web/router.go`
- Modify: `server/internal/i18n/catalog.go`
- Test: `server/internal/web/watch_test.go`

**Interfaces:**
- Produces: `config.Config.WatchDir string` from `TVLIVE_WATCH_DIR`; handlers `(s *Server) watchPage`, `(s *Server) watchFile`; routes `GET /watch` → 301 `/watch/`, `GET /watch/` → page, `GET /watch/src/*path` and `GET /watch/icon.png` → files.
- Page rewrite (exact): remove the line containing `$WEBAPIS/webapis/webapis.js`; insert after `<head>`: `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">` and `<script>window.TvLiveWatch={version:"<version.Version, JS-escaped>"};</script>`.

- [ ] **Step 1: Write failing tests** in `watch_test.go` using a temp dir holding a fake `index.html` (with the `$WEBAPIS` script line and `<head>`), `src/app.js`, `icon.png`, `config.xml`:
  - `TestWatchServesTheAppPage`: `GET /watch/` → 200, body lacks `webapis.js`, contains the viewport meta and `window.TvLiveWatch={version:"` ; `Cache-Control: no-cache`.
  - `TestWatchRedirectsToTheSlash`: `GET /watch` → 301 `Location: /watch/`.
  - `TestWatchServesOnlyTheApp`: `/watch/src/app.js` 200 with JS content type; `/watch/icon.png` 200; `/watch/config.xml`, `/watch/src/../config.xml`, `/watch/src/..%2fconfig.xml` → 404.
  - `TestWatchNeedsSignIn`: request without `X-Forwarded-User` → not 200.
  - `TestWatchWithoutTheAppSaysSo`: `Cfg.WatchDir == ""` → `/watch/` 404 with text containing `TVLIVE_WATCH_DIR`.
  - In `config_test.go`: `TVLIVE_WATCH_DIR` is read into `WatchDir`.
- [ ] **Step 2: Run** `go test ./internal/web/ -run Watch ./internal/config/` → FAIL.
- [ ] **Step 3: Implement.** Files via `http.FileServer`-free reads: clean `path.Clean("/"+p)`, require prefix `/src/` and no `..`, serve with `c.File(filepath.Join(WatchDir, "src", rel))` only if it is a regular file. i18n key `watch.missing` ("The web player is not installed: set TVLIVE_WATCH_DIR to the TV app folder." / pt) used in the 404 body.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 5: Stage** `git add server/internal/config server/internal/web server/internal/i18n`.

### Task 3: Link browsers, their stream addresses, TVs page

**Files:**
- Modify: `server/internal/web/watch.go` (`watchLink`)
- Modify: `server/internal/web/router.go` (`admin.POST("/watch/link", s.watchLink)`)
- Modify: `server/internal/web/tvapi.go` (`tvChannels` stream base)
- Modify: `server/internal/web/templates/tvs.html`, `templates/layout.html`, `server/internal/i18n/catalog.go`
- Test: `server/internal/web/watch_test.go`

**Interfaces:**
- Consumes: `SetTVKind`, `KindBrowser` (Task 1); `SetTVOwner`, `auth.NewToken()`, `Store.CreateTV`, `maxTVName`.
- Produces: `POST /watch/link` JSON `{label}` → 200 `{"token": "<plain>"}`; 400 on bad JSON; label blank → name `"Browser"`.
- `func (s *Server) streamBase(r *http.Request, tv store.TV) string`: `requestBase(r)` for `KindBrowser`, else `s.lanBase(r)`; `tvChannels` uses it for both `CameraURL` calls.

- [ ] **Step 1: Write failing tests:**
  - `TestWatchLinkCreatesABrowserTVOfTheAccount`: POST `{"label":"Firefox · Linux"}` → token; `ListTVs` has a TV named `Firefox · Linux`, `Kind "browser"`, `Owner defaultUser`; `GET /api/tv/channels` with the token → 200.
  - `TestWatchLinkRefusesCrossSiteAndBadBodies`: `Origin: https://evil.example` → 403; body `nope` → 400; label of 100 runes → name of `maxTVName` runes; blank label → `Browser`.
  - `TestBrowserStreamsUseTheAddressItUsed`: env with `Cfg.LanBaseURL = "http://192.168.1.5:8095"`, go2rtc configured and a camera; browser TV request carrying `X-Forwarded-Proto: https`, `Host: tv.example.com` → camera `url` starts `wss://tv.example.com/api/ws`; a TV of kind `tv` on the same request → starts `ws://192.168.1.5:8095`. (Look at `CameraURL` for the scheme mapping before writing the assertion.)
  - `TestTVsPageMarksBrowsersAndLinksTheWebPlayer`: browser row contains `<span class="icon">computer</span>`; layout has `href="/watch/"`.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement.** Log `Logs.Add(Info, "", fmt.Sprintf("browser %q linked to %s", name, user))`. i18n `nav.watch` ("Watch" / "Assistir"). Nav link uses icon `live_tv`.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` → PASS.
- [ ] **Step 5: Stage.**

### Task 4: Image, compose and docs

No unit tests: build configuration and docs (say so in the report). Verified by a Docker build.

**Files:**
- Modify: `server/Dockerfile` (paths relative to repo root: `COPY server/go.mod server/go.sum ./`, `COPY server/ .`; second stage `COPY tv/index.html tv/icon.png /watch/` and `COPY tv/src /watch/src`; `ENV TVLIVE_WATCH_DIR=/watch`)
- Create: `.dockerignore` (exclude `.git`, `docs`, `tv/test`, `tv/node_modules`, `*.wgt`, `*.ipk`, `deploy/.env`)
- Modify: `deploy/docker-compose.yml`, `deploy/docker-compose.proxy.yml` (`build: {context: .., dockerfile: server/Dockerfile}`)
- Modify: `README.md` (web player section: `/watch/`, needs go2rtc for playlist channels, mobile, iPhone iOS 17.1+, unsupported codecs; config table row `TVLIVE_WATCH_DIR`; development `TVLIVE_WATCH_DIR=../tv`)

- [ ] **Step 1: Edit the files.**
- [ ] **Step 2: Verify** `docker build -f server/Dockerfile -t tvlive:watch-check .` succeeds and `docker run --rm --entrypoint /tvlive tvlive:watch-check version` (or listing `/watch/src/main.js` via a throwaway `docker create` + `docker cp`) shows the app is in the image. If Docker is unavailable, report that it was not verified.
- [ ] **Step 3: Stage.**

### Task 5: Browser platform and linking in the app

**Files:**
- Modify: `tv/src/platform.js` (browser platform; `detect`)
- Modify: `tv/src/api.js` (`link`)
- Test: `tv/test/platform.test.js`, `tv/test/api.test.js`

**Interfaces:**
- Produces: `Platform.detect(w)` → browser platform when `w.TvLiveWatch` and neither Tizen nor webOS. Object: `name: 'browser'`, `keyName(code)`, `isBackKey(code)` (27 Escape, 8 Backspace), `ignoredKey() → false`, `setup()`, `start() → Promise` (resolves), `exit()` (`w.location.href = '/'`), `appVersion()` → `w.TvLiveWatch.version || null`, `label()`, `device()` → `{platform: 'Browser', model: label, language}`.
- Keys: 37–40 arrows, 13 Enter, 27/8 Back, 33 ChannelUp, 34 ChannelDown, 71 (G) Guide, 70 (F) `'Fullscreen'`, digits via `digit()`.
- `Platform.browserLabel(ua) → string` exported for tests: browser in order Edge (`Edg/`), Firefox, Chrome, Safari; OS in order Android, iPhone/iPad (`iOS`), Windows, Mac, Linux; `"<Browser> · <OS>"`, unknown parts `Browser`.
- `api.link(label) → Promise<void>`: `POST /watch/link` (no bearer; XHR `withCredentials` irrelevant, same origin) `{label}`; 200 with `token` → stores `tvlive.token`; otherwise rejects `failure('server', 'link HTTP <status>')`, network → `failure('network')`.

- [ ] **Step 1: Write failing tests:**
  - platform: `detects the browser only on the web player page` (no flag → null; flag → `browser`; flag + `tizen` → tizen); `browser keys` (keyName for 33/34/27/8/70/71/49 → ChannelUp/ChannelDown/Back/Back/Fullscreen/Guide/'1'; isBackKey 27 true); `browser label from the user agent` (Chrome Android, Safari iPhone, Firefox Linux, Edge Windows, empty → `Browser · Browser`); `browser device and version` (`appVersion` `'0.9.0'` from flag; `device().platform === 'Browser'`).
  - api: `link stores the token of a new browser TV` (route `POST /watch/link` 200 `{token:'abc'}` → `hasToken()`; body `{label:'Chrome · Linux'}`); `link rejects when the server refuses` (403 → code `server`, no token stored).
- [ ] **Step 2: Run** `cd tv && npm test` → the new tests FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `npm test` → PASS.
- [ ] **Step 5: Stage.**

### Task 6: Player and app behavior for browsers

**Files:**
- Modify: `tv/src/msePlayer.js` (attach injection, `onMuted`, `unmute`)
- Modify: `tv/src/main.js`, `tv/src/probe.js` callers of `MsePlayer.create`
- Modify: `tv/src/app.js` (`playerError('unsupported')`, `deps.linkOnly`)
- Modify: `tv/src/i18n.js`
- Test: `tv/test/players.test.js`, `tv/test/app.test.js`

**Interfaces:**
- `MsePlayer.create(video, WebSocketCtor, MediaSourceCtor, codecs, attach, now)` — `attach(video, ms)` replaces `createObjectURL`. Main passes `function (v, ms) { v.src = URL.createObjectURL(ms); }` for MediaSource, and for ManagedMediaSource `function (v, ms) { v.disableRemotePlayback = true; v.srcObject = ms; }`.
- `self.onMuted` called once per session when playback fell back to muted; `self.unmute()` sets `video.muted = false` and calls `video.play()`.
- App deps: `linkOnly: true` → where the app would call `pair()` it instead calls `player.stop()`, `ui.hideLoading()`, `ui.message(t('msg.unlinked'))` and stops watching (bump `watchId`) — no API calls after.
- `playerError('unsupported')` → `ui.message(t('msg.browserUnsupported'))`, logs once, **no** retry timer.
- i18n: `msg.unlinked` en "This browser was unlinked. Reload the page to link it again." / pt "Este navegador foi desvinculado. Recarregue a página para vinculá-lo de novo."; `msg.browserUnsupported` en "This channel can't play in this browser" / pt "Este canal não toca neste navegador"; `sound.on` en "Click for sound" / pt "Clique para ativar o som".

- [ ] **Step 1: Write failing tests:**
  - players: `attach receives the video and the media source` (fake attach records args; `video.src` untouched); `onMuted fires when sound is refused and unmute restores it` (reuse the existing refused-play fake; `unmute()` → `muted === false`, `play` called again).
  - Update existing players tests that pass `createObjectURL` to pass an attach function.
  - app: `an unsupported channel says so and does not retry` (`h.app.playerError('unsupported')` → log has `message Este canal não toca neste navegador`; no timer with `ms === 5000`); `unlinked browser shows the message and stops` (harness with `linkOnly: true`, channels answer `err('unpaired')` → `message Este navegador foi desvinculado…`, no `pairing` log line, `api.pair` never called — add a counter to the harness).
- [ ] **Step 2: Run** `npm test` → FAIL.
- [ ] **Step 3: Implement** (harness: add `linkOnly` from `opts` to `App.create` deps).
- [ ] **Step 4: Run** `npm test` → PASS.
- [ ] **Step 5: Stage.**

### Task 7: Browser wiring: screen fit, touch, keys, sound, no direct playback

**Files:**
- Create: `tv/src/web.js` (browser-only helpers, ES5, `root.TvLive.Web`)
- Modify: `tv/src/main.js` (browser branch), `tv/index.html` (`<script src="src/web.js">` before `main.js`, `playsinline` on both `<video>`, `<button id="sound" style="display:none">`), `tv/src/ui.css` (`#stage` wrapper scaling, `#sound` style)
- Test: `tv/test/web.test.js`

**Interfaces:**
- Consumes: browser platform (Task 5), `api.link` (Task 5), `MsePlayer` attach/onMuted (Task 6), `linkOnly` (Task 6).
- `Web.fitScale(width, height) → number` = `Math.min(width / 1920, height / 1080)`.
- `Web.gestures(handlers, now) → {start(x, y), move(x, y), end(x, y)}`; handlers `{tap(), doubleTap(), swipe(dy), scroll(dy)}`: movement < 10 px = tap; second tap within 300 ms = doubleTap (the first tap still fires); vertical travel ≥ 60 px with |dy| > |dx| = `swipe(dy)` (negative = up) unless `handlers.listOpen()` is true, then `scroll(dy)` on each move.
- `Web.noDirect(setTimeout) → {play(url), stop(), stats() → null, onError, onStarted}`: `play` calls `onError('unsupported')` on the next tick (unless stopped).
- `Web.keyAllowed(ev) → boolean`: false when `ev.target` is an `INPUT`/`TEXTAREA`.
- `Web.codecMismatch(what) → boolean`: true for go2rtc's codec-mismatch error. Before writing the regex, read go2rtc v1.9.15's source for the exact text it sends over the MSE WebSocket (`/api/ws`, `type: "error"`), and pin it in the test.
- main.js browser branch:
  - Skip the `!SERVER` error.
  - Use `Web.noDirect` as the direct engine.
  - `mse.onError(what)` never calls `engines.fallback()`: when `Web.codecMismatch(what)` is true it calls `app.playerError('unsupported')`, otherwise `app.playerError(what)` (the existing 5 s retry).
  - MediaSource: `root.MediaSource || root.ManagedMediaSource`, with the matching attach.
  - Before `boot`: `api.hasToken() ? boot() : api.link(platform.label()).then(boot, showLinkError)`; `showLinkError` shows `msg.offline`.
  - `linkOnly: true`.
  - No suspend on `visibilitychange`.
  - Scale `#stage` on `resize`/`orientationchange`.
  - Touch listeners on `document` feed `gestures`: `swipe(dy)` → `app.key(dy < 0 ? 'ChannelUp' : 'ChannelDown')`, `scroll(dy)` → `app.wheel(-dy)`, `doubleTap` → toggle full screen.
  - Key `Fullscreen` toggles full screen and does not reach `app.key`; full screen also tries `screen.orientation.lock('landscape')` and ignores failure.
  - `mse.onMuted` shows `#sound`; the next click/keydown/touchend calls `mse.unmute()` and hides it.

- [ ] **Step 1: Write failing tests** in `web.test.js` (load `['web.js']`):
  - `fitScale fills a 16:9 window` (`fitScale(1280, 720) === 2/3`).
  - `fitScale letterboxes portrait phones` (`fitScale(390, 844) === 390/1920`).
  - `a short touch is a tap and two quick taps a double tap` (fake clock: taps at 0 and 200 ms → tap, tap, doubleTap; at 0 and 500 → no doubleTap).
  - `a vertical swipe changes channel with the list closed and scrolls it when open` (start 100,500 → end 100,400: `swipe(-100)`; with `listOpen() → true`, moves emit `scroll` and no swipe).
  - `a sideways drag is neither` (dx 200, dy 20 → nothing).
  - `the direct engine refuses every stream` (`play('http://x.ts')`, run timers → `onError('unsupported')`; `stop()` before the tick → nothing).
  - `codec mismatch is told apart from other go2rtc errors` (the exact go2rtc mismatch text → true; `go2rtc: mse: streams: exec: timeout` and `go2rtc: mse: streams: exec/rtsp … Connection reset by peer` → false).
  - `browser keys ignore events from inputs` (`keyAllowed({target:{tagName:'INPUT'}}) === false`, body → true).
- [ ] **Step 2: Run** `npm test` → FAIL.
- [ ] **Step 3: Implement** web.js, then the main.js branch, index.html and ui.css.
- [ ] **Step 4: Run** `npm test` (includes `es5.test.js` over the new file) → PASS; `cd server && go test ./...` → PASS.
- [ ] **Step 5: Real-browser check.** Run the server with `TVLIVE_WATCH_DIR=../tv TVLIVE_AUTH=proxy TVLIVE_TRUSTED_PROXIES=127.0.0.1/32`. Open `/watch/` with `X-Forwarded-User` in headless Chrome (`google-chrome --headless=new --screenshot --window-size=1280,720` cannot set headers: use a tiny local reverse proxy in the scratchpad that adds the header, or `--user-data-dir` + DevTools protocol). Then look at the screenshot: the app shows (no pairing screen) and the server's TVs list gains a `browser` TV. Repeat at `--window-size=390,844`. Report what was and was not verified (no go2rtc here: playback itself is not exercised).
- [ ] **Step 6: Stage.**
