# Home fixes, round 2 (after 0.63.0) — design

Date: 2026-12-14 · Size: small changes (TV app + server) · Status: approved in chat

## Why

Six points from the user after 0.63.0: no favorite button on a title's page; a tab's top
area is black until the cursor moves onto a card; SporTV 2 comes before SporTV; channels with
a guide should come first; no way to change a channel's quality while watching; OK while
watching should show the guide. Also: holding OK does nothing on the Samsung TVs (no key
repeat), so nothing important may depend on holding.

## Decisions (the user's)

- The channel order (guide first, then name) applies **only inside the smart-group
  categories**; every other group keeps the playlist's order.
- Actions while watching work without holding OK.

## What changes

1. **Favorite on the title page:** a "★ Favoritar" / "★ Remover dos favoritos" button on every
   movie and series page of the playlist (before Voltar); it toggles at once and the page and
   the home's Favoritos follow.
2. **The top area follows the tab:** while the cursor is in the bar, the hero shows the card the
   tab would open on (its remembered card, else the first).
3–4. **Order inside a category** (server, `channels.SmartGroups`): channels the guide knows
   (with programmes) first, then by name, natural order, quality tags ignored ("SPORTV [FHD]"
   before "SPORTV 2 [FHD]", "ESPN 2" before "ESPN 10"); ties keep the playlist's order.
5. **Quality and favorite while watching:** OK on a live channel shows the strip with a guide
   panel above it (item 6); ↑ from the strip goes to the panel's buttons "★ Favoritar /
   Remover" and "Qualidade: FHD" (channels with copies) for the highlighted channel; OK acts
   (quality of the channel on screen switches it at once); ↓ returns to the strip; Back from
   the buttons returns to the strip. Holding OK on a strip card opens the same choices.
6. **Guide on OK while watching:** the panel shows the highlighted strip channel: name and
   number, its quality, the programme now (times, title, progress, a short description) and
   what comes next; it follows ←/→ and ↑/↓ in the strip.
7. **Hold on release:** OK let go after ≥ 0.6 s with no key repeat counts as a hold (in case the
   Samsungs report the release).

## Approaches considered

- Hold OK only (declined: does not work on the Samsungs).
- A separate quality screen from the bar (declined: the strip is where the viewer is).
- Order in every group (declined by the user: categories only).

## Constraints

ES5; pt + en; tests with each change; bump to 0.64.0 (tv/config.xml, version.go, notes);
deploy only when asked.

## Left to the builder

The panel's layout over the picture; the hint text in the strip.
