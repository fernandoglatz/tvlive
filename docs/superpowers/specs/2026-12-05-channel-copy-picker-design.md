# Picking which copy of a channel plays

## Why

Playlists often list one channel several times, in several qualities (FHD, HD, SD). With
"Best quality only" on, the source keeps the best copy visible and hides the others as
duplicates. Sometimes that best copy is offline or stutters, and today the TV cannot
switch to another copy. The user wants a quality picker like YouTube's: choose another
copy of the same channel from the TV, and have the choice remembered automatically, so
the channel opens on that copy from then on.

## Goals

- From the TV's channel list, see which copy a channel plays and pick another one.
- The choice is saved at once (no Save button) **per account**, like favorites: every TV
  and web player of that account plays the chosen copy.
- Everything else about the channel stays on the channel: its number, name, position,
  favorite star, guide, history, and the playlist's limit of channels at once.

## Non-goals

- Switching to another copy automatically when one fails (YouTube's "Auto"). It may come
  later; "auto" here means "remembered automatically".
- Matching copies across playlists or across groups. Copies are what dedupe already
  groups: same source, same exact group title, and only when the source has "Best quality
  only" on.
- Admin-page changes. The admin keeps seeing duplicates as today.

## Anti-goals

- A choice made on one account changing what another account plays.
- Losing a channel's favorite, history or guide because its copy changed.

## Approaches

1. **The server applies the choice (picked).** Copies are linked to their main channel
   at refresh. A per-account table stores the chosen copy. The TV list arrives with each
   channel already pointing at its chosen copy, plus the list of copies. Picking saves on
   the server, and the account's TVs reload their list as they do for favorites. The TV
   still plays the main channel's id, so nothing keyed on the channel changes.
2. **The TV applies the choice.** The server sends every copy's address and the TV swaps
   them itself; the choice is still saved per account. Switching is a bit faster
   (no reload), but it puts more logic in the TV, makes the list bigger, and the other
   TVs only see the change at their next reload. Not picked.
3. **Showing the chosen copy instead of the best one** (swapping the hidden flag). Ruled
   out: hidden is global, so it would change every account's list.

## Design

### Server

**Linking copies.** `Dedupe` (`server/internal/sources/dedupe.go`) records, on each
lower copy, the key of the copy that won (`ChannelEntry.CopyOf`). When a later, better
copy wins, the copies that pointed at the earlier winner (and the earlier winner itself)
point at the new one. A winner, and every entry of a source without dedupe, has
`CopyOf = ""`.

**Storage** (migration 12):

- `channels.copy_of TEXT NOT NULL DEFAULT ''`: the main channel's key within the same
  source. `UpsertChannels` writes it on every refresh, inserts and updates alike, so it
  follows the playlist.
- `channel_copies (owner TEXT, channel_id INTEGER → channels ON DELETE CASCADE,
  copy_id INTEGER → channels ON DELETE CASCADE, PRIMARY KEY (owner, channel_id))`: an
  account's chosen copy per channel. Picking the main copy deletes the row.
  Saving bumps the store version, so the account's TVs reload.

**The TV list** (`GET /api/tv/channels`). For each visible stream channel that has
copies (present rows of its source whose `copy_of` is its key), the entry gains:

- `copies: [{id, label}]`: the main channel first, then the others best quality first.
  The label is the quality tag (`4K`, `FHD`, `HD`, `SD`, from the name, else the group
  title). When a copy has no tag, or its tag repeats another copy's, its label is the
  copy's own name.
- `copy`: the id of the copy that plays (the main channel's id when nothing is chosen).
- `url` and `mse` point at that copy: its `stream_ref`, and its own go2rtc stream
  `tvlive_ch_<copy id>`.

A channel without copies looks as it does today. A saved choice whose copy is now missing,
or no longer a copy of that channel, is ignored: the main copy plays, and the row stays
stored in case the copy comes back.

**Saving a choice:** `POST /api/tv/copy {channelId, copyId}`, the same auth as
`/api/tv/favorite`. 400 for bad JSON; 404 when the channel is not visible or `copyId` is
neither the channel nor one of its present copies. `copyId == channelId` clears the
choice.

**go2rtc pass-through.** `StreamAuthorizer` lets a TV in only on visible channels today,
so a hidden copy's go2rtc stream would be refused. It also accepts a present stream
channel whose `copy_of` names a visible channel of the same source.

**Unchanged:** history, favorites and the guide use the main channel's id and name.
**The playlist's limit** counts provider connections: TVs share one only on the same
stream, so presence records the copy that plays (`Playing.StreamID`, resolved from the
TV's account on `tune` and on the admin's channel change), and two accounts on different
copies of a channel take two places.

### TV app (TVs, projectors and the web player)

- **The row.** A channel with copies shows the playing copy's label (`FHD ▾`) as a
  column between the star and the number. Moving left from the channel goes to the
  label on rows that have one, then to the star, then to the menu; right goes back.
  The pointer can also click the label.
- **The picker.** OK on the label opens the existing choice dialog (the one the playlist
  conflict uses), titled "Qualidade", listing the copies with the playing one selected
  and the first marked "(melhor)". OK picks, Back closes without changes.
- **After a pick:** `api.copy(channelId, copyId)`. On success the list reloads; the
  channel's URL changed, so a TV playing it switches to the new copy (the existing
  "replay when the URL changed" rule). On failure the TV shows a message and nothing
  changes.
- The banner shows the copy's label next to the channel name when the channel has
  copies.
- The player-error log line names the copy's label, so the server log shows which copy
  failed.
- New strings in `tv/src/i18n.js`, pt and en.

## Calls made (for the user to check)

- Every TV of the account playing that channel switches to the new copy when its list
  reloads. This follows from the existing reload rule and fits a choice saved per
  account.
- The label column sits left of the number, next to the star, so right still goes to
  the groups as before.
- A choice for a copy that disappears falls back to the best copy without telling the
  user, and comes back on its own if the copy returns.
- A duplicate the admin made visible stays its own channel in the list, and is also
  offered as a copy of its main channel.
- Out of scope, as today: when the best copy leaves the playlist, a hidden copy becomes
  the winner but stays hidden, so the channel drops off the TVs until the admin shows it.

## Left to the builder

- Exact styling of the label and the dialog, within the current look.
- Names of Go and JS functions and the shape of the store helpers.
- Tests, following the existing layout: Go (`dedupe_test`, `store_test`, `web/*_test`,
  `auth` tests) and the TV's `tv/test/*` (rows, list navigation, dialog, api).

## Revision (2026-12-05, after the first deploy)

The user could not find the picker: most channels they watch have one stream only, and a
text tag in the row was not what they had in mind. Approved changes:

- **Quality icon** on every stream channel row with a quality tag (`4K`, `FHD`, `FHD H265`,
  `HD`, `SD`): the quality of the copy that plays. On channels with copies it gets a `▾`
  and opens the popup (← on the TV, click in the browser); elsewhere it only informs.
- **Names without quality:** the TV list shows names without quality and codec tags
  (`HBO 2 [FHD][H265]` → `HBO 2`); empty brackets left behind go too. Admin-set names are
  kept as typed; the admin pages keep the playlist's names.
- **Quality popup:** a modal titled with the channel's name, one row per copy, a ✓ on the
  one that plays and "melhor" on the best; OK/click picks (saved per account, the channel
  replays), Back closes.
- **Short labels:** quality plus codec (`FHD H265`); copies still alike are numbered
  (`FHD 2`); a copy without a tag is `Alt`.
- The server sends `quality` (the playing copy's label) on every stream channel that has
  one, so the TV draws the icon without working it out.
