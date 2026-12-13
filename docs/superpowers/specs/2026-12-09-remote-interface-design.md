# The TV interface from the server — design

Date: 2026-12-09 · Status: approved (2026-12-09)

## Why

Every interface change (menus, screens, texts, styles) needs a new app installed on each TV:
Samsungs found by MAC and installed from the server one by one, LGs over ares, TVs asleep,
a remote LG reachable only sometimes. The user wants interface changes to reach the TVs with
a server deploy, as the web player already does.

## Goals

1. The installed app becomes a **loader** (the "shell"): on start it runs the interface the
   server serves, else the copy packaged inside it.
2. A new interface applies **at the next app start**; meanwhile the TV **offers it** in a
   dialog ("Nova versão do tvlive disponível. Atualizar agora?" — **Atualizar agora** /
   **Depois**); "Atualizar agora" reloads into it.
3. After one last install per TV, interface changes need no install.

## Non-goals

- Updating the loader itself, the package's settings (Samsung privileges, the LG manifest)
  or the packaged fallback without an install.
- Keeping downloaded interfaces on the TV (approach B, rejected).
- The web player (already served by the server; it updates on reload).

## Anti-goals

- A TV that shows nothing: any failure to load or start the server's interface falls back to
  the packaged one.
- An older loader receiving an interface it cannot run.
- The update dialog over a playing movie.

## Approaches (picked: A)

- **A. Loader + the interface loaded from the server, the packaged copy as fallback**
  (picked): the server's scripts and styles run in the app's own page, so the Samsung player
  (AVPlay), the remote keys and the LG services keep working.
- B. The loader downloads the code and runs it from storage: falls back to the last download
  instead of the installed version, but runs downloaded text with `eval` (forbidden by the
  review rules) and old TV storage (5 MB) is tight. Rejected.
- C. The app opens the server's page: a remote page loses the device APIs. Rejected.

## How it works

### The package (one last install)

- `index.html` becomes the loader page: the platform scripts it needs (Samsung's
  `$WEBAPIS/webapis/webapis.js`), `src/config.js` (the server address, built in) and
  `src/loader.js`. The current page moves to `app.html` (the packaged interface, unchanged).
- `loader.js` (ES5, small, rarely changed; `SHELL = 1`):
  1. asks `GET <server>/api/tv/app/manifest` (5 s timeout) → `{version, shell, files: {css: [...], js: [...]}}`;
  2. when the answer is fine and `manifest.shell <= SHELL`: fetches
     `/api/tv/app/<version>/body.html` (the interface's markup) and puts it in the page's body,
     adds the styles, then the scripts one after the other (each waits for the previous);
  3. the server's interface tells it started (`window.TvLiveStarted()` from `main.js` once
     the app runs); without that within 20 s, or a script failing to load, or an error thrown
     while loading → `location.replace('app.html')` (the packaged interface);
  4. no token yet (not paired: pairing does not change), no manifest (server down, old
     server, token refused) or a newer `shell` needed → `app.html` at once.
- `TvLive.Running = {version, remote}` tells the interface which version runs and where from;
  the app reports that version (Sobre, the device report) instead of the package's
  (`tizen…appInfo.version` / the built `config.js`), and the server's `config.js` is never
  loaded (the loader's, with the built-in server address, stays).
- Fetching `body.html` from the app needs no CORS on the server: the TVs' packaged apps
  already call the server's API that way (webOS and Tizen with `<access origin="*">`).

### The server

- `GET /api/tv/app/manifest` (the TV's token, as every `/api/tv/` call: an unpaired TV runs
  the packaged interface) → the interface's version (from the
  image's `/watch/config.xml`), the loader version it needs (`shell`, 1 for now) and its
  files in load order (the `<link>` and `<script src="src/…">` of `index.html`, minus the
  platform and the loader's own). `Cache-Control: no-cache`.
- `GET /api/tv/app/<version>/body.html`: the markup between `<body>` and the first `<script`
  of `index.html`; `GET /api/tv/app/<version>/src/*`: the files. All with the token: the
  manifest and the markup with the `Authorization` header (XHR), the styles and scripts with
  `?token=` (a `<link>` or `<script>` cannot send headers; the stream addresses already carry
  it that way). A version that is not the
  current one → 404 (the loader then falls back). Versioned paths are cached
  (`Cache-Control: max-age=86400`).
- Under `/api/tv/…`, so the remote LG reaches it through the public router.
- The Dockerfile copies `tv/config.xml` into `/watch/`.

### The update dialog

- The interface compares the version it runs with the server's (`/api/tv/app/manifest`,
  asked at start and every 30 minutes, and on each `/api/tv/changes` version bump).
- Newer on the server → the dialog, shown when the TV is on a channel or a menu, never over a
  movie or episode playing or paused (it waits until the file ends or the menu opens).
- **Depois**: not asked again for that version until the app starts again (and then it runs
  the new one anyway). **Atualizar agora**: `location.reload()` — the channel, or the movie
  where it was, comes back as on any start.
- Only on the TVs (not the web player), and only when the running interface came from the
  server or is older than the server's.

## Constraints

- ES5 everywhere on the TV; webOS 4 (Chromium 53) and Tizen 5 (2019) included.
- Tests: Go tests for the endpoints; `node --test` for the loader's decisions (manifest,
  fallback, shell version, the 0 key) with fakes, and for the dialog in `app.test.js`.
- The first install of the loader is a normal TV install (every TV once).
- No commits; deploys only when the user says so.

## Calls made by Claude

- (Decided by the user: the files need the token — pairing runs the packaged interface; no
  key to force the packaged interface.)
- 20 s to start, 5 s for the manifest.
- The dialog waits for a quiet moment (no file playing) — the user's "at any moment" read as
  "whenever the TV is not in the middle of a movie".

## Left to the builder

- How `body.html` is cut from `index.html` (markers or the first `<script`).
- The order the files load in (as `index.html` lists them).
