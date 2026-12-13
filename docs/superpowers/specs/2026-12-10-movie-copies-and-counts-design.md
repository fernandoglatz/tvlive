# One row per film, best copy first (4K dubbed), and Sobre counting each once — design

Date: 2026-12-10. Size: a project (server + TV).

## Why

The playlist lists a film several times: "Oppenheimer", "Oppenheimer 4K [HDR]",
"Oppenheimer [L]" (subtitled), often twice each (two categories). 33,430 movie rows are
about 20,250 films. The user wants movies to work like channels: one entry, the best copy
plays (4K), another can be picked; and Sobre to count channels, movies and series once.

## Decisions (the user's)

- **Order of copies:** 4K dubbed → HD dubbed → 4K subtitled → HD subtitled. A copy is
  subtitled when its name has the [L] tag; otherwise dubbed. 4K = a 4K/UHD tag.
- **If the copy playing fails:** the next one in that order (as channels do).
- **Telling copies of one film apart (approach C):** the panel's TMDB id when it gives one;
  otherwise the name without tags (4K, [L], [HDR]…) plus the year when the name has one.
- **Sobre counts** use the same rule ("C both").

## Approaches considered

- A. Panel TMDB id only: exact, but nothing groups when the panel leaves it empty.
- B. Name only: always groups, but same-name remakes without a year merge (Duna 1984/2021).
- **C. Both (picked).**

## Design

### Film identity (server)

- Migration 21: `vod_titles.tmdb_id INTEGER NOT NULL DEFAULT 0`.
- The Xtream sync (after each refresh, as the dates) also reads `tmdb` / `tmdb_id` from
  `get_vod_streams` items and stores it on the movie with that stream id. A TMDB id learned
  from a title's details (opening its page) is stored too. The server logs once per sync
  how many movies have an id.
- **Film key:** `t:<tmdb id>` when known, else `n:<folded clean name>|<year from the name or 0>`
  (`details.CleanName`). A title with an id never joins a name-keyed group (no wrong merge
  between a known 1984 "Duna" and an unknown 2021 copy).
- **Copy rank:** dubbed before subtitled, then 4K before the rest, then list order.
  Label for the TV: "4K HDR · Dublado", "HD · Dublado", "4K · Legendado", "HD · Legendado"
  (HDR when tagged; en: "Dubbed" / "Subtitled").

### Lists (server answers)

- Movie catalog, search, Novidades and Favoritos/Recentes: **one row per film per
  category** (a film in "Ação" and "4K" shows once in each), named without tags (the
  year kept when the name has it), its poster from the best copy. Each row carries
  `copies: [{id, label}]` (ranked) and `copy` (the one that plays: the account's pick,
  else the first).
- Progress, favorites and "continue watching" follow the **film**: the newest progress of
  any copy shows on the row and resumes on that copy; a star on any copy is the film's.
- Series are not merged in the lists (not asked); only counted once (below).

### Playing and picking (TV)

- **Assistir** plays `copy`. The film's page gets a **Qualidade** button (only with 2+
  copies) opening the same dialog channels use (✓ the one playing, "melhor" on the first);
  a pick is saved for the account per film (`vod_copy_picks(owner, film_key, title_id)`)
  and plays at once.
- **Fallback:** a copy that fails to play (player error, or no picture in 20 s) → the next
  copy in order, from where it was, with a notice "4K indisponível — assistindo em HD ·
  Dublado"; the saved pick does not change; that copy is skipped on this TV for 30 min.

### Sobre counts

- Channels: visible ones, each linked group (same channel in several groups) counted once.
- Movies: distinct film keys. Series: distinct series keys by the same rule (TMDB id when
  tvlive knows it, else clean name + year). Episodes: as today.

### Versions

- Server and interface share one number from now on: this ships as **0.57.0** (both), with
  a test that fails when they differ.

## Tests

- Server: film key (id, name, year, tags, accents, id vs name never merged), copy rank and
  labels, catalog one row per film per category with copies, pick saved/used, progress and
  favorite across copies, Xtream tmdb read and stored, counts deduplicated.
- TV: Assistir plays the best copy, Qualidade dialog and pick, fallback order and notice,
  version equality test.

## Left to the builder

- Exact tag patterns for 4K/HDR/[L] (reuse `details` tags); how Recentes shows a film.
- Whether the series list could later merge copies the same way (not now).

## Not checked by a fresh reviewer

Claude read this as the builder (no subagent requested).
