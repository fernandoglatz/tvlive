# Native player on Android TV, and a player per OS — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On Android TV every picture plays in a native ExoPlayer on a hardware video layer (live from go2rtc over RTSP tunnelled through tvlive, with an in-app 5-minute rewind buffer); every platform names its engines in one table.

**Architecture:** `platform.js` gets an `engines` table per platform and `player.js` routes by it. A new `nativePlayer.js` drives the APK's player through the `TvLiveAndroid` bridge. The server adds `/api/tv/rtsp` (WebSocket ↔ go2rtc RTSP, method allowlist, path pinned to the authorized stream). The APK puts a SurfaceView under a transparent WebView, runs Media3 ExoPlayer, and a local RTSP relay that pipes live through the tunnel, records it to a disk ring and replays it for rewind/pause/hold.

**Tech Stack:** ES5 + node --test; Go 1.26 + gin + gorilla/coder websocket (whatever the server already uses); Kotlin, Media3 1.11.2 (exoplayer, exoplayer-rtsp), OkHttp (WebSocket client), JUnit 4.

**Spec:** `docs/superpowers/specs/2026-12-23-android-native-player-design.md` (read its "Corrections after recon").

## Global Constraints

- `tv/src/*.js` ES5 only (es5.test.js). Tizen/webOS/browser behaviour unchanged.
- No second provider connection: native live joins the same go2rtc stream names (`src`) the MSE path uses.
- The tunnel allows only OPTIONS, DESCRIBE, SETUP, PLAY, PAUSE, TEARDOWN, GET_PARAMETER (others: `RTSP/1.0 405 Method Not Allowed`, connection kept); every request URL is rewritten to `rtsp://<go2rtc rtsp>/<authorized src>[/<track suffix>]`.
- Ring buffer: ≤ 300 s, ≤ 400 MB, never leaves < 1 GB free; in `cacheDir/timeshift`, cleared at start and stop.
- Fallback: native live failing before its first frame → MSE (row `fallback`).
- Bridge protocol (exact): command `TvLiveAndroid.player(json)`; events `TvLiveNative.event(json)`:
  - commands `{cmd:'live', seq, url, kind}` (`url`: the `mse` ws(s) address), `{cmd:'file', seq, url, at}`, `{cmd:'stop'}`, `{cmd:'seek', seconds}`, `{cmd:'pause'}`, `{cmd:'resume'}`, `{cmd:'hold'}`, `{cmd:'toggle'}`.
  - events `{seq, type:'started'}`, `{seq, type:'error', message}`, `{seq, type:'ended'}`, `{seq, type:'trace', line}`, `{seq, type:'status', position, duration, paused, live, behind, max, played, stats:{video, audio, width, height, fps, mbps}}` (every 1 s while playing and right after each command).
- No commits unless the user asks; no deploy/install unless asked (installing on the test stick was asked earlier; the server deploy is asked for before verification).

## Review Focus

- RTSP request for another stream / ANNOUNCE through the tunnel → rewritten / 405 (Task 3 tests).
- Old server (no `/api/tv/rtsp`) with the new APK → live falls back to MSE within the first-frame window (Task 2 JS test + Task 4 relay error path).
- Rewind beyond the kept window / before the first keyframe → clamps to the oldest keyframe (Task 6 test).
- Stick storage low → ring keeps fewer minutes, never fails playback (Task 6 test with a fake free-space function).
- Commands racing a new play (stale `seq` events) → ignored (Task 2 test).

---

### Task 1: Engine table per platform

**Files:** Modify `tv/src/platform.js` (each platform object gains `engines`), `tv/src/player.js` (routing by table), `tv/src/main.js` (build engines by name); Test `tv/test/platform.test.js`, `tv/test/players.test.js`.

**Interfaces:**
- Produces: `platform.engines` = `{camera, channel, sharedFile, file, fallback}`; values `'mse'|'av'|'html'|'native'|null`. tizen `{mse, mse, mse, av, av}`, webos `{mse, mse, mse, html, html}`, browser `{mse, mse, mse, html, null}`, android `{native, native, native, native, mse}`.
- `Player.create(byName, policy, opts)`: `byName` = `{mse, av, html, native}` (missing ones absent); `opts.proxy` as today. Live `play(ch)`: camera → `policy.camera`; channel with `ch.mse` → `policy.channel` (or `policy.sharedFile` when `ch.kind === 'stream' && !ch.url` — a shared movie); channel without `mse` → `policy.fallback` with `ch.url`. Engines receive `play(addr, ch)` where addr is `ch.mse` for mse/native and `ch.url` for av/html. `fallback()` after an error before start: if engine was not the fallback engine, play the fallback (`mse` gets `ch.mse`, av/html get `ch.url`; none when the address is missing) and return true. Existing names (`engine()` returns the *name*; main's `showEngine` maps `mse`→`kind-camera`, `native`→`kind-native`, `av`→`kind-stream`, `html`/`file`→`kind-direct`).

- [ ] Tests: existing players tests keep passing adapted to `create(byName, policy)`; new: android table routes camera/channel/shared/file to `native`; native error before start → mse with `ch.mse`; tizen channel failing → av with `ch.url` (unchanged); `engine()` names.
- [ ] Implement; `cd tv && npm test` green.

### Task 2: `nativePlayer.js` + main wiring

**Files:** Create `tv/src/nativePlayer.js`; modify `tv/app.html` (script before player.js), `tv/src/main.js` (create when `platform.name === 'android' && root.TvLiveAndroid && root.TvLiveAndroid.player`, else table's native → absent so policy falls to `mse`... see below), `tv/src/ui.css` (`body.kind-native`); Test `tv/test/native.test.js`.

**Interfaces:**
- `TvLive.NativePlayer.create(bridge, root)` → engine `{play(addr, ch), playFile(url, at), stop, position, duration, seekBy(s), togglePause, status, hold, resume, pause, stats, onStarted, onError, onEnded, onTrace}`; registers `root.TvLiveNative = {event: fn}`.
- `status()` returns the last pushed `{live, behind, max, played}` (null when none/file); `position/duration` from the last push; `seekBy(s)`: sends `{cmd:'seek'}`, returns for files `{position, duration}` clamped like htmlPlayer, for live `{live, behind, max, played}` predicted (behind = clamp(behind − s, 0, max); live when behind ≤ 3).
- `hold/resume/pause` send commands and return true while live plays; `togglePause` returns the new paused state.
- When `native` is in the table but the bridge lacks `player` (an old APK), main replaces `native` by the row's fallback for live and `html` for files.
- CSS: `body.kind-native, body.kind-native html { background: transparent }`, `#cam, #direct` hidden (as `.kind-stream`).

- [ ] Tests: commands JSON per call; events routed; stale `seq` ignored; status/position from pushes; seekBy prediction; ended → onEnded; trace → onTrace.
- [ ] Implement; tests green (es5 included).

### Task 3: Server `/api/tv/rtsp`

**Files:** Create `server/internal/web/rtsptunnel.go`, `server/internal/rtsptunnel/rewrite.go` (pure request parser/rewriter); modify `server/internal/config/config.go` (`Go2rtcRTSP` from `TVLIVE_GO2RTC_RTSP`, default `<GO2RTC_URL host>:8554`; `Go2rtcRTSPUser/Pass` from `TVLIVE_GO2RTC_RTSP_USER/_PASS`), `server/internal/web/router.go` (`tv.GET("/rtsp", s.rtspTunnel)`), README config table; Tests alongside.

**Interfaces:**
- `rtsptunnel.Rewriter{Target string /* rtsp://go2rtc:8554/<src> */, User, Pass string}`; `(*Rewriter) Next(r *bufio.Reader) (out []byte, deny []byte, err error)`: reads one unit from the TV side: a `$` frame (copied), or a request (header block + Content-Length body) → rewritten bytes in `out`, or `deny` (a 405 reply with the request's CSeq) for a method outside the allowlist.
- URL rewrite: request URI `rtsp://<any>/<anything>[/trackID=N]` → `Target` + the `/trackID=N` (or any last path element starting with `trackID=`) suffix; `*` (OPTIONS) kept.
- Handler: auth via `s.Authz.Check(c.Request.URL.RequestURI())` (401/403 before upgrading), WebSocket upgrade, TCP dial `Go2rtcRTSP` (5 s), copy go2rtc→WS as binary messages, WS→rewriter→go2rtc; deny replies go back to the WS; read deadline 60 s each side (RTSP keep-alives come every ~30 s); either side closing closes both.

- [ ] Tests (rewrite): DESCRIBE for another stream rewritten to target; SETUP `.../trackID=1` keeps suffix; ANNOUNCE/RECORD/SET_PARAMETER → 405 with CSeq; `$` frames passed byte-exact; Content-Length body passed; Authorization added only with User.
- [ ] Tests (handler, httptest + fake TCP RTSP server + websocket client): no token → 401; refused src → 403; DESCRIBE round trip; go2rtc closing closes the WS.
- [ ] Implement; `cd server && go test ./...` green.

### Task 4: APK: video layer, Media3, bridge player (files + live via relay pipe)

**Files:** `tv/android/app/build.gradle.kts` (media3-exoplayer, media3-exoplayer-rtsp 1.11.2, okhttp; minSdk raised only if Media3 requires); `MainActivity.kt` (FrameLayout: SurfaceView + transparent WebView); create `NativePlayer.kt` (commands/events, ExoPlayer, status push), `Bridge.kt` (`player(json)`), `RtspRelay.kt` (live pipe: local ServerSocket ↔ OkHttp WebSocket to `/api/tv/rtsp`), `TunnelUrl.kt`; Tests `TunnelUrlTest.kt`, `PlayerCommandTest.kt`.

**Interfaces:**
- `TunnelUrl.of(mse: String): String?` — `ws(s)://host/api/ws?src=..&token=..` → `ws(s)://host/api/tv/rtsp?src=..&token=..`; null when not that shape.
- `PlayerCommand.parse(json: String): PlayerCommand?` (sealed: Live(seq,url,kind), File(seq,url,at), Stop, Seek(seconds), Pause, Resume, Hold, Toggle).
- `RtspRelay.start(tunnel: String, recorder: Recorder?) : Int` (local port); ExoPlayer item `rtsp://127.0.0.1:<port>/live`; `RtspMediaSource.Factory().setForceUseRtpTcp(true)`.
- Live first-frame watchdog 15 s → `error`.

- [ ] Tests: TunnelUrl shapes; command parsing (bad JSON → null).
- [ ] Implement; `./gradlew testDebugUnitTest assembleRelease` green.

### Task 5: Recording ring (`TimeshiftStore`, `RtpKeyframes`)

**Files:** create `RtpKeyframes.kt`, `TimeshiftStore.kt`; Tests `RtpKeyframesTest.kt`, `TimeshiftStoreTest.kt`.

**Interfaces:**
- `RtpKeyframes.isKeyStart(codec: String /*H264|H265*/, rtp: ByteArray, off: Int, len: Int): Boolean` (RTP header 12 + CSRC*4 + extension skipped; H.264 NAL 5, STAP-A containing 5/7, FU-A start of 5; H.265 types 16–21, AP containing them or 32–34, FU start of 16–21).
- `TimeshiftStore(dir: File, maxAgeMs=300_000, maxBytes=400MB, minFreeBytes=1GB, freeBytes: () -> Long, clock)`: `setSession(sdp: String, channels: Map<Int,String> /*interleaved ch → control*/)`, `append(channel: Int, packet: ByteArray, keyframe: Boolean)`, `oldestMs()`, `newestMs()`, `keyframeAtOrBefore(ms): Long?`, `reader(fromMs): Reader` (`next(): Packet?` with arrival ms), `clear()`.

- [ ] Tests: keyframe detection cases incl. non-key and padding/extension; ring append/trim by age, by bytes, by free space; keyframe lookup clamps to oldest; reader order; clear.
- [ ] Implement; tests green.

### Task 6: Replay (rewind, pause, hold, back to live) + trace

**Files:** extend `RtspRelay.kt` (recording on the live pipe: parse DESCRIBE reply SDP, SETUP replies' interleaved channels, `$` frames → store), create `ReplayServer.kt` (RTSP server side for `/replay?at=`), extend `NativePlayer.kt` (seek/pause/hold → replay item; end of kept → live; status `{live, behind, max, played}`; once-a-minute `trace` line `native live: rebuffers= replays= behind= kept=`); Tests `ReplayServerTest.kt`.

**Interfaces:**
- `ReplayServer.handle(socket, store, atMs, pacer)`: OPTIONS/DESCRIBE (kept SDP, `Content-Base: rtsp://127.0.0.1:<p>/replay/`)/SETUP (interleaved as recorded)/PLAY (stream from `keyframeAtOrBefore(at)`, paced by arrival deltas)/PAUSE (pacing stops)/GET_PARAMETER/TEARDOWN; on reaching the newest packet it reports `caughtUp` to its owner.

- [ ] Tests (scripted client over a socket pair, fake clock): DESCRIBE returns kept SDP; SETUP channels; PLAY starts at keyframe; packets paced; PAUSE stops; caughtUp at end; at before oldest clamps.
- [ ] Implement; tests green.

### Task 7: Docs, version, verification on the stick

**Files:** README (Android player section, `TVLIVE_GO2RTC_RTSP*`), `tv/config.xml` + `server/internal/version/version.go` 0.69.0, `tv/src/notes.js` entry, memory note.

- [ ] Full suites: `cd tv && npm test`, `cd server && go test ./...`, `cd tv/android && ./gradlew testDebugUnitTest`.
- [ ] OCR review (delegation) of the change.
- [ ] Ask the user to deploy the server; then install the APK on the stick and measure: channel, B-frame channel, camera, 4K HEVC movie, shared movie, rewind/pause/hold/back to live, gfxinfo + SurfaceFlinger video layer.

## Deviations while executing (2026-12-23)

- Task 1: `Player.create(mse, av, file, opts)` kept; the table and the native engine come in
  `opts.policy` / `opts.native` (75 existing tests untouched). Engine names: `mse`, `native`,
  `av`, `file`.
- Tasks 4–6: the app is the tunnel's only RTSP client (`Upstream`: DESCRIBE/SETUP/PLAY over
  the WebSocket, keep-alives, records every packet into `TimeshiftStore`), and ExoPlayer
  always plays from the app's `LocalRtspServer`, which serves the kept packets from a start
  point (live: the keyframe a reserve before the newest; rewind: the keyframe at or before
  the target), paced by the packets' media time. Rewind, pause, hold and back to live never
  touch the upstream connection, so recording never stops; the live reserve (as msePlayer's:
  1.6 × the longest gap of the last two minutes, cap 15 s; cameras 0.5 s) absorbs go2rtc's
  bursts.
