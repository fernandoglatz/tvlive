# Channel Copy Picker Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an account pick, from the TV's channel list, which copy (FHD/HD/SD…) of a
channel plays, saved per account like favorites.

**Architecture:** Dedupe links each lower copy to its main channel (`copy_of` = main's
key). A per-account table stores the chosen copy. `/api/tv/channels` points each channel's
`url`/`mse` at the account's copy and lists the copies; `POST /api/tv/copy` saves a
choice. The TV shows a quality tag on rows with copies and opens a picker dialog on it.

**Tech Stack:** Go (Gin, SQLite), ES5 TV app, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-05-channel-copy-picker-design.md`

## Global Constraints

- Everything written to the repo is English; UI strings come in pt and en.
- TV code stays ES5 (`tv/test/es5.test.js` checks it).
- No `git commit` (user rule): leave changes staged/unstaged.
- Labels: `4K`, `FHD`, `HD`, `SD` from the quality score 4..1 (name first, else group).

## Review Focus

- A saved copy that went missing or stopped being a copy: the main copy plays (Task 3 test).
- Another account's choice never leaks (Task 3 test).
- A hidden copy's go2rtc stream is allowed only while its main channel is visible (Task 4 test).
- Back in the picker changes nothing, even though it is the last option's key (Task 6 test).
- Two copies with the same tag get their own names as labels (Task 3 test).

---

### Task 1: Dedupe links copies to their winner

**Files:** Modify `server/internal/store/store.go` (ChannelEntry), `server/internal/sources/dedupe.go`; Test `server/internal/sources/dedupe_test.go`

**Interfaces:** Produces `store.ChannelEntry.CopyOf string` (key of the winning entry; "" on winners and non-deduped entries).

- [ ] Test `TestDedupeLinksEachCopyToTheWinner`: News SD/HD/FHD (u1,u2,u3) in "Live" → u1,u2 have `CopyOf == "u3"`, u3 has `""`; an unrelated "Movies" has `""`; a repeated key entry has `CopyOf == ""`.
- [ ] Run `go test ./internal/sources/ -run Dedupe` → FAIL (no field).
- [ ] Add the field; in `Dedupe` keep per-group member indexes and set `CopyOf` for every member except the final winner after the loop.
- [ ] Run → PASS.

### Task 2: Store copy_of and per-account choices

**Files:** Modify `server/internal/store/migrations.go`, `server/internal/store/store.go`; Test `server/internal/store/store_test.go`

**Interfaces:** Produces `store.Channel.CopyOf string`; `(*Store).SetCopy(owner string, channelID, copyID int64) error` (copyID == channelID deletes; bumps version); `(*Store).Copies(owner string) (map[int64]int64, error)` (channel id → copy id).

- [ ] Tests: `TestUpsertStoresCopyOf` (insert and later update both write it; a refresh without it clears it); `TestCopiesArePerAccount` (SetCopy for ana, Copies(ana) has it, Copies(bob) empty, SetCopy(ch, ch) removes it, version bumps).
- [ ] Run `go test ./internal/store/` → FAIL.
- [ ] Migration 12: `ALTER TABLE channels ADD COLUMN copy_of TEXT NOT NULL DEFAULT '';` + `CREATE TABLE channel_copies (owner TEXT NOT NULL, channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE, copy_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE, PRIMARY KEY (owner, channel_id));`. Upsert writes `copy_of`; ListChannels reads it. Validation of the pair lives in the web layer.
- [ ] Run → PASS.

### Task 3: TV list carries copies; POST /api/tv/copy

**Files:** Modify `server/internal/channels/list.go`, `server/internal/web/tvapi.go`, `server/internal/web/router.go`; Test `server/internal/channels/list_test.go`, `server/internal/web/router_test.go`

**Interfaces:**
- `channels.Copy{ID int64 \`json:"id"\`; Label string \`json:"label"\`}`; `TVChannel.Copies []Copy \`json:"copies,omitempty"\``, `TVChannel.Copy int64 \`json:"copy,omitempty"\``.
- `channels.CopiesOf(main store.Channel, all []store.Channel) []store.Channel`: main first, then present stream rows of the same source with `CopyOf == main.Key`, best quality first (stable).
- `channels.CopyLabels(copies []store.Channel) []string`.
- Quality scoring moves from `sources/dedupe.go` to `channels/quality.go` (`sources` already imports `channels`): `channels.Quality(text string) int` (4..0), `channels.QualityOf(name, group string) int` (name first, else group), `channels.QualityLabel(score int) string` ("" for 0). Dedupe calls them; `baseName` stays in dedupe and uses `channels.StripQuality(name string) string`.
- `POST /api/tv/copy {channelId, copyId}` → 204; 400 bad JSON; 401 unpaired; 404 unknown/invisible channel or copy not among `CopiesOf`.

- [ ] Tests (list_test): `TestCopyLabels` — FHD/HD/SD names → `FHD`,`HD`,`SD`; two `HD` → each its own name; no tag → own name.
- [ ] Tests (router_test) `TestAccountPicksACopyOfAChannel`: m3u source, entries News FHD (main, visible) + News HD + News SD as copies (hidden). ana's list: News has 3 `copies`, `copy` = main id, url = FHD url. POST copy HD → 204; ana's 2nd TV list url = HD url, `copy` = HD id; bob's list still FHD. POST copyId = main → back to FHD. POST unknown copy → 404; POST with copy from another channel → 404; bad JSON → 400; no token → 401. After a refresh where HD is gone (missing), ana's list plays FHD. A channel without copies has no `copies` key.
- [ ] Run `go test ./internal/channels/ ./internal/web/` → FAIL.
- [ ] Implement: `tvChannels` loads `ListChannels(false)` once for copies, `Copies(tv.Owner)`, then per stream channel with >1 copy sets `Copies`, `Copy`, and swaps `URL` (copy's StreamRef) and `MSE` (`ChannelStreamName(copy.ID)`) when the chosen copy is valid. Add `tvCopy` handler + route.
- [ ] Run → PASS.

### Task 4: go2rtc pass-through accepts copies of visible channels

**Files:** Modify `server/internal/auth/forward.go`; Test `server/internal/auth/auth_test.go`

- [ ] Test `TestCheckRegistersAHiddenCopyOfAVisibleChannel`: main visible + hidden copy with `CopyOf` → 200 and registered with the copy's URL; hide the main → 403; a hidden stream that is no copy → 403.
- [ ] Run → FAIL.
- [ ] `Check` passes `ListChannels(false)` to `channelStream`, which allows a present stream row that is visible, or whose `CopyOf` names a visible row of the same source.
- [ ] Run `go test ./...` → PASS.

### Task 5: TV api + list rows carry the copy tag

**Files:** Modify `tv/src/api.js`, `tv/src/channels.js` (ListNav), `tv/src/ui.js`, `tv/src/ui.css`; Test `tv/test/api.test.js`, `tv/test/listnav.test.js`, `tv/test/ui.test.js`

**Interfaces:** `api.copy(channelId, copyId) → Promise` (204/200 ok; 401 unpaired; else failure 'server'). ListNav: focus `'quality'` between `'channels'` and `'star'` on rows whose item has `copies.length > 1`; `enter()` returns `{type:'quality', item}`; view rows gain `quality: '<label>'` ('' when none); `focusAt('quality', …)`. ui: channel row part `'quality'` after the star, text `label + ' ▾'`, hidden when empty; `pointerTarget` returns `'quality'`.

- [ ] Tests: api posts `{channelId, copyId}` to `/api/tv/copy`; listnav left: channels → quality → star → menu on a row with copies, channels → star on a row without; right from quality → channels; enter on quality returns the item; view row `quality` = label of the item's `copy`; ui pointerTarget on the quality span → `'quality'`.
- [ ] Run `cd tv/test && npm test` → FAIL.
- [ ] Implement; style `.quality` like the star column (focus highlight `#list.focus-quality`).
- [ ] Run → PASS.

### Task 6: App picker dialog, banner label, error log

**Files:** Modify `tv/src/app.js`, `tv/src/i18n.js`, `tv/src/ui.js` (banner); Test `tv/test/app.test.js`, `tv/test/i18n.test.js`

**Interfaces:** `openChoice(dialog, pick, index)`; dialogs may set `dialog.back` (id Back picks; default the last option's id). Strings: `copy.title` ('Quality' / 'Qualidade'), `copy.best` ('{label} (best)' / '{label} (melhor)'), `msg.copyFailed` ('Could not change the quality' / 'Não foi possível trocar a qualidade').

- [ ] Tests (app.test): OK on a row's quality opens a choice titled Qualidade with one option per copy, first labelled "(melhor)", the playing copy highlighted; picking HD calls `api.copy(mainId, hdId)` then reloads the list; Back calls nothing; a rejected `api.copy` shows `msg.copyFailed`; banner of a channel with copies shows its label; player-error log line includes the label.
- [ ] Run → FAIL.
- [ ] Implement in `listKey`/`point` (`'quality'` target), `pickCopy(item)`; banner gets `quality` and ui shows `name + ' · ' + label`.
- [ ] Run `cd tv/test && npm test` and `cd server && go test ./...` → PASS.
- [ ] Update README (TV section: picking a channel's quality).

---

## Revision tasks (quality icon, clean names, popup)

### Task 7: Server labels, display names, `quality`
- `channels.CopyLabels`: quality + " H265" when the name has an H.265/HEVC tag; repeats numbered ("FHD 2"); untagged "Alt" ("Alt 2").
- `channels.QualityText(c store.Channel) string`: the single-copy label ("" without a tag).
- `channels.DisplayName(c store.Channel) string`: custom name as is; else the name without quality/codec tags and empty brackets, spaces tidied; the original when nothing is left.
- `TVChannel.Quality string json:"quality,omitempty"`; BuildTVList uses DisplayName for streams; tvChannels sets Quality (playing copy's label).
- Tests: `copies_test.go`, `quality_test.go`, `list_test.go`, `web/copies_test.go`.

### Task 8: TV icon + popup
- Row `quality` from `item.quality`; `pickable` when copies > 1 (▾); icon hidden when "".
- Popup: `openChoice` dialog `{kind: 'quality', title: name, options: [{id, label, current, best}]}`; ui draws ✓ / label / "melhor".
- Banner keeps `name · quality`.
- Tests: `listnav.test.js`, `app.test.js`, `ui.test.js` (if DOM-free), `i18n`.
