# Novidades — design

Date: 2026-12-09 · Status: draft for approval

## Why

The user wants one place on the TV that shows what is new: channels, radios, movies and
series that reached the IPTV list (and later the folders) in the last couple of weeks,
like Netflix's "new" row, including series that got **new episodes** ("Novos
episódios", as Netflix does).

## Goals

1. A menu entry **Novidades** listing what was added in the last **N days** (default
   **14**, set in the admin): channels, radios, movies, new series, and series with new
   episodes, newest first.
2. Real dates from day one for this provider (an Xtream panel), and dates that keep
   working for any playlist (and, later, folders).
3. Opening a row does what it does elsewhere: a channel or radio plays, a movie or series
   opens its title page.

## Non-goals

- Folder files ("Pastas" is the next project; its files join Novidades then, dated by
  the file's modification time).
- Replacing the content guide with the Xtream API's movie details (it has plot, genre,
  cast with proper accents — a later idea, not this).
- Notifications or badges for new things.

## Anti-goals

- Everything looking new after the deploy (400 k rows with no date are *not* new).
- A provider key change or host rotation flooding Novidades with old titles.
- A slower playlist refresh that delays channels: the API calls must not block the
  refresh, and their failure must not fail it.

## Approaches (picked: C)

- A. The provider's dates only (Xtream API): exact from day one, Xtream providers only.
- B. tvlive's own "first seen" dates only: any playlist and folders, but starts empty and
  a key change makes old items look new.
- **C. Both** (picked by the user): every channel, title and episode records when tvlive
  first saw it; when the playlist is an Xtream panel its dates take precedence (and fill
  the past weeks). If the API fails or the provider changes, first-seen keeps working.

## How it works

### Dates

- Migration 17: `added_at INTEGER NOT NULL DEFAULT 0` (the provider's date) and
  `first_seen INTEGER NOT NULL DEFAULT 0` on `channels`, `vod_titles`, `vod_episodes`.
  Rows that exist at migration time keep `first_seen = 0` (unknown, never new); rows a
  refresh inserts from then on get the refresh time.
- A row's date is `added_at` when known, else `first_seen`; 0 is never new.

### The Xtream dates (after each m3u refresh)

- The source is an Xtream panel when its stream addresses look like
  `<base>/movie/<user>/<pass>/<id>.<ext>` (movies) / `<base>/<user>/<pass>/<id>` (live):
  base, user and password come from the stored addresses, never logged.
- After the refresh has stored the playlist (in the background, its own timeout, a failure
  only logged as a warning): `player_api.php?…&action=get_live_streams` and
  `get_vod_streams` → `added` per `stream_id`, matched to channels and movies by the id in
  their address; `get_series` → `last_modified`; for each series modified within the
  window, `get_series_info&series_id=…` → each episode's `added`, matched to our episodes
  by the id in their address. Calls are sequential with a small pause (about 500 series
  in two weeks: a few minutes, once per refresh).
- A series' date is its first episode's date (the series is new); a series older than the
  window with episodes inside it has **new episodes** (how many, and the latest season
  and episode).

### The TV API

- `GET /api/tv/news` → `{days, channels: [id], movies: [{id, name, logo, added,
  progress}], series: [{id, name, logo, added, newEpisodes, latest: {season, episode}}]}`,
  newest first; only what this TV may see (hidden channels, dedupe copies, per-TV
  restrictions, as the other lists). `newEpisodes` is 0 for a new series.

### The admin

- Sources page, next to the guide settings: **Novidades: últimos [14] dias** (1–90),
  stored in `settings` as `news_days`.

### The TV app

- Menu entry **Novidades** after Recentes. Groups column: **Canais**, **Rádios**,
  **Filmes**, **Séries** (only the groups that have something).
- Rows newest first. A series with new episodes reads "Dark · Novos episódios · T2 E5"; a
  new series "Dark · Nova série". Channels and radios as in their own lists.
- OK: a channel or radio plays; a movie or series opens its title page (series: its
  Continuar button already points at the episode being watched; Episódios lists them).
- Empty: "Nada novo nos últimos 14 dias".

## Constraints

- TV code ES5; strings pt and en; tests in the existing suites (`node --test`, `go test`).
- The TV API is public with a token (Traefik `tvlive-public-tv`): `/api/tv/news` checks
  the token like the others.
- Provider credentials appear in stored addresses only; never in logs or errors.

## Calls made by Claude

- The window lives in the admin (settings table), not an environment variable, so it
  changes without a redeploy.
- Rows existing at migration time get no first-seen date (otherwise all would be new).
- Menu position after Recentes; groups by type; newest first.
- Series dates from their episodes (the API gives series only a "last modified").

## Left to the builder

- The exact pause between series calls and the API timeout.
- Where the date columns are indexed.
