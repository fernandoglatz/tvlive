# Skip intro, recap and credits

## Intent

While a movie or episode plays, offer a button to skip its intro, its recap, or its credits
(on an episode with a next one: straight to the next episode). Buttons only; nothing skips
by itself.

## Approaches

1. **Subtitle timings** — credits after the last dialogue line; the intro as the longest
   dialogue-free stretch early on. Works wherever SubDL has subtitles; approximate.
2. Audio comparison across a season's episodes — accurate, but downloads every episode
   through the IPTV provider (connection slots). Rejected.
3. **TheIntroDB** (`api.theintrodb.org/v2/media`, keyed by TMDB id; free, no key) —
   community-marked intro / recap / credits for episodes and movies; patchy coverage.

Picked by the user: **3 first, 1 as the fallback; buttons; movies too.**

## Design

### TheIntroDB (verified 2026-12-13)

- Episodes: `GET /v2/media?tmdb_id=<series>&season=<n>&episode=<n>`; movies:
  `GET /v2/media?tmdb_id=<movie>&type=movie`.
- 200: `{"intro":[{"start_ms":…,"end_ms":…}],"recap":[…],"credits":[{"start_ms":…,"end_ms":null}]}`;
  `start_ms` null = from the start, `end_ms` null = to the end; segments of zero length are
  junk (Dark S01E01 recap 0–0). 404 `{"code":"no_submissions"}`: nothing known.

### Subtitle fallback

The server downloads a subtitle itself (pt, else en; the existing SubDL code, kept).
- Credits: from the end of the last line, when the file has ≥ 30 s after it (file length from
  the probe; unknown length → not offered).
- Intro (episodes only): the longest gap between lines (lines that are only ♪ / music ignored)
  that starts in the first 10 minutes and lasts 20–150 s.

### Server

`GET /api/tv/vod/skips?kind=movie|episode&id=` → `{intro: {start, end} | null, recap: … | null,
credits: start | null, source: "theintrodb" | "subtitles" | ""}` (seconds; `end` 0 = to the
end). Kept per item in `vod_skips`: 7 days when found, 1 day when not. TMDB id from the kept
details (movie: its own; episode: its series'); without one, subtitles only.

### TV

- On a file starting, ask the skips; a 1 s tick shows a button bottom-right while the
  position is inside a segment: **Pular abertura** (intro: OK → its end), **Pular resumo**
  (recap: OK → its end), from the credits' start **Próximo episódio** (an episode with a next
  one) or **Pular créditos** (a movie / last episode: it ends, its page shows).
- With a button up, OK skips; Play/Pause still pause; other keys as before. Shared files
  seek through the server, like a timeline click.
- Sobre lists TheIntroDB among the sources.

## Left to the builder

Exact button styling; tick interval; pt/en wording.
