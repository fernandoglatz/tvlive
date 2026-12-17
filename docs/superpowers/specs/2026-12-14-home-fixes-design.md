# Home fixes after trying 0.62.1 — design

Date: 2026-12-14 · Size: a batch of small changes (TV app + server) · Status: draft for approval

## Why

The user tried the home (0.62.1) on the TVs and sent eight points: the old menu still shows, a
title resumed on another TV starts from the beginning, the pointer does nothing on the top
bar, Sobre should live inside the home, Outras TVs should show the TVs themselves, channels
are hard to find by category, Atores needs no top area, and our subtitles land on top of
subtitles burned into some pictures.

## Decisions (the user's)

- Subtitles: keep turning the last language on by itself, **except for titles the playlist
  marks as subtitled** (Legendado / LEG).
- Smart groups: **keyword rules on the channel name, then the guide's programme categories**
  for channels the rules miss; channels neither places keep their playlist group.
- The smart-groups flag is **per playlist** (Sources page, next to dedupe).
- Resume on another TV: the user does not remember what the first TV was doing; find out from
  the server's data before fixing.

## What changes

1. **The old menu never shows on the home** (bug). The home sits over the old list, which stays
   open under it. Three paths show the list:
   - opening a title (a card, the end of a movie, an actor's credit) hides the home first and
     draws the page only when the server answers: the list shows meanwhile. Fix: the home
     (or the actor screen) stays up until the page is drawn;
   - Back / OK with nothing on screen (a channel still loading after a number was typed over a
     movie) fall through to "open the list". Fix: home first, they open the home;
   - safety net: home first, the list's panels (`#list`, `#info`, `#stats`) are never visible
     (CSS `visibility`, the search box excepted: the TV keyboard needs it focusable).
2. **Resume on another TV** (bug). Positions are kept per account: every TV (all on the same
   account) gets the same one. The server's data shows many titles saved at 3–60 s (Ponto Sem
   Retorno 10 s, Dia Ruim 4K 17 s, A Odisseia 4K 3 s…), mostly files that play directly. Both
   players drop a start position that does not apply: the LG/browser `<video>` sets
   `currentTime` once on `loadedmetadata` (a failure is swallowed), Samsung's AVPlay plays from
   the start when `seekTo` fails. The file then plays from 0 and the progress save (every few
   seconds) writes the new small position over the real one, so the place is lost for every TV.
   Fix: the players retry the start position (`<video>`: again on `canplay`/`playing` while
   short of it; AVPlay: `seekTo` again once playing); the app saves no position short of the
   requested start until the file has reached it (or the viewer moved it), tries the jump once
   more itself, and reports a missed resume to the Logs page (evidence for next time). The
   shared-stream join (a TV joining another TV's go2rtc stream of the title) stays as it is:
   no evidence it is involved.
3. **Pointer on the top bar** (bug): `#shelf .head` (the hero) lies over `#home-bar`; the bar
   gets a higher stacking order.
4. **Sobre inside the home:** with ⚙ selected, its content (TV, network, versions, counts,
   what plays, sources, QR, notes) shows under the bar instead of the "press OK" hint; ↓ goes
   into it (OK on "Verificar atualização", ↑/↓ scroll the notes), ↑ from its top returns to
   the bar. The separate Sobre screen is no longer opened from the home.
5. **Outras TVs:** one card per other TV (also those with nothing playing): its name as the
   title, "Online"/"Offline", what it plays (channel or title, with its logo/poster) and for
   how long ("há 25 min"); an offline TV says when it was last seen and what it played last.
   Server: `/api/tv/others` gains `since` (when the TV started what it plays) and `lastSeen`.
   OK joins as today (nothing to join: nothing happens).
6. **Smart groups:** a per-playlist flag "Agrupar canais por categoria" (Sources page;
   migration adds `sources.smart_groups`). The IPTV playlist splits categories by brand
   (sports in Esportes, ESPN, SporTV, Premiere, DAZN, NBA, Formula 1, Jogos do Dia…; open TV
   in Abertos, Globo Sul/Sudeste/…, Record, SBT, Band; films in Filmes e Séries, HBO, Telecine,
   HBO Max, Disney Plus…). When on, a channel's group as the TVs see it is a category:
   keyword rules on its playlist group and name first (Esportes, Abertos, Notícias, Filmes e
   Séries, Séries 24h, Infantil, Documentários, Música, Variedades, Religiosos, Legendados),
   else the most common category of its guide programmes (XMLTV `<category>`, newly parsed),
   else its playlist group. **Country groups (Estados Unidos, Alemanha, Turquia… ~6,000 of the
   7,842 channels) keep their channels** (Claude's call: name rules would flood Esportes with
   hundreds of foreign sports channels); radios and cameras untouched. A group the admin set by
   hand (custom group) always wins. Categories come first in a fixed order, then the
   playlist's remaining groups in its order. TV app unchanged (it rows/zaps by group).
7. **Atores without the top area:** on Atores the hero (picture, name, synopsis) is hidden and
   the rows start under the bar, so more rows of actors show.
8. **Subtitles skip subtitled titles:** the playlist marks them with `[L]` (12,219 movies,
   2,906 series); the server already reads the tag (`films.Parse(name).Subtitled`, used by the
   copy picker). The play answer gains `subtitled`; the remembered language is then not turned
   on by itself for that file. The viewer can still turn it on in Legendas.

## Approaches considered

- Old menu: removing the list now (spec step 5) is the real end state but rewrites the list
  logic the home still reads its data from; the three targeted fixes plus the CSS safety net
  stop it showing now, step 5 stays as planned.
- Smart groups: editable rules on the admin page (declined for now: built-in rules); a per-TV
  switch (declined: per playlist).
- Subtitles: off by default per title, or a top position (declined: auto-on, skip subtitled).

## Constraints

TV code ES5; strings pt + en; tests with every change (`node --test`, `go test`); bump
`tv/config.xml` and the server version; deploy only when asked.

## Left to the builder

- The exact keyword lists (tuned on the real playlist's groups and names) and category order.
- How many actor rows fit; the Sobre layout under the bar.
