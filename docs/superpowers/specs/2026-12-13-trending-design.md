# Em alta (trending), info pages and the admin PIN — design

Date: 2026-12-13 · Size: a project (server + TV + admin) · Status: draft for approval

## Why

The user wants a screen like Android TV's home: what is popular right now in movies and
series, what is in cinemas, and what is new on the streaming services, whether or not the
playlist has it. It is a place to decide what to watch; the titles the playlist has can be
played from there, the others can still be looked at (synopsis, cast, trailer).

Novidades is not this: it lists what reached *the playlist*; Em alta lists what is popular
*in the world* (TMDB).

## Decisions (the user's)

- **Everything is listed**, not only what the playlist has; the playable ones are marked ▶.
- **Groups:** trending movies, trending series, in cinemas, and new on streaming services.
- **OK on a title the playlist does not have opens an info page** (poster, synopsis, cast,
  trailer), not nothing.
- **Approach A** (below): that info page is the existing movie/series page in a
  "not in the playlist" mode.
- **The info page opens from every TMDB page**, not only Em alta: OK on a row without ▶ on
  an actor's page or a collection's page opens it too (today OK does nothing there).
- **A playlist title the TV is blocked from is listed with ▶ and a lock**; playing it needs
  an **admin PIN**. A correct PIN unlocks that title **until playback stops**.

## Goals

1. A menu entry **Em alta** (en: **Trending**) after Novidades. Groups column:
   **Filmes em alta**, **Séries em alta**, **Nos cinemas**, then one group per streaming
   service picked in the admin (**Netflix**, **Prime Video**, …). A group with no rows is
   left out.
2. Each row: poster, name, year; ▶ when the playlist has it (and this TV may play it).
   The side panel shows the highlighted title's details, as in Filmes.
3. OK on a ▶ row opens the title's page exactly as from Filmes/Séries (Assistir /
   Continuar / Episódios …). OK on any other row opens the same page without the playback
   buttons: Trailer, Coleção, Elenco (→ actor page, whose ▶ rows play), Voltar.
4. The admin picks the streaming services (none by default).
5. On the actor and collection pages, OK on a row without ▶ opens the info page (goal 3).
6. An admin PIN lets a blocked TV play a blocked title reached from a TMDB page (below).

## Non-goals

- A true "just added to Netflix" list: TMDB does not know when a title arrived on a
  service (see "New on a service" below). Named in the UI as what it is.
- Personal recommendations, "because you watched", or watch history from outside tvlive.
- Telling the user where to watch a title (no "available on Netflix" badge on the page).
- Requesting titles from the provider.

## Anti-goals

- A slow menu: opening Em alta must not wait on several TMDB calls each time.
- A playback button on a title that cannot play.
- A blocked title playing without the PIN, by any route (play, stream, episodes,
  subtitles, skips, details): the server enforces it, not the TV.
- The PIN turning blocks into "visible but locked" everywhere: Filmes, Séries, Buscar and
  Novidades keep hiding blocked titles.
- TMDB being down breaking the rest of the app: Em alta shows a message, nothing else
  changes.
- The TMDB key appearing in any log, error or answer (the existing client already keeps it
  out of its errors).

## Approaches (picked: A)

- **A. Reuse the movie/series page (picked).** `openTitle` gains a "not in the playlist"
  mode that hides Assistir/Continuar/Episódios/quality; the server gains details by TMDB
  id in the shape `/vod/details` already answers. Trailer, Coleção, Elenco and the actor
  page work as they do today. Cost: every button and path of the page must respect the
  mode.
- B. A separate, lighter info screen (built like the actor page). Leaves the title page
  alone, but it is a second page that drifts from the first, without cast/actor links
  unless rebuilt.
- (Dropped) Opening TMDB's website: TVs cannot use it.

## How it works

### The lists (server, TMDB)

All asked in pt-BR, region BR where TMDB takes one:

| Group | TMDB call |
| --- | --- |
| Filmes em alta | `GET /trending/movie/week` |
| Séries em alta | `GET /trending/tv/week` |
| Nos cinemas | `GET /movie/now_playing?region=BR` |
| A service | `GET /discover/movie` and `GET /discover/tv` with `watch_region=BR`, `with_watch_providers=<id>`, `with_watch_monetization_types=flatrate`, `sort_by=popularity.desc`, released recently (movies `primary_release_date.gte`, series `air_date.gte` so a series with a new season counts); the two merged by popularity |

- **New on a service:** TMDB has no "added to the service on" date, so a service's group is
  "popular on it in Brazil, released (or aired) in the last **180 days**" (Claude's call;
  fixed, not an admin setting). The group is named after the service alone.
- **Size:** the first two pages of each (about 40 rows) (Claude's call).
- **Cache:** each list is kept in the server's memory for **6 hours** (TMDB updates these
  daily); an older list is still served at once and asked again in the background, so a
  stalled TMDB never keeps Em alta waiting; after a failure TMDB is asked again only after a
  minute. Lists are asked in parallel under one deadline (12 s; the TV waits 20 s). Nothing
  is stored in SQLite: a restart asks again. Lists are the same for every TV; only the ▶
  marks are per TV.

### Matching to the playlist

The matcher the actor and collection pages use (`playlistMatcher(tv)`): the TMDB id kept
for a title first, else the cleaned, accent-folded name and year. A row carries
`play: {kind, id, locked}` or null. Today a blocked title does not match; from now on it
matches with `locked: true` when an admin PIN is set, and does not match (info only) when
none is. This applies to the three TMDB pages: Em alta, actor, collection.

### The TV API

- `GET /api/tv/trending` (TV token) →
  `{groups: [{id, name, rows: [{kind: "movie"|"series", tmdbId, title, year, poster,
  overview, play: {kind, id, locked} | null}]}]}`. Group ids: `movies`, `series`, `cinema`,
  `provider-<tmdb provider id>`; names are the server's (services by TMDB's name), the
  three fixed ones translated on the TV by id. TMDB off (no key): 404 `no TMDB`, as
  `/person`.
- `GET /api/tv/tmdb/details?kind=movie|series&id=<tmdb id>` (TV token) → the same shape
  `/vod/details` answers for a playlist title (name, overview, genres, released, runtime,
  rating, poster, backdrop, cast/people with ids, trailers, collection, years), plus
  `play: {kind, id, locked} | null`: when it matches, the TV opens the playlist title's
  page instead (an actor's film without ▶ by name may still match by TMDB id here).
  Cached in memory like the lists (Claude's call: same 6 h).

### The admin

- Sources page, next to "Novidades: últimos dias": **Em alta: serviços de streaming** —
  checkboxes from TMDB's providers for Brazil (`GET /watch/providers/movie?watch_region=BR`,
  the most-used first), stored in `settings` as `trending_providers` (comma-separated TMDB
  provider ids, in the order shown). TMDB off or failing: the stored ones stay checked,
  with a line saying the list could not be loaded.

### The TV app

- Menu entry **Em alta** after Novidades (`LIST_MODES`, `MENU_LABELS`, pt/en strings).
- The list works like Filmes: groups on the left, rows in TMDB's order (rank), poster and
  details of the highlighted row on the side. A ▶ before the name of playable rows.
- OK on a row:
  - `play` set → `openTitle(play.kind, {id: play.id, …})`, as from Filmes.
  - `play` null → `openTitle` in **info mode** with the TMDB id: no `movieAnswer` /
    `vodSeries` call, details from `/api/tv/tmdb/details`, buttons Trailer / Coleção /
    Elenco / Voltar only (no favorite, no quality, no episodes).
- Back from the page returns to the row it was opened from, through chains such as
  Em alta → page → Elenco → actor → info page → Elenco → … (the page's existing `back`).
- Actor page and collection page: OK on a row without `play` opens info mode with the
  row's TMDB id (today: nothing).
- A `locked` row shows ▶ with a lock; OK, or Assistir/Continuar/an episode on its page,
  asks for the PIN first (below).

### The admin PIN

- **Set in the admin**, TVs page, next to the blocks: one PIN for the account, 4 digits,
  stored hashed (never in clear, never logged); it can be changed or removed. No PIN: blocked
  titles stay info only, as above.
- **Asked on the TV** when a locked title is about to play: digits from the remote's
  number keys or an on-screen pad; Back cancels. Sent to the server with the title:
  `POST /api/tv/unlock {kind, id, pin}` (TV token).
- **Wrong PIN:** an error; after 5 wrong tries the TV must wait 15 minutes (counted per TV,
  on the server).
- **What it unlocks:** that title (a series: all its episodes) on that TV only, **until
  playback stops**. Playback goes on through pauses and from one episode to the next
  (Next button, autoplay); it stops when the TV plays anything else (a tune or start of a
  channel or another title; a progress report of another file does not end it), or reports
  no progress for 10 minutes (Claude's call; the
  TV already reports `/vod/progress` and `/tune`). Then the title is blocked again and
  the next play asks again. The unlock lives in the server's memory: a server restart
  ends it.
- **Server enforcement:** every route that refuses blocked titles (`titleBlocked`,
  `vodItemFor`: play, stream, series, season, details, copies, subtitles, skips) accepts
  the title while that TV's unlock holds. Lists (catalog, search, news) are unchanged.
- **Record:** each unlock (and each refused PIN) is a line in the admin's Logs page:
  which TV, which title (Claude's call; the history dialog is left as it is).
- TMDB off: "Em alta precisa da chave do TMDB" (like Atores); TMDB failing: "Não foi
  possível carregar Em alta"; a group empty is not shown; all empty: "Nada em alta agora".

## Constraints

- TV code ES5; strings pt and en; tests in the existing suites (`node --test`, `go test`).
- The TV API is public with a token: both new endpoints check it like the others.
- Images go through the existing `/api/tv/img` proxy, as the other TMDB pictures.
- Release notes entry and version bumps as usual; deploy only when the user asks.

## Calls made by Claude

- Menu position after Novidades; group order movies, series, cinema, then services in the
  admin's order.
- A service's group mixes movies and series (by popularity), each row tagged Filme/Série.
- 180-day "recent" window for services, 40 rows per group, 6-hour in-memory cache.
- No favorite button in info mode (favorites are playlist titles).
- PIN: one per account, 4 digits, hashed; 5 wrong tries → 15 minutes; 10 minutes without
  progress ends the unlock; the unlock is kept in memory; unlocks are logged.
- Episode to episode keeps the unlock (playback does not stop between them).

## Left to the builder

- How the cache is structured (one per list, or one map) and refreshed (on request after
  expiry, single-flight).
- Whether the side panel's details come from the list row (overview only) or from
  `/tmdb/details` when highlighted.
- Exact pt/en wording beyond the names above.
- The hash function for the PIN (any standard password hash) and where the wrong-try
  counter lives (memory is fine).
- The on-screen pad's layout.
