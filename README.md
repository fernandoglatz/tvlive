# tvlive

One channel list for your Samsung (Tizen) and LG (webOS) TVs and projectors: live cameras from
[go2rtc](https://github.com/AlexxIT/go2rtc) and channels from M3U playlists, with instant
channel switching, favorites, a program guide (XMLTV) and an admin page to organize it all.

- `server/`: Go service (Gin + SQLite). Admin pages, TV pairing, the channel list, the program
  guide and a pass-through for camera streams.
- `tv/`: the TV app (ES5 web app for Tizen and webOS). Cameras play from go2rtc over MSE; M3U
  channels play through go2rtc too when it is configured, else directly (Samsung's AVPlay, or
  the browser's video element on LG).
- `deploy/`: Docker Compose examples (standalone, or behind Traefik with an OAuth proxy).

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
   line, `.xml` or `.xml.gz`).
   Each source and the guide have a **Test** button: it fetches them as typed (nothing is saved)
   and shows what they bring or why they fail. One **Save** at the bottom saves the whole page.
3. **TV app:** build it for your server and install it (below). It shows a QR code and a
   code: scan the QR with your phone (or type the code on the TVs page) to link the TV to
   your account.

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

On the TV:

- **CH+/CH−, ↑/↓:** change channel. **Digits:** go to a number (LG remotes without digits:
  the list).
- **OK:** the list (menu, channels, groups, guide). **←** on a channel reaches its ☆:
  OK there adds or removes the favorite.
- **Outras TVs** (in the list's menu): every other TV with what it is watching, or watched last
  when it is off; OK on one watches the same.
- **Back:** the previous channel; twice: exit.
- **LG Magic Remote pointer:** pointing at a row highlights it, a click acts like OK (on a row, a
  ☆, a dialog button), the wheel scrolls the list; a click elsewhere opens or closes the list.
- **←/→ (list closed):** rewind or go forward 10 s, up to about 5 minutes back (less on
  high-bitrate streams: the TV keeps them in memory). Rewound to the oldest point with the
  TV's memory full, the kept part plays on and the picture goes back to live when it ends. Works for cameras, and for channels
  when go2rtc is configured (below); otherwise ←/→ switch groups.

### The TVs page

Lists the paired TVs: online or not, what each one is watching, and its app version. The ⓘ
button shows what the TV reported when the app last started: model, firmware, Tizen version,
IP and MAC address, connection (Wi-Fi network), gateway, DNS and DUID.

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
and favorites belong to the account.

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
| `TZ` | `UTC` | time zone for times shown in the admin |

## How it fits together

```
TV app ──► tvlive  /api/tv/*  pairing, channel list, favorites, guide (TV token)
                   /api/ws    cameras and channels: token checked, passed through to go2rtc
TV app ──► M3U stream URLs directly (without go2rtc, or as the fallback)
Browser ─► tvlive  admin pages (built-in accounts, or an OAuth proxy in front)
```

## Development

```sh
cd server && go test ./... && go vet ./...
cd tv && npm test                      # node --test, no dependencies
```
