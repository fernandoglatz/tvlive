# Live previews on the home (channels, radios, cameras) — design

Approved 2026-12-16. Ships as 0.66.0.

## Intent

The home already plays a title's trailer behind its top area after the cursor rests on a
card (0.65.0). The same for live cards: resting on a channel, a radio or a camera plays it
behind the top, with sound, like Google TV / Netflix. A playlist channel only previews when
its source has a free place under its limit of streams at once (`max_streams`), so a
preview never takes a place someone needs.

## Behaviour

- After `PREVIEW_REST_MS` (5 s, the user's pick on 2026-12-16) resting on a channel, radio or camera card with the home
  quiet (no page, dialog, strip or anything playing), the TV asks the server for a
  *preview* tune.
- The server answers 200 when the place is free (or the TV joins a stream another TV
  already plays: no new place), else 409 `{"busy": true}`. Busy: nothing happens.
- Channels and cameras play behind the top (`#shelf.preview`, as trailers); a radio plays
  its sound and the top keeps its picture.
- Any key, the pointer on another card, a player error, the app going to the background,
  or `LIVE_PREVIEW_MAX_MS` (3 min, so an idle home does not hold a provider place for
  ever) stop it; the TV then tells the server (`{"channelId": 0, "preview": true}`).
  OK on the card stops it and opens the channel normally.

## Server

- `presence.Playing.Preview`: a preview holds its place in the board like any play, but
  records no history, no last channel, and is not "playing" for anyone else: Outras TVs,
  the admin, the alerts, shared movies and the follow logic do not see it.
- **Previews never block real viewing.** A real tune ignores previews when it checks for
  a conflict, and no TV is ever asked to give its place to a preview. When a real tune
  would put the source over its limit only because of previews, the server tells the
  previewing TVs to stop (`Notice.endPreview`), waits for them as it does for a
  take-over, and plays; the TV that tuned sees no question.
- A preview tune counts every place (real and preview); a preview older than
  `presence.PreviewMax` (5 min) no longer blocks anything (a TV that never said it
  stopped).
- A preview stop only clears the TV's play when it is still a preview (a real tune that
  overtook it on the wire stays).

## Calls made without asking

- 3 min cap on a live preview; 5 min server-side staleness.
- OK on a previewing card restarts the stream through the normal tune (no seamless hand-over).
- The preview plays the account's quality pick (no fallback to lower qualities).

## Approaches considered

1. **Preview flag on the existing tune** (picked): reuses the channel lookup, blocking,
   quality pick and conflict code; the board knows previews and keeps them out of every
   other view.
2. A separate preview endpoint with its own slot table: duplicates the conflict logic and
   two tables could disagree about free places.
3. TV-only (ask `/api/tv/watching` and count): racy between TVs and cannot make a preview
   give way to another TV's real tune.
