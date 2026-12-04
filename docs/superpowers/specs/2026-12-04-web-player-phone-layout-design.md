# Web player on phones: fluid layout, portrait layout, fullscreen button

## Why

The web player (`/watch/`) drew the TV app's fixed 1920×1080 canvas scaled to fit the
window, with black bars around it. A phone is never 16:9: in portrait the canvas was a
thin strip, and in landscape (with the browser's bars) it was about a quarter size with
wide black bars at the sides.

## What changes

1. **Fluid canvas (landscape and desktop).** The canvas keeps the same scale as before
   (`min(w/1920, h/1080)`), but grows in the window's extra direction instead of
   leaving black bars: `width = w/scale`, `height = h/scale`. The video fills the window
   (`object-fit: contain`), and the panels, already anchored to the edges, move to the
   real edges.
2. **Portrait layout** (window at least 1.25× taller than wide). The canvas is 1080
   logical px wide and as tall as the window needs. The video sits on top (1080×608,
   16:9), with the channel list under it (the menu becomes a row of tabs, then channels
   and groups side by side) and, under the list, the guide and the signal panels.
   The list stays open in portrait ("pinned"): it never closes by itself, Back or a tap
   on the video. Turning the phone back to landscape puts the normal list back (it
   closes after the usual 5 s).
3. **Rows that fit.** In the browser the list draws as many rows as fit its column (it
   measures the column), not the TV's fixed 12, so the taller canvases fill up.
4. **Fullscreen button.** A YouTube-style button in the bottom-right corner of the video
   enters and leaves fullscreen (same as F or a double tap; on Android it also turns the
   phone to landscape where allowed). It shows on any touch, mouse move or key and fades
   after 3 s. It is hidden where pages cannot go fullscreen (iPhone).
5. **Web app manifest.** `/watch/manifest.webmanifest` (public: no account details)
   with `display: fullscreen` and `orientation: any`, so the player added to the home
   screen opens without the browser's bars. iOS gets `apple-mobile-web-app-capable`.

## Non-goals

- The TV apps (Tizen, webOS) do not change: every new rule is under `html.browser`, the
  list keeps 12 rows, and nothing is pinned.
- No swipe-to-zap in portrait: the list is always open there, so vertical drags scroll it.

## Calls made

- Portrait threshold 1.25 (near-square windows use the fluid landscape layout).
- Portrait hides the admin QR block of the info panel (it points at the phone itself).
- In the browser's landscape layout the signal panel moves up to make room for the
  fullscreen button.
