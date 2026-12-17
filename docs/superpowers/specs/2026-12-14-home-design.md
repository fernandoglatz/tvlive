# A Google TV–style home for the TV app — design

Date: 2026-12-14 · Size: a project (TV app; one server endpoint) · Status: draft for approval

## Why

The user likes Google TV's interface (photos of its home: a bar of rounded tabs on top, the
highlighted title's picture filling the screen, rows of cards below) and wants tvlive to look
and work like it, instead of a list over the picture. Em alta (0.60.2) already is such a screen;
the rest of the app should follow.

## Decisions (the user's)

- **Plan B:** the whole app becomes a home with a top bar, not only a restyled menu.
- **Home first (option 2):** the app opens on the home (Início); a channel, movie or episode
  plays full-screen once picked; Back from the picture returns to the home.
- **Canais as cards (a):** a row of cards per channel group, each card the channel's logo and
  what is on now; the highlighted channel's programme on top.
- **Approach 1:** one home for every tab, built on Em alta's screen (rows, scrolling, lazy
  pictures, pointer, keys), fed by the data code the list already has; the home lives in a new
  file with its own tests; the old list's display is removed at the end.
- **Browsing while a channel plays (1a):** OK on a live channel shows a **channel strip** over
  the bottom of the picture: one row of the current group's channel cards (logo, what is on
  now); ←/→ choose, ↑/↓ change group, OK tunes, Back hides it. Back without the strip returns
  to the home.
- **No Info key on the user's remotes (2):** a card's other actions (★ favorite, a channel's
  quality) open by **holding OK** (~0.6 s), as Google TV does; a short OK plays/opens as usual
  (the web player: a long tap or a right-click).
- **The phone web player works like the TV (3a):** picking plays full screen, Back returns to
  the home (no list pinned under the video any more).

## Goals

1. **Top bar** on every home screen: `Buscar · Início · Canais · Filmes · Séries · Rádios ·
   Câmeras · Atores · Outras TVs · ⚙ (Sobre)`, rounded tabs, the selected one white (as in the
   photos), the clock at the right.
2. **Início:** the hero (the highlighted card's picture filling the screen, name, "Com A e B",
   genre · runtime · rating, synopsis), then rows: **Continuar assistindo** (Recentes: channels,
   movies, series; the last one first), **Favoritos** (channels, then movies, then series),
   **Novidades** (by type, newest first), then Em alta's rows (Filmes em alta, Séries em alta,
   Nos cinemas, the services).
3. **Canais:** a row per group in the list's order (cameras and radios have their own tabs);
   a card = logo, channel name, the programme on now with a progress bar; the hero shows the
   highlighted channel: its name and number, the programme now (time, title, synopsis) and the
   next two. OK plays it.
4. **Filmes / Séries:** a row per category (the catalog's), portrait poster cards (the
   playlist's picture; a plain card with the name when none), ▶-progress bar for what was
   started; hero from the title's details (asked when the cursor rests, as Em alta does). OK
   opens the title's page (as today).
5. **Rádios, Câmeras:** one row per group of logo cards (cameras: their name); OK plays.
   **Atores:** rows by first letter, round photo cards; OK opens the actor. **Outras TVs:** a
   row of cards, each the other TV's name and what it plays; OK joins it (as today).
   **Buscar:** the search box on top (as today, the remote's keyboard / on-screen typing), the
   results as rows (Canais, Filmes, Séries, Atores).
6. **Start:** after pairing and loading, the app shows Início; nothing plays. Continuar
   assistindo's first card is what played last. Its cards act like any other card: a channel
   plays at once; a movie or series opens its page (its Continuar resumes it). **Coming back
   from the background** (standby, another input) returns to what was on screen: the picture
   that was playing (as today's resume), or the home.
7. **Watching:** picking a card plays full-screen, the home hidden. Back returns to the home,
   on the tab and card it was opened from (the picture stops: home first). CH± and the number
   keys change channel while a channel plays (as today); OK on a channel shows the channel
   strip (above); a file's keys as today (OK/↑ bar and details, Pause, ←/→); ←/→ on a channel
   rewind as today; Guide / ChannelList open the channel strip.
8. **Keys on the home:** ←/→ along a row, ↑/↓ between rows (the cursor's row slides to the top
   of the rows, the next one peeks); ↑ on the first row moves into the top bar; in the bar ←/→
   change tab at once (the screen below shows that tab, like hovering the menu today), ↓ goes
   back into the screen; Back in a screen goes to the bar; Back in the bar asks to leave the app
   (as Back on the menu does today). Number keys on the home type a channel number and play it.
9. **Pointer / taps** (LG Magic Remote, the web player): tabs and cards highlight under the
   pointer, a click opens them (Em alta's pointer handling, generalised).
10. Everything Em alta has stays: the PIN for blocked titles, info pages for titles the
   playlist lacks, title pages, actors, collections, trailers, Back chains returning to the
   card.

## Non-goals

- Changing the title page, the episodes page, the actor page, the pause screen, the PIN dialog,
  the player, subtitles, skip buttons or Sobre's screen (they open from the home as today).
- Recommendations of our own ("because you watched").
- Live picture previews on channel cards (only logos and the guide).
- The admin pages.

## Anti-goals

- **A slow home on the TVs:** never draw every card of every row (Filmes has ~20,000 films):
  only rows near the cursor are built, and only cards near what shows load pictures (Em alta's
  lazy loading); switching tab must answer at once (cached data, loading text otherwise).
- **Losing behaviour the list had:** favorites (starring a channel, a movie, a series), a
  channel's quality picker, Outras TVs' join and conflicts, Recentes, the guide, search,
  restrictions (blocked channels/titles never shown), the PIN, the update dialog's quiet
  moments, Back-twice exit, zapping while watching (the channel strip). Each gets its place in
  the home (below) or stays as it is.
- **The phone web player becoming unusable:** in portrait the home stacks (bar as a sideways
  scrolling row, the hero short, rows below, taps); playing is full screen as on the TV.

## Approaches (picked: 1)

1. **One home on Em alta's screen (picked):** generalise the shelf into the home: a top bar
   plus a screen of rows built per tab from the list's existing data functions. Reuses tested
   behaviour; ships in steps.
2. A rewrite of the TV app around the home: cleaner, but rewrites ~4,600 tested lines
   (zapping, conflicts, sharing, subtitles, resume); high risk of regressions.
3. Keep the list and restyle it (plan A): declined by the user.

## How it works

### Files

- `tv/src/home.js` (new, ES5, `TvLive.Home`): pure functions, no DOM: the tabs, building a
  tab's rows from data (`rowsFor(tab, data, t)`), the cursor and scrolling state (move along a
  row, between rows, into the bar; per-row place; the window of rows and cards to build and to
  load), the hero's content for a card. Tested in `tv/test/home.test.js`.
- `tv/src/app.js`: owns the data and the actions (as today) and drives the home: which tab,
  opening/playing what a card is, Back chains. The shelf code (Em alta) moves into the home.
- `tv/src/ui.js`, `tv/app.html`, `tv/src/ui.css`: `showHome(view)` / `hideHome()` (bar, hero,
  rows; Em alta's `showShelf` generalised), the portrait layout.

### Cards

A card is `{kind: 'channel'|'radio'|'camera'|'movie'|'series'|'episode'|'actor'|'tv'|'title',
id, title, image, wide|tall|round|logo, mark ('play'|'lock'|''), progress, sub (a second line:
the programme on now, "T2 E5", the TV's name)}`. Shapes: wide (backdrops: Em alta, Continuar
assistindo with a backdrop), tall (posters: Filmes, Séries), logo (channels, radios, cameras:
the logo centred on a dark card), round (actors).

### The top bar

Built once; the selected tab white; Sobre as a ⚙ icon at the end (OK opens Sobre's screen as
today). Switching tab keeps each tab's cursor (coming back to Filmes finds the same card).

### Canais: what is on now

New server endpoint `GET /api/tv/epg/now` (TV token) → `{id: {now: {title, start, stop,
desc}, next: [{title, start, stop}] (2)}}` for every channel of this TV that the guide covers,
from the guide in memory. Asked when Canais (or Início's channel cards) open, kept 60 s.

### Actions that lived in the list

- **Starring** a channel, movie or series, and a channel's **quality**: OK on a card plays /
  opens it; **holding OK** (keydown repeats ≥ 600 ms before keyup) opens the card's menu
  (the choice dialog): "★ Favoritar / Remover dos favoritos", "Qualidade: FHD ▾" (channels
  with copies). A short OK acts on keyup (so a hold never also opens). The title page keeps its
  own favorite button.
- **Outras TVs:** joining asks about conflicts as today.
- **Guide:** the channel hero's now + next two; the full day's guide is not shown on the home
  (the banner while watching keeps the now/next).

### Watching and coming back

- Picking a card: the home hides, the item plays (the same functions as today's OK on a list
  row / Assistir). Back while it plays: it stops and the home shows on the tab and card it came
  from (`homeReturn = {tab, row, col}`).
- A movie/episode ending: as today (next episode autoplay; at the end its page over the home).
- A channel failing to play: the error as today, Back to the home.
- The update dialog's quiet moments: on the home with nothing playing.

### Start and pairing

Pairing is unchanged. After the first load the home shows Início; the web player's
`?channel=` link still plays that channel at once (Back → home).

### Steps (each ships and is tried on the TV)

1. Home shell: top bar + Início (Em alta becomes Início's rows plus Continuar assistindo,
   Favoritos, Novidades), start on the home, Back from the picture to the home. The old list is
   still reachable from tabs not built yet (they show the list as today).
2. Canais (+ `/api/tv/epg/now`), the channel strip while watching, the hold-OK card menu.
3. Filmes and Séries.
4. Rádios, Câmeras, Atores, Outras TVs, Buscar.
5. Remove the old list's display; the phone layout; README and screenshots.

## Constraints

- TV code ES5 (Tizen 2.3, webOS 4+); strings pt and en; tests in the existing suites
  (`node --test`, `go test`); the interface ships with a server deploy (bump `tv/config.xml`);
  deploy only when the user asks.
- TMDB pictures through `/api/tv/img` (sizes w185/w300/w500/w1280 only).
- The TV API is public with a token: `/api/tv/epg/now` checks it.

## Calls made by Claude

- Tab order and names; Sobre as ⚙; Atores and Outras TVs kept as tabs.
- Início's rows and their order.
- Back from the picture stops it (home first) and lands on the card it came from.
- Continuar assistindo's cards act like any card (a movie/series opens its page).
- Coming back from the background returns to what was on screen.
- Canais' hero shows now + next two, not the full guide.
- Filmes/Séries use the playlist's poster (portrait cards).

## Left to the builder

- Exact sizes and the portrait layout; how many rows are built around the cursor.
- How the guide's "now" refreshes while Canais is open.
