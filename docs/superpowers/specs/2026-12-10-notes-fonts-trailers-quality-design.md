# Release notes, projector dots, trailers through the server, easier quality, automatic fallback — design

Date: 2026-12-10. Five small, independent parts; built in this order.

## 1. Release notes on Sobre + "updated" notice

**Why:** the family should see what changed, and know when the app changed under them.

- Notes live with the interface: `tv/src/notes.js` (`TvLive.Notes = [{version, date, pt: [lines], en: [lines]}]`,
  newest first), shipped and versioned with it; a new entry with every deploy that changes
  what the TVs show. Written for the family: short lines about what they can see and use,
  no server internals. (Claude's call: the user did not say who reads them.)
- Backfill the last few interface versions (0.42.0–0.45.0) from the earlier sessions'
  records, then the version this work ships.
- **Sobre:** a "Novidades da versão" section listing the newest entries (version + date
  + lines) in the TV's language; as much as fits, newest first.
- **Notice:** on start, the app compares its version with the one it last ran (kept on the
  TV, `tvlive.lastVersion`). Different, and not the first run ever → the blue top message
  (`inform`): "tvlive atualizado para 0.46.0 — veja as novidades em Sobre", for a few
  seconds. Then it stores the new version. Shown only after a start on a new version
  (as the user said), not repeated.
- Tests: notes well-formed (every entry has version, date, pt and en lines; versions
  descending; the current `config.xml` version has an entry); Sobre shows them; the
  notice shows once on a new version, not on the first run, not on the same version.

## 2. Dots (…) out of place on the LG projector

**Why:** on webOS 4.7 the "…" (in "Carregando…" and where names are cut) sits in the
middle or at the top instead of on the baseline.

- Cause to confirm on the device: `ui.css` asks for Samsung fonts and falls back to the
  webOS default, whose "…" glyph comes from another font.
- Inspect the projector live (ares-inspect / CDP from the desktop, as before): computed
  font of a cut name and of "Carregando…", a screenshot.
- Fix after inspection, smallest that works: a webOS font that has the glyph in
  `font-family` (for `html.webos`), else a small bundled font (subset, woff) declared for
  webOS only. Samsung TVs unchanged.
- Test: the stylesheet gives webOS the chosen font (string check like the existing CSS
  tests); the device screenshot is the real check.

## 3. Trailers: always the server's copy

**Why:** the user wants the server's copy of YouTube trailers, never YouTube's player.

- The TV apps already do this; the web player tries YouTube's embedded player first.
  Change: the web player too plays the server's copy (`embedTrailers` off everywhere;
  the embed code path removed if nothing else uses it).
- The loading screen while a trailer starts says it is a trailer:
  "Trailer · Duna (2021)" (en: "Trailer · …"), as the first fetch can take a while.
- Tests: the web player asks `api.trailerUrl` (no embed); the loading screen text.

## 4. Easier quality switch (approach A)

**Why:** picking another quality today needs the list, the row's quality icon and OK.

- OK while a channel plays opens the list on it (as now). **OK on the channel already
  playing**: when it has more than one quality → the quality dialog (the same one the
  quality icon opens: ✓ on the one playing, best first); with one quality → closes the
  list as today. Back still closes the list.
- Tests: OK, OK on a channel with qualities → dialog; picking one plays it (saved as
  today); a channel with one quality → OK closes the list.

## 5. Same channel across groups (approach A) + automatic fallback

**Why:** "CNN Brasil [4K]" (group Canais | 4K) is out; "CNN BRASIL [FHD]" (Canais |
Notícias) works, but tvlive does not know they are the same channel, so neither the
dialog nor a fallback can offer it.

**Linking by name (server):**
- Two visible stream channels of the same playlist are qualities of one channel when
  their names match after `channels.StripQuality`, case and accents ignored, spaces
  collapsed ("CNN Brasil [4K]" ↔ "CNN BRASIL [FHD]"; "CNN Brasil Money" stays apart).
- Both stay where they are in the list; each row's qualities list = its own copies plus
  the linked channels' (and their copies), best first, without repeats.
- Picking a linked one is saved like a copy pick today (per account), and presence counts
  the stream actually played (`playingCopy` accepts linked channels).
- A wrong link can be undone (Claude's call: from the admin Channels page, a per-channel
  "not the same channel" flag, `no_link`; minimal UI).

**Automatic fallback (TV):**
- When a channel's stream fails (a player error, or no picture after the loading cap)
  and it has a lower quality, the TV plays the next one down at once instead of retrying
  the failed one; blue notice: "CNN Brasil 4K fora do ar — assistindo em FHD".
- The account's saved pick does not change; the failed quality is skipped on that TV for
  30 minutes, then tried first again. When every quality failed: today's retry.
- The list gives each quality what is needed to play it (`url`, `mse`); the TV tells the
  server which one it plays (`/api/tv/tune` with `copyId`, checked to belong to the
  channel), so presence and playlist limits stay right.
- Tests: server — linking (match, no match, case/accents, wrong-link flag), qualities list,
  tune with a linked copy, presence; TV — fallback on error, the notice, 30-min skip,
  saved pick unchanged, all failed → retry.

## Left to the builder

- Layout of the notes on Sobre (rows vs. a column beside the QR).
- Exact detection of "no picture" (reuse the loading cap).
- Name normalization details beyond StripQuality (accents, punctuation).

## Not checked by a fresh reviewer

The design was not read by a separate builder (no subagent was requested); Claude read it
as that builder.
