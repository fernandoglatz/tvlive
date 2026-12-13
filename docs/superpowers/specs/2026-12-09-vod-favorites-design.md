# Favorite movies and series — design (short)

**Why:** the user wants to star what they like everywhere a title shows (Buscar, Novidades,
Recentes, Filmes, Séries, Outras TVs) and find it all in one place.

## Approaches

1. **Favoritos lists channels, then Filmes, then Séries** (grouped like Buscar). *Chosen by
   the user* — one place for "my stuff".
2. A "★ Favoritos" group inside Filmes and inside Séries (Favoritos stays channels only).
3. Both.

## Design

- **Server:** migration 19, `vod_favorites(owner, kind 'movie'|'series', title_id, added_at,
  PRIMARY KEY (owner, kind, title_id))`, per account like channel favorites.
  `POST /api/tv/vod/favorite {kind, id, favorite}` (TV token; unknown title → 404) and
  `GET /api/tv/vod/favorites` → `{movies: [{id, name, logo, progress}], series: [...]}`,
  sorted by name, titles gone from the catalog left out.
- **TV:** the favorite titles load with the channels (and again whenever the account's
  favorites change, as channel favorites do). Every movie/series row — Filmes, Séries,
  Buscar, Novidades, Recentes — gets the ☆/★ like a channel row; OK on it toggles, shown at
  once, undone with "não foi possível" if the server refuses.
- **Favoritos:** channels first (as today), then groups "Filmes" and "Séries". Unstarring a
  row there removes it at once (as channels do). OK on a movie/series row opens its page.
- **Outras TVs:** rows are the channels other TVs play; the star there marks that channel
  (checked, fixed if it does not work today).
- **Unchanged:** CH+/CH− "favorites zapping" steps through favorite channels only; the
  web player gets the same interface.

## Left to the builder

Row numbering for the movie/series rows in Favoritos (a range apart from channels', like
Buscar's), the i18n strings, the empty-Favoritos message.
