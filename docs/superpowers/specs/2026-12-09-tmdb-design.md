# TMDB as the source of movie and series details — design

Date: 2026-12-09 · Status: approved in conversation ("ok, do it")

## Why

The user does not like the current source (guiadeconteudo.blog: a site built from TMDB data,
with broken accents on a quarter of its titles, matched by name). TMDB gives clean Brazilian
Portuguese text, episode titles, synopses and stills, and exact matches.

## Goals

1. Movie and series details (synopsis, genres, cast, director, rating, runtime, release
   date, poster, backdrop) come from TMDB; the guide is a fallback.
2. The episodes screen shows each episode's TMDB title, synopsis, still and runtime.
3. Nothing breaks without a key: no `TVLIVE_TMDB_KEY` → everything works as today.

## Non-goals

- Machine translation (decided: count first how often English is shown, then decide).
- Channel information (TMDB has none; iptv-org is a later idea).
- Age ratings / certifications.

## Text fallback (decided with the user)

Per synopsis: **TMDB pt-BR → TMDB pt-PT → the current guide (with the accent repair) →
TMDB en-US** (shown in English). Genres come from the same TMDB answer (pt-BR names).
Each stored answer records where its synopsis came from (`source`: tmdb-pt-BR, tmdb-pt-PT,
guide, tmdb-en), and the server logs a daily count of English synopses served.

## Matching

- **Movies:** the Xtream panel's `get_vod_info&vod_id=<stream id>` gives `info.tmdb_id`
  (15 of 15 sampled); without it (not a panel, no id), TMDB `search/movie` with the name
  cleaned of tags (`[L]`, `4K`, `[DV][HDR]`…) and the year when the name has one.
- **Series:** TMDB `search/tv` with the cleaned name and year; the first result whose
  name/original name matches (folded) wins, else the first result when the year matches.
- The TMDB id is stored with the details (`tmdbId`), and used for the seasons.

## Server

- Config `TVLIVE_TMDB_KEY`: a v3 API key (sent as `api_key`) or a v4 read token (starts
  with `eyJ`, sent as `Authorization: Bearer`). Never logged; errors strip the URL.
- Package `internal/tmdb`: the client (`Movie`, `TV`, `Season`, `SearchMovie`,
  `SearchTV`), images as full URLs (poster w500, backdrop w1280, still w300).
- The details lookup (`/api/tv/vod/details`) becomes a chain: TMDB (by id or search) with
  the text fallback above, else the guide as today. Stored as now (30 days); an answer stored
  from the guide (no `source` starting with `tmdb`) is looked up again once TMDB is on.
  The JSON gains `backdrop`, `rating` (0–10, one decimal) and `tmdbId`; `episodes`
  (running times) keeps coming from the guide when it answers.
- `GET /api/tv/vod/season?id=<series title id>&season=<n>` → `[{episode, name, overview,
  still, runtime}]` from TMDB (pt-BR, synopsis fallback pt-PT → en-US per episode), kept 30
  days in a new table `vod_seasons` (migration 18). No TMDB id or no key → `[]`.
- The Sobre screen credit: "Este produto usa a API do TMDB, mas não é endossado nem
  certificado pelo TMDB." (en: "This product uses the TMDB API but is not endorsed or
  certified by TMDB."), shown when the server says TMDB is on (`/api/tv/info` gains
  `tmdb: true`).

## TV app

- Title page: the backdrop behind the page (dimmed), when there is one.
- Episodes screen: rows show the TMDB name ("1. Segredos"), two lines of synopsis, the still
  and the runtime; without TMDB data, rows stay as today. Rows grow to fit (5 at a time).
  Each season is asked once per page.
- Pause screen on an episode: the episode's TMDB name in the line and its synopsis (when
  known), else the series' as today.

## Calls made by Claude

- Key format accepted both ways (v3 key or v4 token).
- Image sizes: poster w500, backdrop w1280, still w300.
- Rating shown on the title page's meta line ("★ 7.8").
- The guide's episode running times stay as a fallback for rows TMDB lacks.

## Left to the builder

- Name cleaning rules beyond the listed tags; how many search results to consider (5).
