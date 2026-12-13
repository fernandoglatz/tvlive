# Episodes on the series page — design (short)

Date: 2026-12-09 · Status: approved in conversation ("continuer / do inicio question")

- **Why:** Episódios on a series' page jumped to the side menu's list; the user wants it
  like Netflix, on the page itself.
- **What:** Episódios turns the page into seasons (left) and the chosen season's episodes
  (right): picture, "Episódio 2 · Mentiras · 44 min", ✓ when watched, a progress bar when
  started; opens on the episode being watched (or the next to watch); a window of 6 rows
  follows the cursor (▲/▼ when there are more).
- **Keys:** ←/→ between the columns, ↑/↓ within them (a season shows its episodes at once),
  OK on a season goes to its episodes, OK (or Play) on an episode plays it — a started one
  asks **Continuar / Do início** (kept at the user's request); cancelling or a failure
  returns to the episodes. Back returns to the page's buttons (on Episódios).
- **Pointer/touch:** a season on hover, an episode on hover, click plays.
- **Unchanged:** the menu's episode list after the last episode and when Back is pressed
  during an episode.
- **Data:** what tvlive has (the provider's panel has episode synopses/pictures for almost
  no series: sampled 20 series, ~1,180 episodes — one series with synopses).
- **Approaches considered:** the panel's episode details (rejected: nearly empty); a list
  mode in the side menu (what existed; rejected by the user).
