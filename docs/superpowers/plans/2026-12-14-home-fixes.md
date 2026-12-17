# Home fixes after 0.62.1 — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the eight points the user raised after trying the home (old menu, resume, pointer on the bar, Sobre, Outras TVs, smart groups, Atores, subtitles).

**Architecture:** TV app (ES5, `tv/src`) for the home, players and subtitles; Go server (`server/internal`) for `/api/tv/others`, the play answer, the guide's categories and the per-playlist smart-groups flag. Each task is independent; task 6 is server-only.

**Tech Stack:** ES5 + `node --test` (tv/test), Go + gin + SQLite (`go test ./...` in server/).

**Spec:** `docs/superpowers/specs/2026-12-14-home-fixes-design.md`

## Global Constraints

- TV code ES5 (Tizen 2.3, webOS 4+): no arrow functions, `let`, template strings in `tv/src`.
- Strings in pt and en (`tv/src/i18n.js`, `server/internal/i18n/catalog.go`); server i18n uses `%s`/`%d`.
- Every change has tests in the existing suites; run `cd tv && node --test test/` and `cd server && go test ./...`.
- Bump `tv/config.xml` (0.62.1 → 0.63.0) and `server/internal/version/version.go` (0.62.1 → 0.63.0); add a release note in `tv/src/notes.js`.
- No `git commit` (user's global rule); no deploy (deploy only when asked).
- `/api/tv/*` is public with a token: new fields only on token-checked handlers.

## Review Focus

- A title page whose request fails while the home stays up: the home must stay usable (no dead screen, no old list).
- A resumed file the viewer rewinds on purpose (← before reaching the start point): its new place must be saved.
- A start position beyond the file's length or a file shorter than requested: no endless re-seek loop.
- Outras TVs with a TV that never played anything: a card with its name and "Offline/Online", OK does nothing harmful.
- Smart groups with a channel the admin regrouped by hand: the custom group always wins.

---

### Task 1: The old menu never shows on the home

**Files:** Modify `tv/src/app.js` (openTitle ~2991, showShelfItem ~2810, fileEnded ~5288, openCredit ~3502, the key fallbacks ~5558), `tv/src/main.js` (class on `<html>`), `tv/src/ui.css`. Test `tv/test/app.test.js`, `tv/test/ui.test.js`.

**Interfaces:** Produces `openTitle(kind, item, episodeId, back)` unchanged in signature; it now calls `hideShelf()` and `closePerson()`-equivalent cover only when its page draws.

- [ ] Tests (app.test.js, homeFirst section):
  - `homeFirst: opening a card keeps the home up until its page draws (never the old list)`: card → `press Enter`, before the vodPlay promise resolves assert `h.ui.shelf` truthy and `oldMenu(h) === false`; after ticks `h.ui.title.name === 'Terra Revolta'`, `h.ui.shelf === null`.
  - `homeFirst: a movie that ends keeps the home until its page draws`: after `fileEnded()` and 0 ticks, `!oldMenu(h)`.
  - `homeFirst: Back or OK while a channel is still loading return to the home, never the old list`: movie plays, type `2`, before tune resolves press Back → `h.ui.shelf` truthy, `h.ui.isListOpen()` may be true but `oldMenu(h)` false.
  - `oldMenu(h) = h.ui.listOpen && !h.ui.shelf && !h.ui.title && !h.ui.titleEps && !h.ui.person && !h.ui.about && !h.ui.choice && !h.ui.exit && !h.ui.strip`.
  - ui.test.js: `home first: the old list's panels are never visible` — ui.css contains `html.home-first #list`, `#info`, `#stats` with `visibility: hidden` and `html.home-first #search-input` with `visibility: visible`.
- [ ] Run, expect FAIL.
- [ ] Implement: `showShelfItem`/`fileEnded`/`openCredit` stop hiding the home (or closing the actor screen) before `openTitle`; `openTitle`'s answer hides them just before `drawTitle()`/`openEpisodes()`; on failure the home is redrawn as today. Under `deps.homeFirst`, the bottom fallbacks `Enter`/`Back` → `openHome(homeReturn)`. main.js adds `home-first` to `document.documentElement.className` when `homeFirst`.
- [ ] Run all tv tests, expect PASS.

### Task 2: A resumed file starts where it stopped, and a missed start never overwrites the place

**Files:** Modify `tv/src/htmlPlayer.js`, `tv/src/avPlayer.js`, `tv/src/app.js` (playFile ~4323, progressLoop, endFile). Test `tv/test/players.test.js`, `tv/test/app.test.js`.

**Interfaces:** `file.resumeAt` (seconds, 0 when none) on the app's `file`; cleared when `position >= resumeAt - 30`, or when the viewer seeks.

- [ ] Tests:
  - players: `html player: a start position the video refused is set again on canplay/playing` (fake video whose first `currentTime` set is ignored; after `canplay` event `currentTime === 2470`); stops retrying once reached (3 tries max).
  - players: `AVPlay: a start the seek refused is tried again once playing` (fake avplay whose `seekTo` calls the error callback first; after play, `seekTo(2470000)` called again).
  - app: `a resumed movie that starts at 0 saves no place short of where it stopped` — Continuar at 2470, player status `{position: 12}`, run PROGRESS timers: no `progressCalls` with position < 2440; the app seeks the player (`fileSeekBy(2458)` or equivalent) once; a log line `resume missed` is sent via `api.log`.
  - app: `after the viewer rewinds a resumed movie, its new place is saved` — ← presses clear `resumeAt`; next save has the new position.
  - app: `a movie from the start saves its place as before` (regression of current behaviour).
- [ ] Run, expect FAIL.
- [ ] Implement; `endFile` keeps the server's position when `resumeAt` is still set (saves nothing).
- [ ] Run, expect PASS.

### Task 3: The pointer reaches the top bar

**Files:** `tv/src/ui.css`. Test `tv/test/ui.test.js`.

- [ ] Test `the home bar sits above the hero (the pointer reaches the tabs)`: in ui.css `#home-bar` rule has `z-index` ≥ 2 and `#shelf .head` has no higher z-index.
- [ ] Implement `#home-bar { … z-index: 2; }`.
- [ ] Run, expect PASS.

### Task 4: Sobre inside the home

**Files:** `tv/src/app.js` (shelfKey, drawShelf, buildTab 'info', point), `tv/src/ui.js` (showHome draws `v.about`), `tv/app.html` (`#home-about` inside `#shelf`), `tv/src/ui.css`, `tv/src/i18n.js` if needed. Test `tv/test/app.test.js`.

**Interfaces:** `drawShelf()` passes `about: aboutView()` (the object `drawAbout` gives `ui.showAbout` today, plus `focus: 'bar'|'check'|'notes'`, `notesTop`) when `shelf.tab === 'info'`; `aboutView()` is extracted from `drawAbout()` and used by both.

- [ ] Tests:
  - `Sobre: with ⚙ selected its content shows under the bar (no separate screen)`: bar to ⚙ → `h.ui.shelf.about.rows` has the TV row; `h.ui.about === null`.
  - `Sobre: ↓ goes to Verificar atualização, OK checks; ↑ returns to the bar`.
  - `Sobre: the pointer on Verificar atualização checks` (`point('home-about-check', 0, true)`).
  - Update the existing test `OK on a tab goes into its rows … ⚙ opens Sobre` to the new behaviour.
- [ ] Implement; ui hides the hero and rows on the Sobre tab and shows `#home-about` (rows, check + status, QR/url, notes scrolling with ↑/↓).
- [ ] Run, expect PASS.

### Task 5: Outras TVs: one card per TV, online/offline and for how long

**Files:** Server `server/internal/web/tvapi.go` (otherTV, tvOthers), `server/internal/presence/presence.go` if `Since` is not kept; test `server/internal/web/presence_test.go` or `others_vod_test.go`. TV `tv/src/app.js` (rowsOfMode 'tvs', tabRows 'tvs', updateShelfDetails), `tv/src/home.js` if a card helper is needed, `tv/src/i18n.js`. Test `tv/test/app.test.js`.

**Interfaces:** `/api/tv/others` items gain `since` (unix seconds, when the TV began what it plays; 0 when not playing) and `lastSeen` (unix seconds of `tvs.last_seen`). TV card: `{tv: name, title: name, sub: 'Online'|'Offline', logo: channel logo or poster, other: true, …}`; hero: name, "Online · Globo · há 25 min" / "Offline · visto há 2 h · Globo".

- [ ] Go test `others: since and lastSeen` — a playing TV gets `since` = its play time; an offline one `since` 0 and `lastSeen`.
- [ ] TV tests: `Outras TVs: a card per TV with its name and Online/Offline, what it plays and for how long` (including a TV with nothing, still a card); `OK on a playing TV's card joins it as before`.
- [ ] Implement; time text with i18n keys `others.for` ("há %s") using minutes/hours.
- [ ] Run both suites, expect PASS.

### Task 6: Smart groups per playlist

**Files:** Create `server/internal/channels/category.go` + `category_test.go`; modify `server/internal/epg/epg.go` (Programme.Category, `(*Guide).Category(key, name string) string`), `server/internal/store/migrations.go` (23: `ALTER TABLE sources ADD COLUMN smart_groups INTEGER NOT NULL DEFAULT 0;`), `server/internal/store/store.go` (Source.SmartGroups in insert/update/list), `server/internal/web/admin.go` (`smart_groups` form field), `server/internal/web/templates/sources.html`, `server/internal/i18n/catalog.go` (`src.smartGroups`), `server/internal/web/tvapi.go` (tvChannels regroups before `tvList`).

**Interfaces:** `channels.Category(group, name, guideCategory string) string` — "" when no category; `channels.CategoryOrder []string`; `channels.SmartGroup(chs []store.Channel, smart map[int64]bool, guideCat func(store.Channel) string) []store.Channel` returns copies with `Group` replaced (custom group kept; radios/cameras untouched; country groups kept) and reordered: categories in CategoryOrder first, then other groups in playlist order.

Rules (playlist group after "Canais | ", folded, else channel name): Esportes ← esporte, espn, sportv, premiere, dazn, nba, mls, formula 1, goat, sportynet, copinha, estaduais, jogos, eventos, combate, ufc; Abertos ← abertos, globo, record, sbt, band, rede tv, cultura, tv brasil; Notícias ← noticia, news, cnn, globonews, bandnews; Filmes e Séries ← filmes, series (not 24h), hbo, telecine, max, disney, paramount, prime video, apple tv, star+, megapix, warner, tnt, space, universal, axn, sony; Séries 24h ← series [24h], 24 horas; Infantil ← kids, infantil, cartoon, nick, discovery kids, gloob; Documentários ← documentario, discovery, history, nat geo, animal planet; Música ← musica, music, mtv, art & music; Variedades ← variedades, fazenda, bbb, gnt, multishow; Religiosos ← religios, gospel, cancao nova, aparecida; Legendados ← legendados. Guide categories map: Desenho/Infantil/Animação/Children → Infantil; Documentário/Investigação/Viagem/Educativo → Documentários; Informativo/Política/Entrevista/News → Notícias; Esportivo/Sports → Esportes; Musical/Music → Música; Religião → Religiosos; Ação/Drama/Policial/Comédia/Movie/Series/Aventura/Romance/Fantasy/Sitcom → Filmes e Séries; Reality Show/Variety/Show → Variedades. Countries kept: Estados Unidos, Alemanha, Turquia, França, Reino Unido, Canada, Espanha, Italia, Portugal, Argentina, Africa do Sul, Bolivia, Australia, Israel (a group whose folded last part is one of these). Exact lists are the builder's to tune.

- [ ] Tests: category rules (`Canais | ESPN` → Esportes, `Canais | Globo Sul` → Abertos, `Canais | Estados Unidos` + "ESPN US" → "" (kept), name fallback in "Canais | 24 Horas"? → Séries 24h, guide fallback "Desenho" → Infantil, unknown → ""); SmartGroup keeps custom group, leaves radios, orders categories first; epg parses `<category>` and `Guide.Category` returns the most common mapped one; store round-trips `SmartGroups`; migration count; admin form saves the checkbox; tvChannels with the flag on returns `group: "Esportes"` for an ESPN channel and off returns the playlist group.
- [ ] Implement.
- [ ] Run `go test ./...`, expect PASS.

### Task 7: Atores without the top area

**Files:** `tv/src/app.js` (drawShelf passes `compact: shelf.tab === 'actors'`), `tv/src/ui.js` (class `compact` on `#shelf`), `tv/src/ui.css` (`#shelf.compact .head, #shelf.compact #shelf-backdrop, #shelf.compact #shelf-logo {display:none}`, `#shelf.compact #shelf-view {top: 150px; height: 930px}`). Test `tv/test/app.test.js`, `tv/test/ui.test.js`.

- [ ] Tests: `Atores: no top area (the rows start under the bar)` → `h.ui.shelf.compact === true` on Atores, false on Filmes; ui.css has the compact rules.
- [ ] Implement, run, expect PASS.

### Task 8: Subtitles stay off by themselves on subtitled ([L]) titles

**Files:** `server/internal/web/vod.go` (tvVODPlay answer `subtitled: films.Parse(it.Name).Subtitled`, also the series name for episodes), test `server/internal/web/vod_test.go`; `tv/src/app.js` (loadSubtitles: no auto `useSubtitle` when `f.info.subtitled`), test `tv/test/app.test.js`.

- [ ] Tests: Go `play answer says subtitled for an [L] title` (movie "Opus [L]" → true; "Duna" → false; an episode of "Dreamland (2026) [L]" → true). TV `a subtitled ([L]) movie does not turn the remembered subtitles on; Legendas still can` and `a dubbed movie still turns them on`.
- [ ] Implement, run, expect PASS.

### Task 9: Versions, notes, full suites, review

- [ ] Bump `tv/config.xml` and `version.go` to 0.63.0; add a 0.63.0 note (pt/en) in `tv/src/notes.js` listing the eight changes in the user's words.
- [ ] `cd tv && node --test test/` and `cd server && go vet ./... && go test ./...`: all PASS.
- [ ] Review with OCR in delegation mode (user's rule), fix High/Medium.
- [ ] Update the memory note `tvlive-release.md` with the state (not deployed).
