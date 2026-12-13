# Release notes, projector dots, trailers, easier quality, fallback — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The five parts of the spec, then a deploy to the home server.

**Architecture:** TV app (ES5, `tv/src`) for notes, notice, trailers, the OK-OK dialog and the fallback; server (Go, `server/internal`) links same-named channels into one qualities list, carries each quality's `url`/`mse`, accepts `copyId` on tune, and stores a per-channel `no_link` flag set from the admin page.

**Tech Stack:** Go 1.26 + Gin + SQLite (modernc); ES5 TV app; `go test`, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-10-notes-fonts-trailers-quality-design.md`

## Global Constraints

- TV code stays ES5 (webOS 4.7 Chrome 53, Tizen 5): `var`, no arrow functions, no template literals.
- Every user-facing string in both `en` and `pt` (`tv/src/i18n.js`; admin: `server/internal/i18n/catalog.go`, tests fail on missing keys).
- Skip a failed quality for 30 minutes (`QUALITY_SKIP_MS = 30 * 60 * 1000`) on that TV; the account's saved pick never changes on a fallback.
- No `git commit`. Every change with tests. Versions bumped at deploy: server `internal/version`, interface `tv/config.xml` line 2.

## Review Focus

- First run ever (no stored version) → no "updated" notice, but the version is stored (Task 1).
- A channel whose every quality fails → today's retry on the channel's own stream, no loop between qualities (Task 6).
- Linked names that differ only by accents/case/extra spaces link; "CNN Brasil Money" does not link to "CNN Brasil" (Task 5).
- A `copyId` on tune that is not a quality of that channel → 404, presence unchanged (Task 5).
- Source refresh keeps `no_link` (Task 5).

---

### Task 1: Release notes on Sobre + "updated" notice

**Files:** Create `tv/src/notes.js`, `tv/test/notes.test.js`; modify `tv/app.html` (script before `src/app.js`), `tv/src/main.js` (pass `notes: root.TvLive.Notes || []`), `tv/src/app.js` (`drawAbout`, start), `tv/src/ui.js` (`showAbout` draws `v.notes`), `tv/app.html` (`#about-notes` list), `tv/src/ui.css`, `tv/src/i18n.js`; tests `tv/test/app.test.js`, `tv/test/ui.test.js`.

**Interfaces:** `TvLive.Notes: [{version: '0.46.0', date: '2026-12-10', pt: [string], en: [string]}]`, newest first. App deps gain `notes` (array). Storage key `tvlive.lastVersion`. i18n: `about.notes` ("What's new" / "Novidades"), `msg.updated` ("tvlive updated to {version} — see what's new in About" / "tvlive atualizado para {version} — veja as novidades em Sobre").

- [ ] Tests: notes.test — every entry has version/date/non-empty pt+en with equal counts, versions strictly descending, an entry for `config.xml`'s version. app — `Sobre shows the notes of the newest versions`; `a start on a new version says it was updated, once` (stored 0.44.0, app 0.45.0 → `inform` text once; started again → none; storage now 0.45.0); `the first start ever stores the version and says nothing`. ui — `showAbout draws the notes: version, date, lines`.
- [ ] Red; implement (notice through `inform` after the list loads); green; `npm test`.

### Task 2: Dots on the projector (needs the projector on)

**Files:** `tv/src/ui.css`; test `tv/test/ui.test.js`.

- [ ] Inspect the projector (ares-inspect → CDP): computed `font-family` and a screenshot with a cut name and "Carregando…". Record the font in the ledger.
- [ ] Test: `webOS gets a font with a baseline ellipsis` (CSS string check for the `html.webos` rule). Red; fix; green; re-screenshot on the device after deploy.
- [ ] Projector off: Ruling in the ledger; ship the rest; this task waits.

### Task 3: Trailers through the server everywhere + loading label

**Files:** `tv/src/main.js` (`embedTrailers` removed / false), `tv/src/app.js` (trailer start: `ui.showLoading({number: '', name: t('trailer.loading', {name})})`), `tv/src/i18n.js` (`trailer.loading`: "Trailer · {name}" both languages); tests `tv/test/app.test.js`.

- [ ] Tests: `a trailer starts on the server's copy with the loading screen saying Trailer` (harness with `embedTrailers: true` no longer embeds; loading text `Trailer · Duna (2021)`). Red; implement; drop dead embed code only if no test/feature still needs it (Ruling if kept); green.

### Task 4: OK on the playing channel opens the quality dialog

**Files:** `tv/src/app.js` (list Enter on a channel row that is the one playing: `pickCopy(row)` when `item.copies.length > 1`, else close as today); test `tv/test/app.test.js`.

- [ ] Tests: `OK, then OK on the playing channel with qualities opens the quality dialog`; `… with one quality closes the list`; picking an option calls `api.copy` as the icon path does. Red; implement; green.

### Task 5: Server — link same-named channels; qualities with url/mse; tune copyId; no_link

**Files:** `server/internal/channels/copies.go` (+ test), `server/internal/store/migrations.go` (20: `ALTER TABLE channels ADD COLUMN no_link INTEGER NOT NULL DEFAULT 0`), `server/internal/store/store.go` (`Channel.NoLink`, scan, `SetChannelsNoLink(ids []int64, on bool) (int, error)`; refresh keeps it) + test, `server/internal/web/tvapi.go` (`tvChannels`, `tvCopy`, `tvTune`, `playingCopy`), `server/internal/channels/list.go` (`Copy` gains `URL string json:"url,omitempty"`, `MSE string json:"mse,omitempty"`), `server/internal/web/admin.go` + `templates/channels.html` (selected actions `unlink` / `relink`), `server/internal/i18n/catalog.go`; tests in `internal/web`.

**Interfaces — Produces:** `func LinkKey(name string) string` (StripQuality, lower-case, accents folded, non-alphanumerics → single space, trimmed); `func QualitiesByChannel(all []store.Channel) map[int64][]store.Channel` — per visible stream channel with more than one: itself, its copies, and every other visible stream channel of the same source with the same non-empty `LinkKey` (neither `NoLink`) plus their copies; no repeats; ordered by `copyQuality` desc, ties keep the channel itself first. Replaces `CopiesByChannel` in `tvChannels`, `tvCopy`, `playingCopy`. Tune body gains `copyId` (optional): must be in the channel's qualities (else 404), and becomes `p.StreamID`.

- [ ] Tests: `TestLinkKey` ("CNN Brasil [4K]" = "CNN BRASIL [FHD]" = "cnn  brasil hd"; ≠ "CNN Brasil Money"; "São Paulo" = "SAO PAULO"); `TestQualitiesLinkSameNamesAcrossGroups` (4K + FHD in other groups → both rows list both, 4K first; a `NoLink` one stays out; other source stays out); store `TestNoLinkKeptAcrossRefresh`; web `TestTVListOffersLinkedQualitiesWithTheirStreams` (copies carry url and mse), `TestTuneWithALinkedCopyCountsThatStream`, `TestTuneWithAForeignCopyIsRefused`, `TestCopyPickAcceptsALinkedChannel`, `TestAdminUnlinkAndRelink`.
- [ ] Red; implement; `go vet ./... && go test ./...` green.

### Task 6: TV — automatic fallback to the next quality

**Files:** `tv/src/app.js` (`playerError` / no-picture path, `playCurrent` playing a given quality, `api.tune(channelId, force, copyId)`), `tv/src/api.js` (+ test), `tv/src/i18n.js` (`msg.qualityFallback`: "{name} {from} is out — watching in {to}" / "{name} {from} fora do ar — assistindo em {to}"); tests `tv/test/app.test.js`, `tv/test/api.test.js`.

**Interfaces — Consumes:** Task 5 list item `copies: [{id, label, url, mse}]`, `copy`; tune `copyId`. **Produces:** in-memory `qualitySkip {copyId: untilMs}`.

- Algorithm: on failure of the quality playing (id = the one actually tuned), set `qualitySkip[id] = now + QUALITY_SKIP_MS`; next = the first quality after it in `copies` whose skip expired; found → play its `mse` else `url`, tune with `copyId`, `inform(msg.qualityFallback)`; none → today's `say(noSignal)` + retry. `playCurrent` starts from the account's pick unless that pick is skipped (then the first non-skipped in order).
- [ ] Tests: `a quality that fails falls back to the next one down with a notice` (4K error → FHD url played, tune copyId FHD, `api.copy` not called); `a failed quality is skipped for 30 minutes, then tried first again`; `every quality failing goes back to today's retry`; api `tune sends copyId when given`. Red; implement; green; `npm test`.

### Task 7: Deploy

- [ ] Notes entry for the shipped interface version (Task 1 file); bump server and interface versions; full suites.
- [ ] Same procedure as 0.53.0: tar tree → `/tmp`; swap script (src.prev, build, stop, DB backup `bak-2026-12-10-0.53.0`, up; migration 20 runs at start); verify version, interface, log, `no_link` column, a TV list answer has linked copies for CNN (read-only check of the list via a TV? no token — check via sqlite + logs).
