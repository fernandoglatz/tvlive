# Web player: watch tvlive in a browser

Date: 2026-12-03 · Status: draft, awaiting approval

## Intent

Watch the same channels as the TVs from a web browser, on a computer or a phone: the
channel list, groups, favorites, guide, Recentes, Outras TVs and rewind, as on the TV app.
Playlist channels must play for any M3U list someone adds on the Sources page, so the
conversion to a browser-friendly format has to happen on the fly through go2rtc. Nothing
can be set up per list.

## Goals

- `/watch` on the tvlive server opens the TV app in the browser, for signed-in accounts.
- Desktop Chrome, Edge and Firefox; Android Chrome; iPhone/iPad Safari (iOS 17.1+).
- Cameras and playlist channels play through go2rtc, which tvlive already registers on demand
  (`ffmpeg:<url>#video=copy#audio=aac`, in memory, per channel).
- The browser counts as a TV: it links to the signed-in account without typing a code, uses
  a place of a playlist's "channels at once" and appears on the TVs page with its history.
  Its Recentes, rename and remote channel changes work like any TV's.
- Usable by mouse, keyboard and touch.

## Non-goals

- Converting the video (transcoding). Video is passed through unchanged. Channels whose video
  the browser cannot decode (MPEG-2 anywhere, HEVC on most browsers) show a clear message.
  Converting can come later, per channel, if needed.
- Direct playback of the playlist's own addresses in the browser (no go2rtc). Browsers cannot
  play `.ts` streams, and `http` addresses are blocked on `https` pages.
- Chromecast and AirPlay, picture-in-picture, background audio on phones, a separate
  desktop-style layout.

## Anti-goals

- A second app to keep in step with the TV app. The browser runs the same `tv/src` code.
- Streams that open from a public `https` page to a LAN `http` address and then fail
  silently because of mixed content.
- Endless "No signal, retrying…" loops for a channel that can never play in this browser.

## Constraints found in the code

- The TV app (`tv/`) is ES5 and starts only on Tizen or webOS (`Platform.detect` returns null
  otherwise; `main.js` then does nothing). Its pointer support (hover, click, wheel) already
  exists for LG's Magic Remote.
- The layout is a fixed 1920×1080 canvas (`ui.css`).
- Playback: `MsePlayer` (go2rtc over WebSocket, MediaSource) and a direct engine (AVPlay or
  `<video>`). After an MSE error that happened before the first frame, `Player.fallback()`
  switches to direct.
- Camera and channel stream URLs are built on `lanBase()`, which is `TVLIVE_LAN_BASE_URL`
  for requests through the trusted proxy. That address is plain `http` on the LAN in the
  documented setups.
- In the proxy deployment, `/api/tv`, `/api/ws` and `/healthz` bypass the OAuth proxy.
  Everything else, `/watch` included, goes through it.
- The server image is built from `server/` alone and holds only the binary.

## Approaches

- **A. The TV app in browser mode, served by tvlive (picked).** It adds a third platform,
  "browser". The server serves `tv/index.html` and `tv/src` at `/watch` and links the
  browser as a TV of the signed-in account. Every TV feature comes along for free. The
  trade-off is a TV-style screen (full-screen video with an overlay list).
- **B. A new watch page in the admin**, built for mouse and touch. It's nicer on a desktop,
  but favorites, the guide, Recentes and the limit handling would be built a second time and
  kept in step from then on.

The person picked A: one app to maintain, and the browser behaves like another TV.

## Design

### Server

1. **Serving the app.** `GET /watch` (admin group: sign-in required, so it goes through the
   OAuth proxy in proxy mode) serves `index.html` from `TVLIVE_WATCH_DIR`. The server
   changes the page as it serves it:
   - it removes the Tizen `$WEBAPIS/webapis/webapis.js` script;
   - it adds `<meta name="viewport" content="width=device-width, initial-scale=1, minimum-scale=1, maximum-scale=1, viewport-fit=cover">` (no zooming out: the 1920 px canvas would widen the phone's layout);
   - it adds an inline `window.TvLiveWatch = {version: "<server version>"}` before the app's scripts.

   `GET /watch/src/*` and `/watch/icon.png` serve the files as they are (only those).
   Without `TVLIVE_WATCH_DIR`, `/watch` answers 404 with a short explanation. The page lives
   at `/watch/`; `/watch` redirects there so the page's relative `src/…` paths resolve. The
   app talks to the server it was served from: the server address in `config.js` stays
   empty, so API calls are relative (`/api/tv/…`).
2. **Image.** The Docker build context moves to the repository root (`docker build -f
   server/Dockerfile .`, compose `build: {context: .., dockerfile: server/Dockerfile}`, plus
   a root `.dockerignore`). The image copies `tv/index.html`, `tv/icon.png` and `tv/src` to
   `/watch` and sets `TVLIVE_WATCH_DIR=/watch`. In development: `TVLIVE_WATCH_DIR=../tv`.
3. **Kind of TV.** Migration 11 adds `tvs.kind TEXT NOT NULL DEFAULT 'tv'` (`'tv'` or
   `'browser'`). `store.TV` gets `Kind`.
4. **Linking.** `POST /watch/link` (admin group, same-origin check) takes `{label}`. It
   creates a TV of kind `browser`, owned by the signed-in account and named after the label
   (e.g. "Chrome · Android", cut to 40 characters), and answers `{token}`. The app keeps the
   token in `localStorage` like a TV does. Each linked browser is one entry on the TVs page,
   which can rename and revoke it.
5. **Stream addresses for browsers.** For a `browser` TV, `/api/tv/channels` builds camera
   and channel stream URLs on the address the browser used (`requestBase`: `https` behind a
   proxy that sends `X-Forwarded-Proto`), never on `TVLIVE_LAN_BASE_URL`. TVs keep the
   current rule. Without go2rtc, a browser's playlist channels have no `mse` address.
6. **TVs page.** A browser shows a `computer` icon instead of `tv`. The top bar gets a "Watch"
   link to `/watch`.

### TV app, browser platform (`platform.js`, `main.js`)

1. **Detection.** `Platform.detect` returns the browser platform when `window.TvLiveWatch`
   is set and the page is neither Tizen nor webOS. Tests keep getting null without it.
2. **Platform.**
   - `name: 'browser'`.
   - `label()`: browser and OS from the user agent ("Firefox · Linux").
   - `appVersion()`: `TvLiveWatch.version`.
   - `device()`: `{platform: 'Browser', model: <label>, language}`.
   - `exit()`: goes to the admin (`/`).
   - `start()`: links first when there is no token (`POST /watch/link`, with the session
     cookie), then resolves.
3. **Keys.**
   - Arrows: as on the TV. Enter: OK.
   - Escape or Backspace: Back. PageUp/PageDown: CH+/CH−. Digits: go to a number.
   - G: Guide. F: full screen on or off.
   - Keys typed into the search box stay with the search box, as today.
4. **Screen.** The 1920×1080 canvas is scaled to fit the window, centered on black
   (`transform: scale(min(w/1920, h/1080))`), again on resize and orientation change.
   Pointer hit testing is by element, so scaling does not affect it.
5. **Touch.**
   - Tap: like a click (opens or closes the list; acts on rows, stars and dialog buttons).
   - Vertical swipe over the open list: scrolls it (through `app.wheel`).
   - Vertical swipe on the picture with the list closed: CH+/CH−.
   - Double-tap: full screen. On Android this also locks landscape where the browser allows.
6. **Sound and autoplay.** Browsers block sound until the person interacts with the page. If
   unmuted playback is refused, the picture plays muted and a "Click (tap) for sound" button
   shows; the first click, tap or key unmutes.
7. **Lifecycle.** A hidden tab keeps playing (it is a browser, not a TV going to the
   background). Closing the tab stops the long-poll, so the server sees the browser offline
   within ~15 s and frees its playlist place.
8. **No direct playback.** In the browser, the direct engine is a stub that fails at once
   with "unsupported", so a channel with no go2rtc address shows "This channel can't play in
   this browser" with no retry. A go2rtc error is never a reason to fall back. If it says the
   codecs do not match (go2rtc's codec-mismatch error), it shows the same message with no
   retry. Any other go2rtc error (the provider resetting ffmpeg's connection, `exec: timeout`)
   goes through the TV's usual "No signal (…), retrying…" path every 5 s. Production logs show
   13 such failures in 7 days, which TVs hid by playing directly.
9. **iPhone/iPad.** Where `MediaSource` is missing, `ManagedMediaSource` is used instead,
   with `video.disableRemotePlayback = true` and the source attached through `srcObject`.
   The `<video>` elements get `playsinline`. `MsePlayer` takes an `attach(video, ms)`
   function instead of `createObjectURL`, so main.js picks how to attach.
10. **Unlinked.** If the browser's token stops working (revoked), it shows "This browser was
    unlinked. Reload the page to link it again." instead of the TV pairing screen.

### Tests

- **Go:**
  - `/watch` is served with the Tizen script removed and the viewport and version added.
  - `/watch` needs sign-in; files outside `src/` and `icon.png` are refused.
  - `/watch` is 404 without `TVLIVE_WATCH_DIR`.
  - `/watch/link` creates an owned browser TV and returns a working token; it refuses
    cross-site posts.
  - A browser TV's stream URLs use the request address, even behind the trusted proxy.
  - Migration 11.
  - The TVs page icon.
- **Node:**
  - Browser platform detection, label, device and keys.
  - Linking when there is no token, and not when there is one.
  - The scale-to-fit function.
  - Touch gestures mapping to wheel, channel and full screen.
  - Muted autoplay falling back to the sound button.
  - The stub direct engine's message, with no retry.
  - `MsePlayer` with an injected `attach` (MediaSource and ManagedMediaSource).
  - The unlinked message.

## Left to the builder

- Exact UA parsing (a short table of browser and OS names is enough).
- How swipe thresholds and the double-tap window are tuned.
- Styling of the sound button and the unlinked message (consistent with `ui.css`).

## Calls made by Claude (not discussed)

- Video is never converted; unsupported codecs get a message.
- The browser links itself on first visit; each browser is its own TV entry.
- A hidden tab keeps playing.
- Exiting goes to the admin.
- The app version shown for a browser is the server's version.
- iPhone support is built to go2rtc's documented approach (ManagedMediaSource) but cannot be
  tried on a device here.
