# tvlive

One channel list for your Samsung (Tizen), LG (webOS) and Android TVs (Fire TV too) and projectors: live cameras from
[go2rtc](https://github.com/AlexxIT/go2rtc) and channels from M3U playlists, with instant
channel switching, favorites, a program guide (XMLTV) and an admin page to organize it all.

- `server/`: Go service (Gin + SQLite). Admin pages, TV pairing, the channel list, the program
  guide and a pass-through for camera streams.
- `tv/`: the TV app (ES5 web app for Tizen, webOS and Android TV; `tv/android` is the Android shell). Cameras play from go2rtc over MSE; M3U
  channels play through go2rtc too when it is configured, else directly (Samsung's AVPlay, or
  the browser's video element on LG).
- `deploy/`: Docker Compose examples (standalone, or behind Traefik with an OAuth proxy).

![The TV app's home: tabs on top, the highlighted title's picture and details, rows of cards below](docs/images/tv-home.jpg)

## Screenshots

All channels, programmes, titles, people, TVs and accounts below are made up.

**On the TV** (1920×1080):

| Canais: a row per group, what is on now | OK while a channel plays: the channel strip | Changing channel |
| --- | --- | --- |
| ![The Canais tab: channel cards by group with what is on now, the highlighted channel's guide on top](docs/images/tv-channels.jpg) | ![The channel strip over the picture: the group's channels and what is on](docs/images/tv-strip.jpg) | ![The channel banner over the picture](docs/images/tv-banner.jpg) |
| **Câmeras:** a frame of each camera | **Outras TVs:** what each other TV watches | **Skip buttons:** intro, recap, credits, next episode |
| ![The Câmeras tab with a frame of each camera](docs/images/tv-cameras.jpg) | ![The Outras TVs tab: each other TV with what it plays, online or not](docs/images/tv-other-tvs.jpg) | ![The Next episode button over the picture, above the timeline](docs/images/tv-skip.jpg) |

**Movies and series** (details, cast and pictures from TMDB):

| Filmes: a row per category, the highlighted one's details | A series' page: continue, episodes, cast, favorite | Its episodes by season, with what was watched |
| --- | --- | --- |
| ![The Filmes tab: posters by category, the highlighted movie's backdrop and synopsis on top](docs/images/tv-movies.jpg) | ![A series' page with its poster, synopsis and buttons](docs/images/tv-title.jpg) | ![A series' episodes by season, with stills and progress](docs/images/tv-episodes.jpg) |
| **Atores:** the actors of the titles opened so far | **An actor's page:** ▶ on what the playlist has | |
| ![The Atores tab: actors by first letter, with their photos](docs/images/tv-actors.jpg) | ![An actor's page with photo, biography and filmography](docs/images/tv-actor.jpg) | |

**The admin** (`/`, behind sign-in):

| Channels: order, visibility, favorites, guide | TVs: what each one plays, live; watch it here, history, remove |
| --- | --- |
| ![The Channels page](docs/images/admin-channels.png) | ![The TVs page](docs/images/admin-tvs.png) |
| **A TV's history:** time per channel and sessions | **Change a TV's channel** from the page |
| ![The history dialog of a TV](docs/images/admin-history.png) | ![The channel picker of a TV](docs/images/admin-change-channel.png) |

The [web player](#the-web-player) shows the same TV app in a browser.

## Quick start

```sh
cp deploy/.env.example deploy/.env
docker compose -f deploy/docker-compose.yml up -d --build
```

Open `http://<server>:8080`. The first visit creates the first account and shows its
**recovery codes**: save them. Create this account before you expose the server anywhere.

Then:

1. **Sources:** add an M3U playlist URL (one you are entitled to use) and/or your go2rtc
   instance (`GO2RTC_URL`, e.g. `http://go2rtc:1984`). Camera channels arrive visible; M3U
   channels arrive hidden, so show the ones you want on the Channels page.
2. **Program guide (optional):** on the Sources page, add one or more XMLTV addresses (one per
   line, `.xml` or `.xml.gz`). Channels are matched by `tvg-id`, else by name; a `tvg-id` that
   names another channel (no word of the channel's name in common) gives way to the guide's
   channel of that name.
   Each source and the guide have a **Test** button: it fetches them as typed (nothing is saved)
   and shows what they bring or why they fail. One **Save** at the bottom saves the whole page.
3. **TV app:** build it for your server and install it (below). It shows a QR code and a
   code: scan the QR with your phone (or type the code under **Link a TV** on the TVs page) to
   link the TV to your account.

## The TV app

The app is a Tizen web app (`.wgt`). Build it with your server's address:

```sh
cd tv
TVLIVE_SERVER=http://192.168.1.10:8080 ./scripts/package-wgt.sh tvlive.wgt
```

The package is unsigned: sign and install it with Tizen Studio, or with a widget installer
that signs for you (the TV must be in Developer Mode).

**LG webOS** (TVs and projectors): build an `.ipk` with LG's CLI (`npm i -g @webos-tools/cli`):

```sh
cd tv
TVLIVE_SERVER=http://192.168.1.10:8080 ./scripts/package-webos.sh tvlive.ipk
```

Put the TV in Developer Mode (the "Developer Mode" app from the LG Content Store, signed in
with an LG developer account; turn on Dev Mode, then the Key Server), then:

```sh
ares-setup-device --add lg --info "{'host': '<tv ip>', 'port': '9922', 'username': 'prisoner'}"
ares-novacom --device lg --getkey      # asks for the passphrase the Developer Mode app shows
ares-install --device lg tvlive.ipk
```

Older LG models may not trust Let's Encrypt certificates (webOS 4.x lacks its current root). Such
a TV can talk to tvlive straight over HTTP on the LAN: publish tvlive's port (e.g.
`ports: ["192.168.1.10:8095:8080"]` in Compose) and build its app with
`TVLIVE_SERVER=http://192.168.1.10:8095`. Its streams then come from that address too.

LG's developer session expires unless it is extended (the Developer Mode app shows the time
left); apps installed this way go away with it.

**Android TV and Fire TV** (Google TV, Fire TV Stick): build a signed `.apk` with JDK 17 and the
Android SDK (command-line tools with `platforms;android-35` and `build-tools;35.0.0`, in
`~/Android/Sdk` or wherever `ANDROID_HOME` points). `TVLIVE_SERVER` may list several addresses:
at every start the app takes the first that answers as tvlive (`/healthz`), else the last one,
so a device that leaves home falls back to the public address:

```sh
cd tv
TVLIVE_SERVER=http://192.168.1.10:8095,https://tvlive.example.com ./scripts/package-android.sh tvlive.apk
```

The first build makes the signing key in `certificates/android/` (git-ignored): keep it, since
Android only installs an update signed with the same key. Turn on network debugging (Fire TV:
Settings → My Fire TV → Developer options → ADB debugging, after pressing About → your Fire TV
seven times; Android TV: Settings → About → press Build seven times, then Developer options →
USB/network debugging), then:

```sh
adb connect <tv ip>:5555               # accept the prompt on the TV the first time
adb install -r tvlive.apk
```

On Android the app plays everything in the device's own player (ExoPlayer on a hardware
video layer under the page): the WebView redrew every video frame through the GPU, and 4K
missed most of its frames. Channels and cameras come from go2rtc over RTSP, carried inside a
WebSocket through tvlive (`/api/tv/rtsp`: the TV's token and stream are checked as for
`/api/ws`, every request is pinned to that stream, and only playing methods pass), so it
works at home and away and go2rtc's RTSP port stays out of the TVs' reach. The app keeps the
last 5 minutes on its own storage to rewind, pause and hold a live channel (at most 400 MB,
never leaving less than 1 GB free). A stream the native player cannot start plays through
MSE in the page, as on the other TVs. Every platform's choice of player per kind of media is
one table in `tv/src/platform.js` (`engines`).

tvlive shows up in the apps row; the remote works as on the other TVs (the menu key opens the
guide, ⏪/⏩ act as ←/→). Away from home, an OAuth proxy in front of the public address must leave
`/api/tv/` and `/api/ws` outside its login: the TVs sign in with their pairing token.

On the TV, the app opens on its **home**, like Google TV's: a bar of tabs on top (Buscar,
Início, Canais, Filmes, Séries, Rádios, Câmeras, Atores, Outras TVs, ⚙ Sobre), the highlighted
card's picture and details filling the screen, and rows of cards below. ↑ on the first row
reaches the bar (←/→ there change tab, ↓ comes back); Back on the home goes to the bar, then
asks to leave the app.

- **Início:** **Continuar assistindo** (the last 40 channels, movies and series, with how far
  each got), **Favoritos**, **Novidades** (what the playlists added in the last days) and, with
  TMDB, **Filmes em alta** and **Séries em alta** (TMDB's trending of the week; movies only once
  released), **Nos cinemas** (Brazil) and one row per streaming service picked on the Sources page.
  ▶ marks what the playlist has, PIN what is blocked on that TV. OK on a channel card plays it, on
  a movie or series opens its page; Back while something plays returns to its card: a movie stops
  (keeping where it stopped), a channel, radio or camera goes on behind its card as a preview.
- **In the background:** resting 5 s on a movie or series plays its trailer behind the top, with
  sound (also behind the title's page, opened with OK or from anywhere else). Resting on a
  channel, radio or camera previews it the same way, only when its playlist has a free place
  ("Channels at once"); a preview never stops anyone from watching (it gives way at once), ends
  after 3 minutes, and OK on its card goes on with the same stream, full screen. Previews are not
  history and other TVs do not see them. The page's Trailer button goes on with the trailer
  playing behind it, full screen, and its Elenco keeps it playing behind the cast (else the
  page's picture).
- **Canais, Rádios, Câmeras:** a row of channel cards per group, with what is on now and how far
  it is (cameras show a frame); the top shows the highlighted one's guide. Channels with a guide
  come first. A playlist with "Group channels by category" on (Sources page) is grouped by what
  its channels are (Esportes, Abertos, Notícias…), from their names and the guide. Rádios play
  audio only, with their logo and name on screen. Like every playlist channel, they arrive hidden:
  show them on the Channels page.
- **While a channel plays:** **CH+/CH−, ↑/↓** change channel (on a camera they step through the
  cameras; on a channel they skip them); **digits** go to any number; **OK** shows the **channel
  strip**: the group's channels at the bottom with what is on, ←/→ along it, ↑/↓ other groups,
  OK switches (it stays while you move along it). **←/→** rewind or go forward 10 s, up to about
  5 minutes back (less on high-bitrate streams: the TV keeps them in memory); this works for
  cameras, and for channels when go2rtc is configured (below).
- **Hold OK on a card** (right-click in the browser) for its menu: ★ favorite and, for a channel
  listed in several qualities (a playlist with "Best quality only" on), its quality: the copies,
  best first, to pick another when the best one is offline or stutters. The pick is saved for the
  account, like favorites.
- **Filmes / Séries:** the playlist's movies and series, a row per category, with their details
  (synopsis, genre, cast…; from TMDB with `TVLIVE_TMDB_KEY`, else the content guide) and a red
  bar under what was started. A title's page has Assistir (or Continuar), Trailer, Episódios,
  Elenco, Coleção, ★ Favoritar and, for a title the playlist has in a dubbed and a subtitled
  ([L]) version, Versão (↑/↓ move between the rows of buttons). OK on a movie or episode plays it, asking "Continuar de 41:10" or "Do
  início" when it was started before (where it stopped is kept per account); the quality picker
  lists the subtitled copies too. While it plays: **←/→** 10 s, **↑/↓** show the bar, **OK**
  pause, **Back** hides the bar (with none, returns to the home); the next episode follows on its
  own. In the web player, a click on the timeline jumps
  there; → at the live point of a shared movie jumps to the next minute.
  **↓** with the bar up (or its **▼ Legendas** button) picks subtitles: Desligadas, Português or
  Inglês, found on SubDL (`TVLIVE_SUBDL_KEY`), kept on the server once downloaded; the language
  chosen loads by itself on the next movies, except on subtitled ([L]) copies, whose own subtitles
  are in the picture. A movie takes the playlist's place like a channel.
  **Skip buttons:** while the picture is in a movie's or episode's intro, recap or credits, a
  button shows at the bottom right: **Pular abertura**, **Pular resumo**, and from the credits
  **Próximo episódio** (or **Pular créditos** on a movie or the last episode). OK (or a click)
  skips; nothing skips by itself. The times come from [TheIntroDB](https://theintrodb.org) by
  the title's TMDB id, else from the title's subtitle (credits after the last spoken line; an
  episode's opening as its longest early stretch without dialogue), worked out by the server
  and kept for a week (a day when nothing was found).
- **Atores** (needs TMDB): the actors of the casts kept so far, by first letter, with their photo
  and how many of the playlist's titles they are in. A title's cast is kept the first time its
  page is opened, so the list grows as movies and series are opened. OK opens the actor's page.
  **Buscar** also asks TMDB for actors by name: they come after Filmes and Séries, the ones in
  the playlist first. A title from TMDB the playlist does not have (Em alta, an actor's or a film
  series' titles) opens an info page (synopsis, Trailer, Coleção, Elenco) without Assistir.
- **Outras TVs:** every other TV with what it is watching (a channel, radio, camera, movie or
  series), or watched last when it is off. OK on a channel watches the same; on a movie or
  series, opens its page (titles blocked on this TV are left out).
- **⚙ Sobre:** the app's and server's versions, what changed in each version, and the playlist's
  counts.
- **LG Magic Remote pointer:** pointing at a card highlights it, a click acts like OK, the wheel
  scrolls.

### The TVs page

Lists the paired TVs: online or not, what each one is watching, and its app version. The ⓘ
button shows what the TV reported when the app last started: model, firmware, Tizen version,
IP and MAC address, connection (Wi-Fi network), gateway, DNS and DUID.

- **✎ next to the name:** rename the TV (the other TVs see the new name at once).
- **Change channel** (online TVs): pick a channel by name or number; the TV tunes it and says
  who changed it. When the playlist's channels at once are all in use, the page asks before
  taking the place from the other TV.
- **Watch here** (TVs playing something): opens the [web player](#the-web-player) in a new tab
  on that TV's channel (a playlist channel shares the TV's connection, so it takes no extra place).
- **🔒 What this TV may see:** tick channel groups (or single channels, radios and cameras
  inside them) and movie or series categories this TV must not have. They vanish from that TV
  entirely: its lists, numbers, search, Continuar assistindo and Outras TVs; the server also refuses to play
  them there (a title listed in several categories is hidden when any of them is ticked).
  Other TVs are not affected.
- **Link a TV:** the button opens the code and name to link a TV (a TV's QR code opens it filled in).
- **Admin PIN** (the button; 4 digits, one per account, stored hashed): with it set, a title blocked on a TV
  that shows up in Em alta, on an actor's page or in a film series is listed there with
  "com PIN" instead of being left out, and plays on that TV after the PIN, until it stops
  playing (another channel or title, the end, or 10 minutes without playing). Five wrong tries
  make that TV wait 15 minutes. Each unlock and each wrong PIN is in the Logs. Filmes, Séries,
  Buscar and Novidades keep hiding blocked titles.
- **Remove** (revoked TVs): deletes the TV and its history; a TV removed by mistake links again
  with a new code.
- **History:** what the TV played, when and for how long, and the time per channel, for the
  last 24 hours, 7, 30 or 90 days. Kept for 90 days; channels zapped past in under 10 s are
  left out. A TV that loses power ends its session at its last contact with the server.

### Logs

The Logs page shows the latest 2,000 lines from the server and the TVs (kept in memory),
filtered by level (info, warnings, errors), source and text. Server code marks a line's level
with an `error: ` or `warn: ` prefix; TVs send theirs. User names, passwords and query strings
in addresses are hidden.

### Several TVs, one playlist

Providers often limit how many channels play at once. Set it per playlist on the Sources
page ("Channels at once"). TVs on the same channel share one connection (through go2rtc);
the list tags channels playing on other TVs. When a TV picks another channel and the limit
is used, it asks: watch the other TV's channel together, switch anyway (the other TV stops
and is told who took over, with an option to follow), or cancel.

TVs watching a channel together stay together: when one of them changes the channel and the
playlist has no place for both, the others change with it and show who changed it.

### Rewinding channels

With `GO2RTC_URL` set, channels also play through go2rtc: when a TV tunes one, tvlive
registers it in go2rtc's memory (never in its config file) as
`ffmpeg:<channel URL>#video=copy#audio=aac`, so the TV can keep and rewind it like a camera.
Only the audio is converted. A channel go2rtc cannot play falls back to direct playback (no
rewind). ffmpeg's default probing makes channels start ~5 s later; a shorter probe in
go2rtc's config brings that to ~2 s:

```yaml
# go2rtc.yaml
ffmpeg:
  tvlive: "-fflags nobuffer -flags low_delay -analyzeduration 1000000 -probesize 1000000 -i {input}"
```

and `TVLIVE_GO2RTC_INPUT=tvlive` for tvlive.

Channels whose H.264 has B-frames (about a third of a sampled IPTV list) play out of order
through go2rtc's MSE output: it looks like low fps. tvlive reads each channel's SPS from
go2rtc while it plays; when it declares reordered frames, tvlive remembers the channel and
from its next tune on has go2rtc decode and encode it again, here on an Intel GPU (VAAPI,
`/dev/dri` mapped into the go2rtc container):

```yaml
# go2rtc.yaml
ffmpeg:
  tvlive_vaapi: "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va -hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi -hwaccel_flags allow_profile_mismatch -fflags nobuffer -flags low_delay -analyzeduration 1000000 -probesize 1000000 -i {input}"
  tvlive_h264: "-vf format=nv12|vaapi,hwupload -c:v h264_vaapi -bf 0 -g 60 -profile:v high -level:v 4.1 -sei:v 0 -b:v 6M -maxrate 8M"
```

and `TVLIVE_GO2RTC_REENCODE_INPUT=tvlive_vaapi`, `TVLIVE_GO2RTC_REENCODE_VIDEO=tvlive_h264`.
The first tune of a newly found channel still plays the copy; the remembered channels are in
the `reencode_channels` setting.

### Camera mosaic

A grid of cameras is one go2rtc stream composed by `tvlive-mosaic` (`server/cmd/mosaic`): one
ffmpeg decoder per camera, one x264 encoder. Unlike an ffmpeg `xstack`, which waits for every
camera before its first frame (~10 s for nine DVR cameras), the grid starts black at once and
each camera appears as it arrives (all nine in ~6 s); a camera that stalls only blacks its
own cell, and its decoder starts again. Build a static binary
(`CGO_ENABLED=0 go build -o tvlive-mosaic ./cmd/mosaic` in `server/`), mount it into the go2rtc
container and list the cameras left to right, top to bottom:

```yaml
# go2rtc.yaml
streams:
  mosaic:
    - "exec:tvlive-mosaic -out {output} -in rtsp://127.0.0.1:8554/cam01_sd?video -in rtsp://127.0.0.1:8554/cam02_sd?video ...#killsignal=15#killtimeout=3"
```

Options: `-cols 3`, `-tile 640x360`, `-fps 10`, `-first 15s` (wait for a camera's first
frame), `-stale 5s` (wait for later frames), `-ffmpeg ffmpeg`. Nine 704x480 HEVC cameras take
~1.5 cores of an i3-5005U while someone watches (the `xstack` took ~1.1).

## The web player

**Watch** in the admin's top bar (`/watch/`) opens the TV app in the browser: the same home,
tabs, favorites, guide, channel strip, movies, series and rewind. The first visit links the
browser to your account as one more TV (no code to type): it shows on the TVs page, where it can
be renamed or revoked, and takes a playlist's "channels at once" place like a TV.

- **Keys:** arrows, Enter (OK), Esc or Backspace (Back), PageUp/PageDown (CH+/CH−), digits,
  G (guide), F (full screen). **Mouse:** as the LG pointer: hover, click, wheel; right-click on a
  card for its menu.
- **Touch:** a tap picks; a drag on any screen moves like the arrows (rows sideways, between
  rows up and down); a **Back** button shows top left once you are past the home; double-tap
  goes full screen (landscape on Android).
- **Full screen:** the button in the picture's corner (it fades after a few seconds; any touch,
  mouse move or key brings it back), F or a double-tap. Added to a phone's home screen, the
  player opens full screen.
- **Phones:** sideways, the picture fills the screen; upright, the home's tabs are a row that
  scrolls sideways, with the cards under the highlighted title.
- **Browsers:** Chrome, Edge and Firefox on computers, Chrome on Android, Safari on iPhone and
  iPad from iOS 17.1.
- Everything plays through go2rtc, so **playlist channels need `GO2RTC_URL`**: browsers cannot
  play the playlists' own `.ts` addresses. go2rtc passes the video through: a channel whose
  video the browser cannot decode (MPEG-2; HEVC on most browsers) says so.
- Browsers block sound until you click or tap the page: the picture then plays muted with a
  **Click for sound** button.

<img src="docs/images/web-phone.jpg" alt="The web player on a phone, upright: the tabs, the highlighted title and the rows of cards" width="300">

The Docker image includes the player. Running the binary yourself, point `TVLIVE_WATCH_DIR` at the
repository's `tv/` folder.

## IPTV alerts

tvlive tells when IPTV stops working, and when it works again, as the TVs see it:

- **Down:** 3 or more playlist channels failing to start on the TVs within 10 minutes, on at
  least two channels or two TVs (one channel failing on one TV is that channel), or a playlist
  that does not load. One message per outage, with the latest errors.
- **Up:** a TV playing a playlist channel for a minute with no error of its own (or the playlist
  loading again, when that was the cause), with how long it was down.

Cameras do not count, nor channels a browser cannot decode. Every change shows on the Logs
page; with `TVLIVE_ALERT_URL` set it is also POSTed there as JSON
(`{"event": "down"|"up", "text": "<Telegram HTML>", "since", "reasons"}`, header
`X-Tvlive-Token: $TVLIVE_ALERT_TOKEN`), e.g. to an n8n webhook that sends `text` to Telegram.
TVs only see failures while someone watches: keep a separate check of the provider for the rest.

## Signing in

Set `TVLIVE_AUTH` to choose how people sign in to the admin pages.

**`local` (default): built-in accounts.**

- The first visit creates the first account. After that, only signed-in people can add others
  (Users page); there is no public sign-up.
- Each account gets 8 one-time **recovery codes**: "Forgot your password?" sets a new
  password with one of them.
- No codes left? Whoever runs the server can set a temporary password, which has to be
  changed at the next sign-in:

  ```sh
  docker compose -f deploy/docker-compose.yml exec tvlive /tvlive reset-password ana@example.com
  ```

**`proxy`: an OAuth proxy in front** (oauth2-proxy, traefik-forward-auth, Authelia…) signs
people in and forwards their e-mail in a header. tvlive believes that header only from the
addresses in `TVLIVE_TRUSTED_PROXIES`. See `deploy/docker-compose.proxy.yml`.

Either way, an account is an e-mail address. TVs are linked to the account that approved them,
and favorites (and the quality picked for each channel) belong to the account.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `TVLIVE_DB` | (required) | SQLite file, e.g. `/data/tvlive.db` |
| `TVLIVE_LISTEN` | `:8080` | listen address |
| `TVLIVE_AUTH` | `local` | `local` or `proxy` |
| `TVLIVE_TRUSTED_PROXIES` | | proxy mode: addresses/CIDRs of the proxy (required) |
| `TVLIVE_AUTH_HEADER` | `X-Forwarded-User` | proxy mode: header with the e-mail |
| `TVLIVE_ADMIN_URL` | address the TV used | admin address, shown on the TVs as QR codes |
| `TVLIVE_LAN_BASE_URL` | address the TV used | where TVs open camera streams (`/api/ws`); with trusted proxies set, a TV that connects straight to tvlive (not through the proxy) gets the address it used |
| `GO2RTC_URL`, `GO2RTC_USER`, `GO2RTC_PASS` | | go2rtc API, for camera sources and streams |
| `TVLIVE_GO2RTC_INPUT` | | an ffmpeg input template from go2rtc's config, for channels (see above) |
| `TVLIVE_GO2RTC_REENCODE_INPUT`, `TVLIVE_GO2RTC_REENCODE_VIDEO` | | ffmpeg input and video templates from go2rtc's config that re-encode channels with B-frames (see above); both or none |
| `TVLIVE_ALERT_URL`, `TVLIVE_ALERT_TOKEN` | | webhook told when IPTV stops and starts working (see above), and its secret |
| `TVLIVE_GO2RTC_VOD_INPUT` | | prefix of go2rtc's input templates, one every 10 seconds (`<prefix>_0` … `<prefix>_2160`: `-re -ss <n×10>` plus GPU decoding; the example uses `tvlive_vod10`, see `deploy/examples/go2rtc-vod.yaml`). Set (with `TVLIVE_GO2RTC_REENCODE_VIDEO`), H.264 movies and episodes play through go2rtc, one provider stream shared by every TV on the same title; HEVC/MKV files still play directly, one TV each. Each file's codec is read once from its MP4 index |
| `TVLIVE_SORT_BY_NAME` | off | `1`: the TVs list channels by name inside their groups (radio groups by name, last), numbered in that order. Turn it on with TV apps of 0.31.0 or later: older ones keep their channel by number and jump when numbers shift |
| `TVLIVE_SUBDL_KEY` | | SubDL API key (free account at subdl.com) movie and episode subtitles are searched with; each subtitle is downloaded once and kept. Unset: no subtitles |
| `TVLIVE_TMDB_KEY` | | TMDB API key (v3) or read token (v4) from a free themoviedb.org account: movie and series details (pt-BR, then pt-PT, the content guide, English), episode names, synopses and stills. Movies are matched by the IPTV panel's TMDB id. Unset: the content guide only. This product uses the TMDB API but is not endorsed or certified by TMDB |
| `TVLIVE_YTDLP_PROXY` | | proxy yt-dlp goes out through for trailers (`socks5h://warp:1080`), when YouTube asks the server's address to "confirm you're not a bot"; a Cloudflare WARP container (e.g. `caomingjun/warp`) next to tvlive works |
| `TVLIVE_TRAILER_CHANNEL` | `@ingresso-com` | YouTube channel searched for a movie's trailers (by its Portuguese name; dubbed, then subtitled), played before TMDB's; answers kept 30 days (none found: 7). `off`: TMDB's only |
| `TVLIVE_GO2RTC_RTSP` | `GO2RTC_URL`'s host, port 8554 | go2rtc's RTSP port (`host:port`), where `/api/tv/rtsp` takes the Android app's streams; reachable from tvlive only (e.g. the Docker network) |
| `TVLIVE_GO2RTC_RTSP_USER` / `_PASS` | | go2rtc's RTSP credentials, when its `rtsp:` section has `username`/`password` |
| `TVLIVE_IMAGE_DIR` | `images` beside the database | where TMDB's pictures (actor photos, posters, backdrops, episode stills) are kept. The TVs load them from tvlive (`/api/tv/img/<size>/<file>`), which fetches each from image.tmdb.org once: some TVs (LG webOS 4.7) cannot fetch them themselves. The cameras' last frames are kept there too (`frames/`), so a camera's card has its picture at once, also after a restart |
| `TVLIVE_VOD_INFO_URL` | `https://guiadeconteudo.blog` | content guide asked for movie and series details (on demand, kept 30 days); `off`: none |
| `TVLIVE_WATCH_DIR` | `/watch` in the image | the TV app's folder, served as the web player at `/watch/` |
| `TZ` | `UTC` | time zone for times shown in the admin |

## How it fits together

```
TV app ──► tvlive  /api/tv/*  pairing, channel list, favorites, guide (TV token)
                   /api/ws    cameras and channels: token checked, passed through to go2rtc
TV app ──► M3U stream URLs directly (without go2rtc, or as the fallback)
Browser ─► tvlive  admin pages (built-in accounts, or an OAuth proxy in front)
                   /watch/    the web player: the TV app, linked as a TV of the account
```

## Development

The Docker image is built from the repository root (`docker build -f server/Dockerfile .`): it
takes the server and the TV app. To run the server with the web player:
`cd server && TVLIVE_WATCH_DIR=../tv TVLIVE_DB=/tmp/tvlive.db go run .`

```sh
cd server && go test ./... && go vet ./...
cd tv && npm test                      # node --test, no dependencies
```
