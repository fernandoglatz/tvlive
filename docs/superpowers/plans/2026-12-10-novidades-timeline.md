# Novidades timeline + details close with the bar — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Novidades shows days (newest first, with counts) before its type groups; a movie's details shown while it plays close when the timeline bar closes.

**Architecture:** Server adds `channelAdded: {id: unix}` to `/api/tv/news`; the TV builds day groups from the dates (local days) in `newsRows()`; `showBar()`'s auto-hide also hides the playing details.

**Tech Stack:** Go + Gin (`go test`), ES5 TV app (`node --test`).

**Spec:** `docs/superpowers/specs/2026-12-10-novidades-timeline-design.md` (+ the user's message: "the movie/serie info need to auto close with the timeline bar").

## Global Constraints

- ES5 in `tv/src`; strings in pt and en; no `git commit`; deploy at the end as before.

## Review Focus

- A day's count equals its rows; a series with new episodes sits on its newest episode's day.
- Midnight: an item at 23:59 and one at 00:01 land on different days (local time).
- Paused: the details stay (the bar stays while paused).

---

### Task 1: Server — channel dates in Novidades

**Files:** `server/internal/web/news.go`; test `server/internal/web/news_test.go`.
- [ ] Test `TestNewsGivesEachChannelsDate`: `channelAdded[id]` equals the channel's date for every id in `channels`. Red; implement; `go test ./...` green.

### Task 2: TV — day groups first

**Files:** `tv/src/app.js` (`newsRows`, opening Novidades on the first group), `tv/src/i18n.js` (`news.today`, `news.yesterday`, `news.day` "{wd} {d}/{m}" / "{wd} {m}/{d}", weekday names, `news.dayCount` "{day} · {n}", kinds `news.kind.movie|channel|radio`); test `tv/test/app.test.js`.
- Rows of a day: newest first, then by name; name + " · " + kind (series keep their note). Day rows come first in the row list (their `group` = the day label), then today's type rows unchanged.
- [ ] Tests: `Novidades starts with the days, newest first, with counts, then the types`; `a day lists what arrived that day newest first, saying what each is`; `Novidades opens on the newest day`; `days are the TV's local days (23:59 and 00:01 apart)`. Red; implement; `npm test` green.

### Task 3: TV — the playing details close with the bar

**Files:** `tv/src/app.js` (`showBar` auto-hide → `hidePauseInfo()` when `file.pauseInfo` and not paused); test `tv/test/app.test.js`.
- [ ] Tests: `playing, the details go when the bar goes`; `paused, the details stay`. Red; implement; green.

### Task 4: Notes + deploy

- [ ] `tv/src/notes.js` entry 0.48.0; bump interface 0.48.0 and server 0.56.0; both suites; deploy (swap script, DB backup `bak-2026-12-10-0.55.1`); verify version and log.
