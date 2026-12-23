# tvlive on Android TV and Fire TV — design

Date: 2026-12-23 · Status: implemented (2026-12-23), not yet tried on a device

## Intent

Run the tvlive TV app on Android TVs and Amazon Fire TV Sticks, the way it already runs on
Samsung (Tizen) and LG (webOS): paired with a code, driven by the remote, with the
interface sent by the server so later interface changes reach these devices without a
reinstall. Android phones are out of scope: they keep using the web player (`/watch/`).

## Goals

- One APK that installs and runs on Android TV (Google TV included) and Fire TV (Fire OS).
- Shows up on the TV launcher (Android TV Leanback banner, Fire TV "Your Apps").
- The same shell as the other TVs: `index.html` + `src/loader.js` load the server's
  interface, falling back to the packaged `app.html`.
- Remote control: D-pad, OK, Back, Play/Pause, and the channel/menu keys a remote has.
- Live channels and cameras over MSE (go2rtc), movies/series and direct streams in the
  plain `<video>` — the same engines LG uses.
- Built from this machine with one script, installed over the network with `adb`.

## Non-goals

- Android phones/tablets (the web player covers them).
- Native video (ExoPlayer). It can be added later as another engine behind the WebView if
  HEVC/MKV playback proves weak on these devices.
- Publishing to Google Play or the Amazon Appstore.
- A native (Compose/Leanback) rewrite of the interface.

## Anti-goals

- A shell that needs reinstalling for interface changes (that would defeat the loader).
- Diverging behaviour: the Android app must not fork the interface's logic; differences
  stay inside `platform.js`, as for Tizen and webOS.

## Approaches considered

- **A. WebView shell (chosen).** A minimal Kotlin app with a full-screen WebView that loads
  the packaged `tv/` shell; a small JavaScript bridge for Back, exit, version and device
  details. Reuses everything; playback relies on the WebView's Chromium (MSE works; direct
  HEVC/MKV depends on the device's decoders).
- **B. A + ExoPlayer.** Better codec coverage, but a new player engine and a native/JS
  video bridge; deferred until A shows a need.
- Dropped: a native rewrite (duplicates the interface, loses server-sent updates); a PWA
  (Android TV has no Chrome to install one from, and the web player sits behind oauth).

The user picked A.

## Design

### Android project — `tv/android/`

- Gradle project (Kotlin DSL) with the Gradle wrapper checked in; one module `app`,
  package/applicationId `com.fernandoglatz.tvlive` (the webOS id).
- `minSdk 22` (Fire OS 5 / Android 5.1, the oldest Fire TV still around), `targetSdk` the
  current stable one, Java 17 toolchain.
- **Manifest:** one activity, landscape, `singleTask`, with intent filters `MAIN` +
  `LAUNCHER` and `MAIN` + `LEANBACK_LAUNCHER`; `android:banner` (320×180, made from
  `tv/icon.png` on the app's background colour `#0b0f14`) and `android:icon`;
  `uses-feature android.software.leanback required=false` and
  `android.hardware.touchscreen required=false`; permissions `INTERNET` and
  `ACCESS_NETWORK_STATE` / `ACCESS_WIFI_STATE` (device details);
  `usesCleartextTraffic=true` through a network security config (LAN builds talk plain
  HTTP to the server, like the LG projector's).
- **Activity:** full-screen (immersive, no system bars), keeps the screen on, hosts one
  WebView:
  - loads `file:///android_asset/www/index.html`; JavaScript and DOM storage on;
    `allowFileAccess`, `allowUniversalAccessFromFileURLs` on — the server sends no CORS
    headers, and the TV apps on Tizen/webOS also call it from a local origin;
    `mediaPlaybackRequiresUserGesture=false`; mixed content always allowed.
  - `WebChromeClient.getDefaultVideoPoster` returns a transparent 1×1 bitmap (Android
    WebView otherwise draws a grey play button over a loading `<video>`).
  - hardware acceleration on; the WebView keeps focus.
- **Keys:** the WebView already turns D-pad and Enter/OK into page `keydown` events
  (37–40, 13). The activity intercepts the keys the WebView does not hand on reliably and
  sends them to the page as a synthetic `keydown` with a fixed code (via
  `evaluateJavascript` calling a function the bridge script defines):
  Back (`KEYCODE_BACK`), Play/Pause/PlayPause (85, 126, 127), Channel Up/Down (166/167),
  Menu (82), Guide (172), digits on remotes that have them. Home is left to the system.
  The mapping lives in one small pure Kotlin object so it can be unit-tested.
- **Bridge** (`addJavascriptInterface`, exposed as `window.TvLiveAndroid`):
  `exit()` → `finish()`; `version()` → `versionName`; `device()` → JSON with
  `model` (`Build.MANUFACTURER` + `Build.MODEL`), `firmware` (`Build.DISPLAY`),
  `platform` (`"Android <release>"`, or `"Fire OS"` + version when
  `Build.MANUFACTURER == "Amazon"`), `panel` (4K / Full HD from the display mode), `ip`,
  `network` (Ethernet / Wi-Fi), `ssid` when readable, `language`. Fields it cannot read
  are left out (the server's dialog already skips empty rows).
- **Versioning:** `versionName` = the app version from `tv/config.xml` (one version for all
  builds, as webOS does); `versionCode` = major·1 000 000 + minor·1 000 + patch, passed in
  by the packaging script.
- **Signing:** one release keystore, kept in `certificates/android/` (git-ignored, never
  printed), created by the packaging script on first run with a generated password stored
  beside it. Every later APK is signed with it, so `adb install -r` updates in place
  (Android refuses an update signed by another key).

### Server address — home network first, then the public host

User's decision (2026-12-23): the Fire Stick may be away from home, like the remote LG TV.
The build takes a list of addresses, tried in order: `TVLIVE_SERVER` may hold several,
comma-separated (e.g. `http://192.168.100.252:8095,https://tvlive.fernandoglatz.com`).

- At every cold start the activity, before loading the page, probes each address but the
  last with `GET <address>/healthz` (1.5 s timeout) and takes the first that answers `200`
  with body `ok`; if none does, it takes the last address without probing (the public
  host puts `/healthz` behind oauth; only `/api/tv/` and `/api/ws` are open there).
- The bridge exposes the choice as `TvLiveAndroid.server()`; the Android build's
  `src/config.js` reads it (`server: TvLiveAndroid.server()`, the last address as the
  fallback when the bridge is missing), so `loader.js` and `main.js` stay untouched.
- One pairing works on both addresses (same server, same token); the server already
  answers camera URLs with the address the TV used (`lanBase`), so no server change.
- The choice holds until the app is started again (a network change mid-session is out of
  scope).

### Web app — `tv/src/platform.js`

A new `android(w)` platform, detected by `w.TvLiveAndroid`, checked after Tizen and webOS
and before the browser:

- `name: 'android'` (gives `html.android` for CSS); key names for the codes the activity
  sends (Back, ChannelUp/Down, Play, Pause, PlayPause, Guide) plus arrows/Enter/digits.
- `isBackKey`, `searchDoneKey` (Back, OK, ↑/↓, as webOS), `ignoredKey` → false,
  `setup` no-op, `start` reads `TvLiveAndroid.device()` once, `exit` → bridge,
  `appVersion` → the server interface's version when remote, else
  `TvLive.Config.version`, `label` → e.g. "Amazon AFTKA" / "Android TV <model>", `device`.
- `main.js` needs no change beyond what `platform.name !== 'tizen'` already implies (the
  HTML `<video>` direct engine). Whether `html.android` needs the `webos.loading`
  video-hiding rule is checked on a device and added to `ui.css` only if it shows.

### Packaging — `tv/scripts/package-android.sh`

`TVLIVE_SERVER=<url> scripts/package-android.sh [out.apk]`, mirroring
`package-webos.sh`:

- validates each comma-separated `TVLIVE_SERVER` address with the same pattern; reads the version from `config.xml`;
- stages `index.html`, `app.html` (both without the `$WEBAPIS` script), `icon.png`, `src/`
  into `tv/android/app/src/main/assets/www/` (generated, git-ignored), writing the server
  and version into `src/config.js` (the server read from the bridge, the last address
  as fallback), and the address list into the Gradle build (`BuildConfig.SERVERS`);
- `TVLIVE_ANDROID_STAGE=<dir>` only stages (no SDK needed: used by the tests);
- otherwise runs `./gradlew assembleRelease` with the version name/code and the keystore,
  and copies the signed APK to `out.apk`.
- A personal wrapper `local/build-tv-android.sh` (git-ignored, like the webOS one) holds
  the home server's address.

### Install (README)

A new "Android TV and Fire TV" section: enable developer options and network/ADB
debugging (Fire TV: Settings → My Fire TV → Developer options → ADB debugging; Android
TV: Settings → About → press Build seven times, then Developer options → USB/network
debugging), then `adb connect <ip>:5555`, `adb install -r tvlive.apk`, accept the prompt on
the TV, and open tvlive from the apps row. Updates are the same `adb install -r`, and
interface changes arrive from the server as on the other TVs.

### Build environment

JDK 17 and the Android SDK command-line tools (platform, build-tools) in `~/Android/Sdk`,
installed on this desktop; the README lists what is needed.

## Tests

- `tv/test/platform.test.js`: Android detection order, key names, Back/search keys,
  `exit` and `device` through a fake `TvLiveAndroid`, version fallback.
- `tv/test/package.test.js`: Android staging writes the server and version, strips
  `$WEBAPIS`, refuses odd server addresses, leaves the repository's `config.js` alone.
- `tv/android`: JVM unit tests for the key mapping, the version code and the address
  choice (first answering address, last as fallback, wrong body refused).
- The existing suites (`npm test` in `tv/`, `go test ./...` in `server/`) stay green.
- Manual: install on a Fire TV Stick and an Android TV; pair; zap channels and cameras;
  play a movie; Back and exit.

## Left to the builder

- Exact Gradle/AGP/Kotlin versions (current stable), banner artwork details.
- Whether a key the WebView already delivers correctly needs the synthetic path at all
  (keep the synthetic path only where a device shows the need).
- Bumping the TV app version in `tv/config.xml`.

## Out of this change

Deploying or installing on any device happens only when the user asks.
