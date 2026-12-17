# Em alta as a screen — design (short)

Date: 2026-12-13 · Size: a small change (TV app only) · Approved by the user ("Yes do it and deploy it")

**Why:** the user wants Em alta like the Android TV home, opened like Sobre, not a list in the
menu.

**Approaches:** (picked) a full screen over the list, opened by OK on the menu entry, like
Sobre; (dropped) keeping the list mode with bigger posters (still a list, not the screen the
user described).

**Design**
- Menu: hovering Em alta no longer switches the list (as Sobre); OK opens the screen.
- Screen (2026-12-14, the user's Google TV photo): the highlighted title's backdrop fills the
  screen (w1280, from the list at once), its name large at the left, "Com A e B" (its first two
  actors), genre · runtime · rating and synopsis; below, one row of wide cards (the backdrop,
  w300; the poster inside the card when there is none) per group (Filmes em alta, Séries em alta, Nos cinemas, each
  streaming service), scrolling like Google TV / Netflix: the cursor's row slides to the top
  (the next row peeks below), and a row slides so the poster before the cursor's stays in sight
  (12 posters across); ▶ on posters the playlist has,
  "PIN" on locked ones; the title under each poster.
- Keys: ←/→ along a row (each row keeps its place), ↑/↓ between rows; OK opens the title's page
  (playlist page, info page, or the PIN first for a locked one); Back from that page returns to
  the same poster; Back on the screen returns to the menu on Em alta. Pointer/taps: a poster
  under the pointer is highlighted, a click opens it.
- Loading: "Carregando…"; TMDB off / failing / empty: the same messages as before.
- Starting a title closes the screen with the list.

**Left to the builder:** poster sizes and the exact layout; the portrait (phone) layout.
