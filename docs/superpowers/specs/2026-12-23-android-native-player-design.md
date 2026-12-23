# Native player on Android TV, and a player per OS — design

Date: 2026-12-23 · Status: approved (2026-12-23), corrected after recon (see the end) · Project 1 of 4 (then: gentler MSE live edge;
Samsung review; LG review)

## Why

Measured on the Google TV stick (Skyworth "4K Google TV Stick", Android 14, 2 GB RAM, 1080p
UI on a 4K panel), app 0.68.0, through the WebView:

- 4K HEVC movie: hardware decoder fine (`c2.amlogic.hevc.decoder`), but 84% of frames late
  (median 32 ms, 362 frames in 15 s). No video layer in SurfaceFlinger: every 4K frame is a
  GPU texture the WebView composites with the page.
- 1080p channel through go2rtc (MSE): draws fine (30 fps, 4% late), but the MSE live-edge
  logic changes speed and seeks (first minute: 14 rate changes, 4 seeks; each seek flushes
  the decoder). Samsung shows the same pattern.
- Memory: 60 MB free, 718 MB swapped.

The user wants every TV to use the best player for its OS; this project builds that for
Android and the per-OS choice it rests on. Samsung and LG are reviewed in later projects.

## Goals

- On Android, everything that fills the screen plays in a native ExoPlayer (Media3) on a
  hardware video layer under a transparent WebView: channels, cameras, movies, episodes,
  shared movies (go2rtc minute streams) and full-screen trailers.
- Channels and cameras come from go2rtc over RTSP (user's choice), tunnelled through
  tvlive inside a WebSocket, so it works at home and away and go2rtc's credentials stay on
  the server.
- Rewind, pause and hold on live channels keep working, from a buffer the app keeps
  (user's choice: in the app, not on the server): the last 5 minutes.
- One table per platform says which engine plays which kind of media; the Samsung and LG
  reviews later change only their rows.

## Non-goals

- Changing what Samsung, LG or the web player use (their rows keep today's engines).
- Small pictures: the camera mosaic and live previews behind home cards stay in the
  WebView (MSE / `<video>`), which draws 1080p fine.
- The gentler MSE live edge (project 2).

## Anti-goals

- A second connection to the IPTV provider (one stream per account): the native path joins
  the same go2rtc restream the MSE path uses.
- go2rtc's credentials or a go2rtc port reaching a TV.
- A blank picture when the native path fails: it falls back to today's MSE path.

## Approaches considered

- Live delivery: **RTSP from go2rtc (chosen)** vs go2rtc's HLS (robust, but seconds more
  delay and slower zapping). RTSP keeps B-frame timing right, so the stick does not need
  the server's GPU re-encode.
- RTSP transport: **WebSocket tunnel through tvlive (chosen)**; a TCP RTSP proxy on its own
  port would need a new public port and send tokens in clear away from home; go2rtc's port
  straight to the TVs would hand them its credentials.
- Rewind: **a buffer in the app (chosen by the user)** vs a server-side HLS window
  (reusable by Samsung/LG) vs no rewind for now.
- Everything native, including previews and the mosaic: native layers cannot follow the
  page's layout cheaply; dropped.

## Design

### 1. Engine per platform (`tv/src/platform.js`, `tv/src/player.js`)

Each platform names its engines per kind:
`engines: {camera, channel, sharedFile, file, trailer, fallback}`, values from
`'mse' | 'av' | 'html' | 'native'`.

| platform | camera | channel | sharedFile | file | trailer (full screen) | fallback (live) |
|---|---|---|---|---|---|---|
| tizen | mse | mse | mse | av | as today | av (channel URL) |
| webos | mse | mse | mse | html | as today | html |
| browser | mse | mse | mse | html (proxy) | as today | none |
| android | native | native | native | native | native | mse |

`player.js` stops hard-coding the choice: `create(engines, policy, opts)` takes the engines
by name and the platform's table; the existing behaviour (go2rtc first, direct on a channel
that never started through go2rtc) becomes the Tizen/webOS rows. `canSeek`, `status`,
`seekBy`, `hold/resume/pause` go to whichever engine plays (native implements them all).
`main.js` builds the engine set from the table (`native` only when `TvLiveAndroid.player`
exists) and shows the layer: a new `kind-native` body class makes the page transparent over
the video (`#cam`, `#direct` hidden, html/body background transparent), as `kind-stream`
does for AVPlay.

### 2. `tv/src/nativePlayer.js` (ES5)

The engine over the bridge, same surface as the others: `play(url)` (live: the channel's
or camera's `mse` WebSocket address), `playFile(url, startAt)`, `position`, `duration`,
`seekBy`, `togglePause`, `status` (`{behind, back}` like MSE), `hold`, `resume`, `pause`,
`stop`, `stats`, callbacks `onStarted`, `onError`, `onEnded`. Commands go out as
`TvLiveAndroid.player(JSON)`; the app answers with `TvLiveNative.event(JSON)`
(`started`, `error {code, message}`, `ended`, `status {...}` pushed every second while
playing, so the synchronous getters answer from the last push). A sequence number on
every play drops events from an older one.

### 3. Server: `/api/tv/rtsp` (Go)

A WebSocket endpoint under `/api/tv/` (already open on the public host; no proxy change):

- query `src` + `token` as `/api/ws`; checked with the same authorizer.
- dials go2rtc's RTSP port (new `TVLIVE_GO2RTC_RTSP`, default: GO2RTC_URL's host, port
  8554) and relays bytes in both directions (binary WebSocket messages ↔ TCP).
- TV → go2rtc: parses the RTSP stream (text requests, `$` interleaved frames passed
  through): each request's URL and `Content-Base`-relative URLs are rewritten to the
  authorized stream (`rtsp://<go2rtc>/<src>`, track suffixes kept), and
  `Authorization` is set from go2rtc's credentials (Basic; the builder confirms go2rtc
  accepts Basic on RTSP, else implements its Digest challenge). Any request naming another
  stream is answered by the rewrite, never forwarded as asked.
- one session per connection; closes with either side; read deadlines so a dead TV frees
  the go2rtc consumer.
- go2rtc → TV: passed as is (DESCRIBE answers keep go2rtc's SDP; the app rewrites
  addresses locally).

### 4. Android app (Kotlin, `tv/android`)

- **Layout:** a `FrameLayout` with a `SurfaceView` (the ExoPlayer output) under the
  WebView; the WebView's background transparent. The SurfaceView shows only while native
  plays.
- **Player:** Media3 ExoPlayer (latest stable): `RtspMediaSource` with TCP interleaving
  forced, for live; the default factory for files (HTTP progressive, HLS, MKV, MP4).
  Hardware decoders; audio passthrough when the TV offers it. One player instance.
- **Bridge:** `TvLiveAndroid.player(json)` (main thread hop), events back through
  `evaluateJavascript("TvLiveNative.event(...)")`.
- **Local RTSP relay (`RtspRelay`)** on 127.0.0.1, random port:
  - *Live:* ExoPlayer connects to `rtsp://127.0.0.1:<port>/live/<n>`; the relay opens the
    tunnel (`ws(s)://<server>/api/tv/rtsp?src=…&token=…`, made from the channel's `mse`
    address) and pipes RTSP both ways, and **records** what go2rtc sends: the DESCRIBE SDP,
    the SETUP channel numbers and every interleaved packet with its arrival time.
  - *Recording (`TimeshiftStore`):* an on-disk ring in the app's cache directory: the last
    5 minutes, capped at 400 MB and never leaving less than 1 GB free (the stick had 1.9 GB
    free; less room keeps fewer minutes), packets appended to segment files with an index
    (arrival time, offset, keyframe flag). Keyframes found from the video RTP payload
    (H.264: NAL 5 single or FU-A start; H.265: types 16–21 single or FU start). Cleared on
    stop and at app start.
  - *Replay:* rewind, pause and hold switch ExoPlayer to
    `rtsp://127.0.0.1:<port>/replay?at=<ms>`: the relay answers DESCRIBE with the kept
    SDP, SETUP with the recorded channels, and on PLAY sends the kept packets from the
    keyframe at or before `at`, paced by their arrival times. The live tunnel stays open
    meanwhile, so the ring keeps filling. Pause stops the pacing; resume continues;
    reaching the end of what was kept switches back to live.
  - `status` reports `behind` (seconds behind live) and `back` (seconds kept).
- **Live buffering:** channels arrive in bursts (go2rtc blocks 1–7 s apart); the player's
  start/rebuffer thresholds follow the gaps the relay measures (like msePlayer's reserve,
  cap 15 s; cameras ~0.5 s). The once-a-minute `live:` trace line goes to the server log
  as today (`native`, waits, rebuffers, behind, kept).
- **Fallback:** a live play that fails before its first frame (tunnel refused — an older
  server answers 404 —, RTSP error, decoder error) is told as `error`; `player.js` then
  plays it with the row's fallback (MSE in the WebView). Files fail as today.
- **Trailers:** a trailer playing full screen (the page's Trailer button) uses native; the
  ones behind cards and pages stay in the WebView.

### 5. Deploy

Server first (endpoint + interface with `nativePlayer.js` and the table); then the APK.
An old APK with the new server keeps the WebView path (no `TvLiveAndroid.player`). A new
APK with an old server falls back to MSE (tunnel 404).

## Tests

- JS (`node --test`): `nativePlayer.js` against a fake bridge (commands, events, stale
  sequence dropped, getters from the last status); `player.js` per platform table
  (including Tizen/webOS behaviour unchanged, Android fallback to MSE); `platform.js`
  tables; `main.js` body class for `native`.
- Go: the tunnel against a fake RTSP server: token refused (401) and wrong src (403);
  Authorization injected; request URLs rewritten to the authorized stream (a request for
  another stream rewritten, not forwarded); `$` frames passed through both ways; closing
  either side closes the other; deadline frees go2rtc.
- Kotlin (JVM): RTP keyframe detection (H.264 single/FU-A, H.265 single/FU, not-key
  cases); `TimeshiftStore` (append, index, trim by age and size, keyframe lookup, clear);
  replay server protocol against a scripted client (DESCRIBE → kept SDP, SETUP channels,
  PLAY from keyframe, pacing, PAUSE/PLAY, end → caught-up event); relay URL derivation from
  the `mse` address.
- On the stick: channel (with and without B-frames), camera, 4K HEVC movie, MKV, a shared
  movie, rewind/pause/hold/back to live, zapping, away-from-home path (public host),
  fallback with the old server; frame timing measured again with `dumpsys gfxinfo` and the
  SurfaceFlinger layer list (a video layer must be there).

## Left to the builder

- Exact Media3 version, LoadControl numbers within the rules above, tunnelling mode on
  Amlogic (measure).
- go2rtc RTSP auth scheme (Basic vs Digest) — verify against the running go2rtc.
- Segment file format of the ring.

## Out of this change

Samsung and LG rows (projects 3 and 4), the MSE live-edge change (project 2), installs and
deploys (only when asked).

## Corrections after recon (2026-12-23, before the plan)

- **Previews and trailers are full screen.** app.js plays card trailers and live previews
  through the same single player, behind the translucent home; the camera mosaic is one
  stream composed by go2rtc. So on Android *everything* plays native; there is no
  "small pictures stay in the WebView" case and no separate `trailer` row. The table is
  `{camera, channel, sharedFile, file, fallback}`.
- **go2rtc's RTSP port has no credentials** (`rtsp: listen: ":8554"`, reachable only on the
  Docker network as `go2rtc:8554`, from tvlive's container). The tunnel adds Basic
  credentials only when `TVLIVE_GO2RTC_RTSP_USER/_PASS` are set. It answers **only**
  OPTIONS, DESCRIBE, SETUP, PLAY, PAUSE, TEARDOWN and GET_PARAMETER: go2rtc's RTSP port
  also accepts ANNOUNCE/RECORD (publishing a stream), which a TV must never reach (405).
- go2rtc's SDP carries the parameter sets (`sprop-sps/pps/vps`), so a replay that starts on
  a keyframe decodes without the stream's in-band ones. Cameras are H.265 + AAC 8 kHz.
- Media3: 1.11.2 (latest stable).
