# Radios, Movies and Series Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Radios, movies and series from the m3u playlist on the TVs and the web player, with details from guiadeconteudo.blog.

**Architecture:** Radios stay channels (flag + own menu). Movies/series are parsed in the same refresh into `vod_*` tables, served by `/api/tv/vod/*`, played as files (direct on TVs, proxied for the browser), with per-account resume and details scraped on demand.

**Tech Stack:** Go (Gin, SQLite), ES5 TV app, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-05-radios-movies-series-design.md`

## Global Constraints
- English in code; UI strings pt + en; TV code ES5. No `git commit`.
- VOD changes never call `store.bump()` (no channel-list reloads).
- Movie presence id: `-titleID`; episode: `-(1_000_000_000 + episodeID)`.

## Review Focus
- An 80 MB playlist with 400 k VOD entries: refresh must stay one transaction, prepared statements.
- The stream proxy must not become an open proxy: only catalog ids, token required.
- Scraper failures (timeout, 500, layout change) must give "no details", never break the page.
- Browser playing a file while the list is open / switching to a channel stops the file.
- A TV playing a movie must count for the playlist limit.

---

### Task 1: Radios (server + TV)
- `channels.IsRadio(c store.Channel) bool` (effective group matches `(?i)r[aá]dios?`); `TVChannel.Radio bool json:"radio,omitempty"`.
- `ChannelStreamSource(url, input string, audioOnly bool)`: `ffmpeg:<url>#audio=aac` when audioOnly; callers pass `IsRadio`.
- TV: `isRadio(c)`; mode `radios`; menu `radios` after `cameras`; `all` excludes cameras and radios; `sameKind` = cameras | radios | others; `openList` opens on radios while one plays; ui `showRadio(ch)/hideRadio()` (logo + name over black).
- Tests: list_test (IsRadio, source), forward/tvapi MSE for radios, app.test (menu, zapping, list), listnav menu length.

### Task 2: Playlist parsing for VOD
- `sources.VODEntry{Kind, Key, Name, Group, Logo, URL, Series string; Season, Episode int}`; `ParsePlaylist(r, keep) (live []store.ChannelEntry, vod []store.VODEntry, err)`; `ParseM3U` keeps its contract (live only).
- Key: last path segment without extension; series name = text before `SxxEyy`, trimmed.
- Tests: m3u_test.

### Task 3: Catalog store
- Migration 13 (`vod_titles`, `vod_categories`, `vod_episodes`, `vod_details`, `vod_progress`).
- `UpsertVOD(sourceID int64, entries []VODEntry) error` (one tx; missing marking; no bump); `VODCategories(kind)`, `VODCatalog(kind) (titles, categories)`, `VODSeries(id)`, `VODMovie(id)`, `VODEpisode(id)`, `VODDetails/SetVODDetails`, `VODProgress/SetVODProgress`.
- Refresher stores VOD for m3u sources.
- Tests: store vod_test, refresh_test.

### Task 4: Catalog API, tune, proxy
- `GET /api/tv/vod/catalog?kind=movie|series` (gzip): `{categories:[{name, ids:[…]}], titles:[{id, name, logo, progress}]}` (progress 0..1 of the account: the movie, or a series' last watched episode).
- `GET /api/tv/vod/series/:id`: `{id, name, logo, seasons:[{season, episodes:[{id, episode, name, logo, progress}]}]}`.
- `GET /api/tv/vod/play?kind=movie|episode&id=`: `{url, proxy, name, position, duration}`.
- `POST /api/tv/vod/progress {kind, id, position, duration}`.
- `GET /api/tv/vod/stream/:kind/:id?token=`: reverse proxy (Range, status, headers).
- `POST /api/tv/tune {vod:{kind,id}, force}`: presence with negative ids, limit of the source.
- Tests: web vod_test.

### Task 5: Details from guiadeconteudo.blog
- Package `internal/vodinfo`: `Client{HTTP, Base}`; `Lookup(ctx, kind, name, logo) (Details, bool, error)`; `Details{Synopsis, Genre, Released, Duration, Cast, Director, Image, URL}`.
- `GET /api/tv/vod/details?kind=movie|series&id=` with cache rules (30 d / 7 d), one lookup at a time.
- Tests: vodinfo_test (httptest server with site-shaped HTML), web details cache test.

### Task 6: TV catalog screens
- `api.vodCatalog(kind)`, `api.vodSeries(id)`, `api.vodDetails(kind, id)`, `api.vodPlay(kind, id)`, `api.vodProgress(...)`, `api.tune` with vod.
- Modes `movies`, `series`, `episodes`; menu entries; items built from the catalog (number = running index); OK: movie → play flow, series → episodes; Back in episodes → series; details panel via ui `showDetails`.
- Tests: app.test, api.test.

### Task 7: TV file playback
- Engines: `Player.playFile(url, startAt)`; AvPlayer/HtmlPlayer gain `seekBy`, `togglePause`, `position()`, `duration()`, `onEnded`; web: HtmlPlayer on its own video element with the proxy URL.
- App: resume dialog, controls (←/→ 10 s, ↑/↓ 60 s, OK pause, Back to catalog), progress every 30 s + on stop, next episode at the end, ui `showVodBar`.
- Tests: players.test, app.test.

### Task 8: Docs, review, deploy
- README sections; OCR delegated review; full suites.
