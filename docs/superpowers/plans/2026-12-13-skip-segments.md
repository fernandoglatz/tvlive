# Skip segments Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Pular abertura / resumo / créditos and Próximo episódio buttons from TheIntroDB, else subtitles.

**Spec:** `docs/superpowers/specs/2026-12-13-skip-segments-design.md`

## Global Constraints

- English in code; pt-BR + English strings; no commits; every change tested.

## Review Focus

- TheIntroDB down / slow → subtitles still tried; never a 500 for a lookup failure.
- Segments of zero length, intro end past the file length, credits at 0 → ignored.
- Seeking a shared file goes through the server (`vodSeek`), never the local player.
- A button for a file that ended or changed never acts on the next file.
- OK with no button up still pauses.

---

### Task 1: `internal/introdb` client
`type Range struct{ Start, End float64 }` (seconds; End 0 = to the end); `type Segments struct{ Intro, Recap, Credits *Range }` (first valid of each);
`func (c *Client) Episode(ctx, seriesTMDB int64, season, episode int) (Segments, error)`, `func (c *Client) Movie(ctx, tmdb int64) (Segments, error)`; `ErrNotFound` on 404.
Tests: parse sample answers, null start/end, zero-length dropped, 404 → ErrNotFound, 500 → error, query params.

### Task 2: subtitle markers (`internal/subtitles`)
`func Markers(cues []Cue, length float64, episode bool) (intro *Range-like {Start, End}, credits float64)` — rules from the spec. Tests: credits ≥ 30 s left, < 30 s none, unknown length none; intro gap chosen, ♪ lines ignored, gaps < 20 s or > 150 s or after 10 min ignored, movies no intro.

### Task 3: store `vod_skips` + endpoint `/api/tv/vod/skips`
Migration 22; `VODSkips(kind, id) (data string, fetched time.Time, ok bool, err error)`, `SetVODSkips(kind, id, data, at)`.
`web.IntroLookup` interface on `Server.Intros`; handler in `skips.go`; subtitle download refactored out of `tvVODSubtitle` into `subtitleCues(ctx, it, lang)`. Wire `introdb.Client` in `main.go`.
Tests: TheIntroDB hit (source theintrodb), miss → subtitles, both miss → nulls, kept (no second ask), missing kept 1 day, no TMDB id → subtitles only, unpaired 401, bad params 400.

### Task 4: TV buttons
`api.vodSkips(kind, id)`; `ui.showSkip(label | '')`; app: `loadSkips(f)`, `skipLoop`, `currentSkip(f, pos)`, OK in `fileKey` → `doSkip`; `seekFileTo(target)` shared/direct. Sobre source line. Version note.
Tests: intro button at 10 s shows "Pular abertura", OK seeks to its end; recap; credits on episode with next → "Próximo episódio" → next file; movie credits → "Pular créditos" → page; button gone outside segments; OK without button pauses; shared file seeks via vodSeek.
