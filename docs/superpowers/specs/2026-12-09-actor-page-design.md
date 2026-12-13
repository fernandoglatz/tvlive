# Actor page — design (short)

**Why:** from a film's cast, pick an actor, see who they are and everything they made, and
start one of those titles from the playlist.

## Approaches (what the filmography lists)

1. Only the titles in the playlist (every row playable; matching may miss some).
2. **The whole filmography, playable ones marked ▶** — *chosen by the user*: the whole
   career, with a direct way to what is available.

## Design

- **Where an actor is picked:** the pause screen's cast row (↑ while paused moves onto the
  photos — the user's choice —, ←/→ between them, OK opens the actor; ↓/Back leaves the row;
  ↓ with the bar up still opens the subtitles) and the movie/series page (a "Elenco" button → a list of the cast → the
  actor). Builder's call: both, since the cast only shows on the pause screen today.
- **Actor screen:** photo, name, age (born dd/mm/yyyy, N anos; or the years and age at
  death), birthplace, biography (pt-BR, else English; a few lines), then the films and series
  newest first (the user changed it from oldest first): year · title · character, ▶ on the ones in the
  playlist. Back returns to where it was opened from.
- **OK on a ▶ title** opens its page (Assistir / Continuar / Episódios), as from the menu.
- **Server:** `GET /api/tv/person?id=<tmdb id>` (TV token) → `{name, photo, birthday,
  deathday, age, place, bio, credits: [{kind, title, year, character, poster, play:
  {kind, id} | null}]}`. TMDB `/person/{id}` with `combined_credits`. A credit is playable
  when a playlist title has its TMDB id (kept from earlier lookups) or the same cleaned,
  accent-folded name (pt-BR or original title); titles blocked for the TV are never offered.
  The cast in the details gains each actor's TMDB id; details kept before that are asked
  again once.

## Left to the builder

Row window size, how talk-show/self appearances are filtered (TMDB "Self" characters and
zero-year rows left out), caching of person answers.
