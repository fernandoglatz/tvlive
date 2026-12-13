# Title page, pause details, no signal panel over the bar — design

Date: 2026-12-06 · Status: draft for approval

## Why

The user wants movies and series to feel like Netflix: see what a title is before it
plays, and see what is playing when it is paused. Today OK on a movie starts it at once
(a started one asks "Continue / Start over" in a small dialog), OK on a series opens its
episode list, a paused movie shows only the position bar, and the "Sinal" panel (codec,
fps, Mbps) sits above the bar whenever it shows.

## Goals

1. **Title page.** OK on a movie or a series (in Filmes, Séries, Buscar, Recentes) opens
   a full-screen page about it, with buttons to play it or go back.
2. **Pause details.** A paused movie or episode dims the picture and shows what it is.
3. **No signal panel over the position bar** while a movie or episode plays.

## Non-goals

- New details sources (episode titles/synopses, TMDB, trailers, backdrops). The page
  uses what the guide already gives (`/api/tv/vod/details`).
- Changing how episodes start: OK on an episode row plays it as today (with today's
  Continue / Start over dialog when started).
- A details page for channels, radios or cameras.

## Anti-goals (a failure even if it works)

- A page that is slower to reach the movie than today: one extra OK at most, and OK on the
  first button plays.
- A movie that starts by itself (resume on reopen, next episode, following another TV)
  being stopped by the page: those never show it.
- Anything that breaks the web player on phones (portrait) or with mouse/touch.

## Approaches (picked: A)

- **A. A new full-screen title page** (picked by the user): poster, name and year, meta,
  synopsis, cast and a row of buttons; its own key handling; works with pointer/touch and
  stacks in portrait. Most new UI, but the one that looks like what was asked and gathers
  the resume choice in one place.
- B. Enlarge today's Continue / Start-over dialog with poster and synopsis: cheapest, but
  still a small box over the menu, and it does not fit series.
- C. The page as one more step inside the menu (buttons as list rows): reuses the menu's
  navigation, but its columns are too narrow for the layout and buttons read as rows.

## The title page

```
┌──────────────────────────────────────────────────────────────┐
│ ┌──────────┐  Duna (2021)                                    │
│ │          │  Ficção · 21 de Outubro de 2021 · 2h 35min      │
│ │  poster  │                                                 │
│ │          │  Paul Atreides, um jovem brilhante e talentoso… │
│ │          │                                                 │
│ └──────────┘  Elenco: Timothée Chalamet, Zendaya, …          │
│                                                              │
│   [▶ Continuar de 41:10]   [Do início]   [Voltar]            │
└──────────────────────────────────────────────────────────────┘
```

- **Content:** the poster (the guide's image, else the row's logo), the name with the year
  (`Vod.withYear`), a meta line (genre · release date · running time, as the menu's
  details panel builds it), the synopsis and the cast. Fields the guide does not have are
  left out; while the details load the page shows the name and logo with a "loading" line,
  and the buttons work at once.
- **Data:** the existing `detailsCache` / `api.vodDetails`, shared with the menu's details
  panel. A movie also needs `api.vodPlay` (position, duration) to label its buttons; a
  series needs `api.vodSeries` (episodes and their progress).
- **Movie buttons:** started (`Vod.resumable`): **Continuar de 41:10 · Do início ·
  Voltar**; otherwise **Assistir · Voltar**. Continuar/Assistir/Do início go through
  today's `beginFile` (the playlist place, conflicts and all), so the old Continue /
  Start-over dialog is no longer shown for movies.
- **Series buttons:** **Continuar T1 E3 · Episódios · Voltar** when an episode was
  started or watched (the episode `Vod.resumeIndex` picks), else **Assistir T1 E1 ·
  Episódios · Voltar**. Continuar/Assistir play that episode the way the episode list does
  (continuing where it stopped, no extra question), with the series loaded as the
  `episodes` state so the next episode and the list afterwards behave as today.
  Episódios opens the episode list (today's `openSeries` result); Back from that list goes
  where it goes today.
- **Keys:** ←/→ move between buttons (wrapping like the choice dialog), OK picks, Back
  closes the page onto the menu at the same row (same mode, same cursor). The remote's
  Play picks the first button. Other keys do nothing. The list's idle timer does not close
  the page.
- **Pointer/touch:** hovering a button highlights it, a click/tap picks it.
- **Portrait (web player on a phone):** poster on top (smaller), text below, buttons full
  width, stacked.
- **When it is not shown:** the title that is already playing (OK on it goes back to it, as
  today), resume on reopen, the next episode, following or being moved by another TV.
- **Errors:** `vodPlay`/`vodSeries` failing shows today's "Não foi possível abrir agora"
  and stays on the menu.

## Pause details

```
┌──────────────────────────────────────────────────────────────┐
│  (picture, dimmed)                                           │
│  Você está assistindo                                        │
│  Duna (2021)                                                 │
│  Ficção · 2h 35min                                           │
│  Paul Atreides, um jovem brilhante e talentoso, nascido…     │
│  (synopsis, a few lines at most)                             │
│                                                              │
│  ❚❚ Duna (2021)                              41:10 / 2:35:12 │
│  ━━━━━━━━━━━━━━━━━━━━━━━──────────────────────────────────── │
└──────────────────────────────────────────────────────────────┘
```

- Shows **3 s after the file pauses** (OK, Pause, tap) and goes when it resumes or the file
  ends/stops; the position bar stays visible below it, as it does while paused today.
  Seeking while paused leaves it up.
- **Movie:** "Você está assistindo", the name with the year, a meta line (genre · running
  time) and the synopsis (clamped to a few lines).
- **Episode:** the series name with its year, a line with the season and episode
  ("T1 · E2", plus the episode's name when the playlist has one), then the series' meta
  and synopsis.
- **Data:** `detailsCache` (movie, or the series); when missing, asked once on pause.
  Nothing found: the name (and the episode line) only.
- **Knowing the series of an episode:** the server's `/api/tv/vod/play` answer gains the
  episode's series id, season and episode number (`series`, `season`, `episode`), so an
  episode resumed on reopen, or joined from another TV, still knows its series. The TV keeps
  them on `file`. (Server change, small; older apps ignore the new fields.)

## No signal panel over the bar

`showBar` stops showing the stats panel and moving it above the bar
(`ui.statsAboveBar(true)` / `ui.showStats` there). The panel still shows in the menu as
today. `statsAboveBar` and its `#stats.above-bar` style go if nothing else uses them.

## Constraints

- TV code is ES5 (`tv/test/es5.test.js`), no libraries; UI in `tv/src/ui.js` +
  `ui.css` + `index.html`, logic in `tv/src/app.js`, wired in `tv/src/main.js`.
- Every new UI string in Portuguese and English (`tv/src/i18n.js`).
- Tests with the existing `node --test` suites: `app.test.js` (flows, keys, pointer),
  `ui.test.js` (rendering), Go tests for the server field.
- Release: server version bump for the play answer; TV app version (`tv/config.xml`)
  bumped with the next TV install. Both TVs and the web player use the same code.

## Calls made by Claude (not discussed)

- Episodes keep starting from their row (no page per episode); Back from Episódios keeps
  today's destination (the series list or the search).
- The pause details wait 3 s (Netflix waits a few seconds so a quick pause stays clean).
- Remote Play on the title page plays (first button).
- The series id/season/episode come from the server's play answer rather than being
  remembered on the TV, so every way an episode starts has them.
- A series without episodes shows only **Episódios · Voltar**.
- The pause details hide while the menu is open over the paused file, and come back
  (without the 3 s wait) when it closes and the file is still paused.
- A shared movie being resumed (rejoining the stream) hides the pause details at once.
- Opening the title page while a movie plays under the menu leaves it playing; picking a
  play button there replaces it, Back returns to the menu over it.

## Left to the builder

- Exact sizes, spacing and colours (follow the menu's look: `#vod-details`, `#vodbar`).
- How many synopsis lines to clamp on each screen.
- How the page's state sits beside `choice`/`exitChoice` in `app.key` and `app.point`.
