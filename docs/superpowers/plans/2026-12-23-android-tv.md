# tvlive on Android TV and Fire TV — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An APK that runs the tvlive TV shell on Android TV and Fire TV, home server first, public host as fallback.

**Architecture:** A Kotlin activity hosts a full-screen WebView on `file:///android_asset/www/index.html` (the same `tv/` shell). A `TvLiveAndroid` JavaScript bridge gives the page the chosen server, version, device details and exit; the activity injects the remote keys the WebView does not deliver as synthetic `keydown`/`keyup`. `platform.js` gains an `android` platform.

**Tech Stack:** Kotlin, Android Gradle Plugin 8.7.3, Gradle 8.10.2 wrapper, compileSdk/targetSdk 35, minSdk 22, JUnit 4; ES5 web app tested with `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-23-android-tv-design.md`

## Global Constraints

- `tv/src/*.js` stays ES5 (+ Promise): `tv/test/es5.test.js` enforces it.
- applicationId `com.fernandoglatz.tvlive`; versionName = `tv/config.xml` version; versionCode = major·1 000 000 + minor·1 000 + patch.
- `TVLIVE_SERVER` for Android: one or more comma-separated `^https?://[^/[:space:]"'\\]+$` addresses, tried in order; all but the last probed with `GET /healthz` (1500 ms), accepted only on `200` + body `ok`; the last is used unprobed.
- `loader.js` and `main.js` are not changed (a loader change needs a reinstall on every TV).
- Signing keystore and its password live only in `certificates/android/` (git-ignored); never printed.
- No commits (user's global rule); no device installs unless the user asks.

## Review Focus

- LAN server down/unreachable at start (Fire Stick away from home) → the public address is used after ≤1.5 s, not a hang: `ServerChooserTest.fallsBackToLast`.
- Something else answers on the LAN address (wrong body, 401, redirect) → not taken: `ServerChooserTest.wrongAnswerRefused`.
- A single address given → used without probing: `ServerChooserTest.singleNotProbed`.
- Bridge missing in `config.js` (page opened without the app) → the last address: package test asserts the fallback literal.
- Old server interface without the `android` platform → the loader's 20 s fallback to the packaged `app.html` (no code; noted for deploy).

---

### Task 1: `android` platform in `platform.js`

**Files:**
- Modify: `tv/src/platform.js` (new `android(w)` before the browser section; `detect` checks `w.TvLiveAndroid` after webOS)
- Test: `tv/test/platform.test.js`

**Interfaces:**
- Consumes: `w.TvLiveAndroid` with `server(): string`, `version(): string`, `device(): string` (JSON), `exit(): void`.
- Produces: platform `{name: 'android', keyName, isBackKey, searchDoneKey, ignoredKey, setup, start, exit, appVersion, label, device}`. Key codes the activity injects (Task 3 must use exactly these): Back 461, ChannelUp 427, ChannelDown 428, Play 415, Pause 19, PlayPause 10252, Guide 458; arrows 37–40, Enter 13, digits arrive natively; 33/34 also ChannelUp/Down, 179 PlayPause.

- [ ] Step 1: tests — `detects Android from the app bridge` (detect order: tizen > webos > android > browser); `Android keys` (names for 461, 427, 428, 33, 34, 415, 19, 10252, 179, 458, 37–40, 13, digits; `isBackKey(461)` true; `searchDoneKey` true for 461, 13, 38, 40); `Android device details and label from the bridge` (device JSON `{model:'Amazon AFTKA', platform:'Fire OS 7.6', ip:'192.168.1.9'}` → `device()` equals it, `label()` `'Amazon AFTKA'`; bad JSON / throwing bridge → `{}` and label `'Android TV'`); `Android exit and version` (exit calls bridge; `appVersion` = remote version when `TvLive.Running.remote`, else `TvLive.Config.version`, else `bridge.version()`).
- [ ] Step 2: `cd tv && npm test` → the new tests fail.
- [ ] Step 3: implement.
- [ ] Step 4: `cd tv && npm test` → all pass (es5 included).

### Task 2: Android packaging script

**Files:**
- Create: `tv/scripts/package-android.sh`
- Modify: `.gitignore` (`tv/android/.gradle/`, `tv/android/**/build/`, `tv/android/local.properties`, `*.apk`)
- Test: `tv/test/package.test.js`

**Interfaces:**
- Produces: `TVLIVE_SERVER=<a>[,<b>…] scripts/package-android.sh [out.apk]`; `TVLIVE_ANDROID_STAGE=<dir>` stages `<dir>/www/{index.html,app.html,icon.png,src/}` only. Otherwise stages into a temp dir and runs `tv/android/gradlew assembleRelease -PtvliveAssets=<dir> -PtvliveVersionName=<v> -PtvliveVersionCode=<n> -PtvliveServers=<list>` with env `TVLIVE_KEYSTORE`, `TVLIVE_KEYSTORE_PASSWORD` (created with `keytool` into `certificates/android/tvlive.jks` + `password.txt` on first run), copies `app/build/outputs/apk/release/app-release.apk` to out.
- Staged `src/config.js`: `server: (root.TvLiveAndroid && root.TvLiveAndroid.server()) || '<last>', version: '<v>'`.

- [ ] Step 1: tests — `Android packaging stages the shell with the bridge's server and the last address as fallback` (two addresses; config contains `root.TvLiveAndroid.server()` and `'https://tv.example'`; version; no `$WEBAPIS` in either html; `icon.png`; repo `config.js` untouched); `Android packaging refuses odd addresses` (`''`, `tvlive.local`, `http://a,tvlive.local`, quote injection → exit 1); `Android version code` (script prints it with `TVLIVE_ANDROID_STAGE`: `0.68.0` → `68000`).
- [ ] Step 2: run → fail.  Step 3: implement.  Step 4: run → pass.

### Task 3: Android app

**Files:**
- Create: `tv/android/{settings.gradle.kts,build.gradle.kts,gradle.properties,gradlew,gradlew.bat,gradle/wrapper/*}`, `tv/android/app/build.gradle.kts`, `app/src/main/AndroidManifest.xml`, `app/src/main/res/{xml/network_security_config.xml,drawable/banner.xml,drawable-nodpi/tvlive_icon.png,values/strings.xml}`, `app/src/main/java/com/fernandoglatz/tvlive/{MainActivity.kt,ServerChooser.kt,RemoteKeys.kt,DeviceInfo.kt,Bridge.kt}`
- Test: `app/src/test/java/com/fernandoglatz/tvlive/{ServerChooserTest.kt,RemoteKeysTest.kt}`

**Interfaces:**
- `ServerChooser.parse(list: String): List<String>`; `ServerChooser.choose(servers: List<String>, healthy: (String) -> Boolean): String`; `ServerChooser.httpHealthy(base: String, timeoutMs: Int = 1500): Boolean` (`GET base + "/healthz"`, no redirects, `200` and trimmed body `ok`).
- `RemoteKeys.pageCode(androidKeyCode: Int): Int?` — BACK→461, CHANNEL_UP→427, CHANNEL_DOWN→428, MEDIA_PLAY→415, MEDIA_PAUSE→19, MEDIA_PLAY_PAUSE→10252, MENU→458, GUIDE→458, MEDIA_REWIND→37, MEDIA_FAST_FORWARD→39; others null (left to the WebView). `RemoteKeys.script(code: Int, type: String): String` — JS dispatching a bubbling `KeyboardEvent` of `type` with `keyCode`/`which` defined as `code`, on `document.activeElement || document`.
- `Bridge` (`@JavascriptInterface` `server()`, `version()`, `device()`, `exit()`), registered as `TvLiveAndroid`.
- `BuildConfig.TVLIVE_SERVERS` (String) from `-PtvliveServers`; versionName/Code from the properties (defaults `0.0.0`/1).

- [ ] Step 1: JUnit tests — `ServerChooserTest`: `firstHealthyWins`, `fallsBackToLast` (healthy always false → last, last never probed), `singleNotProbed`, `wrongAnswerRefused` (local `com.sun.net.httpserver` answering 401 / `nope` / 302 → `httpHealthy` false; `ok` → true; closed port → false within 1.5 s), `parseTrimsAndDropsEmpty`. `RemoteKeysTest`: the table above; `script` contains `keydown` and `461`.
- [ ] Step 2: install SDK (cmdline-tools → `platforms;android-35`, `build-tools;35.0.0`, `platform-tools` in `~/Android/Sdk`), generate wrapper; `./gradlew testDebugUnitTest` → fails.
- [ ] Step 3: implement the classes, manifest (LAUNCHER + LEANBACK_LAUNCHER, banner, leanback/touchscreen not required, INTERNET, ACCESS_NETWORK_STATE, network security config allowing cleartext), activity (immersive, keep screen on, probe on a background thread then `loadUrl`, WebView settings per spec, transparent default video poster, `dispatchKeyEvent` injecting mapped keys down/up, Back never closes the activity itself).
- [ ] Step 4: `./gradlew testDebugUnitTest` → pass; `TVLIVE_SERVER=http://192.168.100.252:8095,https://tvlive.fernandoglatz.com scripts/package-android.sh /tmp/…/tvlive.apk` builds; `aapt2 dump badging` shows the id, version, leanback launcher.

### Task 4: Docs, version, wrapper

**Files:** `README.md` (Android TV / Fire TV section, build env), `tv/config.xml` (0.68.0), `local/build-tv-android.sh` (git-ignored; the two home addresses).

- [ ] Docs/config only — nothing to test beyond the full suites: `cd tv && npm test`, `cd server && go test ./...`.
