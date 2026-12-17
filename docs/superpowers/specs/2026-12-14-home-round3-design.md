# Home, round 3: longer Continuar assistindo, released films, [L] versions, background trailers — design

Date: 2026-12-14 · Size: small changes + one feature (TV app + server) · Status: approved in chat

## Decisions (the user's)

1. Continuar assistindo holds up to **40** items.
2. Filmes em alta shows only films whose **release date has passed** (cinemas count); TMDB's
   weekly list also has films announced for later.
3. Subtitled copies (`[L]`) appear in a film's quality picker; series with a dubbed and an
   `[L]` version get a **"Versão: Dublada / Legendada" button** on their page that switches to
   the other version.
4. Resting on a movie or series card on the home plays its trailer **with sound** behind the
   top of the screen (the backdrop), like Google TV; the server **fetches a trailer it lacks
   while the cursor rests**, one such fetch at a time.

## What changes

1. Server: `tvRecentFull` gets its own limit (`continueMax = 40`, asked from the history as
   4×); the old Recentes and the admin page keep 10.
2. Server: the "Filmes em alta" group drops films with no release date or one after today
   (TMDB `release_date`, kept in `tmdb.Listed.Released`); Séries em alta, Nos cinemas and the
   services are unchanged.
3. Server, films: a name group is trusted when its **dubbed** copies are regular (each dubbed
   kind the same number of times); subtitled copies join it whatever their count (Turbo: 2
   dubbed + 1 `[L]` → one film with HD · Dublado and HD · Legendado). Remakes sharing a name
   stay apart as before (their dubbed copies are irregular).
   Server, series: `/api/tv/vod/series/<id>` gains `versions: [{id, subtitled}]` (the series
   whose name is this one's with or without `[L]`, same playlist). TV: the series page shows
   "Versão: Legendada" (on the dubbed one) / "Versão: Dublada" (on the `[L]` one) before
   ★ Favoritar; OK opens the other version's page in its place (Back as the page's Back).
4. Background trailers:
   - Server: `GET /api/tv/trailer-ready/<key>` (TV token): answers at once `{ready: true}`
     when the trailer is kept; else, when no other preview fetch runs, fetches it and answers
     when done (up to `trailerWait`); another preview fetch running → 429. Fetches started
     this way keep going when the TV gives up (cached for next time), as today.
   - TV: on the home (nothing playing, no page/dialog), when the top shows a movie or series
     whose details list trailers and the cursor rests `PREVIEW_REST_MS = 3000`, the TV asks
     trailer-ready for the first key, then plays the server's copy full screen behind the
     home: the home's own backdrop and background go transparent at the top (`#shelf.preview`),
     the rows stay. Any key that moves the cursor, changes tab, opens something, or the
     trailer's end or failure stops it and the backdrop comes back. Nothing is saved, no
     presence is told, the update dialog's quiet moments are unchanged.

5. **Novidades shows duplicates** (bug, reported mid-round; also the Filmes tab): a film's copies
   were kept apart when their counts were uneven (Cara-de-Barro: 2× 4K, 1 dubbed, 1 `[L]` → 4
   cards), and `[L]` series show next to their dubbed twin. Evidence (real catalog, 33 k
   movies): 1,202 name groups were split; most far-apart same-name copies are re-uploads of
   the same film (Hook, Snatch, Saltburn's later 4K), a few are remakes (A Hora do Espanto).
   Claude's call: **one film per name**: every copy with the same name is one film (the
   regularity check goes); the best copy is dubbed before `[L]`, 4K first, the newest upload
   (highest provider key) first among alike copies; the quality picker lists every copy, an
   older upload of the same kind marked "(outra versão)" so a remake stays reachable. Series:
   an `[L]` series whose dubbed twin exists is left out of the lists (Séries, Novidades) and
   reached through the Versão button. This supersedes point 3's "dubbed copies regular" rule.

## Approaches considered

- Out-for-home-viewing release (declined: release date passed).
- Muted previews; only already-fetched trailers (declined: with sound; fetch while resting).
- One merged series with per-episode versions (declined: a Versão button).
- Grouping copies by how close their provider keys are (measured: still ~1,600–2,300 names
  split; re-uploads are months apart) — not taken.

## Constraints

ES5; pt + en; tests first; 0.65.0; no deploy until asked; `/api/tv/*` token-checked.

## Left to the builder

Exact fade; whether the web player previews too (it does, as the TVs).
