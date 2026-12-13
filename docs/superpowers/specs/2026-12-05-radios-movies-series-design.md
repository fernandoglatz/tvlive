# Radios, movies and series

## Why

The TV app shows live channels and cameras only. The user's IPTV playlist also has radios,
movies and series, and the user wants all of them on the TVs and the web player, with
details (synopsis, cast…) for movies and series from guiadeconteudo.blog. The user asked
to skip the questions ("dive in"): every decision below is Claude's call.

## What the playlist holds (2026-12-05)

- Live: 8,733 entries; radios are the 45 in group `RADIOS` (audio only).
- Movies: 45,896 entries (`/movie/` URLs, `.mp4`), 33,271 distinct files: one movie is
  listed in several categories (`Filmes | Lancamentos`, `Filmes | Nacionais`…), 36 groups.
- Series: 356,747 episodes (`/series/` URLs), 293,170 distinct files, 9,991 series, 35
  groups. Every name parses as `<series> S<season>E<episode>` (e.g.
  `Percy Jackson e os Olimpianos [L] S03E06`).
- Posters: `tvg-logo` on nearly every movie and episode.

## Decisions

### Radios
- A stream channel whose group says radio (`rádio`, `radios`, any case) is a radio. It
  stays a channel (admin, favorites, history, numbers); the TV list marks it `radio`.
- **Menu "Rádios"**, like Câmeras: Todos os canais leaves radios out; on a radio, CH± and
  the arrows step through radios only.
- Through go2rtc a radio is audio only (`ffmpeg:<url>#audio=aac`, no video copy).
- While a radio plays, the screen shows its logo and name (there is no picture).
- New m3u channels still arrive hidden: the admin shows the radios on the Channels page
  (filter "RADIOS", Show all).

### Movies and series: the catalog (server)
- Each refresh of an m3u source also reads its movies and series (the same download) into
  their own tables, not the channel list (400 k entries would swamp it):
  - `vod_titles`: one row per movie (key: the file's id in its URL) or series (key: its
    name), with name, poster and, for movies, the URL; categories in `vod_categories`
    (a title in several groups is one title in several categories).
  - `vod_episodes`: series episodes (key: the file's id), season, episode, name, poster, URL.
  - Entries gone from the playlist are marked missing, as channels are.
- The source's filters (groups, excluded names) apply to them too.
- Catalog changes do not make the TVs reload their channel list.

### Details from guiadeconteudo.blog
- Fetched only when someone opens a title on a TV (no crawling), one request at a time,
  10 s timeout, and kept in `vod_details`: found ones for 30 days, misses for 7.
- Matching: the site's search (`/search?search=<name>`), then a result of the same kind
  (`/movie/…` for movies, `/serie/…` for series) whose title equals the playlist's (case,
  accents and punctuation ignored) or whose poster is the playlist's poster. No match → no
  details (the poster and name still show).
- From the details page: synopsis, genre, release date, duration, cast, director, image.

### Playing a movie or an episode
- Files play directly on the TVs (Samsung AVPlay, the LG video element). The web player
  cannot fetch `http` files from its `https` page: it plays them through the server
  (`/api/tv/vod/stream/…`, with Range for seeking), with its own video element.
- A movie or episode takes the playlist's place like a channel (the provider's limit): it
  goes through `tune`, conflicts included. Presence/history show it under its title; it
  uses negative ids so it never collides with a channel id.
- **Resume per account**, like favorites: the TV reports the position every 30 s and when
  it stops; opening a title started before asks "Continuar de 41:10" or "Do início". A
  title watched to its last 2 minutes starts over next time.
- **Progress like Netflix (user's request):** in Filmes, Séries and the episode list a
  started movie or episode shows a thin bar under its name with how much was watched; a
  series row shows the bar of the episode watched last. While a file plays, the bar at
  the bottom shows position / duration (on every seek and pause, a few seconds after a
  change, and while paused).
- **Asking on open (user's request):** opening a movie or an episode started before (and
  not finished) always asks "Continuar de 41:10" or "Do início"; Back closes the
  question without playing.
- Controls while a file plays: ←/→ 10 s back/forward, ↑/↓ 1 minute, OK pause/play (a bar
  shows position and duration), Back stops and goes back to the catalog. At the end of an
  episode the next one starts.

### The TV screens
- Menu: Buscar, Favoritos, Recentes, Câmeras, **Rádios**, **Filmes**, **Séries**, Outras
  TVs, Todos os canais.
- **Filmes / Séries** use the same three-column list: categories on the right (the groups
  column), titles in the middle, and, in the top-right panel where channels show their
  guide, the highlighted title's poster and details.
- OK on a movie plays it; OK on a series opens its episodes: the middle column lists them,
  the right column its seasons ("Temporada 1"…); Back returns to the series.
- The catalog loads when Filmes or Séries is opened (one compact, gzipped request per kind).
- Search (Buscar) stays on channels in this version.

## Non-goals (this version)
- Searching movies and series; favorites of movies and series; adult filtering; details
  from any other source; crawling the guide site ahead of time; subtitles/audio tracks.

## Tests
- Go: playlist parsing (live/movie/series, episode names), catalog upsert (categories,
  missing, keys), catalog API, stream proxy (Range passes, token required), tune with a
  movie (limit), details scraper against hand-written HTML in the site's shape, details
  cache.
- TV: menu entries, radio zapping and list, catalog list/episodes navigation, resume
  dialog, controls, progress reports, next episode, web player engine choice.
