# Atores menu, actor search, Sobre without the in-between row

## Intent

From the TV menu, browse the actors of the films and series in the playlist and open the
same actor page the title page's "Elenco" opens today; find any actor by name from Buscar.
Separately, Sobre stops showing an "OK: abrir Sobre" row when the cursor moves onto it.

## Approaches

1. **List only what is stored** — actors from the cast kept in `vod_details` (the first 8 of
   each title, saved when a title's page is first opened). Cheap; incomplete, grows over time.
2. Fetch every title's details in the background so the list is complete — thousands of
   TMDB calls on the first pass.
3. **Search TMDB's people directly** — finds any actor; many have nothing in the playlist.

Picked by the user: **1 for the list, 3 for the search.**

## Design

### Server

- `GET /api/tv/actors` → `{actors: [{id, name, photo, titles}]}`: every actor (TMDB id > 0)
  in the kept cast of titles that are in the playlist (`missing = 0`) and not blocked for this
  TV; once per actor id (name and photo from any of their titles), `titles` = how many such
  titles they are in; sorted by folded name. `404` when TMDB is off.
- `GET /api/tv/actors/search?q=` → `{actors: [{id, name, photo, titles}]}`: TMDB
  `/search/person` (pt-BR, no adult), up to 20 hits; actors already in the stored list first (with their `titles`), then the
  rest in TMDB's order (`titles` 0). Empty `q` → `[]`. TMDB off → `[]` (Buscar must not
  break). TMDB error → 500.
- No new table.

### TV app

- Menu: **Atores** after Séries. Builder's call: always shown (the menu is a fixed list); with
  TMDB off the list says "Atores precisa do TMDB ligado no servidor".
- The list groups by first letter of the folded name (A–Z, `#` for the rest); each row:
  photo, name, "N títulos".
- OK on a row opens the actor page (`openPerson`); Back returns to the Atores list on the
  same row.
- Buscar: a third group **Atores** after Filmes and Séries, from the search endpoint; OK
  opens the actor page; Back returns to the search results.
- Sobre: moving onto it in the menu no longer switches the list (no "OK: abrir Sobre" row);
  OK / click on it opens the Sobre screen, as now.

### Tests

Go: both endpoints (blocked, missing, duplicates across titles, casts without ids, TMDB off,
TMDB error, empty query, ordering). TMDB client: person search request and parsing. TV: menu
entry present/hidden, list rows and groups, OK opens the actor page and Back returns, Buscar
group, Sobre hover.

## Left to the builder

Exact i18n wording (pt-BR and English), row layout reuse of the channel row, how photos
render in rows (the existing `logo` field).
