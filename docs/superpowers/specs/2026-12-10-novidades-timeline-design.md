# Novidades: a timeline by day — design

Date: 2026-12-10. Size: a small change.

## Why

The user wants to see in Novidades **when** each thing arrived, as a timeline, not only
what is new by type. In the last 14 days the catalog got ~630 movies (2–122 a day), ~13
series and ~3,700 episodes, so one flat list would be unreadable: the timeline is split by
day.

## Approaches (picked: C)

- A. Days replace the type groups: a timeline, but browsing by type goes.
- B. Type groups kept, each sorted newest first with a date on every row: smallest, but
  reads as a list, not a timeline.
- **C. Days first, then the type groups (picked by the user).** The groups column starts
  with the days, newest first, the cursor on the newest; below them the type groups stay
  as they are today (by name).

## Design

- **Groups column:** one group per day that has something, newest first, labelled with
  how many items it has: "Hoje · 32", "Ontem · 26", then weekday and date "seg 08/12 · 14"
  (en: "Today", "Yesterday", "Mon 12/08"). Days are the TV's local days. Then the type
  groups exactly as today: Canais, Rádios, Filmes, Séries (by name).
- **Opening Novidades** puts the cursor on the first day (the newest).
- **A day's rows:** everything dated that day (channels, radios, movies, new series,
  series with new episodes), newest first (same time: by name), each saying what it is:
  "Duna · Filme", "GloboNews · Canal", "CBN · Rádio", "O Pinguim · Nova série",
  "Dark · Novos episódios T2 E5". OK on a row does what it does today (a channel plays, a
  title opens its page).
- **Server:** the Novidades answer also gives each channel's date
  (`channelAdded: {id: unix}`), next to today's `channels: [id]` (unchanged). Movies and
  series already carry `added` (a series: its newest episode's date).
- Tests: server — the channel dates in the answer; TV — day groups before the type groups,
  labels (Hoje/Ontem/weekday, counts, both languages), a day's rows newest first with their
  kind, the cursor on the newest day, type groups unchanged, a row opens as before.

## Left to the builder

- Days with nothing are left out; the day label format beyond the examples.
