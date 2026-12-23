/* tvlive app logic: pairing, channel list, remote keys, retries. ES5.
 * Everything it touches comes in through `deps`, so it runs the same on the TV
 * (main.js wires the real DOM, players and XHR) and in the Node tests. */
(function (root) {
    'use strict';

    var POLL_MS = 3000;
    var RETRY_LOAD_MS = 10000;
    var RETRY_PLAY_MS = 5000;
    var RETRY_WATCH_MS = 5000;
    var LIST_ROWS = 12; // rows per column the list overlay draws (fits 1080p)
    var STATS_MS = 1000;
    var LIST_IDLE_MS = 10000;   // the list closes itself after this long without a key
    var GUIDE_WAIT_MS = 300;    // the guide column asks once the cursor rests this long
    var GUIDE_KEEP_MS = 10 * 60 * 1000; // guide answers are reused this long

    var ACCENTS = { 'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
        'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i', 'ó': 'o', 'ò': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o',
        'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u', 'ç': 'c', 'ñ': 'n' };

    // fold: lower case without accents, for searching names.
    function fold(text) {
        return String(text || '').toLowerCase().replace(/[^\u0000-\u007f]/g, function (c) { return ACCENTS[c] || c; });
    }
    var OTHERS_MS = 3000;       // Outras TVs asks the server again this often while shown
    var FOLLOW_MSG_MS = 6000;   // how long "<TV> changed the channel" stays up
    var LOADING_MAX_MS = 20000; // a missed "started" signal must not hide a working picture
    var SEEK_S = 10;            // one ←/→ press rewinds or goes forward this much

    // deps: ui, player, api, t (TvLive.I18n translator), channels (TvLive.Channels), listNav (TvLive.ListNav), numberEntry (TvLive.NumberEntry),
    // storage, setTimeout, clearTimeout, exit, label
    function create(deps) {
        var ui = deps.ui;
        var t = deps.t || root.TvLive.I18n.create('en');
        var api = deps.api;
        var player = deps.player;
        var chs = null;          // channel navigation, null while unpaired
        var nav = null;          // list overlay navigation (TvLive.ListNav) while it is open
        var lastNumber = null;   // channel on screen
        var prevNumber = null;   // the one before it: where Back goes
        var idleId = 0;          // bumps on every list key; stale idle timers do nothing
        var exitChoice = null;   // 'yes' | 'no' while the exit dialog is open
        var choice = null;       // an open choice dialog: {options, index, pick}
        var followMsgId = 0;     // bumps on every follow message; a stale timer leaves it
        var reported = false;    // this start's device report reached the server
        var lastLogged = null;   // the last player error sent to the server log
        var shownView = null;    // the list as last drawn (the pointer's rows are its rows)
        var tuneSeq = 0;         // bumps on every tune; a late server answer checks it
        var watching = {};       // channel id → names of the other TVs playing it
        var zapFavorites = false; // CH+/CH- and the arrows step through favorites only
        var guide = null;        // {name, number, loading, failed, programmes} of the highlighted channel
        var guideSeq = 0;        // bumps on every cursor move; late guide answers check it
        var guideCache = {};     // channel id → {at, programmes}
        var mode = 'all';        // list overlay contents: 'all' | 'favorites' | 'recent' | 'cameras' | 'radios' | 'tvs' | 'search'
                                 // | 'movies' | 'series' | 'episodes' (the playlists' catalog)
        var Vod = root.TvLive.Vod;
        var Home = root.TvLive.Home;
        var catalog = { movie: null, series: null }; // loaded catalogs, as list rows
        var catalogLoading = {};
        var vodFavs = { movie: [], series: [] }; // the account's starred titles [{id, name, logo, progress}], by name
        var wanted = null; // {kind, id}: the title playing; the cursor goes on it when its catalog loads
        var episodes = null;     // the series whose episodes are listed: {series: {id, name, logo}, items}
        var details = null;      // the details panel of the highlighted title
        var detailsCache = {};   // 'movie 1' → what the guide said
        var detailsSeq = 0;
        var page = null;         // the title page shown over the list: {kind, item, answer, buttons, index, view}
        var titleSeq = 0;        // bumps per title asked; stale answers are dropped
        var file = null;         // the movie or episode playing: {kind, id, name, next, info, mode, number, status, paused}
        var fileId = 0;          // bumps per file; stale progress loops stop
        var barId = 0;           // bumps per bar shown; stale bar loops stop
        var barUp = false; // the bar is on screen
        var fileBack = false;    // a movie or a series' last episode ended: nothing plays; its list stays open until something is picked
        var found = null;        // movies and series Buscar found: {query, rows}
        var foundSeq = 0;        // bumps per search typed; stale answers are dropped
        var recentIds = [];      // what this TV played last, newest first, from the server: {id} or {id, vod, name, logo, progress}
        var startPending = deps.startChannelId != null; // the web player opened on a channel: play it first
        var others = [];         // the other TVs: [{tv, online, playing, channelId, channel}]
        var othersId = 0;        // bumps when Outras TVs is shown again; stale refreshes stop
        var query = '';          // search text
        var remembered = {};     // mode → highlighted channel number, while the list stays open
        var searching = false;   // the on-screen keyboard is up
        var pinned = false;      // the web player in portrait: the list stays open under the video
        var now = deps.now || function () { return new Date().getTime(); };
        var BACK_TWICE_MS = 1500; // two Backs closer than this are "twice in a row"
        var backOpenedAt = null;  // when a Back opened the menu
        var backTwice = false;    // the key being handled is the second Back in a row
        var loadingId = 0;       // bumps on every tune; stale loading timers do nothing
        var statsId = 0;         // bumps on every open/close; stale stats loops stop
        var info = { appVersion: deps.appVersion || null, serverVersion: null, adminUrl: null, adminQr: null };
        var playingUrl = null;
        var pairingId = 0;       // bumps on every new pairing; stale polls stop
        var watchId = 0;         // bumps on every new watcher; stale loops stop
        var digits = deps.numberEntry.create(function (n) {
            if (!chs) {
                return;
            }
            zapFavorites = false;
            if (chs.byNumber(n)) {
                if (shelf && shelf.shown) { // typed on the home: the home goes, the channel plays
                    homeReturn = null;
                    closeShelf();
                    if (nav && ui.isListOpen()) {
                        closeList();
                    }
                }
                playCurrent();
                return;
            }
            // Maybe the channel was just added on the server: refresh once and retry.
            load(false).then(function () {
                if (chs && chs.byNumber(n)) {
                    if (shelf && shelf.shown) {
                        homeReturn = null;
                        closeShelf();
                        if (nav && ui.isListOpen()) {
                            closeList();
                        }
                    }
                    playCurrent();
                } else {
                    flash(t('msg.noChannel', { n: n }));
                }
            });
        }, deps.setTimeout, deps.clearTimeout);

        // playCurrent(force): plays the current channel. A playlist channel asks the
        // server first, which may answer that other TVs use the playlist's places
        // (conflict dialog); force takes the place from them.
        function playCurrent(force) {
            var ch = chs && chs.current();
            if (!ch) {
                return;
            }
            var took = handOver; // the card's live preview: its stream goes on as this channel
            handOver = null;
            if (preview) {
                stopPreview(); // a background trailer or channel gives way to what is picked
            }
            channelPaused = false;
            endFile(); // a channel ends the movie or episode playing (where it stopped is saved)
            forgetFile();
            fileBack = false;
            fileComing = false; // a channel picked: no movie is coming back any more
            var before = { last: lastNumber, prev: prevNumber };
            if (lastNumber !== null && ch.number !== lastNumber) {
                prevNumber = lastNumber;
            }
            lastNumber = ch.number;
            var q = qualityFor(ch);
            playingQuality = q;
            var play = ch;
            if (q && q.id !== (ch.copy || ch.id)) { // the pick is out: a lower quality of it
                play = {};
                for (var k in ch) {
                    if (Object.prototype.hasOwnProperty.call(ch, k)) {
                        play[k] = ch[k];
                    }
                }
                play.url = q.url;
                play.mse = q.mse || null;
                play.quality = q.label;
            }
            playingUrl = ch.url; // the row's (what the list compares); playedUrl: the stream playing
            playedUrl = play.url;
            // The preview played ch itself: the same stream, unless a lower quality plays now.
            var keep = !!took && took.id === ch.id && play === ch;
            channelStarted = keep && !!took.started;
            ui.clearMessage();
            ui.hideShift();
            if (channelStarted) {
                ui.hideLoading(); // its picture shows already
            } else {
                ui.showLoading(ch);
            }
            var id = ++loadingId;
            deps.setTimeout(function () {
                if (id === loadingId) {
                    ui.hideLoading();
                    // No picture by now on a channel with other qualities: this one is out.
                    if (!channelStarted && playingQuality && playedUrl === play.url) {
                        playerError('no picture');
                    }
                }
            }, LOADING_MAX_MS);
            if (isRadio(ch)) {
                ui.showRadio(ch); // no picture: its logo and name
            } else {
                ui.hideRadio();
            }
            ui.banner({ number: ch.number, name: ch.name, group: zapFavorites ? '★ ' + t('list.favorites') : ch.group,
                quality: deps.channels.copyLabel(play) });
            var tid = ++tuneSeq;
            if (ch.kind === 'camera' || ch.id == null) {
                if (!keep) {
                    player.play(ch);
                }
                tell(ch.id); // cameras never conflict: just say what is on
                return;
            }
            api.tune(ch.id, !!force, play !== ch ? q.id : 0).then(function (r) {
                if (tid !== tuneSeq) {
                    return;
                }
                if (r && r.conflict && r.conflict.length) {
                    player.stop();
                    loadingId++;
                    ui.hideLoading();
                    askConflict(ch, r.conflict, before);
                    return;
                }
                if (!keep) {
                    player.play(play);
                }
            }, function () {
                if (tid === tuneSeq && !keep) {
                    player.play(play); // the server is unreachable: play anyway
                }
            });
        }

        // --- A quality that is out: the next one down plays by itself (the account's pick
        // stays; the failed one is skipped on this TV for QUALITY_SKIP_MS, then tried again). ---

        var QUALITY_SKIP_MS = 30 * 60 * 1000;
        var qualitySkip = {};        // quality id → until when it is skipped
        var playingQuality = null;   // the quality playing ({id, label, url, mse}), null: one only
        var channelStarted = false;  // the channel playing showed its picture
        var playedUrl = null;        // the stream playing (another quality's after a fallback)

        // qualityFor(ch): the quality to play: the account's pick, else (out) the first one
        // below it not skipped; the pick when every one below is out. null: one quality only.
        function qualityFor(ch) {
            var qs = ch.copies || [];
            if (qs.length < 2) {
                return null;
            }
            var pick = ch.copy || ch.id;
            var at = 0;
            for (var i = 0; i < qs.length; i++) {
                if (qs[i].id === pick) {
                    at = i;
                }
            }
            for (var j = at; j < qs.length; j++) {
                if (!(qualitySkip[qs[j].id] > now())) {
                    return qs[j];
                }
            }
            return qs[at];
        }

        // qualityOut(): the quality playing failed; true when a lower one now plays instead.
        function qualityOut() {
            var ch = chs && chs.current();
            var failed = playingQuality;
            if (!ch || !failed || failed.url !== playedUrl) {
                return false;
            }
            qualitySkip[failed.id] = now() + QUALITY_SKIP_MS;
            var next = qualityFor(ch);
            if (!next || next.id === failed.id || qualitySkip[next.id] > now()) {
                return false;
            }
            playCurrent();
            brief(t('msg.qualityFallback', { name: ch.name, from: failed.label, to: next.label }));
            return true;
        }

        // tell(id): what this TV plays now, for the other TVs (best effort).
        function tell(id) {
            api.tune(id || 0, false).then(null, function () { /* best effort */ });
        }

        function byId(id) {
            var list = chs ? chs.list() : [];
            for (var i = 0; i < list.length; i++) {
                if (list[i].id === id) {
                    return list[i];
                }
            }
            return null;
        }

        function namesOf(watches) {
            var names = [];
            for (var i = 0; i < watches.length; i++) {
                if (names.indexOf(watches[i].tv) < 0) {
                    names.push(watches[i].tv);
                }
            }
            return names.join(', ');
        }

        // The playlist's places are used by other TVs: join their channel, take the
        // place anyway, or go back to what was on.
        function askConflict(ch, conflict, before) {
            var other = conflict[0];
            var tvs = namesOf(conflict);
            openChoice({
                title: t('conflict.title', { tv: tvs, channel: other.channel }),
                text: t('conflict.text'),
                options: [
                    { id: 'join', label: t('conflict.join', { channel: other.channel }) },
                    { id: 'force', label: t('conflict.force', { tv: tvs }) },
                    { id: 'cancel', label: t('conflict.cancel') }
                ]
            }, function (id) {
                if (id === 'join') {
                    var target = byId(other.channelId);
                    if (target && chs.byNumber(target.number)) {
                        zapFavorites = false;
                        playCurrent();
                    }
                } else if (id === 'force') {
                    playCurrent(true);
                } else {
                    lastNumber = before.last;
                    prevNumber = before.prev;
                    if (before.last !== null && chs.byNumber(before.last)) {
                        playCurrent();
                    } else {
                        say(t('msg.pickAnother'));
                    }
                }
            });
        }

        // Another TV took this one's place in the playlist: stop at once (freeing the
        // provider's connection, and no retries that would take it back), and offer to
        // follow it.
        function taken(notice) {
            var cur = chs && chs.current();
            if (!cur || cur.kind === 'camera') {
                return;
            }
            tuneSeq++;
            loadingId++;
            playingUrl = null;
            player.stop();
            ui.hideLoading();
            ui.hideShift();
            tell(0);
            openChoice({
                title: t('taken.title', { tv: notice.by, channel: notice.channel }),
                text: t('taken.text'),
                options: [
                    { id: 'follow', label: t('taken.follow', { channel: notice.channel }) },
                    { id: 'ok', label: t('taken.ok') }
                ]
            }, function (id) {
                if (id === 'follow' && notice.vodKind) {
                    followFile(notice);
                    return;
                }
                var target = id === 'follow' ? byId(notice.channelId) : null;
                if (target && chs.byNumber(target.number)) {
                    zapFavorites = false;
                    playCurrent();
                } else if (deps.homeFirst) {
                    closeStrip();
                    openHome(homeReturn); // home first: nothing plays: the home
                } else {
                    say(t('msg.stopped'));
                }
            });
        }

        // A TV this one shared the channel with changed it (the playlist has no place
        // for both): change too, and say who did. A channel this TV does not list
        // cannot be followed: stop as on a take-over.
        function followed(notice) {
            if (notice.vodKind) {
                followFile(notice); // onto a movie or episode
                return;
            }
            var cur = chs && chs.current();
            if (!cur || cur.kind === 'camera') {
                return;
            }
            var target = byId(notice.channelId);
            if (!target || !chs.byNumber(target.number)) {
                taken(notice);
                return;
            }
            if (choice) {
                choice = null;
                ui.hideChoice();
            }
            if (nav && ui.isListOpen()) {
                dismissList();
            }
            player.stop(); // let go of the old channel's connection before tuning
            zapFavorites = false;
            playCurrent();
            if (nav && ui.isListOpen()) { // pinned: it shows the new channel
                drawList();
            }
            inform(t('follow.changed', { tv: notice.by, channel: notice.channel }));
            var id = ++followMsgId;
            deps.setTimeout(function () {
                if (id === followMsgId) {
                    ui.clearNotice();
                }
            }, FOLLOW_MSG_MS);
        }

        // A TV this one shared the channel with opened a movie or episode: join it (it is
        // shared, so it takes no other place), and say who did.
        function followFile(notice) {
            if (choice) {
                choice = null;
                ui.hideChoice();
            }
            if (nav && ui.isListOpen()) {
                dismissList();
            }
            player.stop(); // let go of the channel's connection first
            var kind = notice.vodKind;
            startFile(kind, { id: notice.vodId, number: null, name: notice.channel || '' }, kind === 'movie' ? 'movies' : 'series', true);
            inform(t('follow.changed', { tv: notice.by, channel: notice.channel }));
            var id = ++followMsgId;
            deps.setTimeout(function () {
                if (id === followMsgId) {
                    ui.clearNotice();
                }
            }, FOLLOW_MSG_MS);
        }

        // Someone changed this TV's channel in the admin: close what is open, tune it (force:
        // they already agreed to take the playlist's place) and say who did.
        function remoted(notice) {
            var target = byId(notice.channelId);
            if (!target) {
                flash(t('msg.remoteMissing', { channel: notice.channel }));
                return;
            }
            if (choice) {
                choice = null;
                ui.hideChoice();
            }
            if (exitChoice !== null) {
                exitChoice = null;
                ui.hideExit();
            }
            if (nav && ui.isListOpen()) {
                dismissList();
            }
            zapFavorites = false;
            var cur = chs.current();
            if (!cur || cur.number !== target.number || cur.url !== playingUrl) {
                if (chs.byNumber(target.number)) {
                    playCurrent(!!notice.force);
                }
            }
            if (nav && ui.isListOpen()) { // pinned: it shows the new channel
                drawList();
            }
            inform(t('remote.changed', { by: notice.by, channel: notice.channel }));
            var id = ++followMsgId;
            deps.setTimeout(function () {
                if (id === followMsgId) {
                    ui.clearNotice();
                }
            }, FOLLOW_MSG_MS);
        }

        // openChoice(dialog, pick, index): a dialog on options[index] (default the first);
        // dialog.back is the id Back picks (default the last option's: cancel / OK).
        function openChoice(dialog, pick, index) {
            closeTitle();
            if (nav && ui.isListOpen() && !(shelf && shelf.shown)) { // over the home: it stays under the dialog
                dismissList();
            }
            choice = { dialog: dialog, index: index || 0, pick: pick };
            ui.showChoice(dialog, choice.index);
        }

        // Keys in a choice dialog: up/down (or left/right) move, OK picks, Back picks
        // dialog.back, else the last option (cancel / OK).
        function choiceKey(name) {
            var n = choice.dialog.options.length;
            if (name === 'ArrowUp' || name === 'ArrowLeft') {
                choice.index = (choice.index + n - 1) % n;
            } else if (name === 'ArrowDown' || name === 'ArrowRight') {
                choice.index = (choice.index + 1) % n;
            } else if (name === 'Enter' || name === 'Back') {
                var picked = name === 'Enter' ? choice.dialog.options[choice.index].id :
                    choice.dialog.back || choice.dialog.options[n - 1].id;
                var pick = choice.pick;
                choice = null;
                ui.hideChoice();
                pick(picked);
                return;
            } else {
                return;
            }
            ui.showChoice(choice.dialog, choice.index);
        }

        // --- A newer interface on the server (TVs only): offered in a dialog ---

        var UPDATE_EVERY_MS = 30 * 60 * 1000;
        var updateOffer = null;   // the newer version waiting to be offered
        var updateDeclined = '';  // "Depois" for this version: not asked again until restart
        var updateLoop = 0;

        // newer(a, b): version a is newer than b ("0.38.0" vs "0.37.1"; a suffix is ignored).
        function newer(a, b) {
            var x = String(a || '').split('-')[0].split('.');
            var y = String(b || '').split('-')[0].split('.');
            for (var i = 0; i < Math.max(x.length, y.length); i++) {
                var d = (parseInt(x[i], 10) || 0) - (parseInt(y[i], 10) || 0);
                if (d !== 0) {
                    return d > 0;
                }
            }
            return false;
        }

        // checkUpdate(): asks the server which interface it serves; a newer one is offered
        // at the next quiet moment.
        function checkUpdate() {
            if (!deps.offerUpdates || !api.appManifest) {
                return;
            }
            api.appManifest().then(function (m) {
                if (m && newer(m.version, deps.appVersion) && m.version !== updateDeclined) {
                    updateOffer = m.version;
                    offerUpdate();
                }
            }, noop);
        }

        function updateEvery(id) {
            deps.setTimeout(function () {
                if (id === updateLoop) {
                    checkUpdate();
                    updateEvery(id);
                }
            }, UPDATE_EVERY_MS);
        }

        // offerUpdate(): the dialog, when the TV is quiet: no movie or episode (playing or
        // paused), no menu, page or other dialog open.
        // offerUpdate(asked): the newer interface, at a quiet moment (no movie, page, list or
        // dialog); asked (Verificar atualização on Sobre): at once, over what plays.
        function offerUpdate(asked) {
            if (!updateOffer || choice || exitChoice !== null) {
                return;
            }
            // A quiet moment: nothing playing, no page, and no list (the home, with nothing over
            // it, is one).
            if (!asked && (file || page || pinOpen || trailer || person || (nav && ui.isListOpen() && !(shelf && shelf.shown)))) {
                return;
            }
            var v = updateOffer;
            updateOffer = null;
            openChoice({ title: t('update.title', { version: v }), text: t('update.text'), back: 'later',
                options: [{ id: 'now', label: t('update.now') }, { id: 'later', label: t('update.later') }] }, function (id) {
                if (id === 'now') {
                    deps.reload();
                } else {
                    updateDeclined = v;
                }
            });
        }

        function handleNotice(n) {
            if (n.endPreview) { // another TV's viewing needs this preview's place
                if (preview && preview.live) {
                    stopPreview();
                } else {
                    api.tune(0, false, 0, true).then(null, noop); // already stopped: say it again
                }
                return;
            }
            if (n.moved) {
                fileMoved(n); // someone jumped on the shared movie this TV plays
            } else if (n.remote) {
                remoted(n);
            } else if (n.follow) {
                followed(n);
            } else {
                taken(n);
            }
        }

        // Long-poll loop: reload the list as soon as the server's version changes.
        function watch(id, since) {
            if (id !== watchId) {
                return;
            }
            if (since === null) { // the first ask after start: the interface too, then half-hourly
                checkUpdate();
                updateEvery(++updateLoop);
            }
            api.changes(since === null ? '0' : since).then(function (r) {
                if (id !== watchId) {
                    return;
                }
                var v = r.version;
                if (r.notice) {
                    handleNotice(r.notice);
                }
                if (since !== null && v !== since) {
                    load(false, true);
                    checkUpdate(); // a deploy restarts the server: maybe a new interface
                }
                deps.setTimeout(function () { watch(id, v); }, 0);
            }, function (e) {
                if (id !== watchId) {
                    return;
                }
                if (e && e.code === 'unpaired') {
                    pair();
                    return;
                }
                deps.setTimeout(function () { watch(id, since); }, RETRY_WATCH_MS);
            });
        }

        // A browser (the web player) is linked by the page, never with a code: when its
        // token is gone or revoked it stops and says how to link it again.
        function unlinked() {
            watchId++;
            pairingId++;
            chs = null;
            playingUrl = null;
            player.stop();
            ui.hideLoading();
            say(t('msg.unlinked'));
        }

        function pair() {
            if (deps.linkOnly) {
                unlinked();
                return;
            }
            watchId++; // a revoked or re-pairing TV stops watching
            var id = ++pairingId;
            chs = null;
            playingUrl = null;
            player.stop();
            ui.hideLoading();
            api.pair(deps.label).then(function (p) {
                if (id !== pairingId) {
                    return;
                }
                ui.showPairing(p.code, p.qr);
                deps.setTimeout(function () { poll(id, p.code); }, POLL_MS);
            }, function () {
                say(t('msg.offline'));
                deps.setTimeout(function () { if (id === pairingId) { pair(); } }, RETRY_LOAD_MS);
            });
        }

        function poll(id, code) {
            if (id !== pairingId) {
                return;
            }
            api.pollPair(code).then(function (token) {
                if (id !== pairingId) {
                    return;
                }
                if (token) {
                    ui.hidePairing();
                    load(true);
                } else {
                    deps.setTimeout(function () { poll(id, code); }, POLL_MS);
                }
            }, function (e) {
                if (id !== pairingId) {
                    return;
                }
                if (e && e.code === 'expired') {
                    pair();
                } else {
                    deps.setTimeout(function () { poll(id, code); }, POLL_MS);
                }
            });
        }

        // load(first): fetch the list; the first load plays, later ones replay only
        // when the current channel's URL changed.
        function load(first, changed) {
            return api.channels().then(function (list) {
                if (changed) {
                    // The server's list changed (what this TV may see, among others): the
                    // movies and series are asked again next time they are opened.
                    catalog = { movie: null, series: null };
                }
                if (chs) {
                    chs.load(list);
                } else {
                    chs = deps.channels.create(list, deps.storage);
                }
                loadVodFavs();
                forgetTabs(); // the tabs' rows come from the list: built again when shown
                // An open list shows the fresh channels (favorites included), on the same one.
                if (nav && ui.isListOpen()) {
                    nav.reload(itemsFor());
                    drawList();
                }
                if (!list.length) {
                    player.stop();
                    playingUrl = null;
                    say(t('msg.empty'));
                    return;
                }
                // The web player opened from "Watch here" (TVs page) starts on that TV's channel.
                var startMissing = false;
                if (first && startPending) {
                    startPending = false;
                    var want = byId(deps.startChannelId);
                    startMissing = !(want && chs.byNumber(want.number));
                }
                var cur = chs.current();
                if (first && deps.homeFirst && !deps.startChannelId) {
                    cur = null; // home first: the home, nothing plays until something is picked
                    openHome(null, true); // the first focus in the bar, the kept place under it
                } else if (first && !deps.startChannelId && resumeFile()) {
                    cur = null; // the movie or episode that was playing goes on instead
                } else if ((file || trailer || fileComing || fileBack) && !first) {
                    cur = null; // a movie, episode or trailer plays (or is coming back, or just ended): no channel over it
                } else if (deps.homeFirst && !first && !playingUrl) {
                    cur = null; // home first: nothing was playing (the home is up): a reload starts nothing
                } else if (first || !cur || cur.url !== playingUrl) {
                    playCurrent();
                }
                if (startMissing) {
                    flash(t('msg.startGone'));
                }
                if (first) {
                    watch(++watchId, null);
                }
                keepOpen();
                report();
                if (first) {
                    announceUpdate();
                }
            }, function (e) {
                if (e && e.code === 'unpaired') {
                    pair();
                    return;
                }
                say(t('msg.offline'));
                deps.setTimeout(function () { load(first); }, RETRY_LOAD_MS);
            });
        }

        // Tells the server what this TV is (app version, model, network) once per start,
        // for the TVs page; a report that fails goes again on the next load.
        function report() {
            if (reported || !deps.device || !api.device) {
                return;
            }
            var d = deps.device() || {};
            if (deps.appVersion) {
                d.app = deps.appVersion;
            }
            reported = true;
            api.device(d).then(null, function () { reported = false; });
            if (api.log) {
                api.log('app ' + (deps.appVersion || '?') + ' started', 'info').then(null, function () {});
            }
        }

        // Cameras have their own list (Câmeras) and their own zapping: on a camera, CH+/CH-
        // step through the cameras; on a channel, they skip them.
        function isCamera(c) { return !!c && c.kind === 'camera'; }
        function isRadio(c) { return !!c && !!c.radio; }
        // A TV channel: neither a camera nor a radio (those have their own lists).
        function isTvChannel(c) { return !!c && !isCamera(c) && !isRadio(c); }
        // Zapping stays in the playing channel's kind: cameras, radios or TV channels.
        function sameKind() {
            var cur = chs.current();
            return isCamera(cur) ? isCamera : isRadio(cur) ? isRadio : isTvChannel;
        }

        // The favorite after (delta 1) or before (-1) the playing channel, wrapping; null
        // when there are none.
        function nextFavorite(delta) {
            var favs = chs.list().filter(function (c) { return c.favorite; });
            if (!favs.length) {
                return null;
            }
            var cur = chs.current();
            var at = -1;
            for (var i = 0; cur && i < favs.length; i++) {
                if (favs[i].number === cur.number) {
                    at = i;
                }
            }
            if (at < 0) {
                return favs[delta > 0 ? 0 : favs.length - 1];
            }
            return favs[(at + delta + favs.length) % favs.length];
        }

        function step(delta) {
            if (!chs) {
                return;
            }
            var fav = zapFavorites ? nextFavorite(delta) : null;
            if (fav) {
                if (chs.byNumber(fav.number)) {
                    playCurrent();
                }
                return;
            }
            var keep = sameKind();
            var ch = delta > 0 ? chs.next(keep) : chs.prev(keep);
            if (ch) {
                playCurrent();
            }
        }

        // The rows that fit the list's column, measured by the ui (the web player, whose
        // canvas changes size; it leaves room for the search box when shown); null on the
        // TVs, and while the list is not on screen.
        function fitRows() {
            return ui.fitRows ? ui.fitRows() : null;
        }

        // Rows each column of the list shows (fewer while the search box is open).
        function listRows() {
            return fitRows() || (searching ? LIST_ROWS - 2 : LIST_ROWS);
        }

        // again: the redraw once the list is on screen and can be measured.
        function drawList(again) {
            var cur = chs && chs.current();
            var rows = listRows();
            var vod = isVod(mode);
            // What plays is marked: the channel, unless a movie or episode plays (its row is,
            // from itemsFor).
            var view = nav.view(rows, vod || file ? null : cur ? cur.number : null);
            // A movie or series row (Buscar), or an actor: details in the panel, no guide.
            var onTitle = vod || !!(view.current && (view.current.vod || view.current.actor));
            for (var w = 0; w < view.channels.items.length; w++) {
                // Outras TVs: each row already names its TV (from itemsFor).
                if (mode !== 'tvs' && !vod && !view.channels.items[w].vod) {
                    view.channels.items[w].watch = watching[view.channels.items[w].id] || '';
                    view.channels.items[w].idle = '';
                }
            }
            view.mode = mode;
            view.query = query;
            view.guide = onTitle ? null : guide;
            view.details = onTitle ? details : null;
            view.loading = ((mode === 'movies' || mode === 'series') && !catalog[vodKind(mode)]) || (mode === 'actors' && !actors);
            view.empty = mode === 'actors' && actors ? actorsEmpty() : undefined;
            view.episodesOf = mode === 'episodes' && episodes ? episodes.series.name : '';
            view.newsDays = news && news.days || 0;
            shownView = view;
            ui.showList(view);
            var fit = fitRows();
            if (!again && fit && fit !== rows) {
                drawList(true);
            }
        }

        // The list closes for the viewer (idle, Back, a tap on the video, OK on the playing
        // channel, a dialog or a channel change from elsewhere), unless it is pinned.
        function dismissList() {
            if (!pinned) {
                closeList();
            }
        }

        // A pinned list opens as soon as there are channels to show.
        function keepOpen() {
            if (pinned && chs && chs.list().length && !(nav && ui.isListOpen())) {
                openList();
            }
        }

        // pinList(on): the web player turned to portrait (on) or landscape (off); an open
        // list redraws with the rows that fit now.
        function pinList(on) {
            pinned = !!on && !deps.homeFirst; // home first: the phone has the home, no list pinned under the video
            if (nav && ui.isListOpen()) {
                if (pinned) {
                    idleId++;
                } else {
                    armIdle();
                }
                drawList();
                return;
            }
            keepOpen();
        }

        // The channels the list shows in the current mode.
        // itemsFor(): the rows of the current mode, movies and series marked when starred.
        function itemsFor() {
            var rows = modeRows();
            for (var i = 0; i < rows.length; i++) {
                if (rows[i].vod === 'movie' || rows[i].vod === 'series') {
                    rows[i].name = Vod.listName(rows[i].name); // no "(2018)" in the menu
                    rows[i].favorite = !!vodFav(rows[i].vod, rows[i].id);
                    rows[i].playingNow = !!file && (rows[i].vod === 'movie' ? file.kind === 'movie' && file.id === rows[i].id :
                        file.kind === 'episode' && file.series === rows[i].id);
                }
            }
            return rows;
        }

        function vodFav(kind, id) {
            var list = vodFavs[kind] || [];
            for (var i = 0; i < list.length; i++) {
                if (list[i].id === id) {
                    return list[i];
                }
            }
            return null;
        }

        // Favoritos: the starred channels; with starred movies or series too, grouped
        // Canais, Filmes, Séries (numbers apart from the channels').
        function favoriteRows(list) {
            var chans = list.filter(function (c) { return c.favorite; });
            if (!vodFavs.movie.length && !vodFavs.series.length) {
                return chans;
            }
            var rows = [];
            for (var c = 0; c < chans.length; c++) {
                var row = {};
                for (var k in chans[c]) {
                    if (chans[c].hasOwnProperty(k)) {
                        row[k] = chans[c][k];
                    }
                }
                row.group = t('list.channelsGroup');
                rows.push(row);
            }
            var kinds = [['movie', t('list.movies')], ['series', t('list.series')]];
            for (var n = 0; n < kinds.length; n++) {
                var titles = vodFavs[kinds[n][0]];
                for (var i = 0; i < titles.length; i++) {
                    rows.push({ id: titles[i].id, number: 4000000 + rows.length, name: titles[i].name, logo: titles[i].logo || '',
                        group: kinds[n][1], vod: kinds[n][0], progress: titles[i].progress || 0 });
                }
            }
            return rows;
        }

        // loadVodFavs(): the starred movies and series, again with every channel list.
        function loadVodFavs() {
            if (!api.vodFavorites) {
                return;
            }
            api.vodFavorites().then(function (r) {
                vodFavs = { movie: (r && r.movies) || [], series: (r && r.series) || [] };
                if (nav && ui.isListOpen()) {
                    nav.reload(itemsFor());
                    drawList();
                }
            }, noop);
        }

        function modeRows() {
            if (mode === 'actors') {
                return (actors && actors.rows) || [];
            }
            if (mode === 'movies' || mode === 'series') {
                return catalog[vodKind(mode)] || [];
            }
            if (mode === 'episodes') {
                return episodes ? episodes.items : [];
            }
            var list = chs.list();
            if (mode === 'favorites') {
                return favoriteRows(list);
            }
            if (mode === 'cameras') {
                return list.filter(isCamera);
            }
            if (mode === 'radios') {
                return list.filter(isRadio);
            }
            if (mode === 'recent') {
                var recent = [];
                for (var r = 0; r < recentIds.length; r++) {
                    var entry = typeof recentIds[r] === 'object' ? recentIds[r] : { id: recentIds[r] };
                    if (entry.vod) { // a movie or series: a row of its own (numbers apart from the channels')
                        recent.push({ id: entry.id, number: 2000000 + r, name: entry.name, logo: entry.logo || '',
                            group: t('list.recent'), vod: entry.vod, progress: entry.progress || 0 });
                        continue;
                    }
                    var rc = byId(entry.id);
                    if (rc) {
                        recent.push(rc);
                    }
                }
                return recent;
            }
            if (mode === 'news') {
                return newsRows();
            }
            if (mode === 'tvs') {
                // One row per other TV: the channel it plays, or played last when off, tagged
                // with the TV's name; a TV with no channel (or one this TV lacks) has no row.
                var rows = [];
                for (var o = 0; o < others.length; o++) {
                    var v = others[o].vod; // a movie or series (a movie or an episode playing)
                    var ch = v ? { id: v.id, number: 2500000 + o, name: Vod.listName(v.name), logo: v.logo || '', vod: v.kind, title: v.name } :
                        others[o].channelId ? byId(others[o].channelId) : null;
                    if (!ch) {
                        continue;
                    }
                    var row = {};
                    for (var k in ch) {
                        if (ch.hasOwnProperty(k)) {
                            row[k] = ch[k];
                        }
                    }
                    var playing = others[o].playing !== false;
                    row.watch = playing ? others[o].tv : '';
                    row.idle = playing ? '' : others[o].tv;
                    rows.push(row);
                }
                return rows;
            }
            if (mode === 'search') {
                var q = fold(query);
                var hits = list.filter(function (c) { return fold(c.name).indexOf(q) >= 0; });
                return found && found.query === query ? hits.concat(found.rows) : hits;
            }
            return list.filter(isTvChannel); // Todos os canais: cameras and radios have their own lists
        }

        // New contents for the open list, on `prefer` (a channel number) when it is in
        // them, else on the playing channel.
        function rebuild(prefer) {
            var items = itemsFor();
            var cur = isVod(mode) ? null : chs.current(); // catalog rows are no channels
            var at = -1;
            for (var i = 0; i < items.length; i++) {
                if (items[i].number === prefer) {
                    at = i;
                    break;
                }
                if (at < 0 && cur && items[i].number === cur.number) {
                    at = i;
                }
            }
            var menuAt = nav ? nav.menuIndex() : 0;
            var grouped = mode === 'favorites' && (vodFavs.movie.length || vodFavs.series.length);
            var flat = mode === 'favorites' && !grouped ? t('list.favorites') : mode === 'recent' ? t('list.recent') :
                mode === 'cameras' ? t('list.cameras') : mode === 'radios' ? t('list.radios') : mode === 'tvs' ? t('list.tvs') : null;
            nav = deps.listNav.create(items, at, { flat: flat, noStar: mode === 'episodes' || mode === 'actors' });
            nav.setMenu(menuAt);
            updateGuide(true);
        }

        // Opens the two-column list on the playing channel at once, then redraws it
        // with the server's latest list.
        // Stream stats in the corner, refreshed while the list stays open.
        // The clock: the server's time (corrected for the TV's own clock being off) in the
        // server's time zone; the TV's own until the server has answered.
        var clockSkew = 0;     // server time − TV time, ms
        var clockOffset = null; // the server zone's UTC offset, s
        function clockNow() {
            var t = now() + clockSkew;
            if (clockOffset === null) {
                return new Date(t);
            }
            // A Date whose local fields read as the server's local time.
            var shifted = new Date(t + clockOffset * 1000);
            return new Date(shifted.getUTCFullYear(), shifted.getUTCMonth(), shifted.getUTCDate(),
                shifted.getUTCHours(), shifted.getUTCMinutes(), shifted.getUTCSeconds());
        }

        function statsLoop(id) {
            if (id !== statsId) {
                return;
            }
            ui.showClock(clockNow());
            ui.showStats(player.stats());
            deps.setTimeout(function () { statsLoop(id); }, STATS_MS);
        }

        // Versions and the admin QR: the last known ones at once, then the server's.
        function showInfo() {
            ui.showInfo(info);
            var asked = now();
            api.info().then(function (i) {
                info = { appVersion: info.appVersion, serverVersion: i.serverVersion || null,
                    adminUrl: i.adminUrl || null, adminQr: i.adminQr || null, tmdb: !!i.tmdb,
                    tvName: i.tvName || '', subtitles: !!i.subtitles };
                if (typeof i.time === 'number') {
                    // The answer left the server about half-way through the request.
                    clockSkew = i.time - Math.round((asked + now()) / 2);
                    clockOffset = typeof i.utcOffset === 'number' ? i.utcOffset : null;
                    if (nav) {
                        ui.showClock(clockNow());
                    }
                }
                if (nav) {
                    ui.showInfo(info);
                }
                if (about) {
                    drawAbout();
                }
            }, function () { /* keep what we have */ });
        }

        function armIdle() {
            var id = ++idleId;
            if (pinned || fileBack || (shelf && shelf.shown)) { // after a file ended nothing is behind the list: it stays;
                return; // the home is up: the list under it stays
            }
            deps.setTimeout(function () {
                if (id === idleId && nav && !searching && !pinned && !fileBack) {
                    closeList();
                }
            }, LIST_IDLE_MS);
        }

        // Shows another list (favorites / every channel) on the channel it was left on;
        // stayInMenu keeps the cursor in the menu (the item was only hovered).
        function switchMode(next, stayInMenu) {
            var cur = nav.view(1).current;
            if (cur) {
                remembered[mode] = cur.number;
            }
            mode = next;
            query = '';
            rebuild(remembered[next]);
            if (stayInMenu) {
                nav.focusMenu();
            }
            drawList();
            if (next === 'tvs') {
                othersLoop(++othersId);
            }
            if (next === 'recent') {
                loadRecent();
            }
            if (next === 'news') {
                loadNews();
            }
            if ((next === 'movies' || next === 'series') && !catalog[vodKind(next)]) {
                loadCatalog(vodKind(next));
            }
            if (next === 'actors') {
                loadActors();
            }
        }

        // Recentes: the server keeps what this TV played; asked each time the list is shown.
        function loadRecent() {
            if (!api.recent) {
                return;
            }
            api.recent().then(function (ids) {
                recentIds = ids || [];
                if (nav && ui.isListOpen() && mode === 'recent') {
                    nav.reload(itemsFor());
                    updateGuide(false);
                    drawList();
                }
            }, function () { /* keep what we have */ });
        }

        // Novidades: what reached the playlists lately, asked each time it is shown; when the
        // server cannot say, the list stays empty.
        function loadNews() {
            if (!api.news) {
                return;
            }
            api.news().then(function (d) {
                news = d || null;
                if (nav && ui.isListOpen() && mode === 'news') {
                    nav.reload(itemsFor());
                    updateGuide(false);
                    drawList();
                }
            }, function () { /* nothing to show */ });
        }

        // newsRows(): Novidades' rows: first a timeline, one group per day (the TV's local
        // days, newest first, "Hoje · 4"), each with what arrived that day, by name and
        // saying what it is; then the type groups Canais, Rádios, Filmes, Séries, by name:
        // channels as in their lists (this TV's only), movies and series as catalog rows (a
        // series tells whether it is new or has new episodes).
        function newsRows() {
            if (!news) {
                return [];
            }
            var types = newsTypeRows();
            return newsDayRows().concat(types);
        }

        // newsDayRows(): the timeline part of Novidades (undated items are left out).
        function newsDayRows() {
            var items = []; // {at: ms, row}
            var chIds = news.channels || [];
            var chAt = news.channelAdded || {};
            for (var i = 0; i < chIds.length; i++) {
                var ch = byId(chIds[i]);
                if (!ch || !(chAt[chIds[i]] > 0)) {
                    continue;
                }
                var row = {};
                for (var k in ch) {
                    if (ch.hasOwnProperty(k)) {
                        row[k] = ch[k];
                    }
                }
                row.title = ch.name;
                row.name = ch.name + ' \u00B7 ' + t(isRadio(ch) ? 'news.kind.radio' : 'news.kind.channel');
                items.push({ at: chAt[chIds[i]] * 1000, row: row });
            }
            (news.movies || []).forEach(function (m) {
                if (m.added > 0) {
                    items.push({ at: m.added * 1000, row: { id: m.id, name: m.name + ' \u00B7 ' + t('news.kind.movie'), title: m.name,
                        logo: m.logo || '', vod: 'movie', progress: m.progress || 0 } });
                }
            });
            (news.series || []).forEach(function (sr) {
                if (sr.added > 0) {
                    items.push({ at: sr.added * 1000, row: { id: sr.id, name: sr.name + ' \u00B7 ' + seriesNote(sr), title: sr.name,
                        logo: sr.logo || '', vod: 'series', progress: sr.progress || 0 } });
                }
            });
            // Newest day first; inside a day by name (the user's choice).
            var dayOf = function (at) {
                var d = new Date(at);
                return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
            };
            items.sort(function (a, b) {
                var da = dayOf(a.at);
                var db = dayOf(b.at);
                if (da !== db) {
                    return db - da;
                }
                var x = fold(a.row.title);
                var y = fold(b.row.title);
                return x < y ? -1 : x > y ? 1 : 0;
            });
            // Each day's label with its count: the rows know their day first, then the count.
            var counts = {};
            var keys = items.map(function (it) {
                var d = new Date(it.at);
                var key = d.getFullYear() + '-' + d.getMonth() + '-' + d.getDate();
                counts[key] = (counts[key] || 0) + 1;
                return key;
            });
            var rows = [];
            for (var j = 0; j < items.length; j++) {
                var r = items[j].row;
                r.group = t('news.dayCount', { day: dayLabel(new Date(items[j].at)), n: counts[keys[j]] });
                if (r.vod) {
                    r.number = 4000000 + j;
                }
                rows.push(r);
            }
            return rows;
        }

        // dayLabel(d): "Hoje", "Ontem", else the weekday and date ("ter 08/12").
        function dayLabel(d) {
            var today = new Date(now());
            var start = function (x) { return new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime(); };
            var days = Math.round((start(today) - start(d)) / 86400000);
            if (days === 0) {
                return t('news.today');
            }
            if (days === 1) {
                return t('news.yesterday');
            }
            var pad = function (n) { return (n < 10 ? '0' : '') + n; };
            return t('news.day', { wd: t('news.weekdays').split(',')[d.getDay()], d: pad(d.getDate()), m: pad(d.getMonth() + 1) });
        }

        // seriesNote(sr): "Novos episódios · T2 E5" or "Nova série".
        function seriesNote(sr) {
            return sr.newEpisodes > 0 && sr.latest ? t('news.newEpisodes', { s: sr.latest.season, e: sr.latest.episode }) :
                t('news.newSeries');
        }

        // newsTypeRows(): Novidades' type groups (Canais, Rádios, Filmes, Séries), by name.
        function newsTypeRows() {
            if (!news) {
                return [];
            }
            var tvRows = [];
            var radioRows = [];
            var ids = news.channels || [];
            for (var i = 0; i < ids.length; i++) {
                var ch = byId(ids[i]);
                if (!ch) {
                    continue;
                }
                var row = {};
                for (var k in ch) {
                    if (ch.hasOwnProperty(k)) {
                        row[k] = ch[k];
                    }
                }
                row.group = isRadio(ch) ? t('list.radios') : t('list.channelsGroup');
                (isRadio(ch) ? radioRows : tvRows).push(row);
            }
            // Each type by name (the user's choice), not by when it arrived.
            var byName = function (a, b) {
                var x = fold(a.title || a.name);
                var y = fold(b.title || b.name);
                return x < y ? -1 : x > y ? 1 : 0;
            };
            tvRows.sort(byName);
            radioRows.sort(byName);
            var rows = tvRows.concat(radioRows);
            var movies = (news.movies || []).slice().sort(byName);
            for (var m = 0; m < movies.length; m++) {
                rows.push({ id: movies[m].id, number: 3000000 + rows.length, name: movies[m].name, logo: movies[m].logo || '',
                    group: t('list.movies'), vod: 'movie', progress: movies[m].progress || 0 });
            }
            var series = (news.series || []).slice().sort(byName);
            for (var s = 0; s < series.length; s++) {
                var sr = series[s];
                var note = seriesNote(sr);
                rows.push({ id: sr.id, number: 3000000 + rows.length, name: sr.name + ' \u00B7 ' + note, title: sr.name,
                    logo: sr.logo || '', group: t('list.series'), vod: 'series', progress: sr.progress || 0 });
            }
            return rows;
        }

        // While Outras TVs is shown, what the other TVs play is asked again every few seconds.
        function othersLoop(id) {
            loadWatching();
            deps.setTimeout(function () {
                if (id === othersId && ((nav && mode === 'tvs') || (shelf && shelf.tab === 'tvs'))) {
                    othersLoop(id);
                }
            }, OTHERS_MS);
        }

        // Opens the list where the picture is: Câmeras on a camera, else Todos os canais.
        function openList() {
            ui.hidePauseInfo(); // back when the list closes over a still paused file
            mode = isCamera(chs.current()) ? 'cameras' : isRadio(chs.current()) ? 'radios' : 'all';
            query = '';
            remembered = {};
            nav = null;
            rebuild();
            drawList();
            armIdle();
            showInfo();
            statsLoop(++statsId);
            load(false);
            loadWatching();
        }

        // Which channels the other TVs play, tagged in the list.
        function loadWatching() {
            if (!api.watching) {
                return;
            }
            // Every other TV (older servers: only the ones playing, from /watching).
            var ask = api.others ? api.others() : api.watching();
            ask.then(function (list) {
                others = list || [];
                refreshTab('tvs');
                var map = {}; // the "watching" tags: only TVs playing now
                for (var i = 0; i < others.length; i++) {
                    var o = others[i];
                    if (o.channelId && o.playing !== false) {
                        map[o.channelId] = map[o.channelId] ? map[o.channelId] + ', ' + o.tv : o.tv;
                    }
                }
                watching = map;
                if (nav && ui.isListOpen()) {
                    if (mode === 'tvs') {
                        nav.reload(itemsFor());
                        updateGuide(false);
                    }
                    drawList();
                }
            }, function () { /* no tags */ });
        }

        function closeList() {
            hideShelf();
            nav = null;
            remembered = {};
            idleId++;
            guide = null;
            guideSeq++;
            if (searching) {
                searching = false;
                ui.hideSearch();
            }
            statsId++;
            closeTitle();
            ui.hideList();
            deps.setTimeout(offerUpdate, 0); // a quiet moment, unless a file starts at once
            if (file && file.paused) {
                showBar(); // paused: the timeline stays up
                if (file.pauseInfo) {
                    drawPauseInfo(file);
                }
            }
        }

        // Keys while the list is open: up/down move in the focused column, right/left
        // switch between the channels and the groups, Enter tunes (or, on a group,
        // goes back to its channels), Back closes.
        function listKey(name) {
            if (name === 'ArrowUp' || name === 'ArrowDown') {
                if (name === 'ArrowUp') {
                    nav.up();
                } else {
                    nav.down();
                }
                if (hoverMenu()) {
                    return;
                }
            } else if (name === 'ArrowRight') {
                nav.right();
            } else if (name === 'ArrowLeft') {
                nav.left();
            } else if (name === 'Enter') {
                // A new channel tunes and keeps the list open; the one already playing closes it.
                var picked = nav.enter();
                if (picked && picked.type === 'menu') {
                    menu(picked.id);
                    return;
                }
                if (picked && picked.type === 'star') {
                    star(picked.item);
                    return;
                }
                if (picked && picked.type === 'quality') {
                    pickCopy(picked.item);
                    return;
                }
                if (picked && picked.type === 'channel' && picked.item.actor) {
                    idleId++; // the list under the actor's page stays
                    openPerson(picked.item.id, 'list');
                    return;
                }
                if (picked && picked.type === 'channel' && (isVod(mode) || picked.item.vod)) {
                    vodPick(picked.item);
                    return;
                }
                if (picked && picked.type === 'channel') {
                    var cur = chs.current();
                    if (cur && picked.item.number === cur.number && cur.url === playingUrl) {
                        // OK on the channel playing: its qualities when it has several (like
                        // ↓ for a movie's subtitles), else the list closes.
                        if (cur.copies && cur.copies.length > 1) {
                            pickCopy(picked.item);
                            return;
                        }
                        dismissList();
                        return;
                    }
                    zapFavorites = mode === 'favorites';
                    if (chs.byNumber(picked.item.number)) {
                        playCurrent();
                    }
                }
            } else if (name === 'Back') {
                if (mode === 'episodes') {
                    leaveEpisodes();
                    return;
                }
                if (backTwice || fileBack) { // Back twice in a row (the first opened the menu), or
                    // nothing behind the list (a file ended): leave the app?
                    exitChoice = 'no';
                    ui.showExit(exitChoice);
                    return;
                }
                dismissList(); // a later Back closes the menu again
                return;
            } else {
                return;
            }
            updateGuide(false);
            drawList();
        }

        // A menu item under the cursor (Favoritos / Recentes / Outras TVs / Todos os canais) shows its
        // list at once; true when it did (and drew it).
        function hoverMenu() {
            var view = nav.view(1);
            if (view.focus !== 'menu') {
                return false;
            }
            var hovered = view.menu.items.filter(function (m) { return m.selected; })[0].id;
            if ((LIST_MODES.indexOf(hovered) >= 0 || hovered === 'all') &&
                hovered !== mode) {
                switchMode(hovered, true);
                return true;
            }
            return false;
        }

        // The LG Magic Remote's pointer: target is what it is on ('menu', 'channels', 'star', 'quality',
        // 'groups' with the row shown on screen; 'choice' with the option; 'exit-yes',
        // 'exit-no'; 'screen' anywhere else). Hovering moves the cursor there; a click is OK.
        function point(target, index, click) {
            if (!chs) {
                return;
            }
            // The pointer moves the cursor (another card: the preview stops after, previewCheck);
            // a click on the preview's card opens its page over it.
            if (target === 'strip-action' && strip && !choice && !pinOpen && exitChoice === null) {
                if (index >= 0 && index < stripActions().length) { // a button over the channel strip
                    strip.focus = 'actions';
                    strip.action = index;
                    drawStrip();
                    if (click) {
                        stripActionKey('Enter');
                    }
                }
                return;
            }
            if (shelf && shelf.shown && !pinOpen && !choice && exitChoice === null) { // Em alta: a poster (index: its row × 100000 + its place)
                if (target === 'home-tab' && index >= 0 && index < Home.TABS.length) {
                    var fromTab = shelf.tab;
                    shelf.bar = true;
                    shelf.tab = Home.TABS[index];
                    if (fromTab !== shelf.tab) {
                        showTab(fromTab, shelf.tab); // the tab's screen, not only its name
                    }
                    drawShelf();
                    if (click) {
                        openTab(shelf.tab);
                    }
                    return;
                }
                if (target === 'about-check' && shelf.tab === 'info') {
                    shelf.bar = false;
                    drawShelf();
                    if (click) {
                        aboutCheck();
                    }
                    return;
                }
                if (target === 'shelf' && !shelf.loading) {
                    var sr = Math.floor(index / 100000);
                    var srow = shelf.rows[sr];
                    var sc = srow ? index % 100000 : -1;
                    if (srow && sc < srow.items.length) {
                        moveShelf(sr, sc);
                        if (click) {
                            openShelfItem(shelfItem());
                        }
                    }
                }
                return;
            }
            if (pinOpen) { // the PIN pad: hovering a key puts the cursor there, a click types it
                if (target === 'pin' && index >= 0 && index < PIN_PAD.length && !pinOpen.busy) {
                    pinOpen.at = index;
                    drawPin();
                    if (click) {
                        pinKey('Enter');
                    }
                }
                return;
            }
            if (choice) {
                if (target !== 'choice' || index < 0 || index >= choice.dialog.options.length) {
                    return;
                }
                choice.index = index;
                ui.showChoice(choice.dialog, index);
                if (click) {
                    choiceKey('Enter');
                }
                return;
            }
            if (target === 'skip') { // a click on Pular abertura / … / Próximo episódio
                if (click && file && skipShown) {
                    doSkip(skipShown);
                }
                return;
            }
            if (target === 'cast-more') { // the cast's ‹ / › (no dialog over them)
                if (click && !person) {
                    slideCast(index);
                }
                return;
            }
            if (person) {
                if (target === 'person-credit' && index >= 0 && person.top + index < person.data.credits.length) {
                    person.at = person.top + index;
                    drawActor();
                    if (click) {
                        personKey('Enter');
                    }
                }
                return;
            }
            if (exitChoice !== null) {
                if (target !== 'exit-yes' && target !== 'exit-no') {
                    return;
                }
                exitChoice = target === 'exit-yes' ? 'yes' : 'no';
                ui.showExit(exitChoice);
                if (click) {
                    exitKey('Enter');
                }
                return;
            }
            if (page && page.mode === 'episodes') {
                pointEpisodes(target, index, click);
                return;
            }
            if (page) {
                if (target === 'title' && index >= 0 && index < page.buttons.length) {
                    page.index = index;
                    drawTitle();
                    if (click) {
                        titleKey('Enter');
                    }
                }
                return;
            }
            var open = nav && ui.isListOpen();
            if (target === 'screen' && click && file && !open) {
                fileKey('Enter'); // a tap on the movie or episode pauses or resumes it
                return;
            }
            if (target === 'screen' && !click && file && !open) {
                showBar(); // the pointer moves over the picture: where it is
                return;
            }
            if (target === 'screen' && deps.homeFirst && !open) {
                if (click && strip) {
                    closeStrip();
                } else if (click && playingUrl && !file) {
                    openStrip(); // a tap on a channel's picture: the channel strip
                } else if (click && !playingUrl && !file && !(shelf && shelf.shown)) {
                    openHome(homeReturn); // nothing on screen: the home
                }
                return;
            }
            if (target === 'screen') {
                if (click) {
                    if (open && !fileBack) { // after a file ended nothing is behind the list
                        dismissList();
                    } else if (open) {
                        return;
                    } else {
                        openList();
                    }
                }
                return;
            }
            if (!open || !shownView) {
                return;
            }
            var row = target === 'channels' || target === 'star' || target === 'quality';
            var at = row ? shownView.channels.start + index :
                target === 'groups' ? shownView.groups.start + index : index;
            var start = row ? shownView.channels.start :
                target === 'groups' ? shownView.groups.start : null;
            if (!nav.focusAt(target, at, start)) {
                return;
            }
            armIdle();
            if (click) {
                listKey('Enter');
                return;
            }
            if (target === 'menu' && hoverMenu()) {
                return;
            }
            updateGuide(false);
            drawList();
        }

        // The pointer's wheel scrolls the open list under the pointer (and never zaps with
        // it closed); hovering never scrolls.
        function wheel(delta) {
            if (about && delta) { // Sobre: the release notes
                ui.scrollAboutNotes(delta > 0 ? 1 : -1);
                return;
            }
            if (!chs || choice || exitChoice !== null || page || !(nav && ui.isListOpen()) || !delta) {
                return;
            }
            armIdle();
            nav.scroll(delta, listRows());
            updateGuide(false);
            drawList();
        }

        // The guide of the highlighted channel for the left column: a kept answer at
        // once, else asked when the cursor rests (immediate: ask now).
        function updateGuide(immediate) {
            var row = nav.view(1).current;
            if (row && row.actor) {
                guide = null; // an actor: their photo and titles, no guide
                guideSeq++;
                detailsSeq++;
                details = actorDetails(row);
                return;
            }
            if (isVod(mode) || (row && row.vod)) {
                updateDetails(immediate);
                return;
            }
            var cur = nav.view(1).current;
            var id = ++guideSeq;
            if (!cur) {
                guide = null;
                return;
            }
            guide = { name: cur.name, number: cur.number, loading: false, failed: false, programmes: [] };
            if (cur.id == null) {
                return;
            }
            var kept = guideCache[cur.id];
            if (kept && now() - kept.at < GUIDE_KEEP_MS) {
                guide.programmes = kept.programmes;
                return;
            }
            guide.loading = true;
            var shown = guide;
            var ask = function () {
                if (id !== guideSeq) {
                    return;
                }
                api.epg(cur.id).then(function (list) {
                    guideCache[cur.id] = { at: now(), programmes: list || [] };
                    if (id === guideSeq && nav) {
                        shown.loading = false;
                        shown.programmes = list || [];
                        drawList();
                    }
                }, function () {
                    if (id === guideSeq && nav) {
                        shown.loading = false;
                        shown.failed = true;
                        drawList();
                    }
                });
            };
            if (immediate) {
                ask();
            } else {
                deps.setTimeout(ask, GUIDE_WAIT_MS);
            }
        }

        // Middle button (Guide / Channel List): the list on the first group's first channel.
        function jumpStart() {
            if (!(nav && ui.isListOpen())) {
                openList();
            }
            nav.first();
            updateGuide(false);
            drawList();
            armIdle();
        }

        // The list menu: search, favorites, recent channels, what the other TVs watch, every channel.
        function menu(id) {
            if (id === 'info') {
                openAbout(); // OK on Sobre: its screen (hovering it keeps the list as it is)
                return;
            }
            if (id === 'trending') {
                openShelf(); // OK on Em alta: its screen, as Sobre
                return;
            }
            if (id === 'search') {
                searching = true;
                ui.showSearch(query);
                drawList();
                return;
            }
            switchMode(LIST_MODES.indexOf(id) >= 0 ? id : 'all', false);
        }

        // Stars or unstars a row of the list (OK on its star): shown at once, undone if
        // the server refuses. In Favoritos an unstarred row leaves the list at once and
        // the cursor stays on the same row (now the next favorite).
        function star(row) {
            if (!row || row.id == null) {
                return;
            }
            if (row.vod === 'movie' || row.vod === 'series') {
                starTitle(row);
                return;
            }
            var item = findNumber(row.number);
            if (!item) {
                return;
            }
            var on = !item.favorite;
            item.favorite = on;
            refreshStars();
            api.favorite(item.id, on).then(null, function () {
                item.favorite = !on;
                if (nav) {
                    refreshStars();
                }
                flash(t('msg.favoriteFailed'));
            });
        }

        // starTitle(row): stars or unstars a movie or series, at once; undone if the server
        // refuses.
        function starTitle(row) {
            var kind = row.vod;
            var was = vodFavs[kind].slice();
            var on = !vodFav(kind, row.id);
            if (on) {
                var name = row.title || row.name;
                vodFavs[kind] = was.concat([{ id: row.id, name: name, logo: row.logo || '', progress: row.progress || 0 }])
                    .sort(function (a, b) { var x = fold(a.name); var y = fold(b.name); return x < y ? -1 : x > y ? 1 : 0; });
            } else {
                vodFavs[kind] = was.filter(function (x) { return x.id !== row.id; });
            }
            refreshStars();
            api.vodFavorite(kind, row.id, on).then(null, function () {
                vodFavs[kind] = was;
                if (nav) {
                    nav.reload(itemsFor());
                    drawList();
                }
                flash(t('msg.favoriteFailed'));
            });
        }

        function findNumber(number) {
            var list = chs.list();
            for (var i = 0; i < list.length; i++) {
                if (list[i].number === number) {
                    return list[i];
                }
            }
            return null;
        }

        // The quality popup of a channel listed in several copies (OK on its quality icon):
        // the copies, best first, on the one that plays (✓). A new pick is saved for the account
        // (its TVs reload) and the channel plays on it; Back changes nothing.
        function pickCopy(row) {
            var item = row && findNumber(row.number);
            if (!item || !item.copies || item.copies.length < 2) {
                return;
            }
            var playing = 0;
            var options = [];
            for (var i = 0; i < item.copies.length; i++) {
                var c = item.copies[i];
                if (c.id === item.copy) {
                    playing = i;
                }
                options.push({ id: c.id, label: c.label, current: c.id === item.copy, best: i === 0 });
            }
            openChoice({ kind: 'quality', title: item.name, text: '', options: options, back: 'cancel' }, function (id) {
                if (id === 'cancel' || id === item.copy) {
                    return;
                }
                var number = item.number;
                api.copy(item.id, id).then(function () {
                    return load(false);
                }).then(function () {
                    // The playing channel replays on its own (its URL changed); another one tunes.
                    var cur = chs.current();
                    if ((!cur || cur.number !== number) && chs.byNumber(number)) {
                        zapFavorites = false;
                        playCurrent();
                    }
                }, function () {
                    flash(t('msg.copyFailed'));
                });
            }, playing);
        }

        // Redraws the stars; the favorites list also gains or loses the row.
        function refreshStars() {
            if (!nav) {
                return; // no list open (a channel playing, starred from its strip): nothing to redraw
            }
            if (mode === 'favorites') {
                nav.reload(itemsFor());
                updateGuide(false);
            } else {
                itemsFor(); // the rows' stars follow the starred titles
            }
            drawList();
        }

        // Search text from the on-screen keyboard: the list filters as it changes.
        function searchInput(text) {
            query = String(text || '');
            mode = query ? 'search' : 'all';
            searchVod(query);
            if (nav) {
                rebuild();
                drawList();
            }
            refreshTab('search');
        }

        // The keyboard closed (done, cancel or back): the results stay, the cursor on them.
        function searchDone() {
            searching = false;
            ui.hideSearch();
            if (shelf && shelf.tab === 'search') { // the home's Buscar: the cursor on the results
                buildTab('search', null);
                shelf.bar = !shelf.rows.length;
                drawShelf();
                return;
            }
            if (nav) {
                rebuild();
                drawList();
                armIdle();
            }
        }

        // Keys in the exit dialog: left/right pick, OK confirms, Back cancels.
        function exitKey(name) {
            if (name === 'ArrowLeft' || name === 'ArrowRight') {
                exitChoice = exitChoice === 'yes' ? 'no' : 'yes';
                ui.showExit(exitChoice);
            } else if (name === 'Enter' || name === 'Back') {
                var leave = name === 'Enter' && exitChoice === 'yes';
                exitChoice = null;
                ui.hideExit();
                if (leave) {
                    endFile(); // a movie or episode: where it stopped is saved
                    player.stop();
                    tell(0); // the other TVs see this one leave at once
                    deps.exit();
                }
            }
        }


        // --- Movies and series ------------------------------------------------------

        var LIST_MODES = ['favorites', 'recent', 'news', 'cameras', 'radios', 'movies', 'series', 'actors', 'tvs'];
        var shelf = null;    // Em alta's screen (OK on its menu entry, like Sobre): see openShelf
        var shelfSeq = 0;
        var pinOpen = null;  // the admin PIN dialog: {play, name, digits, at, error, busy, then}
        var pinTitle = null; // the title the PIN opened last ({kind, id}): its page cannot open once it ends
        var PIN_PAD = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '\u232B'];
        var news = null;   // Novidades: the server's answer ({days, channels, movies, series}), asked on each open
        var counts = null; // Sobre: what this TV has, from the server
        var actors = null; // Atores: {rows} as the server answered, {failed: true} when it refused; asked on each open
        var actorsSeq = 0; // bumps per ask; a stale answer is dropped
        var PROGRESS_MS = 30000; // a playing file reports where it is this often
        var HOLD_MS = 180000;    // a shared file paused longer than this lets its stream go
        var SEARCH_WAIT_MS = 400; // Buscar asks for movies and series once the typing rests this long
        var BAR_MS = 4000;       // the position bar stays this long after a key (always while paused)
        var PAUSE_INFO_MS = 3000; // paused this long, the file shows what it is over the picture
        var pauseInfoId = 0;     // bumps per pause / resume; a stale wait shows nothing

        function isVod(m) { return m === 'movies' || m === 'series' || m === 'episodes'; }
        function vodKind(m) { return m === 'movies' ? 'movie' : m === 'series' ? 'series' : null; }
        function noop() {}

        function grouped(n) {
            return String(n || 0).replace(/\B(?=(\d{3})+(?!\d))/g, t('info.thousands'));
        }

        // loadActors(): Atores, asked each time it is shown (casts are kept as titles are
        // opened); the list shows them when they arrive.
        function loadActors() {
            var seq = ++actorsSeq;
            actors = null;
            api.actors().then(function (r) {
                answered({ rows: actorRows(r) });
            }, function () {
                answered({ failed: true });
            });
            function answered(a) {
                if (seq !== actorsSeq) {
                    return;
                }
                actors = a;
                refreshTab('actors');
                if (nav && ui.isListOpen() && mode === 'actors') {
                    var inMenu = nav.view(1).focus === 'menu';
                    rebuild();
                    if (inMenu) {
                        nav.focusMenu();
                    }
                    drawList();
                }
            }
        }

        // actorRows(r, group): rows for the server's actors ({actors: [{id, name, photo,
        // titles}]}), grouped by group or, without one, by the first letter of the name
        // ('#' for the rest); numbers apart from the channels' and titles'.
        function actorRows(r, group) {
            var list = (r && r.actors) || [];
            var rows = [];
            for (var i = 0; i < list.length; i++) {
                var a = list[i];
                var letter = fold(a.name).charAt(0).toUpperCase();
                rows.push({ id: a.id, number: 5000000 + i, name: a.name, logo: a.photo || '', actor: true, titles: a.titles || 0,
                    group: group || (letter >= 'A' && letter <= 'Z' ? letter : '#') });
            }
            return rows;
        }

        // actorDetails(row): the panel for an actor: photo, name, how many titles here.
        function actorDetails(row) {
            var n = row.titles || 0;
            return { name: row.name, image: row.logo || '', loading: false, synopsis: '', cast: '',
                meta: n ? t(n === 1 ? 'actors.title' : 'actors.titles', { n: n }) : '' };
        }

        // trendingRows(r): Em alta's rows, by group in the server's order: "▶ Duna (2021)"
        // when the playlist has it ("· com PIN" when it is blocked here), else the name.
        // A row keeps its TMDB id (tmdb) for its details and info page; id is the
        // playlist's title (null when it has none). Numbers apart from the others'.
        function trendingRows(r) {
            var names = { movies: 'trending.movies', series: 'trending.series', cinema: 'trending.cinema' };
            var groups = (r && r.groups) || [];
            var rows = [];
            for (var g = 0; g < groups.length; g++) {
                var group = names[groups[g].id] ? t(names[groups[g].id]) : groups[g].name;
                var list = groups[g].rows || [];
                for (var i = 0; i < list.length; i++) {
                    rows.push(tmdbRow(list[i], group, 4000000 + rows.length));
                }
            }
            return rows;
        }

        // tmdbRow(row, group, number): a list row for a title from TMDB ({kind, tmdbId, title,
        // year, poster, card, backdrop, play}): "▶ Duna (2021)" when the playlist has it ("·
        // com PIN" when blocked here), else the name and year.
        function tmdbRow(row, group, number) {
            var p = row.play || null;
            var label = row.title + (row.year ? ' (' + row.year + ')' : '');
            if (p) {
                label = '\u25B6 ' + label + (p.locked ? ' \u00B7 ' + t('trending.pin') : '');
            }
            return { id: p ? p.id : null, number: number, name: label, title: row.title, year: row.year || 0,
                logo: row.poster || '', card: row.card || '', backdrop: row.backdrop || '', group: group,
                vod: p ? p.kind : row.kind, tmdb: row.tmdbId, tmdbKind: row.kind,
                play: p, locked: !!(p && p.locked) };
        }

        // elsewhereRows(r): Buscar's titles the playlist lacks, from TMDB ({movies, series}),
        // in rows of their own after the playlist's (2026-12-22); their page says where to
        // watch them. Numbers apart from the others'.
        function elsewhereRows(r) {
            var rows = [];
            var kinds = [[(r && r.movies) || [], t('search.moviesElsewhere')], [(r && r.series) || [], t('search.seriesElsewhere')]];
            for (var k = 0; k < kinds.length; k++) {
                for (var i = 0; i < kinds[k][0].length; i++) {
                    rows.push(tmdbRow(kinds[k][0][i], kinds[k][1], 6000000 + rows.length));
                }
            }
            return rows;
        }

        // WHERE_MAX: the services each list of whereLine names.
        var WHERE_MAX = 4;

        // whereLine(d): where a title the playlist lacks can be watched in Brazil, from its
        // TMDB details' where ({stream, free, rent, buy: [{name}]}): "Onde assistir: Netflix ·
        // Grátis: Pluto TV · Alugar ou comprar: Apple TV"; on no service, it says so; '' when
        // the details do not say (an older server).
        function whereLine(d) {
            var w = d && d.where;
            if (!w) {
                return '';
            }
            var names = function () {
                var out = [];
                for (var a = 0; a < arguments.length; a++) {
                    var list = arguments[a] || [];
                    for (var i = 0; i < list.length; i++) {
                        if (list[i] && list[i].name && out.indexOf(list[i].name) < 0) {
                            out.push(list[i].name);
                        }
                    }
                }
                return out.length > WHERE_MAX ? out.slice(0, WHERE_MAX).join(', ') + '\u2026' : out.join(', ');
            };
            var parts = [];
            var stream = names(w.stream);
            var free = names(w.free);
            var shop = names(w.rent, w.buy);
            if (stream) {
                parts.push(t('where.stream', { list: stream }));
            }
            if (free) {
                parts.push(t('where.free', { list: free }));
            }
            if (shop) {
                parts.push(t('where.shop', { list: shop }));
            }
            return parts.length ? parts.join(' \u00B7 ') : t('where.none');
        }

        // --- Em alta: a screen like a streaming app's home, opened by OK on its menu entry
        // (like Sobre): the highlighted title on top, one row of posters per group ---

        var SHELF_ROWS = 3; // rows of posters on screen
        var SHELF_COLS = 5; // cards of a row fully on screen (the sixth peeks)
        var TAB_LABELS = { search: 'tab.search', home: 'tab.home', channels: 'tab.channels', movies: 'tab.movies', series: 'tab.series',
            radios: 'tab.radios', cameras: 'tab.cameras', actors: 'tab.actors', tvs: 'tab.tvs', info: 'tab.info' };

        // openShelf(back, inBar): the home on Início (Em alta's screen with the bar). The rows
        // of last time show at once (homeData) and each source brings its rows up to date as
        // it answers (Em alta, the slowest, holds nothing back); "Carregando…" only before any
        // answer. The cursor goes to back ({row, key}: the card the picture came from), else
        // the place kept on the TV; inBar: the first focus in the bar (the app's start).
        var homeData = null; // {trending, failed, recent, news}: the sources' last answers
        function openShelf(back, inBar) {
            var seq = ++shelfSeq;
            idleId++; // the list under the screen stays
            shelf = { loading: !homeData, rows: [], r: 0, cols: [], starts: [], top: 0, message: '', details: null, bar: !!inBar, tab: 'home' };
            var want = back || keptPlace();
            shelf.want = want; // until a key moves the cursor, it aims here as the rows come
            var got = homeData = homeData || { trending: null, failed: false, recent: [], news: null };
            if (!got.loaded) {
                got.loaded = {};
            }
            buildHome(want);
            if (want && want.tab && want.tab !== 'home' && Home.BUILT[want.tab]) { // back to the tab it came from
                shelf.tab = want.tab;
                shelf.want = want;
                showTabData(want.tab);
                buildTab(want.tab, want);
            }
            drawShelf();
            loadEpgNow();
            var answered = function (fill) {
                return function (r) {
                    if (seq !== shelfSeq || !shelf) {
                        return;
                    }
                    fill(r);
                    if (shelf.tab !== 'home') { // another tab shows: Início is built when it comes back;
                        if (TOP_KINDS[shelf.tab]) { // this one's Continuar assistindo and Favoritos follow
                            buildTab(shelf.tab, null);
                            if (shelf.shown) {
                                drawShelf();
                            }
                        }
                        return;
                    }
                    shelf.loading = false;
                    buildHome(null);
                    if (shelf.shown) {
                        drawShelf();
                        deps.setTimeout(offerUpdate, 0); // a quiet moment for a new version
                    }
                };
            };
            var ask = function (call, ok, fail) {
                if (!call) {
                    answered(fail)();
                    return;
                }
                call().then(answered(ok), answered(fail));
            };
            ask(api.trending, function (r) { got.trending = r; got.failed = false; }, function () { got.failed = !got.trending; });
            ask(api.recent, function (r) { got.recent = r || []; }, noop);
            ask(api.news, function (r) { got.news = r || null; }, noop);
        }

        // buildHome(want): Início's rows from homeData, the cursor on want ({row, key}), else
        // on the card it is on now (rows coming up to date keep it).
        function buildHome(want) {
            var s = shelf;
            var d = homeData;
            var cur = Home.current(s);
            if (!want && !s.moved) {
                want = s.want; // not moved yet: where it was going (the first row when nothing)
            } else if (!want && s.rows[s.r]) {
                want = { row: s.rows[s.r].id, key: cur ? cardKey(cur) : '' };
            }
            s.rows = Home.homeRows({ recent: d.recent, channel: byId, news: d.news, trending: shelfRows(trendingRows(d.trending)),
                favorites: { channels: (chs ? chs.list() : []).filter(function (c) { return c.favorite; }),
                    movies: vodFavs.movie || [], series: vodFavs.series || [] } }, t);
            s.message = s.rows.length || s.loading ? '' : d.failed ? t(info.tmdb ? 'list.trendingFailed' : 'list.trendingNeedsTmdb') :
                t('list.noTrending');
            placeCursor(want);
        }

        // placeCursor(want): the rows just built get their places; the cursor on want ({row,
        // key}) when it is there (the first row else); channel cards say what is on now.
        function placeCursor(want) {
            var s = shelf;
            s.cols = [];
            s.starts = [];
            s.r = 0;
            for (var i = 0; i < s.rows.length; i++) {
                s.cols.push(0);
                s.starts.push(0);
                if (want && want.row === s.rows[i].id) {
                    s.r = i;
                    s.cols[i] = Math.max(0, cardIndex(s.rows[i].items, want.key));
                }
            }
            updateShelfDetails(false);
        }

        // nowOn(card): a channel card's programme on now (its title as the card's second line,
        // how far it is as its bar), from the guide's now (/api/tv/epg/now).
        function nowOn(card) {
            var g = card.channel && !card.other && epgNow ? epgNow[card.id] : null; // another TV's card keeps its own line
            if (!g || !g.now) {
                return;
            }
            var n = g.now;
            card.sub = n.title;
            card.progress = n.stop > n.start ? Math.max(0, Math.min(1, (now() / 1000 - n.start) / (n.stop - n.start))) : 0;
        }

        // decorateCard(card): what a card drawn shows beyond its row: a channel's programme on
        // now, a camera's frame, a title's TMDB pictures (asked for the cards on screen).
        function decorateCard(card) {
            nowOn(card);
            if (card.channel && card.kind === 'camera' && api.frameUrl) {
                card.logo = api.frameUrl(card.id) + '&t=' + Math.floor(now() / 30000); // a fresh frame every 30 s
                return;
            }
            if ((card.vod === 'movie' || card.vod === 'series') && card.id != null && !card.card) {
                var art = artCache[card.vod + ' ' + card.id];
                if (art) {
                    card.card = art.card || '';
                    card.backdrop = card.backdrop || art.screen || '';
                    if (art.poster) {
                        card.logo = art.poster;
                    }
                    if (art.card) {
                        card.shape = 'wide'; // its backdrop: a wide card, as Em alta's
                    }
                } else if (art !== false) {
                    askArt(card.vod, card.id);
                }
            }
        }

        // Titles' pictures: asked in batches for the cards drawn; a title still without one
        // after ART_TRIES answers is left as it is.
        var artCache = {};   // 'movie 1' → {poster, card, screen} | false (none)
        var artTries = {};
        var artQueue = { movie: [], series: [] };
        var artTimer = false;
        var ART_TRIES = 3;
        function askArt(kind, id) {
            if (!api.vodArt || artQueue[kind].indexOf(id) >= 0) {
                return;
            }
            artQueue[kind].push(id);
            if (!artTimer) {
                artTimer = true;
                deps.setTimeout(sendArt, GUIDE_WAIT_MS);
            }
        }

        function sendArt() {
            artTimer = false;
            ['movie', 'series'].forEach(function (kind) {
                var ids = artQueue[kind].splice(0, 30);
                if (!ids.length) {
                    return;
                }
                api.vodArt(kind, ids).then(function (r) {
                    var got = false;
                    for (var i = 0; i < ids.length; i++) {
                        var key = kind + ' ' + ids[i];
                        var a = r && r[ids[i]];
                        if (a) {
                            artCache[key] = a;
                            got = true;
                        } else if ((artTries[key] = (artTries[key] || 0) + 1) >= ART_TRIES) {
                            artCache[key] = false;
                        }
                    }
                    if (got && shelf && shelf.shown) {
                        drawShelf();
                    }
                }, noop);
            });
        }

        var epgNow = null;   // the guide's now per channel id (/api/tv/epg/now), asked at most once a minute
        var epgNowAt = 0;
        function loadEpgNow() {
            if (!api.epgNow || (epgNow && now() - epgNowAt < 60000)) {
                return;
            }
            epgNowAt = now();
            api.epgNow().then(function (r) {
                epgNow = r || {};
                epgNowAt = now();
                if (strip) {
                    drawStrip(); // the strip's guide panel, now that the guide is here
                }
                refreshTab(shelf && shelf.tab);
            }, noop);
        }

        // --- The tabs: each a screen of rows from the list's own rows ---

        var tabPlaces = {}; // tab → {row, key}: the card each tab was on
        var tabCache = {};  // tab → its rows, built once until its data changes (Filmes: ~20k films)
        var catalogFailed = {}; // kind → the catalog could not be loaded (the tab says so; OK asks again)

        // forgetTabs(): the data behind the tabs changed (the channel list, a favorite): their
        // rows are built again when shown.
        function forgetTabs() {
            tabCache = {};
        }

        // rowsOfMode(m): the list's rows of mode m (restrictions, favorites, copies as there).
        function rowsOfMode(m) {
            var keep = mode;
            mode = m;
            try {
                return itemsFor();
            } finally {
                mode = keep;
            }
        }

        // tabRows(tab): a tab's home rows; null while its data comes.
        function tabRows(tab) {
            switch (tab) {
            case 'channels':
                return Home.listRows(rowsOfMode('all'), 'logo');
            case 'radios':
            case 'cameras':
                return Home.listRows(rowsOfMode(tab), 'logo');
            case 'movies':
            case 'series':
                return catalog[vodKind(tab)] ? Home.listRows(rowsOfMode(tab), 'tall') : catalogFailed[vodKind(tab)] ? [] : null;
            case 'actors':
                return actors ? Home.listRows((actors && actors.rows) || [], 'round') : null;
            case 'tvs':
                return Home.listRows(otherCards(), 'logo', t('tab.tvs'));
            case 'search':
                return query ? Home.listRows(rowsOfMode('search'), 'logo') : [];
            }
            return [];
        }

        // TOP_KINDS: the tabs that open on their own Continuar assistindo and Favoritos, and
        // which titles or channels are theirs (2026-12-21).
        var TOP_KINDS = { channels: { keep: isTvChannel }, radios: { keep: isRadio }, movies: { vod: 'movie' }, series: { vod: 'series' } };

        // topRows(tab): the tab's Continuar assistindo and Favoritos (Início's data, its kind
        // only); none for the other tabs.
        function topRows(tab) {
            var kind = TOP_KINDS[tab];
            if (!kind || !homeData) {
                return [];
            }
            return Home.kindRows({ recent: homeData.recent, channel: byId,
                favorites: { channels: (chs ? chs.list() : []).filter(function (c) { return c.favorite; }),
                    movies: vodFavs.movie || [], series: vodFavs.series || [] } }, kind, t);
        }

        // otherCards(): Outras TVs' cards, one per other TV (also one playing nothing): named
        // by the TV, "Online · 25 min" / "Offline"; what it plays (or played last) behind it,
        // so OK does what it did on its row (watch the same channel, open the title).
        function otherCards() {
            var out = [];
            for (var o = 0; o < others.length; o++) {
                var x = others[o];
                var v = x.vod;
                var ch = v ? null : x.channelId ? byId(x.channelId) : null;
                var card = {};
                if (v) {
                    card = { id: v.id, number: 2500000 + o, logo: v.logo || '', vod: v.kind };
                } else if (ch) {
                    for (var k in ch) {
                        if (ch.hasOwnProperty(k)) {
                            card[k] = ch[k];
                        }
                    }
                } else {
                    card = { id: 'tv:' + x.tv, logo: '', idleTv: true }; // nothing to join
                }
                var playing = x.online && x.playing !== false;
                card.other = { tv: x.tv, online: !!x.online, playing: playing, what: v ? Vod.listName(v.name) : ch ? ch.name : '',
                    since: playing ? x.since || 0 : 0, lastSeen: x.lastSeen || 0 };
                card.name = x.tv;
                card.title = x.tv;
                card.group = '';
                card.sub = x.online ? t('others.online') + (card.other.since ? ' \u00B7 ' + ago(card.other.since) : '') : t('others.offline');
                out.push(card);
            }
            return out;
        }

        // ago(unix): how long since then, "25 min", "2 h", "3 dias".
        function ago(unix) {
            var minutes = Math.max(0, Math.floor((now() / 1000 - unix) / 60));
            if (minutes < 60) {
                return t('others.minutes', { n: minutes });
            }
            if (minutes < 48 * 60) {
                return t('others.hours', { n: Math.floor(minutes / 60) });
            }
            return t('others.days', { n: Math.floor(minutes / (24 * 60)) });
        }

        // otherDetails(o): the top for another TV: its name; on or off, what it plays, for how long.
        function otherDetails(item) {
            var o = item.other;
            var parts = [o.online ? t('others.online') : t('others.offline')];
            if (o.online && !o.playing) {
                parts.push(t('others.nothing'));
            } else if (o.online) {
                parts.push(o.what);
                if (o.since) {
                    parts.push(t('others.for', { time: ago(o.since) }));
                }
            } else {
                if (o.lastSeen) {
                    parts.push(t('others.seen', { time: ago(o.lastSeen) }));
                }
                if (o.what) {
                    parts.push(o.what);
                }
            }
            return { name: o.tv, image: item.logo || '', logo: item.logo || '', loading: false, cast: '', people: '', after: '',
                meta: parts.filter(function (p) { return !!p; }).join(' \u00B7 '), synopsis: '', backdrop: '' };
        }

        var TAB_EMPTY = { channels: 'list.noResults', radios: 'list.noRadios', cameras: 'list.noCameras', movies: 'list.noMovies',
            series: 'list.noSeries', actors: 'list.noActors', tvs: 'list.noTvs', search: 'home.searchHint' }; // ⚙: Sobre itself

        // buildTab(tab, want): the shelf shows tab's rows, the cursor on want.
        function buildTab(tab, want) {
            if (tab === 'home') {
                buildHome(want);
                return;
            }
            var s = shelf;
            var cur = Home.current(s);
            if (!want && !s.moved) {
                want = s.want;
            } else if (!want && s.rows[s.r]) {
                want = { row: s.rows[s.r].id, key: cur ? cardKey(cur) : '' };
            }
            var rows = tabCache[tab] || tabRows(tab);
            if (rows) {
                tabCache[tab] = rows;
            }
            // Not kept with the rows (what was watched and starred changes often); none when
            // the catalog failed: its message, and OK asks again.
            var failed = (tab === 'movies' || tab === 'series') && rows !== null && !rows.length && catalogFailed[vodKind(tab)];
            var top = failed ? [] : topRows(tab);
            s.loading = rows === null && !top.length;
            s.rows = top.concat(rows || []);
            s.message = s.loading || s.rows.length || tab === 'info' ? '' : tab === 'actors' && actors ? t(actorsEmpty()) :
                tab === 'search' && query ? t('list.noResults') : // typed, nothing found (the hint only before typing)
                (tab === 'movies' || tab === 'series') && catalogFailed[vodKind(tab)] ? t('msg.vodFailed') : t(TAB_EMPTY[tab] || 'list.noResults');
            placeCursor(want);
        }

        // showTab(from, tab): the bar moved from one tab to another: the screen shows it at
        // once (its data asked when missing), each tab back on its own card.
        function showTab(from, tab) {
            var s = shelf;
            var cur = Home.current(s) || (s.rows[s.r] && s.rows[s.r].items[s.cols[s.r]]);
            if (s.rows[s.r] && cur) {
                tabPlaces[from] = { row: s.rows[s.r].id, key: cardKey(cur) };
            }
            s.moved = false;
            s.want = tabPlaces[tab] || null;
            showTabData(tab);
            if (tab === 'home' && !homeData) {
                openShelf(null, true);
                return;
            }
            buildTab(tab, s.want);
            updateShelfDetails(false); // its card at the top at once, the cursor still in the bar
        }

        // showTabData(tab): the data a tab shows, asked when missing (or kept fresh).
        function showTabData(tab) {
            if (tab === 'movies' || tab === 'series') {
                catalogFailed[vodKind(tab)] = false;
                delete tabCache[tab];
                loadCatalog(vodKind(tab));
            } else if (tab === 'actors' && !actors) {
                loadActors();
            } else if (tab === 'tvs') {
                othersLoop(++othersId);
            }
            if (tab === 'home' || tab === 'channels' || tab === 'radios') {
                loadEpgNow();
            }
        }

        // refreshTab(tab): tab's data came (catalog, actors, other TVs, search, guide): the
        // screen shows it when it is the tab shown.
        function refreshTab(tab) {
            if (tab) {
                delete tabCache[tab];
            }
            if (!shelf || !tab || shelf.tab !== tab) {
                return;
            }
            buildTab(tab, null);
            if (shelf.bar || !shelf.details) {
                updateShelfDetails(false); // the tab's data came: its card at the top
            }
            if (shelf.shown) {
                drawShelf();
            }
        }



        // The home's place (tab, row, card) is kept on the TV: the next start comes back to it.
        var HOME_PLACE_KEY = 'tvlive.homePlace';
        function keepPlace() {
            var s = shelf;
            var cur = s && Home.current(s);
            if (!s || !s.rows[s.r] || !cur) {
                return;
            }
            try {
                deps.storage.setItem(HOME_PLACE_KEY, JSON.stringify({ tab: s.tab, row: s.rows[s.r].id, key: cardKey(cur) }));
            } catch (e) { /* best effort */ }
        }

        function keptPlace() {
            try {
                return JSON.parse(deps.storage.getItem(HOME_PLACE_KEY) || 'null');
            } catch (e) {
                return null;
            }
        }

        // shelfRows(rows): Em alta's rows (trendingRows) as [{name, items}], groups in order.
        function shelfRows(rows) {
            var out = [];
            for (var i = 0; i < rows.length; i++) {
                if (!out.length || out[out.length - 1].name !== rows[i].group) {
                    out.push({ name: rows[i].group, items: [] });
                }
                out[out.length - 1].items.push(rows[i]);
            }
            return out;
        }

        function shelfItem() {
            return shelf ? Home.current(shelf) : null;
        }

        // heroItem(): the card the top shows: the one under the cursor, else (the cursor in the
        // bar) the one the tab would open on, so a tab's top is never black.
        function heroItem() {
            var s = shelf;
            var cur = shelfItem();
            if (cur || !s || !s.bar) {
                return cur;
            }
            var row = s.rows[s.r];
            return row ? row.items[s.cols[s.r]] || null : null;
        }

        // drawShelf(): the screen as it is. Every row and poster is drawn and the ui slides
        // them, like a streaming app's home: the cursor's row at the top (top), and in each
        // row the poster before the cursor's still in sight (start: the first on screen) until
        // the row's end. Posters away from what shows wait to load their picture (lazy).
        function drawShelf() {
            var s = shelf;
            // ⚙: Sobre under the bar (the home's own screen makes room); other tabs: gone.
            var inAbout = s.tab === 'info';
            if (inAbout && !(about && about.embedded)) {
                openAbout(true);
            } else if (!inAbout && about && about.embedded) {
                closeAbout();
            } else if (inAbout) {
                drawAbout(); // where the cursor is
            }
            var v = Home.view(s, SHELF_COLS, decorateCard); // only the cards drawn: what is on now, pictures, frames
            var tabs = [];
            for (var i = 0; i < Home.TABS.length; i++) {
                var id = Home.TABS[i];
                tabs.push({ id: id, label: t(TAB_LABELS[id]), selected: id === s.tab, icon: id === 'info' });
            }
            var d = new Date(now());
            var pad = function (n) { return (n < 10 ? '0' : '') + n; };
            s.shown = true;
            ui.showHome({ title: '', loading: s.loading, message: s.message, details: s.bar ? s.details : s.details, rows: v.rows, top: v.top,
                compact: s.tab === 'actors', // Atores: no top area, more rows of actors
                about: inAbout,
                preview: !!(preview && preview.picture !== false), // a trailer or channel shows behind the top (a radio: its picture stays)
                bar: { tabs: tabs, focus: s.bar, clock: pad(d.getHours()) + ':' + pad(d.getMinutes()) } });
        }

        // updateShelfDetails(immediate): the top of the screen: the highlighted title, its
        // details asked once the cursor rests (the playlist's, else TMDB's by its id).
        function updateShelfDetails(immediate) {
            var item = heroItem();
            var seq = ++detailsSeq;
            if (!item) {
                shelf.details = null;
                return;
            }
            if (item.other) { // another TV: its name, on or off, what it plays and for how long
                shelf.details = otherDetails(item);
                return;
            }
            if (item.channel) { // a channel: its number, what is on now, what comes next
                var g = epgNow ? epgNow[item.id] : null;
                var hm = function (u) { var d = new Date(u * 1000); return (d.getHours() < 10 ? '0' : '') + d.getHours() + ':' + (d.getMinutes() < 10 ? '0' : '') + d.getMinutes(); };
                var n = g && g.now;
                if (n && !n.desc && api.epg) { // what it is about: the channel's own guide, once the cursor rests
                    var shownCh = item;
                    deps.setTimeout(function () {
                        if (shelf && Home.current(shelf) === shownCh) {
                            api.epg(shownCh.id).then(function (list) {
                                var p = (list || []).filter(function (x) { return x.start === n.start; })[0];
                                if (p && p.desc && shelf && Home.current(shelf) === shownCh && shelf.details) {
                                    n.desc = p.desc;
                                    shelf.details.synopsis = n.title + ' \u2014 ' + p.desc;
                                    if (shelf.shown) {
                                        drawShelf();
                                    }
                                }
                            }, noop);
                        }
                    }, GUIDE_WAIT_MS);
                }
                shelf.details = { name: item.title, image: item.logo || '', logo: item.logo || '', loading: false,
                    meta: t('home.channel', { n: item.number }) + (n ? ' \u00B7 ' + hm(n.start) + '\u2013' + hm(n.stop) : ''),
                    synopsis: n ? n.title + (n.desc ? ' \u2014 ' + n.desc : '') : '', cast: '',
                    people: '', // the actors' line (titles): a channel's next comes last, under its programme
                    after: g && g.next && g.next.length ? t('home.next', { list: g.next.map(function (x) { return hm(x.start) + ' ' + x.title; }).join(' \u00B7 ') }) : '',
                    backdrop: '' };
                scheduleLivePreview(item); // it plays behind the top after a rest, when a place is free
                return;
            }
            if (item.actor) {
                shelf.details = actorDetails(item);
                return;
            }
            var kind = item.vod === 'series' ? 'series' : 'movie';
            var tmdbRow = byTmdb(item) ? item : null;
            var key = tmdbRow ? 'tmdb ' + kind + ' ' + item.tmdb : kind + ' ' + item.id;
            // Its picture fills the screen at once (from the list); the details when they come.
            var shown = { name: item.title, image: item.logo || '', loading: true, meta: '', synopsis: '', cast: '', people: '',
                backdrop: item.backdrop || '' };
            shelf.details = shown;
            var fill = function (d) {
                fillDetails(shown, d, item.title, item.logo);
                shown.backdrop = shown.backdrop || item.backdrop || '';
                shown.people = castLine(shown.cast);
                shown.after = item.id == null ? whereLine(d) : ''; // not in the playlist: where to watch it
                schedulePreview(item, d); // its trailer behind the top, after a rest
            };
            if (detailsCache[key]) {
                fill(detailsCache[key]);
                return;
            }
            var redraw = function () {
                if (shelf && shelf.details === shown && shelf.shown) {
                    drawShelf();
                }
            };
            var ask = function () {
                if (seq !== detailsSeq || !shelf) {
                    return;
                }
                loadDetails(kind, item.id, function (d) {
                    if (shelf && shelf.details === shown) {
                        fill(d);
                        redraw();
                    }
                }, function () {
                    if (shelf && shelf.details === shown) {
                        shown.loading = false;
                        redraw();
                    }
                }, tmdbRow);
            };
            if (immediate) {
                ask();
            } else {
                deps.setTimeout(ask, GUIDE_WAIT_MS);
            }
        }

        // --- The home's background trailer (as Google TV's): resting on a title plays its
        // trailer behind the top of the screen, with sound; any key, the pointer on another
        // card, its end or a failure stops it. Nothing is saved or told: the home stays the
        // home (nothing else plays there). ---

        var PREVIEW_REST_MS = 5000; // the user's pick (2026-12-16): 3 s came too soon
        var preview = null;  // {key}: the card whose trailer plays behind the home
        var previewSeq = 0;  // bumps on every stop: a rest timer or an answer of before does nothing
        var handOver = null; // the live preview OK on its card turned into the channel (playCurrent)

        function trailersOf(d) {
            return (d && d.trailers && d.trailers.length) ? d.trailers : d && d.trailer ? [d.trailer] : [];
        }

        // previewQuiet(): the home is up with nothing over it and nothing playing.
        function previewQuiet() {
            return !!(shelf && shelf.shown && !file && !playingUrl && !trailer && !page && !choice && !pinOpen && exitChoice === null &&
                !person && !castPick && !strip);
        }

        // previewWhy(at, seq): '' while card at may still preview (nothing stopped since seq),
        // else why not.
        function previewWhy(at, seq) {
            var cur = heroItem();
            if (seq !== previewSeq || !cur || cardKey(cur) !== at) {
                return 'moved';
            }
            if (preview) {
                return 'another plays';
            }
            return previewQuiet() ? '' : 'a screen is up';
        }

        // previewLog(line): what became of a background trailer, on the server's Logs page
        // (2026-12-16: a Samsung had them ready and never played them, silently).
        function previewLog(line) {
            if (api.log) {
                api.log('preview ' + line, 'info').then(null, noop);
            }
        }

        // schedulePreview(item, d): the top shows item (details d): after a rest its trailers,
        // the first the server can have (fetched first when needed, one at a time); asked once
        // per card while that is under way.
        var previewPending = ''; // the card whose trailer is being asked for
        function schedulePreview(item, d) {
            var keys = trailersOf(d);
            var at = cardKey(item);
            if (!keys.length || previewPending === at || !api.trailerReady || !api.trailerUrl) {
                return;
            }
            var seq = previewSeq;
            playTrailerBehind(keys, at, at, function () { return previewWhy(at, seq); }, drawShelf);
        }

        // schedulePagePreview(p, d): the title page p (details d) shows: after the same rest,
        // its trailer behind the page, unless one plays already. Moving along the page's
        // buttons does not stop the wait; leaving the page or playing something does.
        function schedulePagePreview(p, d) {
            var keys = trailersOf(d);
            if (!keys.length || !api.trailerReady || !api.trailerUrl || p.mode === 'episodes' || preview) {
                return;
            }
            var at = p.previewKey || (p.kind === 'series' ? 'series' : 'movie') + ':' + (p.item.id != null ? p.item.id : 't' + p.item.tmdb);
            playTrailerBehind(keys, 'page ' + at, at, function () {
                if (page !== p || p.mode === 'episodes') {
                    return 'moved';
                }
                if (preview) {
                    return 'another plays';
                }
                return !file && !playingUrl && !trailer && !choice && !pinOpen && exitChoice === null && !person && !castPick && !strip ?
                    '' : 'a screen is up';
            }, function () {
                p.previewKey = at; // the page now goes with this trailer (previewFits)
                drawTitle();
            });
        }

        // playTrailerBehind(keys, pending, at, why, shown): after the rest, the first of keys
        // the server can have, played as the preview of at while why() says '' (else why
        // not); shown() redraws the screen it plays behind. Asked once per pending key.
        function playTrailerBehind(keys, pending, at, why, shown) {
            if (previewPending === pending) {
                return;
            }
            previewPending = pending;
            var done = function () {
                if (previewPending === pending) {
                    previewPending = '';
                }
            };
            var tryKey = function (i) {
                if (why()) {
                    done();
                    return;
                }
                api.trailerReady(keys[i]).then(function () {
                    var not = why();
                    done();
                    if (not) {
                        previewLog(keys[i] + ': ready, not played (' + not + ')');
                        return;
                    }
                    preview = { key: at, trailer: keys[i] };
                    previewLog(keys[i] + ': playing');
                    ui.hideLoading(); // the start-up loading screen would show through the top
                    var url = api.trailerUrl(keys[i]);
                    player.playFile({ url: url, proxy: url }, 0);
                    shown();
                }, function (e) {
                    if (e && e.code === 'server' && i + 1 < keys.length) {
                        tryKey(i + 1); // this one cannot be fetched (or another fetch runs): the next
                        return;
                    }
                    done();
                });
            };
            deps.setTimeout(function () { tryKey(0); }, PREVIEW_REST_MS);
        }

        // --- Live previews: a channel, radio or camera card rested on plays behind the top the
        // same way (a radio: its sound, its picture stays), when the server grants a preview: a
        // place of the playlist that is free (or a stream another TV plays). It records
        // nothing and gives way to any TV's viewing (the server's endPreview notice). ---

        var LIVE_PREVIEW_MAX_MS = 3 * 60 * 1000; // an idle home does not hold a provider's place for ever

        // scheduleLivePreview(item): the top shows the channel card item: after a rest, ask for
        // its preview and play it.
        function scheduleLivePreview(item) {
            var ch = byId(item.id);
            var at = cardKey(item);
            if (!ch || !api.tune || previewPending === at) {
                return;
            }
            previewPending = at;
            var seq = previewSeq;
            var done = function () {
                if (previewPending === at) {
                    previewPending = '';
                }
            };
            deps.setTimeout(function () {
                if (previewWhy(at, seq)) {
                    done();
                    return;
                }
                api.tune(ch.id, false, 0, true).then(function (r) {
                    done();
                    if (!r || r.busy) {
                        return; // no free place: the picture stays
                    }
                    if (previewWhy(at, seq)) {
                        if (!(preview && preview.live)) {
                            api.tune(0, false, 0, true).then(null, noop); // granted too late: give it back
                        }
                        return;
                    }
                    var mine = { key: at, live: true, id: ch.id, picture: !isRadio(ch) };
                    preview = mine;
                    ui.hideLoading(); // the start-up loading screen would show through the top
                    player.play(ch);
                    drawShelf();
                    deps.setTimeout(function () {
                        if (preview === mine) {
                            stopPreview();
                        }
                    }, LIVE_PREVIEW_MAX_MS);
                }, done);
            }, PREVIEW_REST_MS);
        }

        // stopPreview(keepWaits): the background trailer or channel stops (and any waiting one
        // is forgotten, unless keepWaits: the cursor moved on, and the card it is on now has
        // just begun its rest); the title's picture is back. A channel's place is given back.
        function stopPreview(keepWaits) {
            if (!keepWaits) {
                previewSeq++;
            }
            if (!preview) {
                return;
            }
            var was = preview;
            preview = null;
            if (!file && !trailer && !playingUrl) {
                player.stop(); // else what plays now took the player over
            }
            if (was.live) {
                api.tune(0, false, 0, true).then(null, noop);
            }
            if (shelf && shelf.shown) {
                drawShelf();
            }
            if (page && page.mode !== 'episodes') {
                drawTitle(); // its page's picture is back
            }
        }

        // previewFits(): the background trailer or channel may go on: its card is the home's
        // highlighted one, or its own page is up (OK on the card), with nothing over them.
        function previewFits() {
            if (!preview) {
                return true;
            }
            if (choice || pinOpen || exitChoice !== null || person || trailer || file || playingUrl || strip) {
                return false;
            }
            if (castPick) { // Elenco of the page the trailer plays behind (2026-12-17)
                return !preview.live && castPick.p.previewKey === preview.key;
            }
            if (page) {
                return !preview.live && page.previewKey === preview.key;
            }
            var cur = shelf && shelf.shown ? heroItem() : null;
            return !!cur && cardKey(cur) === preview.key;
        }

        // previewCheck(): after a key or the pointer, a preview that no longer fits stops.
        function previewCheck() {
            if (!previewFits()) {
                stopPreview(true); // the new card's rest goes on (previewWhy still checks it)
            }
        }

        // keepsPreview(name): the key leaves the preview on: an arrow on the home while its
        // card is the highlighted one (↓ from the bar onto it; previewCheck stops it once the
        // card changes), OK on its card (a title's page opens over its trailer; a channel's
        // stream goes on as the channel), any key on a title's page (what starts playing
        // stops it).
        function keepsPreview(name) {
            if (!preview) {
                return false;
            }
            if (castPick) { // Elenco over its page's trailer: an actor's page stops it after (previewCheck)
                return !preview.live && castPick.p.previewKey === preview.key;
            }
            if (page) {
                return !preview.live && page.previewKey === preview.key;
            }
            var cur = shelf && shelf.shown ? heroItem() : null;
            if (!cur || cardKey(cur) !== preview.key) {
                return false;
            }
            return name === 'Enter' || /^Arrow(Up|Down|Left|Right)$/.test(name);
        }

        // closeShelf(): the screen is done (Back on it, a title starts).
        // castLine(cast): "Com Selena Gomez e Leighton Meester" from the details' cast ("A, B, …").
        function castLine(cast) {
            var names = String(cast || '').split(',').map(function (x) { return x.replace(/^\s+|\s+$/g, ''); })
                .filter(function (x) { return !!x; });
            if (names.length >= 2) {
                return t('shelf.with2', { a: names[0], b: names[1] });
            }
            return names.length ? t('shelf.with1', { a: names[0] }) : '';
        }

        function closeShelf() {
            stopPreview();
            if (shelf) {
                shelf = null;
                shelfSeq++;
                ui.hideShelf();
            }
            closeEmbeddedAbout();
        }

        // closeEmbeddedAbout(): Sobre in the home goes with the home.
        function closeEmbeddedAbout() {
            if (about && about.embedded) {
                closeAbout();
            }
        }

        // hideShelf(): the screen goes from view but keeps its place: a page, an actor, the
        // cast photos or a trailer opened from it come back to it (keys reach it only while
        // it shows).
        function hideShelf(keepPreview) {
            closeEmbeddedAbout();
            if (!keepPreview) {
                stopPreview();
            }
            if (shelf && shelf.shown) {
                shelf.shown = false;
                ui.hideShelf();
            }
        }

        // moveShelf(r, c): the cursor on row r, card c (the pointer), out of the bar.
        function moveShelf(r, c) {
            var s = shelf;
            if (r < 0 || r >= s.rows.length) {
                return;
            }
            s.bar = false;
            s.moved = true;
            s.r = r;
            s.cols[r] = Math.max(0, Math.min(s.rows[r].items.length - 1, c));
            updateShelfDetails(false);
            keepPlace();
            drawShelf();
        }

        // Keys on the home: ←/→ along a row, ↑/↓ between rows, ↑ on the first row into the
        // bar (←/→ there change tab, ↓ back); OK plays a channel or opens a title (after the
        // PIN when it is blocked here), on a tab opens it; Back returns to the menu.
        function shelfKey(name) {
            var s = shelf;
            if (/^[0-9]$/.test(name)) { // a channel number, typed on the home
                digits.press(name);
                ui.digits(digits.pending());
                return;
            }
            if (s.tab === 'info' && aboutInHomeKey(name)) {
                return;
            }
            if (name === 'Back' && deps.homeFirst) { // home first: the bar, then leave the app?
                if (!s.bar) {
                    s.bar = true;
                    drawShelf();
                    return;
                }
                exitChoice = 'no';
                ui.showExit(exitChoice);
                return;
            }
            if (name === 'Back') {
                closeShelf();
                if (!(nav && ui.isListOpen())) {
                    openList();
                }
                armIdle();
                drawList();
                return;
            }
            if (s.loading && !s.bar) {
                return; // the bar answers while a tab's data comes, the cards once they are there
            }
            if (name === 'Enter') {
                if (s.bar && (s.tab === 'movies' || s.tab === 'series') && catalogFailed[vodKind(s.tab)]) {
                    showTab(s.tab, s.tab); // the catalog failed: OK asks again
                } else if (s.bar) {
                    openTab(s.tab);
                } else {
                    openShelfItem(shelfItem());
                }
                return;
            }
            if (name === 'EnterHold') {
                if (!s.bar && shelfItem()) {
                    openCardMenu(shelfItem());
                }
                return;
            }
            var from = s.tab;
            var moved = Home.move(s, name);
            if (moved === 'none') {
                return;
            }
            if (moved === 'tab') {
                showTab(from, s.tab);
            }
            s.moved = true;
            if (moved === 'moved') {
                updateShelfDetails(false);
                keepPlace();
            }
            drawShelf();
        }

        // aboutInHomeKey(name): keys on ⚙ (Sobre under the bar): ↓ or OK from the bar go into
        // it; there OK checks for a new version, ↓/↑ scroll the notes, ↑ at their top or Back
        // return to the bar. True when the key was Sobre's.
        function aboutInHomeKey(name) {
            var s = shelf;
            if (s.bar) {
                if (name === 'ArrowDown' || name === 'Enter') {
                    s.bar = false;
                    drawShelf();
                    return true;
                }
                return false;
            }
            if (name === 'Back') {
                s.bar = true; // Back in Sobre: the bar
                drawShelf();
            } else if (name === 'Enter') {
                aboutCheck();
            } else if (name === 'ArrowDown') {
                ui.scrollAboutNotes(1);
            } else if (name === 'ArrowUp' && !ui.scrollAboutNotes(-1)) {
                s.bar = true; // the notes at their top: the bar
                drawShelf();
            }
            return true;
        }

        // openTab(tab): OK on a tab of the bar: into its rows; Buscar opens the search box;
        // Sobre its screen (Back returns to the home).
        function openTab(tab) {
            if (tab === 'info') { // Sobre is under the bar: OK goes into it
                shelf.bar = false;
                drawShelf();
                return;
            }
            if (tab === 'search') {
                searching = true;
                ui.showSearch(query);
                return;
            }
            if (shelf.rows.length) {
                shelf.bar = false;
                updateShelfDetails(false);
                drawShelf();
            }
        }

        // cardKey(card): what a card is, to find it again when the home is built anew.
        function cardKey(card) {
            return card.channel ? 'c' + card.number : (card.vod || '') + ':' + (card.id != null ? card.id : 't' + card.tmdb);
        }

        function cardIndex(items, key) {
            for (var i = 0; i < items.length; i++) {
                if (cardKey(items[i]) === key) {
                    return i;
                }
            }
            return -1;
        }

        var homeReturn = null; // {row, key}: the card the picture was opened from (Back returns to it)
        // filePage: the title page a movie or series was started from ({kind, item, back,
        // episodes}): Back from the picture (and its end) reopens it, with its own Back chain
        // (an actor, the page before), instead of the home (2026-12-21).
        var filePage = null;

        // --- The channel strip: OK while a channel plays (home first): the current group's
        // channels over the bottom of the picture; ←/→ choose, ↑/↓ another group, OK tunes,
        // Back (or 8 s without a key) hides it ---

        var strip = null; // {groups: [name], g, items, at, id}
        var STRIP_MS = 8000;

        // stripGroups(): the groups of the playing channel's kind, in the list's order.
        function stripGroups() {
            var keep = sameKind();
            var seen = {};
            var out = [];
            var list = chs.list();
            for (var i = 0; i < list.length; i++) {
                var c = list[i];
                if (!keep(c) || seen[c.group || '']) {
                    continue;
                }
                seen[c.group || ''] = true;
                out.push(c.group || '');
            }
            return out;
        }

        function stripItems(group) {
            var keep = sameKind();
            return chs.list().filter(function (c) { return keep(c) && (c.group || '') === group; });
        }

        function openStrip() {
            var cur = chs.current();
            var groups = stripGroups();
            var g = Math.max(0, groups.indexOf(cur ? cur.group || '' : ''));
            strip = { groups: groups, g: g, items: stripItems(groups[g]), at: 0, id: 0, focus: 'cards', action: 0 };
            for (var i = 0; i < strip.items.length; i++) {
                if (cur && strip.items[i].number === cur.number) {
                    strip.at = i;
                }
            }
            loadEpgNow();
            drawStrip();
        }

        function drawStrip() {
            var s = strip;
            var id = ++s.id;
            var start = Math.max(0, Math.min(s.at - 1, s.items.length - SHELF_COLS));
            var cur = chs.current();
            var actions = stripActions();
            if (s.focus === 'actions' && !actions.length) {
                s.focus = 'cards';
            }
            ui.showStrip({ name: groupLabelOf(s.groups[s.g]), start: start, items: s.items.map(function (c, i) {
                var card = { channel: true, id: c.id, number: c.number, title: c.name, logo: c.logo || '' };
                nowOn(card);
                return { title: card.title, image: card.logo, shape: 'logo', sub: card.sub || '', progress: card.progress || 0,
                    selected: s.focus === 'cards' && i === s.at, mark: cur && cur.number === c.number ? 'play' : '' };
            }), info: stripInfo(s.items[s.at]), focus: s.focus, hint: t('strip.hint'),
                actions: actions.map(function (a, i) { return { label: a.label, selected: s.focus === 'actions' && i === s.action }; }) });
            deps.setTimeout(function () {
                if (strip === s && s.id === id) {
                    closeStrip();
                }
            }, STRIP_MS);
            askStripDesc(s, s.items[s.at]);
        }

        // stripInfo(c): the guide panel over the strip for channel c: its name, number and
        // quality; the programme on now (times, how far, what it is about once asked); what
        // comes next.
        function stripInfo(c) {
            if (!c) {
                return null;
            }
            var item = findNumber(c.number) || c;
            var g = epgNow ? epgNow[c.id] : null;
            var n = g && g.now;
            var hm = function (u) { var d = new Date(u * 1000); return (d.getHours() < 10 ? '0' : '') + d.getHours() + ':' + (d.getMinutes() < 10 ? '0' : '') + d.getMinutes(); };
            var progress = n && n.stop > n.start ? Math.max(0, Math.min(1, (now() / 1000 - n.start) / (n.stop - n.start))) : 0;
            return { title: [item.name, t('home.channel', { n: c.number }), item.quality || ''].filter(function (x) { return !!x; }).join(' \u00B7 '),
                now: n ? hm(n.start) + '\u2013' + hm(n.stop) + '  ' + n.title : '', progress: progress, desc: (n && n.desc) || '',
                next: g && g.next && g.next.length ? t('home.next', { list: g.next.slice(0, 2).map(function (x) { return hm(x.start) + ' ' + x.title; })
                    .join(' \u00B7 ') }) : '' };
        }

        // askStripDesc(s, c): what c's programme on now is about (the quick guide has no
        // description): its guide, once the cursor rests on it, then the panel again.
        function askStripDesc(s, c) {
            var g = c && epgNow ? epgNow[c.id] : null;
            var n = g && g.now;
            if (!n || n.desc || n.asked || !api.epg) {
                return;
            }
            deps.setTimeout(function () {
                if (strip !== s || s.items[s.at] !== c || n.asked) {
                    return;
                }
                n.asked = true;
                api.epg(c.id).then(function (list) {
                    var p = (list || []).filter(function (x) { return x.start === n.start; })[0];
                    if (p && p.desc) {
                        n.desc = p.desc;
                        if (strip === s && s.items[s.at] === c) {
                            drawStrip();
                        }
                    }
                }, noop);
            }, GUIDE_WAIT_MS);
        }

        // stripActions(): the buttons over the strip for the highlighted channel (no held OK
        // needed: the Samsungs cannot hold it): ★ favorite, and its quality when it has several.
        function stripActions() {
            var c = strip && strip.items[strip.at];
            var item = c ? findNumber(c.number) : null;
            if (!item) {
                return [];
            }
            var out = [{ id: 'fav', label: '\u2605 ' + t(item.favorite ? 'home.favRemove' : 'home.favAdd') }];
            if (item.copies && item.copies.length > 1) {
                out.push({ id: 'quality', label: t('home.quality', { q: item.quality || '' }) });
            }
            return out;
        }

        // stripActionKey(name): keys on the strip's buttons: ←/→ choose, OK acts, ↓ or Back
        // return to the cards.
        function stripActionKey(name) {
            var s = strip;
            var actions = stripActions();
            if (name === 'ArrowDown' || name === 'Back') {
                s.focus = 'cards';
            } else if (name === 'ArrowLeft' || name === 'ArrowRight') {
                s.action = Math.max(0, Math.min(actions.length - 1, s.action + (name === 'ArrowLeft' ? -1 : 1)));
            } else if (name === 'Enter') {
                var a = actions[s.action];
                var item = findNumber(s.items[s.at].number);
                if (a && item && a.id === 'fav') {
                    star({ id: item.id, number: item.number });
                    forgetTabs();
                } else if (a && item && a.id === 'quality') {
                    pickCopy(item); // the one on screen switches; another one plays in that quality
                    return;
                }
            } else if (name !== 'ArrowUp') {
                closeStrip();
                key(name);
                return;
            }
            drawStrip();
        }

        // stripGroup(dir): the strip on the next (1) or previous (-1) group, on its first card
        // (the previous: its last).
        function stripGroup(dir) {
            var s = strip;
            var g = s.g + dir;
            if (g < 0 || g >= s.groups.length) {
                return;
            }
            s.g = g;
            s.items = stripItems(s.groups[g]);
            s.at = dir < 0 ? Math.max(0, s.items.length - 1) : 0;
        }

        function groupLabelOf(name) {
            return name || t('list.otherGroup');
        }

        function closeStrip() {
            if (strip) {
                strip = null;
                ui.hideStrip();
            }
        }

        function stripKey(name) {
            var s = strip;
            if (s.focus === 'actions') {
                stripActionKey(name);
                return;
            }
            if (name === 'Back') {
                closeStrip();
            } else if (name === 'ArrowLeft' && s.at === 0) {
                stripGroup(-1); // the first card: the group before
                drawStrip();
            } else if (name === 'ArrowRight' && s.at >= s.items.length - 1) {
                stripGroup(1); // the last card: the next group
                drawStrip();
            } else if (name === 'ArrowLeft' || name === 'ArrowRight') {
                s.at = Math.max(0, Math.min(s.items.length - 1, s.at + (name === 'ArrowLeft' ? -1 : 1)));
                drawStrip();
            } else if (name === 'ArrowUp') {
                s.focus = 'actions'; // the buttons: ★ favorite, quality
                s.action = 0;
                drawStrip();
            } else if (name === 'ArrowDown') {
                stripGroup(1);
                drawStrip();
            } else if (name === 'EnterHold') {
                var held = s.items[s.at];
                if (held) {
                    openCardMenu({ channel: true, number: held.number, title: held.name });
                }
            } else if (name === 'Enter') {
                var c = s.items[s.at];
                var cur = chs.current();
                if (!c || (cur && cur.number === c.number)) {
                    closeStrip(); // the channel already playing: the strip goes, nothing restarts
                    return;
                }
                if (chs.byNumber(c.number)) {
                    zapFavorites = false;
                    playCurrent();
                }
                drawStrip();
                var drawn = s.id; // every key redraws it (a new id): the viewer still using it keeps it
                deps.setTimeout(function () { // tuned: the strip goes a moment later, as Google TV's
                    if (strip === s && s.id === drawn) {
                        closeStrip();
                    }
                }, 1500);
            } else if (name === 'Guide' || name === 'ChannelList') {
                closeStrip(); // the key that opened it closes it
            } else { // any other key: the strip goes, the key does what it does
                closeStrip();
                key(name);
            }
        }
        var suspendedPlaying = false; // something played when the app went to the background

        // openHome(back): the home on Início over the list (the list stays under it), on the
        // card back names ({row, key}) when it is still there.
        function openHome(back, inBar) {
            closeStrip();
            if (!(nav && ui.isListOpen())) {
                var q = query;
                openList();
                query = q; // Buscar keeps what was typed
            }
            openShelf(back, inBar);
        }

        // leaveToHome(): Back from the picture (home first): a movie's or episode's place is
        // saved, the picture stops, the home shows on the card it came from. A channel, radio
        // or camera opened from its card goes on behind it as its preview (2026-12-17).
        function leaveToHome() {
            var ch = !file && playingUrl && chs ? chs.current() : null;
            var started = channelStarted;
            var ret = takeFilePage(file);
            endFile();
            forgetFile();
            tuneSeq++;
            loadingId++;
            playingUrl = null;
            ui.hideLoading();
            if (ch && ch.id != null && api.tune && homeReturn && homeReturn.key === 'c' + ch.number) {
                openHome(homeReturn);
                keepBehind(ch, homeReturn.key, started);
                return;
            }
            player.stop();
            tell(0);
            openHome(homeReturn);
            if (ret) {
                pageOverHome(ret.kind, ret.item, ret.episode, ret.back);
            }
        }

        // pageOverHome(kind, item, episodeId, back): a title's page straight after its file
        // stopped or ended: the home is there under it (for Back) but hidden, the title's
        // loading screen until the page draws (2026-12-21: the home showed for a second);
        // when the page cannot come, the home.
        function pageOverHome(kind, item, episodeId, back) {
            hideShelf();
            ui.showLoading({ number: '', name: item.title || item.name || '' });
            openTitle(kind, item, episodeId, back, true);
        }

        // keepFilePage(p, episodes): the page p starts a title from (episodes: from its
        // episodes view). Its Back keeps going where it went, but never to a paused file (it
        // ends now) nor to a trailer behind the home (it stops).
        function keepFilePage(p, episodes) {
            var back = p.back;
            if (back && back.file) {
                back = deps.homeFirst ? { shelf: true } : null;
            } else if (back && back.shelf && back.preview) {
                back = { shelf: true };
            }
            filePage = { kind: p.kind, item: p.item, back: back, episodes: !!episodes };
        }

        // takeFilePage(f): the page file f (playing, or just ended) was started from (null
        // when there is none, or f is another title); used once.
        function takeFilePage(f) {
            var p = filePage;
            filePage = null;
            if (!p || !f || !titleOf(p, f)) {
                return null;
            }
            return { kind: p.kind, item: p.item, back: p.back, episode: p.episodes && f.kind === 'episode' ? f.id : null };
        }

        // keepBehind(ch, key, started): the channel playing goes on as the live preview of its
        // card (key): the server ends the viewing and holds it as a preview (busy: it stops).
        function keepBehind(ch, key, started) {
            previewSeq++; // a rest timer of before does nothing
            var mine = { key: key, live: true, id: ch.id, picture: !isRadio(ch), started: started };
            preview = mine;
            ui.hideRadio();
            drawShelf();
            api.tune(ch.id, false, 0, true).then(function (r) {
                if (r && r.busy && preview === mine) {
                    stopPreview(); // no place for it as a preview
                }
            }, noop);
            deps.setTimeout(function () {
                if (preview === mine) {
                    stopPreview();
                }
            }, LIVE_PREVIEW_MAX_MS);
        }

        // openCardMenu(card): held OK on a card (Google TV's options): ★ favorite (a channel, a
        // movie, a series) and, for a channel in several copies, its quality.
        function openCardMenu(card) {
            var options = [];
            var ch = card.channel ? findNumber(card.number) : null;
            var fav = card.channel ? !!(ch && ch.favorite) : !!vodFav(card.vod, card.id);
            if (card.channel ? !!ch : (card.vod === 'movie' || card.vod === 'series') && card.id != null) {
                options.push({ id: 'fav', label: t(fav ? 'home.favRemove' : 'home.favAdd') });
            }
            if (ch && ch.copies && ch.copies.length > 1) {
                options.push({ id: 'quality', label: t('home.quality', { q: ch.quality || '' }) });
            }
            if (!options.length) {
                if (card.channel) {
                    flash(t('msg.noChannel', { n: card.number })); // gone from the list
                }
                return;
            }
            options.push({ id: 'back', label: t('title.back') });
            openChoice({ title: card.title, options: options, back: 'back' }, function (id) {
                if (id === 'fav') {
                    star(card.channel ? { id: ch.id, number: ch.number } : { id: card.id, vod: card.vod, name: card.title, title: card.title,
                        logo: card.logo || '', progress: card.progress || 0 });
                    forgetTabs();
                    refreshTab(shelf && shelf.tab);
                } else if (id === 'quality') {
                    pickCopy(ch);
                }
            });
        }

        // holdable(): a held OK means something here (a card of the home): main.js holds OK
        // back until it is let go (or held: the card's menu).
        function holdable() {
            if (strip && strip.focus === 'cards' && !choice && !pinOpen && exitChoice === null) {
                return !!strip.items[strip.at]; // a strip card: its menu
            }
            return !!(shelf && shelf.shown && !shelf.bar && !page && !pinOpen && !choice && exitChoice === null && !person && !about &&
                Home.current(shelf));
        }

        // openShelfItem(item): its page over the screen (Back returns to it): the playlist's,
        // its info page when the playlist lacks it, after the PIN when it is blocked here.
        function openShelfItem(item) {
            if (!item) {
                return;
            }
            var row = shelf.rows[shelf.r];
            homeReturn = row ? { tab: shelf.tab, row: row.id, key: cardKey(item) } : null;
            keepPlace();
            if (item.idleTv) {
                return; // another TV playing nothing: nothing to join
            }
            if (item.actor) { // an actor: their page (Back returns to the home)
                hideShelf();
                openPerson(item.id, 'home');
                return;
            }
            if (item.channel) { // a channel: it plays full screen
                if (!chs.byNumber(item.number)) {
                    flash(t('msg.noChannel', { n: item.number })); // gone from the list: the home stays
                    return;
                }
                if (preview && preview.live && preview.key === cardKey(item)) {
                    handOver = preview; // its stream becomes the channel: closeShelf leaves it on
                    preview = null;
                }
                closeShelf();
                playCurrent();
                if (nav && ui.isListOpen()) {
                    closeList();
                }
                return;
            }
            if (item.locked && item.play) {
                openPin(item.play, item.title, function () { showShelfItem(item); });
                return;
            }
            showShelfItem(item);
        }

        function showShelfItem(item) {
            var back = { shelf: true }; // the home goes once the page draws (openTitle)
            if (preview && !preview.live && preview.key === cardKey(item)) {
                back.preview = preview.key; // its background trailer goes on behind the page
            }
            var kind = item.vod === 'series' ? 'series' : 'movie';
            if (item.id == null) {
                openTitle(kind, infoItem(item.tmdb, item.title, item.year, item.logo, item.number), null, back);
                return;
            }
            openTitle(kind, item, null, back);
        }

        // byTmdb(row): a row whose details come from TMDB by its id: not in the playlist, or
        // blocked here (its playlist details are refused until the PIN).
        function byTmdb(row) {
            return !!(row && row.tmdb && (row.id == null || row.locked));
        }

        // actorsEmpty(): why Atores has no rows (an i18n key).
        function actorsEmpty() {
            if (actors.failed) {
                return info.tmdb ? 'list.actorsFailed' : 'list.actorsNeedTmdb';
            }
            return 'list.noActors';
        }

        // loadCatalog(kind): the movies or series, once; the list shows them when they arrive.
        function loadCatalog(kind) {
            if (catalogLoading[kind]) {
                return;
            }
            catalogLoading[kind] = true;
            api.vodCatalog(kind).then(function (data) {
                catalogLoading[kind] = false;
                catalog[kind] = Vod.items(data, kind);
                refreshTab(kind === 'movie' ? 'movies' : 'series');
                if (wanted && wanted.kind === kind) { // the title playing: the cursor on it
                    for (var i = 0; i < catalog[kind].length; i++) {
                        if (catalog[kind][i].id === wanted.id) {
                            remembered[kind === 'movie' ? 'movies' : 'series'] = catalog[kind][i].number;
                        }
                    }
                    wanted = null;
                }
                if (nav && ui.isListOpen() && vodKind(mode) === kind) {
                    var inMenu = nav.view(1).focus === 'menu';
                    rebuild(remembered[mode]);
                    if (inMenu) {
                        nav.focusMenu();
                    }
                    drawList();
                }
            }, function () {
                catalogLoading[kind] = false;
                catalogFailed[kind] = true;
                refreshTab(kind === 'movie' ? 'movies' : 'series'); // the home's tab says so (OK tries again)
                if (nav && vodKind(mode) === kind) {
                    flash(t('msg.vodFailed'));
                }
            });
        }

        // The details panel: what the guide says about the highlighted movie or series (in
        // a series' episodes, about the series), asked when the cursor rests.
        function updateDetails(immediate) {
            var cur = nav.view(1).current;
            var seq = ++detailsSeq;
            if (mode === 'episodes' && episodes) {
                cur = { id: episodes.series.id, name: episodes.series.name, logo: episodes.series.logo };
            }
            if (!cur) {
                details = null;
                return;
            }
            var kind = mode === 'movies' || cur.vod === 'movie' ? 'movie' : 'series';
            var tmdbRow = byTmdb(cur) ? cur : null;
            var key = tmdbRow ? 'tmdb ' + kind + ' ' + cur.tmdb : kind + ' ' + cur.id;
            var logo = cur.logo || '';
            details = { name: cur.name, image: logo, loading: true, meta: '', synopsis: '', cast: '' };
            var shown = details;
            function fill(d) {
                fillDetails(shown, d, cur.name, logo);
            }
            if (detailsCache[key]) {
                fill(detailsCache[key]);
                return;
            }
            var ask = function () {
                if (seq !== detailsSeq) {
                    return;
                }
                loadDetails(kind, cur.id, function (d) {
                    if (seq === detailsSeq && nav) {
                        fill(d);
                        drawList();
                    }
                }, function () {
                    if (seq === detailsSeq && nav) {
                        shown.loading = false;
                        drawList();
                    }
                }, tmdbRow);
            };
            if (immediate) {
                ask();
            } else {
                deps.setTimeout(ask, GUIDE_WAIT_MS);
            }
        }

        // fillDetails(view, d, name, logo): a title's details view ({name, image, meta,
        // synopsis, cast, loading}) from what the guide said (d; null: nothing).
        function fillDetails(view, d, name, logo) {
            d = d || {};
            view.loading = false;
            // A series from TMDB: its years, first episode to last ("Dark (2017–2020)").
            view.name = d.years && !/\((19|20)\d{2}/.test(name || '') ? name + ' (' + d.years + ')' : Vod.withYear(name, d.released);
            view.image = d.image || logo || '';
            view.synopsis = d.synopsis || '';
            view.cast = d.cast || '';
            view.backdrop = d.backdrop || '';
            view.meta = [d.genre, d.years ? '' : d.released, d.duration, d.rating > 0 ? '\u2605 ' + Number(d.rating).toFixed(1) : '']
                .filter(function (x) { return !!x; }).join(' · ');
        }

        // TMDB's episodes of a season ('series id/season' → {episode number → {name, overview,
        // still, runtime}}), asked once; null while asked.
        var seasonCache = {};
        function loadSeason(seriesId, season, done) {
            var key = seriesId + '/' + season;
            if (seasonCache[key] !== undefined || !api.vodSeason) {
                return;
            }
            seasonCache[key] = null;
            api.vodSeason(seriesId, season).then(function (list) {
                if (!list || !list.length) {
                    delete seasonCache[key]; // nothing yet (the series' details first): asked again next time
                    return;
                }
                var byNumber = {};
                for (var i = 0; i < list.length; i++) {
                    byNumber[list[i].episode] = list[i];
                }
                seasonCache[key] = byNumber;
                if (done) {
                    done();
                }
            }, function () {
                delete seasonCache[key]; // asked again next time
            });
        }

        function tmdbEpisode(seriesId, season, episode) {
            var s = seasonCache[seriesId + '/' + season];
            return s ? s[episode] || null : null;
        }

        // loadDetails(kind, id, done, fail, tmdbRow): what the guide says about a movie or
        // series ('movie' | 'series'), asked once and kept; with tmdbRow ({tmdb, title,
        // year}), TMDB's details of that title by its id instead.
        function loadDetails(kind, id, done, fail, tmdbRow) {
            var key = tmdbRow ? 'tmdb ' + kind + ' ' + tmdbRow.tmdb : kind + ' ' + id;
            if (detailsCache[key]) {
                done(detailsCache[key]);
                return;
            }
            var ask = tmdbRow ? (api.tmdbDetails ? api.tmdbDetails(kind, tmdbRow.tmdb, tmdbRow.title, tmdbRow.year) :
                Promise.reject(new Error('tmdb'))) : api.vodDetails(kind, id);
            ask.then(function (d) {
                detailsCache[key] = d || {};
                done(detailsCache[key]);
            }, fail || noop);
        }

        // The title page: OK on a movie or a series shows what it is, over the list (which
        // stays, so Back is where it was), with buttons to play it or go back.
        // openTitle(kind, item, episodeId, back): with episodeId (a series' episode playing),
        // the page opens on its seasons and episodes, on that one. back ({person, closeList}):
        // opened from an actor, Back returns there (as a browser goes back).
        // An item with info (a title the playlist lacks: {tmdb, title, year}) opens in info
        // mode: TMDB's details, no playback buttons; when TMDB's answer says the playlist
        // has it after all, its own page opens instead.
        function openTitle(kind, item, episodeId, back, overHome) {
            var seq = ++titleSeq;
            var ask = item.info ? Promise.resolve(null) : kind === 'movie' ? movieAnswer(item) : api.vodSeries(item.id);
            var from = mode;
            ui.showBusy();
            ask.then(function (answer) {
                if (seq === titleSeq) {
                    ui.hideBusy();
                    if (overHome) {
                        ui.hideLoading();
                    }
                }
                if (seq !== titleSeq || !(nav && ui.isListOpen()) || choice || exitChoice !== null) {
                    if (overHome && seq === titleSeq && shelf && !shelf.shown) {
                        drawShelf(); // the page will not draw (a dialog came up): the home
                    }
                    return;
                }
                if (!item.title && !item.name && answer && answer.name) {
                    item.name = answer.name; // opened without a name (the other version): the server's
                }
                // The screen it was opened from stays up until the page is there (the old list
                // under the home must never show while the page is asked).
                var previewKey = back && back.shelf && back.preview && preview && preview.key === back.preview ? back.preview : '';
                if ((back && back.shelf) || overHome) {
                    hideShelf(!!previewKey); // its trailer goes on behind the page
                }
                if (back && back.person && person) {
                    closePerson();
                }
                var shown = { kind: kind, item: item, from: from, back: back || null, answer: answer, info: !!item.info, previewKey: previewKey,
                    buttons: item.info ? [{ id: 'back', label: t('title.back') }] : withFav(titleButtons(kind, answer), kind, item.id), index: 0,
                    view: { name: item.title || item.name, image: item.logo || '', meta: '', synopsis: '', cast: '', loading: true } };
                page = shown;
                idleId++; // the list under it stays while the page shows
                if (episodeId) {
                    openEpisodes(shown, episodeId);
                } else {
                    drawTitle();
                }
                loadDetails(kind === 'movie' ? 'movie' : 'series', item.id, function (d) {
                    if (page === shown && item.info && d && d.play && !d.play.locked) {
                        openTitle(d.play.kind === 'series' ? 'series' : 'movie', { id: d.play.id, number: item.number,
                            name: item.title || item.name, title: item.title, logo: item.logo }, null, back);
                        return;
                    }
                    if (page === shown) {
                        fillDetails(shown.view, d, item.title || item.name, item.logo);
                        shown.view.where = item.info && !(d && d.play) ? whereLine(d) : ''; // the playlist lacks it: where to watch it
                        addDetailButtons(shown, d);
                        schedulePagePreview(shown, d); // its trailer behind the page, after a rest
                        if (item.info && d && d.play && d.play.locked && !shown.unlock) { // blocked here: Assistir asks the PIN
                            shown.unlock = d.play;
                            shown.buttons.unshift({ id: 'unlock', label: t('title.play') });
                        }
                        drawTitle();
                    }
                }, function () {
                    if (page === shown) {
                        shown.view.loading = false;
                        drawTitle();
                    }
                }, item.info ? item : null);
            }, function () {
                if (seq === titleSeq) {
                    ui.hideBusy();
                    flash(t('msg.vodFailed'));
                    if (overHome) {
                        ui.hideLoading();
                    }
                    if (((back && back.shelf) || overHome) && shelf) {
                        drawShelf();
                    }
                }
            });
        }

        // addDetailButtons(p, d): once its details are known, the page gains Trailer (TMDB
        // has one) and Elenco (a cast from TMDB), before Voltar.
        function addDetailButtons(p, d) {
            p.cast = castOf(d).filter(function (x) { return !!x.id; });
            p.trailers = (d && d.trailers && d.trailers.length) ? d.trailers : d && d.trailer ? [d.trailer] : [];
            var has = function (id) { return p.buttons.some(function (b) { return b.id === id; }); };
            // before ★ Favoritar and Voltar, which stay last
            var tail = function () { return p.buttons.length - (has('fav') ? 2 : 1); };
            if (p.trailers.length && !has('trailer')) {
                p.buttons.splice(tail(), 0, { id: 'trailer', label: t('title.trailer') });
            }
            p.collection = d && d.collection && d.collection.id ? d.collection : null;
            if (p.collection && !has('collection')) {
                p.buttons.splice(tail(), 0, { id: 'collection', label: t('title.collection') });
            }
            if (p.cast.length && !has('cast')) {
                p.buttons.splice(tail(), 0, { id: 'cast', label: t('title.castButton') });
            }
        }

        // --- Trailers: the server's copy of the YouTube video in the TV's own player (never
        // YouTube's player, the web player included), with the timeline bar; the next trailer
        // when one cannot be fetched. ---

        var trailer = null;          // {keys, i, page, mode: 'file', playing, channel, back}
        var fileComing = false;      // a movie coming back (after a trailer, or the app shown again): the list must not tune a channel
        var quietFile = false;       // the next file starts under the page (back after a trailer)

        function playTrailer(p) {
            // Its own trailer plays behind the page: it goes on, full screen, from where it is
            // (2026-12-17), instead of starting again.
            var at = preview && !preview.live && p.previewKey === preview.key ? (p.trailers || []).indexOf(preview.trailer) : -1;
            if (at >= 0 && !file && !playingUrl) {
                var started = !!preview.started;
                preview = null;
                previewSeq++;
                closeTitle();
                if (nav && ui.isListOpen()) {
                    dismissList();
                }
                trailer = { keys: p.trailers, i: at, page: p, mode: 'file', playing: false, channel: false, back: null };
                if (started) {
                    ui.hideLoading();
                    trailerBar();
                } else {
                    ui.showLoading({ number: '', name: t('trailer.loading', { name: p.view.name }) }); // until it shows
                }
                return;
            }
            stopPreview(); // the background one gives way to the full-screen trailer
            var tr = { keys: p.trailers, i: 0, page: p, mode: 'file', playing: false, channel: !file && !fileBack && !!playingUrl, back: null }; // a channel was playing: it comes back
            if (file) { // it comes back where it was once the trailer ends
                var st = statusOf(file) || file.status;
                tr.back = { kind: file.kind, item: { id: file.id, number: file.number, name: file.name }, mode: file.mode,
                    position: st.position || 0 };
                endFile();
            }
            player.stop();
            playingUrl = null;
            closeTitle();
            if (nav && ui.isListOpen()) {
                dismissList();
            }
            trailer = tr;
            trailerFromServer(tr);
        }

        // trailerFromServer(tr): the server's copy of trailer tr.i (fetched the first time,
        // which can take a while: the loading screen says it is a trailer).
        function trailerFromServer(tr) {
            ui.showLoading({ number: '', name: t('trailer.loading', { name: tr.page.view.name }) });
            var url = api.trailerUrl(tr.keys[tr.i]);
            player.playFile({ url: url, proxy: url }, 0);
        }

        // trailerFailed(): this one cannot play: the next, or give up with a message.
        function trailerFailed() {
            var tr = trailer;
            if (tr.mode === 'file' && tr.i + 1 < tr.keys.length) {
                tr.i++;
                trailerFromServer(tr);
                return;
            }
            flash(t('trailer.failed'));
            stopTrailer();
        }

        // The trailer's bar (the server's copy): "Trailer · <title>", where it is; up for a
        // few seconds after a key, always while paused.
        var trailerBarId = 0;
        function trailerBar() {
            var tr = trailer;
            if (!tr || tr.mode !== 'file') {
                return;
            }
            var id = ++trailerBarId;
            var from = now();
            tr.barUp = true;
            (function draw() {
                if (id !== trailerBarId || trailer !== tr) {
                    return;
                }
                if (!tr.paused && now() - from >= BAR_MS) {
                    tr.barUp = false;
                    ui.hideVodBar();
                    return;
                }
                var st = player.fileStatus() || { position: 0, duration: 0 };
                ui.showVodBar({ name: t('title.trailer') + ' \u00B7 ' + tr.page.view.name, position: st.position || 0,
                    duration: st.duration || 0, paused: !!tr.paused, subs: false });
                deps.setTimeout(draw, 1000);
            })();
        }

        // stopTrailer(): back to the page it came from; a channel that played plays again.
        function stopTrailer() {
            var tr = trailer;
            if (!tr) {
                return;
            }
            trailer = null;
            trailerBarId++;
            ui.hideVodBar();
            ui.hideLoading();
            player.stop();
            // The page first: a TV's player can hold the app for seconds while it starts the
            // channel again (2026-12-09: the page came 16 s after a trailer ended).
            reopenPage(tr.page);
            if (tr.back) {
                resumeAfterTrailer(tr.back);
            } else if (tr.channel) {
                deps.setTimeout(function () {
                    if (!trailer && !file && chs && chs.current()) {
                        playCurrent();
                    }
                }, 0);
            }
        }

        // resumeAfterTrailer(b): the movie or episode the trailer stopped, again where it was,
        // under the page (no channel tunes meanwhile: the list reloading would tune one).
        function resumeAfterTrailer(b) {
            fileComing = true;
            api.vodPlay(b.kind, b.item.id).then(function (info) {
                fileComing = false;
                if (trailer || file) {
                    return;
                }
                quietFile = true;
                beginFile(b.kind, b.item, info, b.position, b.mode, false, function () { quietFile = false; });
            }, function () {
                fileComing = false;
            });
        }

        // Keys during a trailer: OK pauses or plays, ←/→ 10 s (the server's copy), Back ends it.
        function trailerKey(name) {
            if (name === 'Back' && trailer.barUp) { // its timeline up: Back only hides it (2026-12-17)
                trailerBarId++;
                trailer.barUp = false;
                ui.hideVodBar();
            } else if (name === 'Back') {
                stopTrailer();
            } else if (name === 'Enter' || name === 'PlayPause' || name === 'Play' || name === 'Pause') {
                trailer.paused = player.fileTogglePause();
                trailerBar();
            } else if ((name === 'ArrowLeft' || name === 'ArrowRight') && trailer.mode === 'file') {
                player.fileSeekBy(name === 'ArrowLeft' ? -SEEK_S : SEEK_S);
                trailerBar();
            } else if ((name === 'ArrowUp' || name === 'ArrowDown') && trailer.mode === 'file') {
                trailerBar();
            }
        }

        // pickCast(p): the page's cast as photos, as on the pause screen (the page and the menu
        // give way): ←/→ choose, OK opens the actor, Back comes back to the page.
        var castPick = null; // {p, at}

        function pickCast(p) {
            // Its trailer plays behind the page: the list under it stays (closing it hides the
            // home, which stops the trailer); Elenco's keys come before the list's.
            var keep = preview && !preview.live && p.previewKey === preview.key;
            closeTitle();
            if (nav && ui.isListOpen() && !keep) {
                dismissList();
            }
            castPick = { p: p, at: 0, top: 0 };
            drawCastPick();
        }

        function drawCastPick() {
            var c = castPick;
            c.top = castTop(c.p.cast.length, c.at, c.top);
            var shown = castShown(c.p.cast, c.at, c.top);
            // The page's background (2026-12-17): its trailer behind, else its picture.
            ui.showPauseInfo({ label: t('title.castButton'), name: c.p.view.name, line: '', meta: '', synopsis: '',
                people: shown.people, castMore: shown.more, backdrop: c.p.view.backdrop || '',
                preview: !!(preview && !preview.live && c.p.previewKey && c.p.previewKey === preview.key) });
        }

        function castPickKey(name) {
            var c = castPick;
            if (name === 'ArrowLeft' || name === 'ArrowRight') {
                c.at = Math.max(0, Math.min(c.p.cast.length - 1, c.at + (name === 'ArrowLeft' ? -1 : 1)));
                drawCastPick();
            } else if (name === 'Enter') {
                castPick = null;
                ui.hidePauseInfo();
                openPerson(c.p.cast[c.at].id, 'page', c.p);
            } else if (name === 'Back') {
                castPick = null;
                ui.hidePauseInfo();
                if (preview && !preview.live && c.p.previewKey === preview.key) {
                    // Its trailer plays behind: the same page again at once (asking for it anew
                    // would leave a moment without a page, and the trailer would stop).
                    if (!(nav && ui.isListOpen())) {
                        openListOn(c.p.from, c.p.item.number);
                    }
                    page = c.p;
                    idleId++;
                    drawTitle();
                    return;
                }
                reopenPage(c.p);
            }
        }

        // reopenPage(p): the title's page again, over its list.
        function reopenPage(p) {
            if (!(nav && ui.isListOpen())) {
                openListOn(p.from, p.item.number);
            }
            openTitle(p.kind, p.item, null, p.back);
        }

        // --- Sobre: the TV, versions, the catalog, what plays, the sources, the admin page ---

        var about = null; // {status}: the Sobre screen is up

        // openAbout(embedded): Sobre: its own screen, or (embedded) under the home's bar on
        // the ⚙ tab (keys reach it through the home; focus: the cursor left the bar).
        function openAbout(embedded) {
            about = { status: '', embedded: !!embedded };
            drawAbout();
            showInfo(); // fresh versions; drawAbout again when they come
            api.infoCounts().then(function (c) {
                counts = c;
                if (about) {
                    drawAbout();
                }
            }, noop);
        }

        function drawAbout() {
            var dev = (deps.device && deps.device()) || {};
            var rows = [];
            var add = function (key, value) {
                if (value) {
                    rows.push({ label: t(key), value: value });
                }
            };
            add('about.tv', [info.tvName, dev.model].filter(function (x) { return !!x; }).join(' \u00B7 '));
            add('about.network', dev.ip || '');
            add('about.versions', t('about.versionsValue', { app: info.appVersion || '\u2014', server: info.serverVersion || '\u2014' }));
            if (counts) {
                add('about.channels', t('about.channelsValue', { c: grouped(counts.channels), r: grouped(counts.radios), k: grouped(counts.cameras) }));
                add('about.vod', t('about.vodValue', { m: grouped(counts.movies), s: grouped(counts.series), e: grouped(counts.episodes) }));
            }
            var playing = '';
            if (file) {
                var st = statusOf(file) || file.status;
                playing = fileTitle(file) + ' \u00B7 ' + Vod.clock(st.position || 0) + (st.duration ? ' / ' + Vod.clock(st.duration) : '');
            } else if (chs && chs.current()) {
                playing = chs.current().number + ' \u00B7 ' + chs.current().name;
            }
            add('about.playing', playing);
            add('about.sources', [info.tmdb ? t('about.tmdb') : t('about.guide'), info.subtitles ? t('about.subdl') : '',
                info.tmdb ? t('about.introdb') : ''] // TheIntroDB is asked by the TMDB id
                .filter(function (x) { return !!x; }).join(' \u00B7 '));
            // focus: Verificar atualização is under the cursor (in the home: once it left the bar).
            ui.showAbout({ title: 'tvlive', rows: rows, embedded: !!about.embedded,
                focus: !about.embedded || !!(shelf && !shelf.bar), notesTitle: t('about.notes'), notes: aboutNotes(),
                qr: info.adminQr || '', hint: t('info.hint'),
                url: info.adminUrl ? info.adminUrl.replace(/^https?:\/\//, '').replace(/\/$/, '') : '',
                credit: info.tmdb ? t('info.tmdb') : '', button: t('about.check'), status: about.status });
        }

        // aboutNotes(): what changed in each version, newest first, in the TV's language
        // (the section scrolls).
        function aboutNotes() {
            var lang = t('lang');
            return (deps.notes || []).map(function (n) {
                var ymd = String(n.date || '').split('-');
                return { version: n.version, date: t('about.noteDate', { y: ymd[0], m: ymd[1], d: ymd[2] }), lines: n[lang] || n.en || [] };
            });
        }

        // announceUpdate(): the first start on a new version says so for a while (not the
        // first start ever); the version is kept for next time.
        var LAST_VERSION_KEY = 'tvlive.lastVersion';
        function announceUpdate() {
            var version = deps.appVersion;
            if (!version || !deps.storage) {
                return;
            }
            var before = null;
            try { before = deps.storage.getItem(LAST_VERSION_KEY); } catch (e) { /* no storage */ }
            if (before === version) {
                return;
            }
            try { deps.storage.setItem(LAST_VERSION_KEY, version); } catch (e) { /* storage full */ }
            if (!before) {
                return;
            }
            brief(t('msg.updated', { version: version }));
        }

        function closeAbout() {
            about = null;
            ui.hideAbout();
        }

        // Keys on Sobre: OK checks for a new interface (offered at once when there is one),
        // ↑/↓ scroll the release notes, Back returns to the menu.
        function aboutKey(name) {
            if (name === 'ArrowDown' || name === 'ArrowUp') {
                ui.scrollAboutNotes(name === 'ArrowDown' ? 1 : -1);
            } else if (name === 'Back') {
                closeAbout();
                if (shelf) { // opened from the home's ⚙: back to it
                    idleId++;
                    drawShelf();
                    return;
                }
                armIdle();
            } else if (name === 'Enter') {
                aboutCheck();
            }
        }

        // aboutCheck(): Sobre's Verificar atualização: a newer interface is offered at once
        // (over the home when Sobre is in it), else Sobre says the TV is up to date.
        function aboutCheck() {
            if (!about) {
                return;
            }
            if (!deps.offerUpdates || !api.appManifest) {
                about.status = t('about.noUpdates');
                drawAbout();
                return;
            }
            about.status = t('about.checking');
            drawAbout();
            api.appManifest().then(function (m) {
                if (!about) {
                    return;
                }
                if (m && newer(m.version, deps.appVersion)) {
                    if (!about.embedded) { // its own screen goes; in the home, the home stays under the offer
                        closeAbout();
                        if (nav && ui.isListOpen()) {
                            closeList();
                        }
                    }
                    updateDeclined = '';
                    updateOffer = m.version;
                    offerUpdate(true);
                    return;
                }
                about.status = t('about.upToDate', { version: deps.appVersion || '' });
                drawAbout();
            }, function () {
                if (about) {
                    about.status = t('about.checkFailed');
                    drawAbout();
                }
            });
        }

        // --- An actor's page: who they are, and their films and series, oldest first ---

        var person = null;    // {data, from: 'pause' | 'page', at, top}: the actor shown
        var personSeq = 0;
        var PERSON_ROWS = 8;  // filmography rows shown at once; the window follows the cursor

        // openCollection(id, ret): a film series on the actor's screen: its poster, name,
        // overview and films in release order (▶ on what plays); Back comes back to the page.
        function openCollection(id, ret, from) {
            var seq = ++personSeq;
            ui.showBusy();
            api.collection(id).then(function (c) {
                if (seq !== personSeq) {
                    return;
                }
                ui.hideBusy();
                showScreen({ name: c.name, photo: c.poster, bio: c.overview, credits: c.films || [] }, from || 'page', ret,
                    t('collection.films'));
            }, function () {
                if (seq === personSeq) {
                    ui.hideBusy();
                    flash(t('collection.failed'));
                    if (ret) {
                        reopenPage(ret);
                    }
                }
            });
        }

        // showScreen(d, from, ret, heading): the actor's screen with d ({name, photo, birthday,
        // deathday, age, place, bio, credits}), the cursor on the first one that plays.
        function showScreen(d, from, ret, heading) {
            var credits = (d && d.credits) || [];
            var at = 0;
            for (var i = credits.length - 1; i >= 0; i--) {
                if (credits[i].play) {
                    at = i;
                }
            }
            d.credits = credits;
            person = { data: d, from: from, at: at, top: 0, ret: ret, heading: heading };
            drawActor();
        }

        // openPerson(id, from, ret): from 'pause', 'page' (ret: the page to come back to) or
        // 'list' (an actor of Atores or Buscar: Back returns to the list).
        function openPerson(id, from, ret) {
            var seq = ++personSeq;
            ui.showBusy();
            api.person(id).then(function (d) {
                if (seq !== personSeq) {
                    return;
                }
                ui.hideBusy();
                showScreen(d, from, ret, t('person.films'));
            }, function () {
                if (seq === personSeq) {
                    ui.hideBusy();
                    flash(t('person.failed'));
                    if (ret) {
                        reopenPage(ret);
                    }
                    if (from === 'list') {
                        armIdle();
                    }
                }
            });
        }

        function drawActor() {
            var d = person.data;
            var n = d.credits.length;
            person.top = Math.max(0, Math.min(person.at - Math.floor(PERSON_ROWS / 2), n - PERSON_ROWS));
            var rows = [];
            for (var i = person.top; i < Math.min(n, person.top + PERSON_ROWS); i++) {
                var c = d.credits[i];
                rows.push({ label: c.year + ' \u00B7 ' + c.title + (c.character ? ' \u00B7 ' + c.character : ''),
                    play: !!c.play, selected: i === person.at, poster: c.poster || '' });
            }
            var life = '';
            if (d.birthday && d.deathday) {
                life = t('person.lived', { from: d.birthday, to: d.deathday }) + (d.age ? ' ' + t('person.age', { n: d.age }) : '');
            } else if (d.birthday) {
                life = t('person.born', { date: d.birthday }) + (d.age ? ' ' + t('person.age', { n: d.age }) : '');
            }
            ui.showPerson({ name: d.name || '', photo: d.photo || '', facts: [life, d.place].filter(function (x) { return !!x; }).join(' \u00B7 '),
                bio: d.bio || '', heading: person.heading || t('person.films'), credits: rows,
                more: { above: person.top > 0, below: person.top + PERSON_ROWS < n } });
        }

        function closePerson() {
            person = null;
            personSeq++;
            ui.hideBusy();
            ui.hidePerson();
        }

        // Keys on the actor's page: ↑/↓ through the films and series, OK on one that plays
        // opens its page, Back returns to where the actor was opened from.
        function personKey(name) {
            var p = person;
            var n = p.data.credits.length;
            if (name === 'ArrowUp' || name === 'ArrowDown') {
                p.at = Math.max(0, Math.min(n - 1, p.at + (name === 'ArrowUp' ? -1 : 1)));
                drawActor();
            } else if (name === 'Enter') {
                var c = p.data.credits[p.at];
                if (!c || (!c.play && !c.tmdbId)) {
                    return;
                }
                if (c.play && c.play.locked) { // blocked here: after the PIN
                    openPin(c.play, c.title, function () { openCredit(p, c); });
                    return;
                }
                openCredit(p, c);
            } else if (name === 'Back') {
                closePerson();
                if (p.from === 'home' && shelf) { // opened from the home: back to its screen
                    if (!(nav && ui.isListOpen())) {
                        openList();
                    }
                    idleId++;
                    drawShelf();
                    return;
                }
                if (p.from === 'pause' && file && file.pauseInfo) {
                    drawPauseInfo(file);
                } else if (p.ret) {
                    reopenPage(p.ret);
                } else if (p.from === 'list' && nav && ui.isListOpen()) {
                    armIdle();
                    drawList();
                }
            }
        }

        // openCredit(p, c): a film or series of an actor's (or a film series') screen: its
        // page, or its info page when the playlist lacks it; Back returns to the screen.
        function openCredit(p, c) {
            var back = { person: p, closeList: !(nav && ui.isListOpen()) }; // the actor stays until the page draws
            if (page) {
                closeTitle();
            }
            if (!(nav && ui.isListOpen())) {
                openList();
            }
            if (!c.play) { // not in the playlist: its info page (TMDB)
                openTitle(c.kind === 'series' ? 'series' : 'movie', infoItem(c.tmdbId, c.title, c.year, c.poster, null), null, back);
                return;
            }
            openTitle(c.play.kind === 'series' ? 'series' : 'movie', { id: c.play.id, number: null, name: c.title, logo: c.poster || '' },
                null, back);
        }

        // withFav(buttons, kind, id): the page's buttons with ★ Favoritar / Remover dos favoritos
        // before Voltar (the last): starring needs no held OK (the Samsungs cannot hold it).
        function withFav(buttons, kind, id) {
            var at = buttons.length - 1;
            buttons.splice(at, 0, { id: 'fav', label: t(vodFav(kind, id) ? 'title.favRemove' : 'title.favAdd') });
            return buttons;
        }

        // titleButtons(kind, answer): a movie's (its play answer: continue or watch) or a
        // series' (its episodes) buttons, [{id, label}].
        function titleButtons(kind, answer) {
            var back = { id: 'back', label: t('title.back') };
            if (kind === 'movie') {
                var quality = [];
                var cur = playingCopy(answer);
                if (cur) { // a film in several copies: which one plays, and the choice
                    quality.push({ id: 'quality', label: t('title.qualityButton', { q: copyLabel(cur) }) });
                }
                if (Vod.resumable(answer.position, answer.duration)) {
                    return [{ id: 'resume', label: t('vod.resume', { time: Vod.clock(answer.position) }) },
                        { id: 'start', label: t('vod.start') }].concat(quality, [back]);
                }
                return [{ id: 'play', label: t('title.play') }].concat(quality, [back]);
            }
            var rows = Vod.episodeItems(answer, t);
            var at = Vod.resumeIndex(rows);
            var buttons = [];
            if (at >= 0) {
                var watched = rows.some(function (r) { return r.progress > 0; });
                buttons.push({ id: 'play', label: t(watched ? 'title.continueEp' : 'title.playEp', { s: rows[at].season, e: rows[at].episode }) });
            }
            buttons.push({ id: 'episodes', label: t('title.episodes') });
            var other = answer && answer.versions && answer.versions[0];
            if (other) { // the series in its other version (dubbed ↔ [L]): that one's page
                buttons.push({ id: 'version', label: t(other.subtitled ? 'title.versionSubtitled' : 'title.versionDubbed') });
            }
            buttons.push(back);
            return buttons;
        }

        function drawTitle() {
            if (page.mode === 'episodes') {
                ui.showTitleEpisodes(episodesView(page));
                return;
            }
            var labels = [];
            for (var i = 0; i < page.buttons.length; i++) {
                labels.push(page.buttons[i].label);
            }
            var v = page.view;
            ui.showTitle({ name: v.name, meta: v.meta, synopsis: v.synopsis, cast: v.cast, image: v.image, loading: v.loading,
                backdrop: v.backdrop || '', buttons: labels, where: v.where || '',
                preview: !!(preview && page.previewKey && page.previewKey === preview.key) }, page.index); // the trailer behind the page
        }

        // closeTitle(): the page goes (the list under it stays as it is).
        function closeTitle() {
            titleSeq++;
            if (page) {
                page = null;
                ui.hideTitle();
            }
        }

        // Keys on the title page: ←/→ (or ↑/↓) move, OK picks, the remote's Play picks the
        // first button, Back goes back to the list; other keys do nothing.
        function titleKey(name) {
            if (page.mode === 'episodes') {
                episodesKey(name);
                return;
            }
            var n = page.buttons.length;
            // ↓/↑: the button on the next or previous row the buttons wrap into (2026-12-17);
            // the ui measures them, and without a layout they step like →/←.
            var row = (name === 'ArrowDown' || name === 'ArrowUp') && ui.titleRowStep ? ui.titleRowStep(page.index, name === 'ArrowDown' ? 1 : -1) : -1;
            if (row >= 0) {
                if (row !== page.index) {
                    page.index = row;
                    drawTitle();
                }
            } else if (name === 'ArrowLeft' || name === 'ArrowUp' || name === 'ArrowRight' || name === 'ArrowDown') {
                page.index = (page.index + (name === 'ArrowLeft' || name === 'ArrowUp' ? n - 1 : 1)) % n;
                drawTitle();
            } else if (name === 'Enter' || name === 'Play' || name === 'Back') {
                pickTitle(name === 'Back' ? 'back' : page.buttons[name === 'Play' ? 0 : page.index].id);
            }
        }

        // playingTitle(p): the page is of the movie (any of its copies) or series playing.
        function playingTitle(p) {
            return !!file && titleOf(p, file);
        }

        // titleOf(p, f): file f is the page's movie (any of its copies) or one of its series'
        // episodes.
        function titleOf(p, f) {
            if (p.kind === 'movie') {
                return f.kind === 'movie' && (f.film === p.item.id || f.id === p.item.id);
            }
            return f.kind === 'episode' && f.series === p.item.id;
        }

        function pickTitle(id) {
            var p = page;
            if (id === 'unlock') { // an info page of a title blocked here: its own page after the PIN
                var play = p.unlock;
                openPin(play, p.view.name, function () {
                    closeTitle();
                    openTitle(play.kind === 'series' ? 'series' : 'movie', { id: play.id, number: p.item.number,
                        name: p.item.title || p.item.name, title: p.item.title, logo: p.item.logo }, null, p.back);
                });
                return;
            }
            if (p.kind === 'series' && id === 'episodes') {
                openEpisodes(p, playingTitle(p) ? file.id : undefined); // on the episode playing
                return;
            }
            if ((id === 'play' || id === 'resume') && playingTitle(p)) {
                closeTitle();
                dismissList(); // already playing: back to it, where it is
                return;
            }
            if (id === 'cast') {
                pickCast(p);
                return;
            }
            if (id === 'version' && p.answer && p.answer.versions && p.answer.versions[0]) {
                // the other version's page in this one's place (this one stays until it draws);
                // Back goes where this page's Back went
                var v = p.answer.versions[0];
                openTitle('series', { id: v.id, number: p.item.number, name: '', logo: p.item.logo || '' }, null, p.back); // named by its answer
                return;
            }
            if (id === 'fav') { // the page stays; its label turns, the home's Favoritos follows
                p.favChanged = true;
                star({ id: p.item.id, vod: p.kind, name: p.item.title || p.item.name, title: p.view.name, logo: p.item.logo || '',
                    progress: p.item.progress || 0 });
                forgetTabs();
                for (var b = 0; b < p.buttons.length; b++) {
                    if (p.buttons[b].id === 'fav') {
                        p.buttons[b].label = t(vodFav(p.kind, p.item.id) ? 'title.favRemove' : 'title.favAdd');
                    }
                }
                drawTitle();
                return;
            }
            if (id === 'quality') {
                pickFilmCopy(p);
                return;
            }
            if (id === 'trailer') {
                playTrailer(p);
                return;
            }
            if (id === 'collection') {
                closeTitle();
                openCollection(p.collection.id, p);
                return;
            }
            if (id === 'back' && p.back && p.back.file) { // from a paused episode's details: back to it
                closeTitle();
                if (nav && ui.isListOpen()) {
                    closeList();
                }
                showBar();
                return;
            }
            if (id === 'back' && p.back && p.back.shelf) { // opened from Em alta: back to its screen
                closeTitle();
                if (shelf) {
                    if (!(nav && ui.isListOpen())) {
                        openList();
                    }
                    idleId++;
                    if (p.favChanged) {
                        refreshTab(shelf.tab); // Favoritos (and the tabs) with the page's ★
                    }
                    drawShelf();
                }
                return;
            }
            if (id === 'back' && p.back) { // opened from an actor: back to the actor
                closeTitle();
                if (p.back.closeList) {
                    dismissList();
                }
                person = p.back.person;
                drawActor();
                return;
            }
            closeTitle();
            armIdle();
            if (id === 'back') {
                return;
            }
            if (p.kind === 'series') {
                // The episode being watched (or the first): where it stopped, as the next
                // episode does, with the series as its list.
                useSeries(p.answer, p.item);
                leaveForFile(p);
                keepFilePage(p, false);
                startFile('episode', episodes.items[Vod.resumeIndex(episodes.items)], 'episodes', true, backTo(p));
                return;
            }
            var info = p.answer;
            leaveForFile(p);
            keepFilePage(p, false);
            beginFile('movie', copyItem(p.item, info), info, id === 'resume' ? info.position : 0, p.from, false, backTo(p));
        }

        // --- A film in several copies (4K dubbed, HD dubbed, 4K subtitled, HD subtitled) ---

        // movieAnswer(item): a movie's play answer for its page, on the copy that plays
        // (answer.copies, answer.copy); a server without copies: the row's own.
        function movieAnswer(item) {
            if (!api.vodCopies) {
                return api.vodPlay('movie', item.id);
            }
            return api.vodCopies(item.id).then(function (c) {
                var id = (c && c.copy) || item.id;
                return api.vodPlay('movie', id).then(function (a) {
                    a.copies = (c && c.copies) || [];
                    a.copy = id;
                    return a;
                });
            }, function () {
                return api.vodPlay('movie', item.id);
            });
        }

        // playingCopy(answer): the copy a page plays, when the film has several (else null).
        function playingCopy(answer) {
            var cs = (answer && answer.copies) || [];
            if (cs.length < 2) {
                return null;
            }
            for (var i = 0; i < cs.length; i++) {
                if (cs[i].id === answer.copy) {
                    return cs[i];
                }
            }
            return cs[0];
        }

        // copyLabel(c): "4K HDR · Dublado", "HD · Legendado".
        function copyLabel(c) {
            return (c.uhd ? '4K' : 'HD') + (c.hdr ? ' HDR' : '') + ' \u00B7 ' + t(c.subtitled ? 'copy.subtitled' : 'copy.dubbed') +
                (c.older ? ' ' + t('copy.older') : ''); // an earlier upload of this kind (or a remake sharing the name)
        }

        // copyItem(item, answer): what plays: the copy, keeping the film's row and copies.
        function copyItem(item, answer) {
            var out = {};
            for (var k in item) {
                if (Object.prototype.hasOwnProperty.call(item, k)) {
                    out[k] = item[k];
                }
            }
            out.film = item.id;
            out.id = answer.copy || item.id;
            out.copies = answer.copies && answer.copies.length > 1 ? answer.copies : null;
            return out;
        }

        // pickFilmCopy(p): Qualidade on a film's page: its copies, best first (✓ the one that
        // plays); a pick is saved for the account and the page comes back on it.
        function pickFilmCopy(p) {
            var cs = p.answer.copies;
            var cur = playingCopy(p.answer);
            var at = 0;
            var options = cs.map(function (c, i) {
                if (c === cur) {
                    at = i;
                }
                return { id: c.id, label: copyLabel(c), current: c === cur, best: i === 0 };
            });
            closeTitle();
            openChoice({ kind: 'quality', title: p.view.name, text: '', options: options, back: 'cancel' }, function (id) {
                if (id === 'cancel' || id === cur.id) {
                    reopenPage(p);
                    return;
                }
                api.vodCopy(p.item.id, id).then(function () {
                    reopenPage(p); // fresh: the page now plays the picked copy
                }, function () {
                    flash(t('msg.copyFailed'));
                    reopenPage(p);
                });
            }, at);
        }

        // copyOut(f): a film's copy that cannot play: the next one (not skipped) plays from
        // where it was, said briefly; the account's pick stays. True when one does.
        var COPY_SKIP_MS = 30 * 60 * 1000;
        var copySkip = {}; // copy id → until when it is skipped on this TV
        function copyOut(f) {
            var cs = f.kind === 'movie' ? f.copies : null;
            if (!cs) {
                return false;
            }
            copySkip[f.id] = now() + COPY_SKIP_MS;
            var at = -1;
            for (var i = 0; i < cs.length; i++) {
                if (cs[i].id === f.id) {
                    at = i;
                }
            }
            for (var j = at + 1; j < cs.length; j++) {
                if (!(copySkip[cs[j].id] > now())) {
                    var next = cs[j];
                    var from = cs[at] || cs[0];
                    var position = (statusOf(f) || f.status).position || 0;
                    brief(t('msg.copyFallback', { from: copyLabel(from), to: copyLabel(next) }));
                    var item = { id: next.id, film: f.film, copies: cs, name: f.name, number: f.number };
                    api.vodPlay('movie', next.id).then(function (info) {
                        if (file === f) {
                            beginFile('movie', item, info, position, f.mode, false, null);
                        }
                    }, noop);
                    return true;
                }
            }
            return false;
        }

        // Assistir: the list goes at once and the title shows loading while the server
        // starts it (go2rtc takes seconds); backTo(page): when it cannot start, the list
        // comes back on the title.
        function leaveForFile(p) {
            closeShelf(); // a title starts: Em alta is done
            hidePauseInfo(); // a new title starts: the paused one's details do not come back with the list closing
            dismissList();
            ui.showLoading({ number: '', name: p.item.name });
        }

        function backTo(p) {
            return function () {
                ui.hideLoading();
                if (!file) {
                    backToBrowse(p.from, p.item.number);
                }
            };
        }

        // backToBrowse(from, number): where a title that did not start goes back to: the home
        // (home first: never a screen with nothing on it), else the list it came from.
        function backToBrowse(from, number) {
            if (deps.homeFirst) {
                openHome(homeReturn);
                return;
            }
            openListOn(from, number);
        }

        // --- A series' episodes on its page: seasons on the left, episodes on the right ---

        var SEASON_ROWS = 7;  // seasons shown at once; the window follows the cursor
        var EPISODE_ROWS = 5; // episodes shown at once (each with its synopsis); the window follows the cursor

        // openEpisodes(p): the page shows the series' seasons and episodes, on the one being
        // watched (or the next to watch).
        function openEpisodes(p, episodeId) {
            var rows = Vod.episodeItems(p.answer, t);
            var seasons = [];
            for (var i = 0; i < rows.length; i++) {
                if (!seasons.length || seasons[seasons.length - 1].label !== rows[i].group) {
                    seasons.push({ label: rows[i].group, number: rows[i].season, rows: [] });
                }
                seasons[seasons.length - 1].rows.push(rows[i]);
            }
            var at = Vod.resumeIndex(rows);
            for (var k = 0; episodeId && k < rows.length; k++) {
                if (rows[k].id === episodeId) {
                    at = k;
                }
            }
            var si = 0;
            var ei = 0;
            for (var s = 0, seen = 0; s < seasons.length; s++) {
                if (at >= seen && at < seen + seasons[s].rows.length) {
                    si = s;
                    ei = at - seen;
                }
                seen += seasons[s].rows.length;
            }
            p.mode = 'episodes';
            p.eps = { seasons: seasons, si: si, ei: ei, top: 0, stop: 0, focus: 'episodes' };
            idleId++;
            drawTitle();
            loadEpisodesSeason(p);
        }

        // TMDB's names and synopses of the season shown, asked once; the page redraws.
        function loadEpisodesSeason(p) {
            var season = p.eps.seasons[p.eps.si];
            if (season) {
                loadSeason(p.item.id, season.number, function () {
                    if (page === p && p.mode === 'episodes') {
                        drawTitle();
                    }
                });
            }
        }

        // episodesView(p): what the page draws: the seasons, a window of the chosen season's
        // episodes around the cursor, and which column has it.
        function episodesView(p) {
            var e = p.eps;
            var season = e.seasons[e.si] || { rows: [] };
            var n = season.rows.length;
            e.top = Math.max(0, Math.min(e.ei - 2, n - EPISODE_ROWS));
            var shown = [];
            for (var i = e.top; i < Math.min(n, e.top + EPISODE_ROWS); i++) {
                var r = season.rows[i];
                var te = tmdbEpisode(p.item.id, r.season, r.episode);
                var label = te && te.name ? r.episode + '. ' + te.name + (te.runtime ? ' \u00B7 ' + te.runtime + ' min' : '') : r.name;
                shown.push({ label: label, overview: (te && te.overview) || '', image: (te && te.still) || r.logo || p.item.logo || '',
                    progress: r.progress || 0, watched: (r.progress || 0) >= 0.97, selected: i === e.ei });
            }
            // The seasons: a window too (a long series has more than fit), around the chosen one.
            var ns = e.seasons.length;
            e.stop = Math.max(0, Math.min(e.si - Math.floor(SEASON_ROWS / 2), ns - SEASON_ROWS));
            var seasons = [];
            var sy = (detailsCache['series ' + p.item.id] || {}).seasonYears || {};
            for (var s = e.stop; s < Math.min(ns, e.stop + SEASON_ROWS); s++) {
                var year = e.seasons[s].number > 0 ? sy[e.seasons[s].number] : 0; // Especiais: no year
                seasons.push({ label: e.seasons[s].label + (year ? ' \u00B7 ' + year : ''), selected: s === e.si });
            }
            return { name: p.view.name, seasons: seasons, episodes: shown, focus: e.focus,
                more: { above: e.top > 0, below: e.top + EPISODE_ROWS < n },
                seasonsMore: { above: e.stop > 0, below: e.stop + SEASON_ROWS < ns } };
        }

        // Keys on the episodes: ←/→ between seasons and episodes, ↑/↓ within them, OK plays
        // the episode (one started asks Continuar / Do início), Back returns to the buttons.
        function episodesKey(name) {
            var e = page.eps;
            var season = e.seasons[e.si] || { rows: [] };
            if (name === 'ArrowUp' || name === 'ArrowDown') {
                var d = name === 'ArrowUp' ? -1 : 1;
                if (e.focus === 'seasons') {
                    var si = Math.max(0, Math.min(e.seasons.length - 1, e.si + d));
                    if (si !== e.si) {
                        e.si = si;
                        e.ei = 0;
                        loadEpisodesSeason(page);
                    }
                } else {
                    e.ei = Math.max(0, Math.min(season.rows.length - 1, e.ei + d));
                }
            } else if (name === 'ArrowLeft') {
                e.focus = 'seasons';
            } else if (name === 'ArrowRight' || (name === 'Enter' && e.focus === 'seasons')) {
                e.focus = 'episodes';
            } else if (name === 'Enter' || name === 'Play') {
                playEpisode(page, season.rows[e.ei]);
                return;
            } else if (name === 'Back') {
                page.mode = 'buttons';
                for (var b = 0; b < page.buttons.length; b++) {
                    if (page.buttons[b].id === 'episodes') {
                        page.index = b;
                    }
                }
            } else {
                return;
            }
            drawTitle();
        }

        // The pointer on the episodes: a season on hover, an episode on hover (OK on click).
        function pointEpisodes(target, index, click) {
            var e = page.eps;
            index = target === 'title-season' ? index + (e.stop || 0) : index;
            if (target === 'title-season' && index >= 0 && index < e.seasons.length) {
                if (index !== e.si) {
                    e.si = index;
                    e.ei = 0;
                    loadEpisodesSeason(page);
                }
                e.focus = click ? 'episodes' : 'seasons';
                drawTitle();
            } else if (target === 'title-episode' && index >= 0) {
                var at = e.top + index;
                var season = e.seasons[e.si] || { rows: [] };
                if (at >= season.rows.length) {
                    return;
                }
                e.ei = at;
                e.focus = 'episodes';
                if (click) {
                    playEpisode(page, season.rows[at]);
                    return;
                }
                drawTitle();
            }
        }

        // playEpisode(p, row): plays an episode of the page's series (its list: the series);
        // when it cannot, or the question is cancelled, the page shows the episodes again.
        function playEpisode(p, row) {
            if (!row) {
                return;
            }
            useSeries(p.answer, p.item);
            keepFilePage(p, true);
            closeTitle();
            hidePauseInfo();
            dismissList(); // at once: the list must not show while the episode starts
            ui.showLoading({ number: '', name: row.name });
            startFile('episode', row, 'episodes', false, function () {
                ui.hideLoading();
                if (file) {
                    return;
                }
                if (!(nav && ui.isListOpen())) {
                    openListOn(p.from, p.item.number);
                }
                page = p;
                idleId++;
                drawTitle();
            });
        }

        // --- The admin PIN: a title blocked on this TV, reached from Em alta, an actor or a
        // film series, plays after the account's PIN (the server checks it and keeps the
        // title open for this TV until playback stops) ---

        // openPin(play, name, then): asks the PIN for play ({kind, id}); then() once right.
        function openPin(play, name, then) {
            idleId++; // the list under the dialog stays
            pinOpen = { play: play, name: name || '', digits: '', at: 0, error: '', busy: false, then: then };
            drawPin();
        }

        function drawPin() {
            var p = pinOpen;
            ui.showPin({ title: t('pin.title'), name: p.name, filled: p.digits.length, pad: PIN_PAD, at: p.at, error: p.error });
        }

        function closePin() {
            pinOpen = null;
            ui.hidePin();
        }

        // Keys in the PIN dialog: digits type (the remote's number keys, or ←/→ and OK on the
        // pad; ⌫ erases), Back cancels.
        function pinKey(name) {
            var p = pinOpen;
            if (name === 'Back') {
                closePin();
                armIdle();
                return;
            }
            if (p.busy) {
                return;
            }
            if (/^[0-9]$/.test(name)) {
                pinType(name);
            } else if (name === 'ArrowLeft' || name === 'ArrowRight') {
                p.at = (p.at + (name === 'ArrowLeft' ? PIN_PAD.length - 1 : 1)) % PIN_PAD.length;
                drawPin();
            } else if (name === 'Enter') {
                if (p.at === PIN_PAD.length - 1) {
                    p.digits = p.digits.slice(0, -1);
                    drawPin();
                } else {
                    pinType(PIN_PAD[p.at]);
                }
            }
        }

        // pinType(d): one more digit; the fourth sends the PIN.
        function pinType(d) {
            var p = pinOpen;
            p.digits += d;
            p.error = '';
            if (p.digits.length < 4) {
                drawPin();
                return;
            }
            p.busy = true;
            drawPin();
            api.unlock(p.play.kind, p.play.id, p.digits).then(function (r) {
                if (pinOpen !== p) {
                    return;
                }
                p.busy = false;
                if (r && r.ok) {
                    pinTitle = { kind: p.play.kind, id: p.play.id };
                    closePin();
                    p.then();
                    return;
                }
                p.digits = '';
                p.error = r && r.wait ? t('pin.wait', { m: Math.ceil(r.wait / 60) }) : t('pin.wrong', { n: (r && r.left) || 0 });
                drawPin();
            }, function () {
                if (pinOpen !== p) {
                    return;
                }
                p.busy = false;
                p.digits = '';
                p.error = t('pin.failed');
                drawPin();
            });
        }

        // infoItem(tmdb, title, year, logo, number): a title the playlist lacks, for
        // openTitle's info mode.
        function infoItem(tmdb, title, year, logo, number) {
            return { id: null, info: true, tmdb: tmdb, title: title, year: year || 0, name: title, logo: logo || '', number: number };
        }

        // OK on a catalog row: a movie or a series shows its page; an episode plays.
        function vodPick(item) {
            if (item.tmdb && item.id == null) { // Em alta: a title the playlist lacks
                openTitle(item.vod === 'series' ? 'series' : 'movie', infoItem(item.tmdb, item.title, item.year, item.logo, item.number));
                return;
            }
            if (item.locked && item.play) { // Em alta: blocked here, it plays after the PIN
                openPin(item.play, item.title || item.name, function () {
                    openTitle(item.vod === 'series' ? 'series' : 'movie', item);
                });
                return;
            }
            var kind = item.vod === 'movie' || mode === 'movies' ? 'movie' : item.vod === 'episode' || mode === 'episodes' ? 'episode' : null;
            if (file && kind === 'episode' && file.kind === 'episode' && item.id === file.id) {
                dismissList(); // the episode playing (in its series' list): back to it
                return;
            }
            // A movie or series, the one playing too: its page (its Assistir/Continuar then goes
            // back to the picture, see pickTitle).
            if (item.vod === 'series' || (!item.vod && mode === 'series')) {
                openTitle('series', item);
                return;
            }
            if (item.vod === 'movie' || mode === 'movies') {
                openTitle('movie', item);
                return;
            }
            startFile('episode', item, mode, false);
        }

        // Back from a series' episodes: to the series list, or to the search it came from.
        function leaveEpisodes() {
            var from = episodes ? episodes.from : 'series';
            if (from !== 'search' && from !== 'series' && LIST_MODES.indexOf(from) >= 0) {
                switchMode(from, false); // Recentes
                return;
            }
            if (from === 'search' && episodes) {
                remembered.episodes = nav.view(1).current ? nav.view(1).current.number : null;
                mode = 'search';
                query = episodes.query;
                rebuild(episodes.number);
                drawList();
                return;
            }
            switchMode('series', false);
        }

        // Buscar: the movies and series whose name has every word typed, asked once the
        // typing stops (2 letters at least); they join the channels found.
        function searchVod(text) {
            var id = ++foundSeq;
            var q = String(text || '').replace(/^\s+|\s+$/g, '');
            if (q.length < 2) {
                return;
            }
            deps.setTimeout(function () {
                if (id !== foundSeq) {
                    return;
                }
                // Movies and series, the titles the playlist lacks (TMDB) and the actors TMDB
                // finds, asked at once; shown when all have answered (a failed one adds nothing).
                var waiting = api.tmdbSearch ? 3 : 2;
                var titles = null;
                var elsewhere = null;
                var people = null;
                var answered = function () {
                    if (--waiting > 0 || id !== foundSeq || (!titles && !elsewhere && !people)) {
                        return;
                    }
                    found = { query: text, rows: searchRows(titles).concat(elsewhereRows(elsewhere), actorRows(people, t('list.actors'))) };
                    if (query !== text) {
                        return;
                    }
                    if (nav && mode === 'search') {
                        rebuild();
                        drawList();
                    }
                    refreshTab('search'); // the home's Buscar: its rows were built before this answer (2026-12-21)
                };
                api.vodSearch(q).then(function (r) { titles = r; answered(); }, answered);
                if (api.tmdbSearch) {
                    api.tmdbSearch(q).then(function (r) { elsewhere = r; answered(); }, answered);
                }
                api.actorSearch(q).then(function (r) { people = r; answered(); }, answered);
            }, SEARCH_WAIT_MS);
        }

        // Rows for what the search found: Filmes, then Séries (numbers apart from the
        // channels').
        function searchRows(r) {
            var rows = [];
            var kinds = [['movie', (r && r.movies) || [], t('list.movies')], ['series', (r && r.series) || [], t('list.series')]];
            for (var k = 0; k < kinds.length; k++) {
                for (var i = 0; i < kinds[k][1].length; i++) {
                    var x = kinds[k][1][i];
                    rows.push({ id: x.id, number: 1000000 + rows.length, name: x.name, logo: x.logo || '', group: kinds[k][2],
                        vod: kinds[k][0], progress: x.progress || 0 });
                }
            }
            return rows;
        }

        // useSeries(s, item): a series' episodes (its vodSeries answer) become the episodes
        // the list shows and the next episode comes from; item is its row (where Back goes).
        function useSeries(s, item) {
            episodes = { series: { id: s.id, name: s.name, logo: s.logo || item.logo || '' }, items: Vod.episodeItems(s, t),
                from: mode, query: query, number: item.number };
        }



        // The list again, in a catalog mode, on a row (after a file, or a question left).
        // fileMenu(f): where the menu opens over a file (or after it). An episode shows its
        // series' row in the list it came from, never the seasons and episodes (the series
        // page has those).
        function fileMenu(f) {
            if (f.kind === 'movie' && (f.number === null || f.number === undefined || f.mode === 'search')) {
                // Resumed when the app started, or opened from an actor or a film series: no row
                // to go back to: Filmes, on it (once the catalog is there).
                return { mode: 'movies', number: catalogNumber('movie', f.id) };
            }
            if (f.kind !== 'episode' || f.mode !== 'episodes') {
                return { mode: f.mode, number: f.number };
            }
            if (episodes && (!f.series || episodes.series.id === f.series)) {
                return { mode: episodes.from === 'episodes' ? 'series' : episodes.from, number: episodes.number };
            }
            return { mode: 'series', number: catalogNumber('series', f.series) };
        }

        // catalogNumber(kind, id): the row of a movie or series in its catalog; when the
        // catalog is not loaded yet, null, and the cursor goes there once it is.
        function catalogNumber(kind, id) {
            var rows = catalog[kind];
            if (!rows) {
                wanted = { kind: kind, id: id };
                return null;
            }
            for (var i = 0; i < rows.length; i++) {
                if (rows[i].id === id) {
                    return rows[i].number;
                }
            }
            return null;
        }

        function openListOn(m, number) {
            if (!(nav && ui.isListOpen())) {
                openList();
            }
            if (m === 'search') {
                return; // the search is gone: the list as it opens
            }
            remembered[m] = number;
            if (mode !== m) {
                switchMode(m, false);
            } else {
                rebuild(number);
                drawList();
            }
        }

        // startFile(kind, item, from, auto): plays a movie or an episode. One started before
        // asks first (continue / from the start), unless it comes on its own (auto: the
        // next episode), which continues where it stopped.
        // startFile(…, failed): failed() runs when it cannot start (Assistir: back to the list).
        function startFile(kind, item, from, auto, failed) {
            closeShelf(); // a title starts: Em alta is done
            closeStrip();
            hidePauseInfo(); // another title starts: the paused one's details go
            api.vodPlay(kind, item.id).then(function (info) {
                var resume = Vod.resumable(info.position, info.duration);
                if (auto || !resume) {
                    beginFile(kind, item, info, resume ? info.position : 0, from, false, failed);
                    return;
                }
                openChoice({
                    title: info.name || item.name, text: '', back: 'cancel',
                    options: [
                        { id: 'resume', label: t('vod.resume', { time: Vod.clock(info.position) }) },
                        { id: 'start', label: t('vod.start') }
                    ]
                }, function (id) {
                    if (id === 'resume') {
                        beginFile(kind, item, info, info.position, from, false, failed);
                    } else if (id === 'start') {
                        beginFile(kind, item, info, 0, from, false, failed);
                    } else if (failed) {
                        failed(); // cancelled: back where it was asked from
                    } else {
                        backToBrowse(from, item.number);
                    }
                });
            }, function () {
                flash(t('msg.vodFailed'));
                if (failed) {
                    failed();
                }
            });
        }

        // beginFile: asks the server for the playlist's place (a full playlist asks
        // first), then plays.
        function beginFile(kind, item, info, at, from, force, failed) {
            hidePauseInfo();
            var tid = ++tuneSeq;
            api.tuneVod(kind, item.id, force).then(function (r) {
                if (tid !== tuneSeq) {
                    return;
                }
                if (r && r.conflict && r.conflict.length) {
                    ui.hideLoading();
                    var tvs = namesOf(r.conflict);
                    openChoice({
                        title: t('vod.busyTitle', { tv: tvs }), text: t('vod.busyText'),
                        options: [{ id: 'force', label: t('vod.force', { tv: tvs }) }, { id: 'cancel', label: t('conflict.cancel') }]
                    }, function (id) {
                        if (id === 'force') {
                            beginFile(kind, item, info, at, from, true, failed);
                        } else {
                            backToBrowse(from, item.number);
                        }
                    });
                    return;
                }
                api.vodStart(kind, item.id, at).then(function (how) {
                    if (tid === tuneSeq) {
                        playFile(kind, item, info, how, from);
                    }
                }, function () {
                    if (tid === tuneSeq) {
                        flash(t('msg.vodFailed'));
                        if (failed) {
                            failed();
                        }
                    }
                });
            }, function () {
                if (tid === tuneSeq) {
                    flash(t('msg.vodFailed'));
                    if (failed) {
                        failed();
                    }
                }
            });
        }

        // playFile: plays it the way the server said (how): shared through go2rtc (MSE, the
        // position counted from where the stream starts, by the media played), or directly.
        function playFile(kind, item, info, how, from) {
            var at = how.position || 0;
            endFile();
            try {
                deps.storage.setItem(LAST_FILE_KEY, JSON.stringify({ kind: kind, id: item.id, name: info.name || item.name, mode: from }));
            } catch (e) { /* storage full: it just will not resume */ }
            var quiet = quietFile; // back after a trailer: under the page, which stays
            quietFile = false;
            if (nav && ui.isListOpen() && !quiet) {
                dismissList();
            }
            fileBack = false;
            fileComing = false;
            playingUrl = null;
            file = { kind: kind, id: item.id, film: item.film || item.id, copies: item.copies || null, name: info.name || item.name,
                next: info.next || 0, info: info, mode: from,
                number: item.number, status: { position: at, duration: how.duration || info.duration || 0 }, paused: false,
                shared: how.mode === 'shared', base: at,
                // Direct files: where it should start, until it is there (a TV that dropped the
                // jump plays from 0, and its first save would lose the place for every TV).
                resumeAt: how.mode === 'shared' ? 0 : at, resumeTried: false };
            if (kind === 'episode') { // its series, for the details over the paused picture
                var listed = from === 'episodes' && episodes ? episodes.series : null;
                file.series = info.series || (listed ? listed.id : 0);
                file.seriesName = info.seriesName || (listed ? listed.name : '');
                file.season = info.season;
                file.episode = info.episode;
                file.epTitle = info.title || '';
            }
            ui.clearMessage();
            ui.hideRadio();
            ui.hideShift();
            if (!quiet) {
                ui.showLoading({ number: '', name: file.name });
            }
            var lid = ++loadingId;
            deps.setTimeout(function () {
                if (lid === loadingId) {
                    ui.hideLoading();
                }
            }, LOADING_MAX_MS);
            if (file.shared) {
                player.play({ kind: 'stream', number: '', name: file.name, url: '', mse: how.mse });
            } else {
                player.playFile({ url: how.url || info.url, proxy: how.proxy || info.proxy }, at);
            }
            progressLoop(++fileId);
            loadSubtitles(file);
            loadSkips(file);
        }

        // endFile(final): the file stops being "the file playing": where it stopped (or
        // final {position, duration}) is saved. The caller stops the player (or plays
        // something else). Returns it, or null.
        function endFile(final) {
            if (!file) {
                return null;
            }
            var f = file;
            file = null;
            fileId++;
            deps.setTimeout(offerUpdate, 0); // a quiet moment, unless another file starts at once
            barId++;
            hidePauseInfo();
            ui.hideVodBar();
            barUp = false;
            ui.showSubtitle('');
            showSkip('');
            var st = final || statusOf(f) || {};
            var pos = st.position || f.status.position;
            var dur = st.duration || f.status.duration;
            if (pos > 0 && !(f.resumeAt && pos < f.resumeAt - RESUME_NEAR_S)) { // short of where it resumed: the old place stays
                api.vodProgress(f.kind, f.id, pos, dur).then(null, noop);
            }
            return f;
        }

        // resumeMissed(f, st): f should have started further on (resumed) and is not there:
        // its place is not saved; the first time, the file jumps there once more and the Logs
        // page hears of it. Once there, every place counts.
        var RESUME_NEAR_S = 30;
        function resumeMissed(f, st) {
            if (!f.resumeAt) {
                return false;
            }
            if (st.position >= f.resumeAt - RESUME_NEAR_S) {
                f.resumeAt = 0;
                return false;
            }
            if (!f.resumeTried && st.position > 0) {
                f.resumeTried = true;
                api.log('resume missed on ' + f.kind + ' ' + f.name + ': asked ' + Math.round(f.resumeAt) + ' s, at ' +
                    Math.round(st.position) + ' s', 'warn').then(null, noop);
                var moved = player.fileSeekBy(f.resumeAt - st.position);
                if (moved) {
                    f.status = moved;
                }
            }
            return true;
        }

        function progressLoop(id) {
            deps.setTimeout(function () {
                if (id !== fileId || !file) {
                    return;
                }
                if (file.held && now() - file.heldSince >= HOLD_MS) {
                    file.held = false; // paused long: the stream stops; OK joins it again
                    player.pauseStream();
                }
                var st = statusOf(file);
                if (st && st.position > 0 && !resumeMissed(file, st)) {
                    file.status = st;
                    api.vodProgress(file.kind, file.id, st.position, st.duration).then(null, noop);
                }
                progressLoop(id);
            }, PROGRESS_MS);
        }

        // The position bar: shown on every control, for BAR_MS (always while paused); the
        // details shown while the file plays (↑) go with it.
        function showBar() {
            if (!file) {
                return;
            }
            var id = ++barId;
            var from = now();
            barUp = true;
            (function draw() {
                if (id !== barId || !file) {
                    return;
                }
                if (!file.paused && now() - from >= BAR_MS) {
                    hideBar();
                    if (file.pauseInfo) {
                        hidePauseInfo(); // the details shown while it plays go with the bar
                    }
                    return;
                }
                var st = statusOf(file) || file.status;
                var at = st.position + (pendingSeek ? pendingSeek.delta : 0); // where ←/→ will land
                at = Math.max(0, st.duration > 0 ? Math.min(at, st.duration) : at);
                ui.showVodBar({ name: fileTitle(file), position: at, duration: st.duration, paused: file.paused,
                    subs: !!(file.subs && file.subs.enabled) });
                deps.setTimeout(draw, 1000);
            })();
        }

        // ←/→ add up while pressed (or held: the remote repeats the key), in growing steps,
        // and the file jumps once the key rests; the bar shows where it will land.
        var SEEK_STEPS = [10, 10, 10, 30, 30, 30, 60, 60, 60, 60, 120];
        var SEEK_GAP_MS = 700;    // a press within this of the last one continues the run
        var SEEK_COMMIT_MS = 600; // the jump happens this long after the last press
        // SHARED_STEP_S: a shared title restarts only at these points (the server's
        // channels.VODStepSeconds: one go2rtc seek template each).
        var SHARED_STEP_S = 10;
        var pendingSeek = null;   // {dir, count, delta, at, id}

        function addSeek(dir) {
            var t = now();
            if (pendingSeek && (pendingSeek.dir !== dir || t - pendingSeek.at > SEEK_GAP_MS)) {
                var before = pendingSeek.delta; // the other way now: the run so far jumps first
                pendingSeek = null;
                commitSeek(before);
            }
            if (!pendingSeek) {
                pendingSeek = { dir: dir, count: 0, delta: 0, at: t, id: 0 };
            }
            var p = pendingSeek;
            p.delta += dir * SEEK_STEPS[Math.min(p.count, SEEK_STEPS.length - 1)];
            p.count++;
            p.at = t;
            var id = ++p.id;
            showBar();
            deps.setTimeout(function () {
                if (pendingSeek === p && p.id === id) {
                    pendingSeek = null;
                    commitSeek(p.delta);
                }
            }, SEEK_COMMIT_MS);
        }

        // commitSeek(delta): a direct file seeks; a shared one moves inside the picture the
        // TV keeps when it reaches, else the title moves to a seek point, every
        // SHARED_STEP_S (forward: the next one; back: the one before), for every TV on it.
        function commitSeek(delta) {
            if (!file || !delta) {
                return;
            }
            if (!file.shared) {
                file.resumeAt = 0; // the viewer moves it: wherever it goes counts
                var st = player.fileSeekBy(delta);
                if (st) {
                    file.status = st;
                }
                showBar();
                return;
            }
            var live = player.liveStatus ? player.liveStatus() : null;
            var behind = live ? live.behind : 0;
            var kept = live ? live.max : 0;
            if ((delta > 0 && delta <= behind) || (delta < 0 && -delta <= kept - behind)) {
                player.seekBy(delta);
                showBar();
                return;
            }
            var target = (statusOf(file) || file.status).position + delta;
            moveSharedTo(delta > 0 ? Math.ceil(target / SHARED_STEP_S) * SHARED_STEP_S
                : Math.floor(target / SHARED_STEP_S) * SHARED_STEP_S);
        }

        // fileTitle(f): its name with the year, when the guide said it (a series: its year).
        // fileTitle(f): what the bar calls the file: a movie with its year; an episode as
        // "Dark · T1 · E2 · Mentiras" (its own name, else TMDB's, asked once).
        function fileTitle(f) {
            if (f.kind === 'episode' && f.episode) {
                var te = f.series && f.season !== undefined ? tmdbEpisode(f.series, f.season, f.episode) : null;
                if (f.series && f.season !== undefined && !f.seasonAsked) {
                    f.seasonAsked = true;
                    loadSeason(f.series, f.season, function () { // the bar redraws every second
                        if (file === f && f.pauseInfo) {
                            drawPauseInfo(f);
                        }
                    });
                }
                var epName = f.epTitle || (te && te.name) || '';
                var where = f.season ? t('pause.episode', { s: f.season, e: f.episode }) :
                    t('vod.specials') + ' \u00B7 ' + t('vod.episode', { n: f.episode });
                return (f.seriesName || f.name) + ' \u00B7 ' + where + (epName ? ' \u00B7 ' + epName : '');
            }
            var key = f.kind === 'movie' ? 'movie ' + f.id : episodes && f.mode === 'episodes' ? 'series ' + episodes.series.id : '';
            var d = key && detailsCache[key];
            return d ? Vod.withYear(f.name, d.released) : f.name;
        }

        // Subtitles (SubDL, through the server): the languages are asked as a file starts,
        // the one chosen last (SUB_KEY) loads by itself; ↓ with the bar up (or the web
        // player's CC) opens the choice. The line at the file's position is drawn over the
        // picture, looked up every SUB_TICK_MS.
        var SUB_KEY = 'tvlive.subLang';
        var SUB_TICK_MS = 250;
        var SUB_LANGS = ['pt', 'en'];

        function loadSubtitles(f) {
            f.subs = { enabled: false, langs: [], lang: '', cues: null };
            api.vodSubtitles(f.kind, f.id).then(function (r) {
                if (file !== f || !r) {
                    return;
                }
                f.subs.enabled = !!r.enabled;
                f.subs.langs = (r.langs || []).filter(function (l) { return SUB_LANGS.indexOf(l) >= 0; });
                var wanted = '';
                try { wanted = deps.storage.getItem(SUB_KEY) || ''; } catch (e) { /* none */ }
                // A subtitled file ("[L]": its subtitles are in the picture) keeps ours off unless asked.
                if (wanted && f.subs.langs.indexOf(wanted) >= 0 && !(f.info && f.info.subtitled)) {
                    useSubtitle(f, wanted, false);
                }
            }, noop);
        }

        // openSubtitles(at): the Legendas menu (cursor on option at, else the language in
        // use). With a language on, it also moves the lines later or earlier, half a second at
        // a time (the menu stays, to press again), or back to the original timing.
        function openSubtitles(at) {
            if (!file || !file.subs || !file.subs.enabled) {
                return;
            }
            var f = file;
            if (!f.subs.langs.length) {
                flash(t('subs.none'));
                return;
            }
            var options = [{ id: '', label: t('subs.off'), current: !f.subs.lang }];
            var cur = 0;
            for (var i = 0; i < f.subs.langs.length; i++) {
                var l = f.subs.langs[i];
                options.push({ id: l, label: l === 'pt' ? t('subs.pt') : t('subs.en'), current: l === f.subs.lang });
                if (l === f.subs.lang) {
                    cur = i + 1;
                }
            }
            var offset = f.subs.offset || 0;
            if (f.subs.lang) {
                options.push({ id: 'later', label: t('subs.later') }, { id: 'earlier', label: t('subs.earlier') });
                if (offset) {
                    options.push({ id: 'reset', label: t('subs.reset') });
                }
            }
            hideBar();
            var text = offset ? t('subs.offset', { s: (offset > 0 ? '+' : '\u2212') +
                Math.abs(offset).toFixed(1).replace('.', t('subs.decimal')) + ' s' }) : '';
            openChoice({ kind: 'quality', title: t('subs.title'), text: text, options: options, back: 'cancel' }, function (id) {
                if (id === 'cancel' || file !== f) {
                    return;
                }
                if (id === 'later' || id === 'earlier' || id === 'reset') {
                    var shift = id === 'reset' ? -offset : id === 'later' ? 0.5 : -0.5;
                    setSubOffset(f, Math.round((offset + shift) * 10) / 10);
                    var again = 0;
                    for (var k = 0; k < options.length; k++) {
                        if (options[k].id === id) {
                            again = k;
                        }
                    }
                    openSubtitles(Math.min(again, options.length - (id === 'reset' ? 2 : 1)));
                    return;
                }
                if (!id) {
                    f.subs.lang = '';
                    f.subs.cues = null;
                    subId++;
                    ui.showSubtitle('');
                    remember(SUB_KEY, '');
                    return;
                }
                useSubtitle(f, id, true);
            }, at === undefined ? cur : at);
        }

        // The subtitle offsets the viewer set ('kind id lang' → seconds; + = the lines later),
        // kept for the next time the title plays; at most SUB_OFFSETS_MAX of them.
        var SUB_OFFSETS_KEY = 'tvlive.subOffsets';
        var SUB_OFFSETS_MAX = 100;
        function subOffsets() {
            try {
                return JSON.parse(deps.storage.getItem(SUB_OFFSETS_KEY) || '{}') || {};
            } catch (e) {
                return {};
            }
        }

        function setSubOffset(f, seconds) {
            f.subs.offset = seconds;
            var all = subOffsets();
            var key = f.kind + ' ' + f.id + ' ' + f.subs.lang;
            delete all[key];
            if (seconds) {
                all[key] = seconds; // the newest last: the oldest go first when there are too many
                var keys = Object.keys(all);
                for (var i = 0; i < keys.length - SUB_OFFSETS_MAX; i++) {
                    delete all[keys[i]];
                }
            }
            try {
                deps.storage.setItem(SUB_OFFSETS_KEY, JSON.stringify(all));
            } catch (e) { /* storage full: only this time */ }
            drawSubtitleNow(f);
        }

        // --- Skip buttons: where a file's intro, recap and credits are (TheIntroDB, else its
        // subtitle, worked out by the server); while the picture is in one, a button skips it
        // with OK. Nothing skips by itself. ---

        var SKIP_TICK_MS = 1000;
        var skipShown = ''; // the button on screen: 'intro' | 'recap' | 'credits' | ''

        function loadSkips(f) {
            f.skips = null;
            if (!api.vodSkips) {
                return;
            }
            api.vodSkips(f.kind, f.id).then(function (r) {
                if (file !== f || !r) {
                    return;
                }
                f.skips = r;
                skipLoop(f);
            }, noop);
        }

        function skipLoop(f) {
            if (file !== f) {
                return;
            }
            drawSkip(f);
            deps.setTimeout(function () { skipLoop(f); }, SKIP_TICK_MS);
        }

        // skipAt(f): the segment the picture is in ('' none); its button only shows with
        // nothing over the picture.
        function skipAt(f) {
            var k = f.skips;
            if (!k || (nav && ui.isListOpen()) || page || person || about || choice || castPick || exitChoice !== null) {
                return '';
            }
            var st = statusOf(f) || f.status;
            var pos = st.position;
            var dur = st.duration || f.status.duration;
            var inside = function (r) {
                var end = r && (r.end || dur);
                return !!r && end > 0 && pos >= r.start && pos < end - 2; // its last seconds: nothing left to skip
            };
            if (inside(k.intro)) {
                return 'intro';
            }
            if (inside(k.recap)) {
                return 'recap';
            }
            if (typeof k.credits === 'number' && k.credits > 0 && pos >= k.credits && (!(dur > 0) || pos < dur - 2)) {
                return 'credits';
            }
            return '';
        }

        function drawSkip(f) {
            showSkip(skipAt(f));
        }

        function showSkip(id) {
            if (id === skipShown) {
                return;
            }
            skipShown = id;
            var label = id === 'intro' ? t('skip.intro') : id === 'recap' ? t('skip.recap') :
                id === 'credits' ? (file && file.kind === 'episode' && file.next ? t('skip.next') : t('skip.credits')) : '';
            ui.showSkip(label);
        }

        // doSkip(id): past the intro or recap; from the credits, the next episode (or the end:
        // the title's page).
        function doSkip(id) {
            var f = file;
            showSkip('');
            if (id === 'credits') {
                fileEnded();
                return;
            }
            var r = f.skips && f.skips[id];
            if (!r) {
                return;
            }
            var st = statusOf(f) || f.status;
            var to = r.end || st.duration || f.status.duration;
            if (to > 0) {
                seekFileTo(to);
            }
        }

        // seekFileTo(target): the file to target seconds (a shared one through the server,
        // for every TV on it).
        function seekFileTo(target) {
            if (!file || !(target >= 0)) {
                return;
            }
            if (file.shared) {
                moveSharedTo(target);
                return;
            }
            file.resumeAt = 0; // the viewer (or a skip button) moves it: wherever it goes counts
            var st = statusOf(file) || file.status;
            var moved = player.fileSeekBy(target - st.position);
            if (moved) {
                file.status = moved;
            }
            showBar();
        }

        function drawSubtitleNow(f) {
            if (file === f && f.subs.cues) {
                var st = statusOf(f) || f.status;
                ui.showSubtitle(cueAt(f.subs.cues, st.position - (f.subs.offset || 0)));
            }
        }

        var subId = 0;

        // useSubtitle(f, lang, chosen): fetches it and draws it; chosen: picked now, so it is
        // remembered (or a failure said).
        function useSubtitle(f, lang, chosen) {
            var id = ++subId;
            api.vodSubtitle(f.kind, f.id, lang).then(function (r) {
                if (id !== subId || file !== f) {
                    return;
                }
                f.subs.lang = lang;
                f.subs.cues = (r && r.cues) || [];
                f.subs.offset = subOffsets()[f.kind + ' ' + f.id + ' ' + lang] || 0;
                if (chosen) {
                    remember(SUB_KEY, lang);
                }
                subtitleLoop(id, f);
            }, function () {
                if (id === subId && file === f && chosen) {
                    flash(t('subs.failed'));
                }
            });
        }

        function subtitleLoop(id, f) {
            if (id !== subId || file !== f || !f.subs.cues) {
                return;
            }
            drawSubtitleNow(f);
            deps.setTimeout(function () { subtitleLoop(id, f); }, SUB_TICK_MS);
        }

        // cueAt(cues, pos): the text of the line on screen at pos ('' between lines); cues
        // are in order of start.
        function cueAt(cues, pos) {
            var lo = 0;
            var hi = cues.length - 1;
            var found = -1;
            while (lo <= hi) {
                var mid = (lo + hi) >> 1;
                if (cues[mid].s <= pos) {
                    found = mid;
                    lo = mid + 1;
                } else {
                    hi = mid - 1;
                }
            }
            for (var i = found; i >= 0 && i > found - 3; i--) { // overlapping lines: the latest still on
                if (cues[i].e > pos) {
                    return cues[i].t;
                }
            }
            return '';
        }

        function remember(key, value) {
            try { deps.storage.setItem(key, value); } catch (e) { /* storage full */ }
        }

        // Messages: flash(m) a one-off failure, gone after FLASH_MS; say(m) a lasting state
        // (offline, no signal, …), kept until it changes; inform(m) blue news. A timer only
        // clears its own message, never one shown since.
        var FLASH_MS = 6000;
        var msgId = 0;

        function flash(m) {
            var id = ++msgId;
            ui.message(m);
            deps.setTimeout(function () {
                if (id === msgId) {
                    ui.clearMessage();
                }
            }, FLASH_MS);
        }

        function say(m) {
            msgId++;
            ui.message(m);
        }

        function inform(m) {
            msgId++;
            ui.notice(m);
        }

        // brief(m): blue news that goes by itself after BRIEF_MS (unless another message came).
        var BRIEF_MS = 10000;
        function brief(m) {
            var id = ++msgId;
            ui.notice(m);
            deps.setTimeout(function () {
                if (id === msgId) {
                    ui.clearNotice();
                }
            }, BRIEF_MS);
        }

        // hideBar(): the bar goes.
        function hideBar() {
            barId++;
            barUp = false;
            ui.hideVodBar();
        }

        // Keys while a file plays (list closed): ←/→ 10 s, ↑/↓ 1 minute, OK and the
        // remote's Play/Pause pause or resume, Back stop; channel keys (CH±, digits) end
        // the file and go on as usual; other keys do nothing. True when handled.
        function fileKey(name) {
            if (name === 'Enter' && skipShown && !file.pauseInfo) {
                doSkip(skipShown); // OK on Pular abertura / resumo / créditos, Próximo episódio
                return true;
            }
            if (castKey(file, name)) {
                return true;
            }
            // Playing: ↑ shows the details (as when paused), the movie going on; Back hides
            // them (↓ does not: it opens Legendas, as with the bar up).
            if (!file.paused) {
                if (name === 'ArrowUp' && !file.pauseInfo) {
                    file.pauseInfo = true;
                    file.castAt = -1;
                    file.row = null;
                    drawPauseInfo(file);
                    showBar();
                    return true;
                }
                if (name === 'Back' && file.pauseInfo) {
                    hidePauseInfo();
                    return true;
                }
            }
            if (name === 'ArrowDown' && (barUp || file.pauseInfo) && file.subs && file.subs.enabled) {
                openSubtitles(); // ↓ with the bar or the details up: the subtitles
                return true;
            }
            if (name === 'ArrowUp' || name === 'ArrowDown') {
                showBar(); // ↑/↓ only show where it is
                return true;
            }
            if (name === 'ArrowLeft' || name === 'ArrowRight') {
                addSeek(name === 'ArrowLeft' ? -1 : 1);
                return true;
            }
            if (name === 'Enter' || name === 'PlayPause') {
                pauseFile(!file.paused);
                return true;
            }
            if (name === 'Play' || name === 'Pause') {
                pauseFile(name === 'Pause');
                return true;
            }
            if (deps.homeFirst && (name === 'Guide' || name === 'ChannelList')) {
                showBar(); // home first: no list over the movie: where it is
                return true;
            }
            if (name === 'Back' || name === 'Guide' || name === 'ChannelList') {
                hideBar();
                var where = fileMenu(file);
                openListOn(where.mode, where.number); // the menu over the movie, which goes on
                if (name === 'Back') {
                    backOpenedAt = now();
                }
                return true;
            }
            if (name === 'ChannelUp' || name === 'ChannelDown' || /^[0-9]$/.test(name)) {
                endFile(); // a channel key: the channel plays (playCurrent)
                return false;
            }
            return true; // other keys do nothing while a file plays
        }

        // --- Play/Pause keys, on any screen ---

        var channelPaused = false; // a live channel held by Pause (it keeps arriving)

        // mediaKey(name): Play, Pause or Play/Pause for what plays: a movie or episode, or a
        // live channel through go2rtc (held where it is; Play goes on from there, behind live).
        function mediaKey(name) {
            var want = name === 'Pause' ? true : name === 'Play' ? false : null;
            if (file) {
                pauseFile(want === null ? !file.paused : want);
                return;
            }
            if (!player.canSeek || !player.canSeek()) {
                if (want !== false) {
                    flash(t('channel.noPause'));
                }
                return;
            }
            want = want === null ? !channelPaused : want;
            if (want === channelPaused) {
                return;
            }
            if (want) {
                if (player.holdStream && player.holdStream()) {
                    channelPaused = true;
                    say('\u275A\u275A ' + t('channel.paused'));
                }
                return;
            }
            channelPaused = false;
            player.resumeStream();
            ui.clearMessage();
            var st = player.liveStatus ? player.liveStatus() : null;
            if (st) {
                ui.showShift(st);
            }
        }

        // pauseFile(on): pauses (true) or resumes the file. A shared one closes its stream
        // while paused (go2rtc sends it in real time: it would keep downloading) and stands
        // at where it paused; resuming joins the title again from there.
        function pauseFile(on) {
            var f = file;
            if (f.paused !== on && !f.resuming) {
                if (!f.shared) {
                    f.paused = player.fileTogglePause();
                } else if (on) {
                    f.status = statusOf(f);
                    f.pausedAt = f.status.position;
                    // Held: the stream goes on arriving, so OK goes on from this frame; a
                    // long pause lets the provider's stream go (progressLoop).
                    f.held = !!(player.holdStream && player.holdStream());
                    f.heldSince = now();
                    if (!f.held) {
                        player.pauseStream();
                    }
                    f.paused = true;
                } else if (f.held) {
                    f.held = false;
                    player.resumeStream();
                    f.paused = false;
                } else {
                    f.resuming = true;
                    api.vodStart(f.kind, f.id, f.pausedAt).then(function (how) {
                        f.resuming = false;
                        if (file === f) {
                            restartShared(how);
                        }
                    }, function () {
                        f.resuming = false;
                        if (file === f) {
                            flash(t('msg.vodFailed'));
                            armPauseInfo(f); // still paused
                        }
                    });
                }
                if (f.paused && !f.resuming) {
                    if (!f.pauseInfo) {
                        armPauseInfo(f); // up already (↑ while playing): they stay
                    }
                } else {
                    hidePauseInfo();
                }
            }
            if (!(nav && ui.isListOpen()) && !page && !person) {
                showBar(); // not over the menu or a page: it shows when they close
            }
        }

        // armPauseInfo(f): paused PAUSE_INFO_MS, the file shows what it is over the picture.
        function armPauseInfo(f) {
            var id = ++pauseInfoId;
            f.pauseInfo = false;
            f.castAt = -1;
            f.row = null;
            deps.setTimeout(function () {
                if (id === pauseInfoId && file === f && f.paused) {
                    f.pauseInfo = true;
                    drawPauseInfo(f);
                }
            }, PAUSE_INFO_MS);
        }

        function hidePauseInfo() {
            pauseInfoId++;
            if (file) {
                file.pauseInfo = false;
                file.row = null;
            }
            ui.hidePauseInfo();
        }

        // The cast row: CAST_SHOWN photos at a time out of CAST_MAX at most; ←/→ past an edge
        // slides it by one (‹ / › show there is more that way).
        var CAST_MAX = 20;
        var CAST_SHOWN = 6;

        // castTop(n, at, top): the first shown of n people, from the one shown first so far
        // (top), moved only as far as needed to show at (-1: no cursor on the row).
        function castTop(n, at, top) {
            top = top || 0;
            if (at >= 0 && at < top) {
                top = at;
            } else if (at >= top + CAST_SHOWN) {
                top = at - CAST_SHOWN + 1;
            }
            return Math.max(0, Math.min(top, n - CAST_SHOWN));
        }

        // castShown(cast, at, top): the people shown from top (at, the cursor, selected) and
        // the ‹ / › marks.
        function castShown(cast, at, top) {
            var people = [];
            for (var i = top; i < cast.length && i < top + CAST_SHOWN; i++) {
                var who = {};
                for (var k in cast[i]) {
                    if (Object.prototype.hasOwnProperty.call(cast[i], k) && k !== 'selected') {
                        who[k] = cast[i][k];
                    }
                }
                if (i === at) {
                    who.selected = true;
                }
                people.push(who);
            }
            return { people: people, more: { left: top > 0, right: top + CAST_SHOWN < cast.length } };
        }

        // castOf(d): the first CAST_MAX of a title's cast ({name, character, photo}; TMDB's).
        function castOf(d) {
            var out = [];
            var people = (d && d.people) || [];
            for (var i = 0; i < people.length && out.length < CAST_MAX; i++) {
                if (people[i] && people[i].name) {
                    var who = { name: people[i].name, character: people[i].character || '', photo: people[i].photo || '' };
                    if (people[i].id) {
                        who.id = people[i].id; // TMDB's: OK on the photo opens the actor
                    }
                    out.push(who);
                }
            }
            return out;
        }

        // drawPauseInfo(f): a movie's details, or an episode's series with its season and
        // episode; the guide is asked once when it was not yet. Not under the menu.
        // pauseCast(f, d): the paused title's cast, the one under the cursor (↑ onto the
        // photos) marked selected.
        function pauseCast(f, d) {
            f.cast = castOf(d);
            if (f.castAt >= f.cast.length) {
                f.castAt = f.cast.length - 1;
            }
            var at = f.row === 'cast' ? f.castAt : -1;
            f.castTop = castTop(f.cast.length, at, f.castTop);
            var shown = castShown(f.cast, at, f.castTop);
            f.castMore = shown.more;
            return shown.people;
        }

        // castKey(f, name): keys with the details up (playing or paused): ↑ onto the buttons
        // (Episódios / Coleção), ↑ again onto the photos, ←/→ between them, OK opens one, ↓
        // back down, Back off. True when handled.
        function castKey(f, name) {
            var acts = f.actions || [];
            var cast = f.cast || [];
            if (!f.pauseInfo || (!acts.length && !cast.length)) {
                return false;
            }
            if (!f.row) {
                if (name !== 'ArrowUp') {
                    return false;
                }
                f.row = acts.length ? 'actions' : 'cast';
                f.castAt = 0;
            } else if (f.row === 'actions') {
                if (name === 'ArrowUp') {
                    if (cast.length) {
                        f.row = 'cast';
                        f.castAt = Math.max(0, f.castAt);
                    }
                } else if (name === 'ArrowDown' || name === 'Back') {
                    f.row = null;
                } else if (name === 'Enter') {
                    detailsAction(f, acts[0]);
                    return true;
                } else if (name !== 'ArrowLeft' && name !== 'ArrowRight') {
                    return false;
                }
            } else if (name === 'ArrowLeft' || name === 'ArrowRight') {
                f.castAt = Math.max(0, Math.min(cast.length - 1, f.castAt + (name === 'ArrowLeft' ? -1 : 1)));
            } else if (name === 'ArrowDown') {
                f.row = acts.length ? 'actions' : null;
            } else if (name === 'Back') {
                f.row = null;
            } else if (name === 'Enter') {
                if (cast[f.castAt] && cast[f.castAt].id) {
                    openPerson(cast[f.castAt].id, 'pause');
                }
                return true;
            } else if (name !== 'ArrowUp') {
                return false;
            }
            drawPauseInfo(f);
            showBar();
            return true;
        }

        // slideCast(dir): a click on the cast's ‹ (-1) or › (1): as ←/→ on the row (onto it
        // first, from the photo shown at that edge, when the cursor was elsewhere).
        function slideCast(dir) {
            var key = dir < 0 ? 'ArrowLeft' : 'ArrowRight';
            if (castPick) {
                castPickKey(key);
                return;
            }
            var f = file;
            if (!f || !f.pauseInfo || !(f.cast || []).length) {
                return;
            }
            if (f.row !== 'cast') {
                f.row = 'cast';
                f.castAt = dir < 0 ? f.castTop || 0 : Math.min(f.cast.length, (f.castTop || 0) + CAST_SHOWN) - 1;
            }
            castKey(f, key);
        }

        // detailsAction(f, a): Episódios: the series' episodes on the one playing (it goes on
        // under them); Coleção: the film series.
        function detailsAction(f, a) {
            if (a.id === 'collection') {
                openCollection(a.collection.id, null, 'pause');
                return;
            }
            if (!(nav && ui.isListOpen())) {
                hideBar();
                openList();
            }
            // Home first: Back from the episodes returns to the episode, never to the list.
            openTitle('series', { id: f.series, number: null, name: f.seriesName || f.name }, f.id, deps.homeFirst ? { file: true } : undefined);
        }

        function drawPauseInfo(f) {
            if ((nav && ui.isListOpen()) || page || castPick) { // the cast screen draws in the same place
                return;
            }
            var series = f.kind === 'episode' ? f.series : 0;
            var kind = series ? 'series' : 'movie';
            var id = series || f.id;
            var known = f.kind === 'movie' || series;
            var d = known ? detailsCache[kind + ' ' + id] : null;
            var te = series && f.season !== undefined ? tmdbEpisode(series, f.season, f.episode) : null;
            var name = Vod.withYear(f.name, d && d.released);
            var line = '';
            var meta = d ? [d.genre, d.duration].filter(function (x) { return !!x; }).join(' \u00B7 ') : '';
            var synopsis = (te && te.overview) || (d && d.synopsis) || '';
            var seriesSynopsis = '';
            if (f.kind === 'episode' && f.episode) { // the episode's own: its name, then the series and where
                var where = f.season ? t('pause.episode', { s: f.season, e: f.episode }) :
                    t('vod.specials') + ' \u00B7 ' + t('vod.episode', { n: f.episode });
                name = f.epTitle || (te && te.name) || t('vod.episode', { n: f.episode });
                // The series too: its name with its year, its genre, and (under the episode's)
                // its synopsis.
                line = Vod.withYear(f.seriesName || f.name, d && d.released) + ' \u00B7 ' + where;
                meta = [d && d.genre, te && te.runtime ? te.runtime + ' min' : ''].filter(function (x) { return !!x; }).join(' \u00B7 ');
                if (te && te.overview && d && d.synopsis) {
                    seriesSynopsis = t('pause.seriesSynopsis', { text: d.synopsis });
                }
            }
            // Under the photos: the other episodes, or the film series a movie belongs to.
            f.actions = f.kind === 'episode' && series ? [{ id: 'episodes', label: t('title.episodes') }] :
                d && d.collection && d.collection.id ? [{ id: 'collection', label: t('title.collection'), collection: d.collection }] : [];
            for (var a = 0; a < f.actions.length; a++) {
                if (f.row === 'actions') {
                    f.actions[a].selected = true;
                }
            }
            var shown = {
                label: t('pause.watching'), name: name, line: line, meta: meta,
                synopsis: synopsis, people: pauseCast(f, d), castMore: f.castMore,
                actions: f.actions
            };
            if (f.kind === 'episode') {
                shown.seriesSynopsis = seriesSynopsis;
            }
            ui.showPauseInfo(shown);
            if (series && f.season !== undefined && !f.seasonAsked) {
                f.seasonAsked = true;
                loadSeason(series, f.season, function () {
                    if (file === f && f.pauseInfo) {
                        drawPauseInfo(f);
                    }
                });
            }
            if (known && !d && !f.detailsAsked) {
                f.detailsAsked = true;
                loadDetails(kind, id, function () {
                    if (file === f && f.pauseInfo) {
                        drawPauseInfo(f);
                    }
                });
            }
        }

        // The file reached its end: saved as watched; an episode goes on to the next one,
        // else its list shows.
        function fileEnded() {
            if (preview) {
                stopPreview(); // the background trailer ended: the picture is back
                return;
            }
            if (trailer && trailer.mode === 'file') {
                stopTrailer();
                return;
            }
            if (!file) {
                return;
            }
            var f = file;
            var st = statusOf(f) || f.status;
            var dur = st.duration || f.status.duration || st.position;
            endFile({ position: dur, duration: dur }); // watched to the end
            if (f.kind === 'episode' && f.next) {
                var next = { id: f.next, number: null, name: '' };
                var rows = episodes ? episodes.items : [];
                for (var i = 0; i < rows.length; i++) {
                    if (rows[i].id === f.next) {
                        next = rows[i];
                    }
                }
                startFile('episode', next, f.mode, true);
                return;
            }
            forgetFile();
            player.stop();
            tell(0);
            fileBack = true;
            var ret = takeFilePage(f);
            var where = fileMenu(f);
            // A title the PIN opened: the unlock ended with it (the server refuses its page
            // now), so no page: the list (the home, home first) stays.
            var unlocked = pinTitle && (f.kind === 'movie' ? pinTitle.kind === 'movie' && (pinTitle.id === f.id || pinTitle.id === f.film) :
                pinTitle.kind === 'series' && pinTitle.id === f.series);
            pinTitle = null;
            var back = null;
            if (deps.homeFirst) { // home first: its page over the home, Back goes where the page it started from went (the home)
                openHome(homeReturn);
                if (unlocked) {
                    return;
                }
                back = (ret && ret.back) || { shelf: true };
            } else {
                openListOn(where.mode, where.number);
                if (unlocked) {
                    return;
                }
            }
            // Its page over the list, as if picked there: watch it again, another episode…
            var open = deps.homeFirst ? pageOverHome : openTitle; // home first: straight to the page, the home hidden under it
            if (f.kind === 'movie') {
                open('movie', { id: f.film || f.id, number: where.number, name: f.name }, null, back);
            } else if (f.series) {
                open('series', { id: f.series, number: where.number, name: f.seriesName || '' }, null, back);
            }
        }

        // A file failed: say so and try again from where it was.
        function fileError(what) {
            var f = file;
            var id = fileId;
            if (f.shared) {
                var at = statusOf(f) || f.status;
                if (at.duration > 0 && at.position >= at.duration - 90) {
                    fileEnded(); // a shared stream stops at the end of the file
                    return;
                }
                say(t('msg.noSignal', { what: what }));
                deps.setTimeout(function () {
                    if (file === f && fileId === id) {
                        rejoin(at.position);
                    }
                }, RETRY_PLAY_MS);
                return;
            }
            if (api.log) {
                api.log('player error on ' + f.kind + ' ' + f.name + ': ' + what, 'error').then(null, noop);
            }
            ui.hideLoading();
            if (copyOut(f)) {
                return; // the film's next copy plays instead
            }
            say(t('msg.noSignal', { what: what }));
            deps.setTimeout(function () {
                if (file === f && fileId === id) {
                    player.playFile(f.info, f.status.position || 0);
                }
            }, RETRY_PLAY_MS);
        }

        // statusOf(f): where a file is: shared, where its stream starts plus the media
        // played since (rewinds included), or where it paused; direct, from its player.
        function statusOf(f) {
            if (!f) {
                return null;
            }
            if (!f.shared) {
                return player.fileStatus();
            }
            if (f.paused) {
                return { position: f.pausedAt, duration: f.status.duration };
            }
            // The media played since the stream's first frame, not the clock: while go2rtc
            // starts the stream (a black screen) the timeline waits.
            var live = player.liveStatus ? player.liveStatus() : null;
            var pos = f.base + (live && live.played > 0 ? live.played : 0);
            return { position: Math.max(0, pos), duration: f.status.duration };
        }

        // restartShared(how): the shared stream again, as the server says (after a jump).
        function restartShared(how) {
            if (!file || !file.shared) {
                return;
            }
            file.base = how.position || 0;
            file.paused = false;
            hidePauseInfo();
            if (how.duration) {
                file.status.duration = how.duration;
            }
            player.play({ kind: 'stream', number: '', name: file.name, url: '', mse: how.mse });
            showBar();
        }

        // A jump on a shared file: the server moves the title (a new stream from that seek
        // point) for every TV on it.
        function moveSharedTo(position) {
            var f = file;
            var target = Math.max(0, position);
            if (f.status.duration > 0) {
                target = Math.min(target, f.status.duration - 1);
            }
            api.vodSeek(f.kind, f.id, target).then(function (how) {
                if (file === f) {
                    restartShared(how);
                }
            }, function () {
                flash(t('msg.vodFailed'));
            });
        }

        // fileSeekTo(fraction): a click on the timeline: there (a shared movie: from the seek
        // point at or before it, for every TV on it).
        function fileSeekTo(fraction) {
            if (!file) {
                return;
            }
            var st = statusOf(file) || file.status;
            var duration = st.duration || file.status.duration; // the player's, once it knows it
            if (!(duration > 0)) {
                return;
            }
            seekFileTo(Math.max(0, Math.min(1, fraction)) * duration);
        }

        // The shared stream again where it is (after it dropped).
        function rejoin(position) {
            var f = file;
            api.vodStart(f.kind, f.id, position).then(function (how) {
                if (file === f) {
                    restartShared(how);
                }
            }, noop);
        }

        // Another TV moved the shared title this one plays: join it at the new point.
        function fileMoved(n) {
            var f = file;
            if (!f || !f.shared || f.kind !== n.vodKind || f.id !== n.vodId) {
                return;
            }
            api.vodStart(f.kind, f.id, n.position).then(function (how) {
                if (file === f) {
                    restartShared(how);
                    inform(t('vod.moved', { tv: n.by }));
                    var nid = ++followMsgId;
                    deps.setTimeout(function () {
                        if (nid === followMsgId) {
                            ui.clearNotice();
                        }
                    }, FOLLOW_MSG_MS);
                }
            }, noop);
        }

        // The movie or episode playing is remembered, so reopening the app (or coming back
        // from another one) goes on with it; choosing something else forgets it.
        var LAST_FILE_KEY = 'tvlive.lastFile';
        function forgetFile() {
            try { deps.storage.removeItem(LAST_FILE_KEY); } catch (e) { /* nothing to forget */ }
        }
        // resumeFile(): the remembered file again, where it stopped, without asking; false
        // when there is none.
        function resumeFile() {
            var last = null;
            try { last = JSON.parse(deps.storage.getItem(LAST_FILE_KEY) || 'null'); } catch (e) { last = null; }
            if (!last || (last.kind !== 'movie' && last.kind !== 'episode') || !last.id) {
                return false;
            }
            // Coming back: a list reload meanwhile must not tune a channel over it (the app shown
            // again reloads the channels at once; their answer comes before the movie's).
            fileComing = true;
            startFile(last.kind, { id: last.id, number: null, name: last.name || '' },
                last.mode || (last.kind === 'movie' ? 'movies' : 'series'), true, function () {
                    fileComing = false;
                    if (!file && !trailer && chs && chs.current()) {
                        playCurrent(); // it cannot come back: the channel, not a black screen
                    }
                });
            return true;
        }

        function key(name) {
            if (preview && !keepsPreview(name)) {
                stopPreview(); // the viewer acts: the background trailer goes
            }
            // Back twice in a row: the second press comes soon after a Back that opened the
            // menu, with no other key between.
            backTwice = name === 'Back' && backOpenedAt !== null && now() - backOpenedAt < BACK_TWICE_MS;
            backOpenedAt = null;
            if (!chs) {
                if (name === 'Back') {
                    deps.exit();
                }
                return;
            }
            if (choice) {
                choiceKey(name);
                return;
            }
            if (pinOpen) {
                pinKey(name);
                return;
            }
            if (exitChoice !== null) {
                exitKey(name);
                return;
            }
            if (trailer) {
                trailerKey(name);
                return;
            }
            // Play, Pause, Play/Pause: whatever screen is up, the movie, episode or channel under
            // it; but Play on a title's page plays that title.
            if ((name === 'Play' && !page) || name === 'Pause' || name === 'PlayPause') {
                mediaKey(name);
                return;
            }
            if (about && !about.embedded) {
                aboutKey(name);
                return;
            }
            if (person) {
                personKey(name);
                return;
            }
            if (castPick) {
                castPickKey(name);
                return;
            }
            if (page) {
                titleKey(name);
                return;
            }
            if (shelf && shelf.shown) {
                shelfKey(name);
                return;
            }
            if (strip) {
                stripKey(name);
                return;
            }
            if (deps.homeFirst && !file && playingUrl && !(nav && ui.isListOpen()) &&
                (name === 'Enter' || name === 'Guide' || name === 'ChannelList')) {
                openStrip(); // home first: the channel strip, not the old list
                return;
            }
            if (deps.homeFirst && name === 'Back' && file && barUp && !file.pauseInfo && !(nav && ui.isListOpen())) {
                hideBar(); // the timeline up: Back only hides it, the movie goes on (2026-12-17)
                return;
            }
            if (deps.homeFirst && name === 'Back' && !(nav && ui.isListOpen()) && (file || playingUrl) && !(file && file.pauseInfo)) {
                leaveToHome(); // home first: Back from the picture stops it and returns to the home
                return;
            }
            if (file && !(nav && ui.isListOpen()) && fileKey(name)) {
                return;
            }
            if (name === 'Guide' || name === 'ChannelList') {
                jumpStart();
                return;
            }
            if (nav && ui.isListOpen()) {
                armIdle();
                listKey(name);
                return;
            }
            // CH+/CH- follow the channel number; the arrows follow the list on screen
            // (up = the channel above = lower number), as the user asked.
            if (name === 'ChannelUp' || name === 'ArrowDown') {
                step(1);
            } else if (name === 'ChannelDown' || name === 'ArrowUp') {
                step(-1);
            } else if ((name === 'ArrowRight' || name === 'ArrowLeft') && player.canSeek && player.canSeek()) {
                // Rewindable (cameras, channels through go2rtc): 10 s back or forward.
                var shift = player.seekBy(name === 'ArrowLeft' ? -SEEK_S : SEEK_S);
                if (shift) {
                    ui.showShift(shift);
                }
            } else if (name === 'ArrowRight' || name === 'ArrowLeft') {
                zapFavorites = false;
                if (name === 'ArrowRight' ? chs.nextGroup(sameKind()) : chs.prevGroup(sameKind())) {
                    playCurrent();
                }
            } else if (name === 'Enter' && deps.homeFirst) {
                if (chs.current()) {
                    openStrip(); // a channel still coming: its strip, as once it plays
                } else {
                    openHome(homeReturn);
                }
            } else if (name === 'Back' && deps.homeFirst) {
                leaveToHome(); // nothing shows yet (a channel still coming): the home, never the old list
            } else if (name === 'Enter') {
                openList();
            } else if (name === 'Back') {
                openList(); // Back opens the menu, like OK; Back again right away asks to leave
                backOpenedAt = now();
            } else if (/^[0-9]$/.test(name)) {
                digits.press(name);
                ui.digits(digits.pending());
            }
        }

        function playerError(what) {
            if (preview) {
                previewLog((preview.live ? 'channel ' + preview.id : preview.trailer) + ': player error ' + what);
                stopPreview();
                return;
            }
            if (trailer) {
                trailerFailed();
                return;
            }
            if (file) {
                fileError(what);
                return;
            }
            var failed = playingUrl;
            var ch = chs && chs.current();
            var label = ch ? deps.channels.copyLabel(ch) : '';
            var line = 'player error on ' + (ch ? ch.number + ' ' + ch.name + (label ? ' (' + label + ')' : '') : '?') + ': ' + what;
            if (api.log && line !== lastLogged) {
                // For whoever runs the server: what failed, on which channel (best effort);
                // a channel failing the same way on every retry is told once.
                lastLogged = line;
                api.log(line, 'error').then(null, function () {});
            }
            ui.hideLoading();
            if (qualityOut()) {
                return; // a lower quality of the channel plays instead (also when this one cannot play here)
            }
            if (String(what).indexOf('unsupported') === 0) {
                // Cannot play in this browser (no go2rtc for it, or a codec it lacks): no retry;
                // its go2rtc connection closes and the playlist place is freed.
                player.stop();
                tell(0);
                say(t('msg.browserUnsupported'));
                return;
            }
            say(t('msg.noSignal', { what: what }));
            deps.setTimeout(function () {
                if (failed && failed === playingUrl) {
                    playCurrent();
                }
            }, RETRY_PLAY_MS);
        }

        return {
            start: function () {
                if (api.hasToken()) {
                    load(true);
                } else {
                    pair();
                }
            },
            key: function (name) {
                key(name);
                previewCheck();
            },
            holdable: holdable,
            // touchMode(): how a finger's drag reads (the web player on a phone): 'arrows'
            // with a screen up (the home, a page, an actor, the strip, a dialog), else
            // 'video' (only the picture: a vertical swipe changes channel).
            touchMode: function () {
                var screenUp = (shelf && shelf.shown) || page || person || about || castPick || strip || choice || pinOpen ||
                    exitChoice !== null || (nav && ui.isListOpen() && !deps.homeFirst);
                return screenUp ? 'arrows' : 'video';
            },
            // backUseful(): the web player shows its Back button: anything but the home itself
            // (a page, an actor, a picture playing, the strip, a dialog).
            backUseful: function () {
                return !!chs && !(shelf && shelf.shown && !choice && !pinOpen && exitChoice === null);
            },
            point: function (target, index, click) {
                point(target, index, click);
                previewCheck();
            },
            wheel: wheel,
            searchInput: searchInput,
            searchDone: searchDone,
            pinList: pinList,
            refresh: function () { return chs ? load(false, true) : Promise.resolve(); },
            playerError: playerError,
            // The player shows the first frame: drop the loading screen.
            playerStarted: function () {
                if (preview) {
                    preview.started = true; // OK on a live one keeps its picture (playCurrent)
                    return; // the background trailer or channel: nothing else to do
                }
                channelStarted = true;
                ui.hideLoading();
                if (trailer && trailer.mode === 'file') {
                    trailerBar();
                }
            },
            // The movie or episode playing reached its end.
            fileEnded: fileEnded,
            // A notice from the server (as the long-poll delivers it).
            notice: handleNotice,
            // A click on the movie's timeline (0..1).
            fileSeekTo: fileSeekTo,
            openSubtitles: function () { openSubtitles(); },
            // The app went to the background (another app, input change): free the decoder.
            suspend: function () {
                stopPreview();
                suspendedPlaying = !!(file || playingUrl);
                endFile();
                tuneSeq++;
                player.stop();
                if (chs) {
                    tell(0);
                }
            },
            resume: function () {
                if ((shelf && shelf.shown) || (deps.homeFirst && !suspendedPlaying)) {
                    return; // the home (or a page over it) was on screen: nothing plays
                }
                if (!resumeFile()) {
                    playCurrent();
                }
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.App = { create: create };
})(typeof window !== 'undefined' ? window : this);
