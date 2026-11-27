/* Boot on the TV: wire DOM, players, keys and lifecycle to app.js. ES5. */
(function (root) {
    'use strict';

    // Samsung (Tizen) or LG (webOS): keys, exit, version and the TV's details differ.
    var platform = root.TvLive && root.TvLive.Platform && root.TvLive.Platform.detect(root);
    if (!platform) {
        return; // not on a TV (tests load modules one by one)
    }

    // The server address comes from the build (TVLIVE_SERVER → src/config.js).
    var SERVER = (root.TvLive.Config && root.TvLive.Config.server || '').replace(/\/+$/, '');
    var REFRESH_MS = 10 * 60 * 1000;
    var PLATFORM_WAIT_MS = 2000; // the TV's name is asked at start; pairing does not wait longer
    // go2rtc picks from what the TV says it can decode (probe 2026-11-25: all supported).
    var CANDIDATE_CODECS = ['hvc1.1.6.L153.B0', 'hev1.1.6.L153.B0', 'avc1.640029', 'avc1.4D401F', 'mp4a.40.2'];

    platform.setup();
    // Per-platform styles (ui.css): e.g. webOS hides the video under the loading screen.
    root.document.documentElement.className += ' ' + platform.name;

    var codecs = [];
    for (var c = 0; c < CANDIDATE_CODECS.length; c++) {
        var mime = (CANDIDATE_CODECS[c].indexOf('mp4a') === 0 ? 'audio' : 'video') + '/mp4; codecs="' + CANDIDATE_CODECS[c] + '"';
        if (root.MediaSource && root.MediaSource.isTypeSupported(mime)) {
            codecs.push(CANDIDATE_CODECS[c]);
        }
    }

    var doc = root.document;
    var mse = root.TvLive.MsePlayer.create(doc.getElementById('cam'), root.WebSocket, root.MediaSource, codecs,
        function (ms) { return root.URL.createObjectURL(ms); });
    // Direct playback (channels without go2rtc, or that fail through it): Samsung's
    // AVPlay, or a plain <video> elsewhere.
    var av = platform.name === 'tizen' ?
        root.TvLive.AvPlayer.create(root.webapis.avplay, { width: 1920, height: 1080 }, { bufferSeconds: 2 }) :
        root.TvLive.HtmlPlayer.create(doc.getElementById('direct'));
    var engines = root.TvLive.Player.create(mse, av);
    // The <video> sits above AVPlay's layer: show it only while MSE plays (cameras and
    // channels through go2rtc), hide it while AVPlay does; the direct <video> shows only
    // while it plays.
    function showEngine() {
        var e = engines.engine();
        doc.body.className = e === 'mse' ? 'kind-camera' : e === 'av' ? (platform.name === 'tizen' ? 'kind-stream' : 'kind-direct') : '';
    }
    var player = {
        play: function (ch) { engines.play(ch); showEngine(); },
        stop: function () { engines.stop(); showEngine(); },
        stats: function () { return engines.stats(); },
        canSeek: function () { return engines.canSeek(); },
        seekBy: function (seconds) { return engines.seekBy(seconds); }
    };

    var timeout = function (fn, ms) { return root.setTimeout(fn, ms); };
    var clear = function (id) { root.clearTimeout(id); };

    // The TV's menu language: Portuguese or English.
    var lang = root.TvLive.I18n.pick(root.navigator && root.navigator.language);
    var t = root.TvLive.I18n.create(lang);
    doc.documentElement.lang = lang === 'pt' ? 'pt-BR' : 'en';

    if (!SERVER) {
        var missing = doc.getElementById('message');
        missing.textContent = 'tvlive: no server address. Build the app with TVLIVE_SERVER=http://<server>:8080 (scripts/package-wgt.sh or package-webos.sh)';
        missing.style.display = '';
        doc.getElementById('loading').style.display = 'none';
        return;
    }
    var api = root.TvLive.Api.create(SERVER, function () { return new root.XMLHttpRequest(); }, root.localStorage);

    var app = null;
    var label = platform.label();
    // A channel that cannot start through go2rtc plays directly instead.
    mse.onError = function (what) {
        if (engines.fallback()) {
            api.log(label + ' go2rtc failed (' + what + '): the channel plays directly, without rewind', 'warn')
                .then(null, function () { /* best effort */ });
            showEngine();
        } else if (app) {
            app.playerError(what);
        }
    };
    av.onError = function (what) {
        if (app) {
            app.playerError(what);
        }
    };
    mse.onStarted = function () { engines.started(); if (app) { app.playerStarted(); } };
    av.onStarted = function () { engines.started(); if (app) { app.playerStarted(); } };

    // While the search box has the on-screen keyboard, keys belong to it.
    var search = doc.getElementById('search-input');
    var IME_DONE = 65376;
    var IME_CANCEL = 65385;
    search.addEventListener('input', function () { if (app) { app.searchInput(search.value); } });
    search.addEventListener('keydown', function (ev) {
        if (ev.keyCode === IME_DONE || ev.keyCode === 13 || ev.keyCode === IME_CANCEL || platform.isBackKey(ev.keyCode)) {
            ev.preventDefault();
            if (app) {
                app.searchDone();
            }
        }
        ev.stopPropagation();
    });
    search.addEventListener('keyup', function (ev) { ev.stopPropagation(); });

    var keyName = platform.keyName;
    doc.addEventListener('keydown', function (ev) {
        var name = keyName(ev.keyCode);
        if (name) {
            ev.preventDefault();
            if (app) {
                app.key(name);
            }
        }
    });
    // Key diagnostic: every key this TV supports is logged once, the safe ones are
    // registered, and presses of keys the app does not use are reported to the server
    // log, so the remote's buttons can be mapped (e.g. the middle channel button).
    var KEEP_SYSTEM = { VolumeUp: 1, VolumeDown: 1, VolumeMute: 1, Power: 1, PowerOff: 1, Exit: 1, Source: 1,
        Menu: 1, Home: 1, Search: 1, Extra: 1, 'E-Manual': 1 };
    var supported = {};
    try {
        var list = platform.name === 'tizen' ? root.tizen.tvinputdevice.getSupportedKeys() : [];
        var names = [];
        for (var i = 0; i < list.length; i++) {
            supported[list[i].code] = list[i].name;
            names.push(list[i].name + ':' + list[i].code);
            if (!KEEP_SYSTEM[list[i].name]) {
                try { root.tizen.tvinputdevice.registerKey(list[i].name); } catch (e) { /* not registrable */ }
            }
        }
        if (names.length && api.hasToken()) {
            api.log(label + ' keys ' + names.join(',')).then(null, function () { /* best effort */ });
        }
    } catch (e) { /* not a Tizen TV */ }
    var lastReport = 0;
    doc.addEventListener('keydown', function (ev) {
        if (keyName(ev.keyCode) || platform.ignoredKey(ev.keyCode) || !api.hasToken() || ev.timeStamp - lastReport < 300) {
            return;
        }
        lastReport = ev.timeStamp;
        api.log(label + ' unmapped key ' + ev.keyCode + ' ' + (supported[ev.keyCode] || '?')).then(null, function () { /* best effort */ });
    });

    // The LG Magic Remote's pointer (or a mouse): hovering moves the cursor to the row under
    // it (reported once per row), a click acts like OK, the wheel scrolls the open list.
    var lastPointed = '';
    var lastWheel = 0;
    doc.addEventListener('mousemove', function (ev) {
        var p = root.TvLive.Ui.pointerTarget(ev.target);
        var at = p.target + ':' + p.index;
        if (!app || at === lastPointed) {
            return;
        }
        lastPointed = at;
        app.point(p.target, p.index, false);
    });
    doc.addEventListener('click', function (ev) {
        if (!app) {
            return;
        }
        var p = root.TvLive.Ui.pointerTarget(ev.target);
        lastPointed = '';
        app.point(p.target, p.index, true);
    });
    doc.addEventListener('wheel', function (ev) {
        if (!app || ev.timeStamp - lastWheel < 80) {
            return;
        }
        lastWheel = ev.timeStamp;
        ev.preventDefault();
        app.wheel(ev.deltaY);
    });

    doc.addEventListener('visibilitychange', function () {
        if (!app) {
            return;
        }
        if (doc.hidden) {
            app.suspend();
        } else {
            app.resume();
            app.refresh();
        }
    });

    // The app starts once the TV has said what it is (its name pairs it), or after
    // PLATFORM_WAIT_MS at most.
    var started = false;
    function boot() {
        if (started) {
            return;
        }
        started = true;
        label = platform.label();
        app = root.TvLive.App.create({
            ui: root.TvLive.Ui.create(doc, timeout, clear, t),
            t: t,
            player: player,
            api: api,
            channels: root.TvLive.Channels,
            listNav: root.TvLive.ListNav,
            appVersion: platform.appVersion(),
            device: platform.device,
            numberEntry: root.TvLive.NumberEntry,
            storage: root.localStorage,
            setTimeout: timeout,
            clearTimeout: clear,
            exit: platform.exit,
            label: label
        });
        root.setInterval(function () { app.refresh(); }, REFRESH_MS);
        app.start();
        probe();
    }
    platform.start().then(boot, boot);
    timeout(boot, PLATFORM_WAIT_MS);

    // Decoder probe: only when the server lists probe tiles (TVLIVE_PROBE_TILES).
    function probe() {
        if (api.hasToken()) {
            api.info().then(function (info) {
                if (!info || !info.probeTiles || !info.probeTiles.length) {
                    return;
                }
                app.suspend();
                var report = function (line) { api.log(label + ' ' + line).then(null, function () { /* best effort */ }); };
                report('probe start, tiles available=' + info.probeTiles.length + ' codecs=' + codecs.join(','));
                root.TvLive.Probe.run({
                    doc: doc,
                    tiles: info.probeTiles,
                    setTimeout: timeout,
                    createPlayer: function (video) {
                        return root.TvLive.MsePlayer.create(video, root.WebSocket, root.MediaSource, codecs,
                            function (ms) { return root.URL.createObjectURL(ms); });
                    },
                    report: report,
                    done: function () {
                        report('probe done');
                        app.resume();
                    }
                });
            }, function () { /* no probe */ });
        }
    }
})(typeof window !== 'undefined' ? window : this);
