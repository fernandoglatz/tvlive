# Direct movies, TMDB images through the server, scrolling cast — design

Date: 2026-12-10. Size: a small change (three independent parts).

## Why

- **Images:** on the LG projector (webOS 4.7, plain HTTP to tvlive on :8095) the actor
  photos never load. Every TMDB picture is an `https://image.tmdb.org/...` link the TV
  fetches itself, and webOS 4.7 does not trust today's certificate chains.
- **Movies and series:** the user wants them played directly from the provider, never
  through go2rtc. Channels and cameras stay on go2rtc as they are (rewind, pause, one
  provider connection per channel).
- **Cast:** the cast row stops at 6 people (`castOf` in `tv/src/app.js` keeps the first 6,
  though the server sends TMDB's whole cast). The user wants to scroll sideways for more.

## Approaches (chosen: A for movies, A for images)

Movies:
- **A (chosen): configuration only.** Unset `TVLIVE_GO2RTC_VOD_INPUT` on the home server;
  `vodSharing()` is then false and every file plays directly. No product code changes;
  it can be turned back on. The shared-movie code (and this morning's 10-second steps)
  stays, unused.
- B: delete the shared-movie code. Simpler code, but large churn for no visible
  difference and no way back.

Images:
- **A (chosen): the TV app rewrites TMDB links** to a server endpoint that fetches and
  keeps them. One rewrite point, covers every screen and the details already saved.
- B: the server rewrites links in each JSON answer (details, actor, season, Novidades…):
  easy to miss one, and saved details would need rewriting.

## Design

### 1. Movies and series direct (deploy step + a regression test)

- Deploy: remove `TVLIVE_GO2RTC_VOD_INPUT` from tvlive's `.env` (back it up first). Keep
  `TVLIVE_GO2RTC_REENCODE_VIDEO`: B-frame channels use it too.
- The go2rtc `tvlive_vod10_*` templates are no longer needed; nothing is added to
  go2rtc.yaml. The old `tvlive_vod_*` entries may stay (unused).
- Test: with the VOD input unset, starting an H.264 movie answers a direct play and
  registers nothing in go2rtc (today's tests only cover sharing turned on).

### 2. TMDB images through the server

- Server route `GET /api/tv/img/:size/:file?token=<tv token>`:
  - token checked like `tvVODStream` (an `<img>` cannot send headers); 401 otherwise.
  - `:size` limited to the sizes tvlive asks for (`w185`, `w300`, `w500`, `w1280`);
    `:file` must look like a TMDB file name (`[A-Za-z0-9_-]+\.(jpg|png)`); else 404.
  - fetches only `https://image.tmdb.org/t/p/<size>/<file>` (the TMDB client's image
    base), with a timeout and a size cap; never an open proxy.
  - keeps a copy on disk next to the database (TMDB files never change), serves it with a
    long `Cache-Control`; a failed fetch is answered 502 and not kept.
- TV app: one helper turns `https://image.tmdb.org/t/p/<size>/<file>` into
  `<server>/api/tv/img/<size>/<file>?token=…`; every place that shows a TMDB picture
  (actor photos, posters, backdrops, episode stills, actor page) goes through it. Other
  links (provider logos and posters) are left as they are. Applies to every TV.
- Tests: server (auth, bad size/name, fetch + cache hit without a second fetch, upstream
  failure not cached); TV (rewrite of TMDB links, others untouched, the screens use it).

### 3. Scrolling cast row

- `castOf` keeps up to **20** people (TMDB's full cast runs into bit parts).
- The row still shows 6 at a time; ←/→ moves the cursor and, past an edge, slides the row
  by one. Small ‹ / › marks show when there are more people on that side.
- Same row on the pause screen and on the title page's Elenco picker; OK still opens the
  actor. Magic Remote: the marks can be clicked to slide.
- Tests: more than 6 people → 6 shown, → past the 6th slides, marks appear/disappear,
  OK opens the right actor after sliding.

## Left to the builder

- Cache folder name and layout; whether two TVs asking the same picture at once share
  one fetch.
- Exact look of the ‹ / › marks and the slide animation (none needed on webOS if slow).
- Where in the TV app the rewrite helper lives (it needs the server address and token).
