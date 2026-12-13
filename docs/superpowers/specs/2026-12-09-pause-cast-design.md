# The cast on the pause screen ("X-ray") — design (short)

Date: 2026-12-09 · Status: approved in conversation (option A)

- **Why:** the user wants to see who is in the movie when it is paused, like Prime Video's
  X-Ray. Scene-by-scene cast (Amazon's IMDb data) has no public API; TMDB has the whole
  cast with photos and characters.
- **What:** paused (after the 3 s), under the synopsis, a row of up to 6 actors: round
  photo, name, character. A movie: its cast; an episode: its series' cast. Nothing when the
  details have no cast (the guide's answers). The synopsis gives up lines (6 at most) when the
  row shows, so nothing reaches the position bar. Phones (portrait): no row (no room).
- **Server:** TMDB credits give `character` and `profile_path` (w185); the details JSON gains
  `people: [{name, character, photo}]` (first 8; always present, maybe empty, in TMDB
  answers). TMDB answers kept before this (no `people`) are asked again once.
- **Approaches considered:** a cast screen on demand (B) and both (C); the user picked A.
