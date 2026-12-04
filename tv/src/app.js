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
    var BACK_DOUBLE_MS = 400;   // a second Back within this asks to exit instead of zapping
    var LIST_IDLE_MS = 5000;    // the list closes itself after this long without a key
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
        var backId = 0;          // bumps on every Back; a pending single Back checks it
        var backPending = false;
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
        var mode = 'all';        // list overlay contents: 'all' | 'favorites' | 'recent' | 'cameras' | 'tvs' | 'search'
        var recentIds = [];      // the channels this TV played last (ids, newest first), from the server
        var startPending = deps.startChannelId != null; // the web player opened on a channel: play it first
        var others = [];         // the other TVs: [{tv, online, playing, channelId, channel}]
        var othersId = 0;        // bumps when Outras TVs is shown again; stale refreshes stop
        var query = '';          // search text
        var remembered = {};     // mode → highlighted channel number, while the list stays open
        var searching = false;   // the on-screen keyboard is up
        var pinned = false;      // the web player in portrait: the list stays open under the video
        var now = deps.now || function () { return new Date().getTime(); };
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
                playCurrent();
                return;
            }
            // Maybe the channel was just added on the server: refresh once and retry.
            load(false).then(function () {
                if (chs && chs.byNumber(n)) {
                    playCurrent();
                } else {
                    ui.message(t('msg.noChannel', { n: n }));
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
            var before = { last: lastNumber, prev: prevNumber };
            if (lastNumber !== null && ch.number !== lastNumber) {
                prevNumber = lastNumber;
            }
            lastNumber = ch.number;
            playingUrl = ch.url;
            ui.clearMessage();
            ui.hideShift();
            ui.showLoading(ch);
            var id = ++loadingId;
            deps.setTimeout(function () {
                if (id === loadingId) {
                    ui.hideLoading();
                }
            }, LOADING_MAX_MS);
            ui.banner(zapFavorites ? { number: ch.number, name: ch.name, group: '★ ' + t('list.favorites') } : ch);
            var tid = ++tuneSeq;
            if (ch.kind === 'camera' || ch.id == null) {
                player.play(ch);
                tell(ch.id); // cameras never conflict: just say what is on
                return;
            }
            api.tune(ch.id, !!force).then(function (r) {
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
                player.play(ch);
            }, function () {
                if (tid === tuneSeq) {
                    player.play(ch); // the server is unreachable: play anyway
                }
            });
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
                        ui.message(t('msg.pickAnother'));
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
                var target = id === 'follow' ? byId(notice.channelId) : null;
                if (target && chs.byNumber(target.number)) {
                    zapFavorites = false;
                    playCurrent();
                } else {
                    ui.message(t('msg.stopped'));
                }
            });
        }

        // A TV this one shared the channel with changed it (the playlist has no place
        // for both): change too, and say who did. A channel this TV does not list
        // cannot be followed: stop as on a take-over.
        function followed(notice) {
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
            ui.notice(t('follow.changed', { tv: notice.by, channel: notice.channel }));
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
                ui.message(t('msg.remoteMissing', { channel: notice.channel }));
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
            ui.notice(t('remote.changed', { by: notice.by, channel: notice.channel }));
            var id = ++followMsgId;
            deps.setTimeout(function () {
                if (id === followMsgId) {
                    ui.clearNotice();
                }
            }, FOLLOW_MSG_MS);
        }

        function openChoice(dialog, pick) {
            if (nav && ui.isListOpen()) {
                dismissList();
            }
            choice = { dialog: dialog, index: 0, pick: pick };
            ui.showChoice(dialog, 0);
        }

        // Keys in a choice dialog: up/down (or left/right) move, OK picks, Back picks
        // the last option (cancel / OK).
        function choiceKey(name) {
            var n = choice.dialog.options.length;
            if (name === 'ArrowUp' || name === 'ArrowLeft') {
                choice.index = (choice.index + n - 1) % n;
            } else if (name === 'ArrowDown' || name === 'ArrowRight') {
                choice.index = (choice.index + 1) % n;
            } else if (name === 'Enter' || name === 'Back') {
                var picked = choice.dialog.options[name === 'Back' ? n - 1 : choice.index].id;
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

        // Long-poll loop: reload the list as soon as the server's version changes.
        function watch(id, since) {
            if (id !== watchId) {
                return;
            }
            api.changes(since === null ? '0' : since).then(function (r) {
                if (id !== watchId) {
                    return;
                }
                var v = r.version;
                if (r.notice) {
                    if (r.notice.remote) {
                        remoted(r.notice);
                    } else if (r.notice.follow) {
                        followed(r.notice);
                    } else {
                        taken(r.notice);
                    }
                }
                if (since !== null && v !== since) {
                    load(false);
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
            ui.message(t('msg.unlinked'));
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
                ui.message(t('msg.offline'));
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
        function load(first) {
            return api.channels().then(function (list) {
                if (chs) {
                    chs.load(list);
                } else {
                    chs = deps.channels.create(list, deps.storage);
                }
                // An open list shows the fresh channels (favorites included), on the same one.
                if (nav && ui.isListOpen()) {
                    nav.reload(itemsFor());
                    drawList();
                }
                if (!list.length) {
                    player.stop();
                    playingUrl = null;
                    ui.message(t('msg.empty'));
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
                if (first || !cur || cur.url !== playingUrl) {
                    playCurrent();
                }
                if (startMissing) {
                    ui.message(t('msg.startGone'));
                }
                if (first) {
                    watch(++watchId, null);
                }
                keepOpen();
                report();
            }, function (e) {
                if (e && e.code === 'unpaired') {
                    pair();
                    return;
                }
                ui.message(t('msg.offline'));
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
        function notCamera(c) { return !isCamera(c); }
        function sameKind() {
            return isCamera(chs.current()) ? isCamera : notCamera;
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
            var view = nav.view(rows, cur ? cur.number : null);
            for (var w = 0; w < view.channels.items.length; w++) {
                // Outras TVs: each row already names its TV (from itemsFor).
                if (mode !== 'tvs') {
                    view.channels.items[w].watch = watching[view.channels.items[w].id] || '';
                    view.channels.items[w].idle = '';
                }
            }
            view.mode = mode;
            view.query = query;
            view.guide = guide;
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
            pinned = !!on;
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
        function itemsFor() {
            var list = chs.list();
            if (mode === 'favorites') {
                return list.filter(function (c) { return c.favorite; });
            }
            if (mode === 'cameras') {
                return list.filter(isCamera);
            }
            if (mode === 'recent') {
                var recent = [];
                for (var r = 0; r < recentIds.length; r++) {
                    var rc = byId(recentIds[r]);
                    if (rc) {
                        recent.push(rc);
                    }
                }
                return recent;
            }
            if (mode === 'tvs') {
                // One row per other TV: the channel it plays, or played last when off, tagged
                // with the TV's name; a TV with no channel (or one this TV lacks) has no row.
                var rows = [];
                for (var o = 0; o < others.length; o++) {
                    var ch = others[o].channelId ? byId(others[o].channelId) : null;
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
                return list.filter(function (c) { return fold(c.name).indexOf(q) >= 0; });
            }
            return list.filter(notCamera); // Todos os canais: the cameras have their own list
        }

        // New contents for the open list, on `prefer` (a channel number) when it is in
        // them, else on the playing channel.
        function rebuild(prefer) {
            var items = itemsFor();
            var cur = chs.current();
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
            var flat = mode === 'favorites' ? t('list.favorites') : mode === 'recent' ? t('list.recent') :
                mode === 'cameras' ? t('list.cameras') : mode === 'tvs' ? t('list.tvs') : null;
            nav = deps.listNav.create(items, at, flat ? { flat: flat } : null);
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
                    adminUrl: i.adminUrl || null, adminQr: i.adminQr || null };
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
            }, function () { /* keep what we have */ });
        }

        function armIdle() {
            var id = ++idleId;
            if (pinned) {
                return;
            }
            deps.setTimeout(function () {
                if (id === idleId && nav && !searching && !pinned) {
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

        // While Outras TVs is shown, what the other TVs play is asked again every few seconds.
        function othersLoop(id) {
            loadWatching();
            deps.setTimeout(function () {
                if (id === othersId && nav && mode === 'tvs') {
                    othersLoop(id);
                }
            }, OTHERS_MS);
        }

        // Opens the list where the picture is: Câmeras on a camera, else Todos os canais.
        function openList() {
            mode = isCamera(chs.current()) ? 'cameras' : 'all';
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
            ui.hideList();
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
                if (picked && picked.type === 'channel') {
                    var cur = chs.current();
                    if (cur && picked.item.number === cur.number && cur.url === playingUrl) {
                        dismissList();
                        return;
                    }
                    zapFavorites = mode === 'favorites';
                    if (chs.byNumber(picked.item.number)) {
                        playCurrent();
                    }
                }
            } else if (name === 'Back') {
                dismissList();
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
            if ((hovered === 'favorites' || hovered === 'recent' || hovered === 'cameras' || hovered === 'tvs' || hovered === 'all') &&
                hovered !== mode) {
                switchMode(hovered, true);
                return true;
            }
            return false;
        }

        // The LG Magic Remote's pointer: target is what it is on ('menu', 'channels', 'star',
        // 'groups' with the row shown on screen; 'choice' with the option; 'exit-yes',
        // 'exit-no'; 'screen' anywhere else). Hovering moves the cursor there; a click is OK.
        function point(target, index, click) {
            if (!chs) {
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
            var open = nav && ui.isListOpen();
            if (target === 'screen') {
                if (click) {
                    if (open) {
                        dismissList();
                    } else {
                        openList();
                    }
                }
                return;
            }
            if (!open || !shownView) {
                return;
            }
            var at = target === 'channels' || target === 'star' ? shownView.channels.start + index :
                target === 'groups' ? shownView.groups.start + index : index;
            var start = target === 'channels' || target === 'star' ? shownView.channels.start :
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
            if (!chs || choice || exitChoice !== null || !(nav && ui.isListOpen()) || !delta) {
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
            if (id === 'search') {
                searching = true;
                ui.showSearch(query);
                drawList();
                return;
            }
            switchMode(id === 'favorites' || id === 'recent' || id === 'cameras' || id === 'tvs' ? id : 'all', false);
        }

        // Stars or unstars a row of the list (OK on its star): shown at once, undone if
        // the server refuses. In Favoritos an unstarred row leaves the list at once and
        // the cursor stays on the same row (now the next favorite).
        function star(row) {
            if (!row || row.id == null) {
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
                ui.message(t('msg.favoriteFailed'));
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

        // Redraws the stars; the favorites list also gains or loses the row.
        function refreshStars() {
            if (mode === 'favorites') {
                nav.reload(itemsFor());
                updateGuide(false);
            }
            drawList();
        }

        // Search text from the on-screen keyboard: the list filters as it changes.
        function searchInput(text) {
            query = String(text || '');
            mode = query ? 'search' : 'all';
            if (nav) {
                rebuild();
                drawList();
            }
        }

        // The keyboard closed (done, cancel or back): the results stay, the cursor on them.
        function searchDone() {
            searching = false;
            ui.hideSearch();
            if (nav) {
                rebuild();
                drawList();
                armIdle();
            }
        }

        // Back: the previous channel, unless a second Back follows quickly, which asks to exit.
        function back() {
            if (backPending) {
                backPending = false;
                backId++;
                exitChoice = 'no';
                ui.showExit(exitChoice);
                return;
            }
            backPending = true;
            var id = ++backId;
            deps.setTimeout(function () {
                if (id !== backId || !backPending) {
                    return;
                }
                backPending = false;
                if (prevNumber !== null && chs && chs.byNumber(prevNumber)) {
                    playCurrent();
                }
            }, BACK_DOUBLE_MS);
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
                    player.stop();
                    tell(0); // the other TVs see this one leave at once
                    deps.exit();
                }
            }
        }

        function key(name) {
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
            if (exitChoice !== null) {
                exitKey(name);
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
            } else if (name === 'Enter') {
                openList();
            } else if (name === 'Back') {
                back();
            } else if (/^[0-9]$/.test(name)) {
                digits.press(name);
                ui.digits(digits.pending());
            }
        }

        function playerError(what) {
            var failed = playingUrl;
            var ch = chs && chs.current();
            var line = 'player error on ' + (ch ? ch.number + ' ' + ch.name : '?') + ': ' + what;
            if (api.log && line !== lastLogged) {
                // For whoever runs the server: what failed, on which channel (best effort);
                // a channel failing the same way on every retry is told once.
                lastLogged = line;
                api.log(line, 'error').then(null, function () {});
            }
            ui.hideLoading();
            if (String(what).indexOf('unsupported') === 0) {
                // Cannot play in this browser (no go2rtc for it, or a codec it lacks): no retry;
                // its go2rtc connection closes and the playlist place is freed.
                player.stop();
                tell(0);
                ui.message(t('msg.browserUnsupported'));
                return;
            }
            ui.message(t('msg.noSignal', { what: what }));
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
            key: key,
            point: point,
            wheel: wheel,
            searchInput: searchInput,
            searchDone: searchDone,
            pinList: pinList,
            refresh: function () { return chs ? load(false) : Promise.resolve(); },
            playerError: playerError,
            // The player shows the first frame: drop the loading screen.
            playerStarted: function () { ui.hideLoading(); },
            // The app went to the background (another app, input change): free the decoder.
            suspend: function () {
                tuneSeq++;
                player.stop();
                if (chs) {
                    tell(0);
                }
            },
            resume: function () { playCurrent(); }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.App = { create: create };
})(typeof window !== 'undefined' ? window : this);
