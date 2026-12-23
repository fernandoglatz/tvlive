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
    // The app opens on the home (Início); Back from the picture returns to it (the TVs and
    // the web player alike).
    var HOME_FIRST = true;
    // Per-platform styles (ui.css): e.g. webOS hides the video under the loading screen.
    // home-first: the app opens on the home; the old list under it is never seen (ui.css).
    root.document.documentElement.className += ' ' + platform.name + (HOME_FIRST ? ' home-first' : '');
    // The web player (a browser): screen fitting, touch, no direct playback (web.js).
    var web = platform.name === 'browser' ? root.TvLive.Web : null;
    // MediaSource on a blob URL; in a browser without it, iPhone's ManagedMediaSource.
    var media = web ? web.mediaSource(root) : null;
    var noPlayback = web && !media; // e.g. iPhone before iOS 17.1
    if (!media) {
        media = { ctor: root.MediaSource, attach: function (v, ms) { v.src = root.URL.createObjectURL(ms); } };
    }

    var codecs = [];
    for (var c = 0; c < CANDIDATE_CODECS.length; c++) {
        var mime = (CANDIDATE_CODECS[c].indexOf('mp4a') === 0 ? 'audio' : 'video') + '/mp4; codecs="' + CANDIDATE_CODECS[c] + '"';
        if (media.ctor && media.ctor.isTypeSupported(mime)) {
            codecs.push(CANDIDATE_CODECS[c]);
        }
    }

    var doc = root.document;
    var mse = root.TvLive.MsePlayer.create(doc.getElementById('cam'), root.WebSocket, media.ctor, codecs, media.attach);
    // Direct playback (channels without go2rtc, or that fail through it): Samsung's
    // AVPlay, or a plain <video> elsewhere.
    // A browser cannot play playlist addresses itself: everything goes through go2rtc.
    var av = web ? web.noDirect(function (fn, ms) { return root.setTimeout(fn, ms); }) :
        platform.name === 'tizen' ?
        root.TvLive.AvPlayer.create(root.webapis.avplay, { width: 1920, height: 1080 }, { bufferSeconds: 2 }) :
        root.TvLive.HtmlPlayer.create(doc.getElementById('direct'));
    // Movies and episodes: the direct player on the TVs; in the browser, the direct
    // <video> with the file through the server (an https page cannot load http files).
    // The platform's table (platform.engines) says what plays what. Android's native player
    // (ExoPlayer under the page) exists only in an app new enough to have it; an older app
    // plays live media with MSE and files in the <video>, as the table's fallbacks.
    var policy = platform.engines || {};
    var bridge = root.TvLiveAndroid;
    var native = bridge && typeof bridge.player === 'function' && root.TvLive.NativePlayer ?
        root.TvLive.NativePlayer.create(bridge, root) : null;
    if (!native) {
        policy = {};
    }
    var file = web ? root.TvLive.HtmlPlayer.create(doc.getElementById('direct')) : native && policy.file === 'native' ? native : av;
    var engines = root.TvLive.Player.create(mse, av, file, { proxy: !!web, native: native, policy: policy });
    // The <video> sits above AVPlay's layer: show it only while MSE plays (cameras and
    // channels through go2rtc), hide it while AVPlay does; the direct <video> shows only
    // while it plays.
    function showEngine() {
        var e = engines.engine();
        var direct = platform.name === 'tizen' && !web ? 'kind-stream' : 'kind-direct';
        if (e === 'native' || (e === 'file' && native && file === native)) {
            doc.body.className = 'kind-native'; // the page is clear over the app's video layer
            return;
        }
        doc.body.className = e === 'mse' ? 'kind-camera' : e === 'av' || e === 'file' ? direct : '';
    }
    var player = {
        play: function (ch) { engines.play(ch); showEngine(); },
        stop: function () { engines.stop(); showEngine(); },
        stats: function () { return engines.stats(); },
        canSeek: function () { return engines.canSeek(); },
        seekBy: function (seconds) { return engines.seekBy(seconds); },
        playFile: function (info, startAt) { engines.playFile(info, startAt); showEngine(); },
        fileStatus: function () { return engines.fileStatus(); },
        fileSeekBy: function (seconds) { return engines.fileSeekBy(seconds); },
        fileTogglePause: function () { return engines.fileTogglePause(); },
        liveStatus: function () { return engines.status(); },
        pauseStream: function () { return engines.pauseStream(); },
        holdStream: function () { return engines.holdStream(); },
        resumeStream: function () { return engines.resumeStream(); }
    };

    var timeout = function (fn, ms) { return root.setTimeout(fn, ms); };
    var clear = function (id) { root.clearTimeout(id); };

    // The TV's menu language: Portuguese or English.
    var lang = root.TvLive.I18n.pick(root.navigator && root.navigator.language);
    var t = root.TvLive.I18n.create(lang);
    doc.documentElement.lang = lang === 'pt' ? 'pt-BR' : 'en';

    if (noPlayback) {
        var why = doc.getElementById('message');
        why.textContent = t('msg.noPlayback');
        why.style.display = '';
        doc.getElementById('loading').style.display = 'none';
        return;
    }
    if (!SERVER && !web) { // the web player talks to the server that served it
        var missing = doc.getElementById('message');
        missing.textContent = 'tvlive: no server address. Build the app with TVLIVE_SERVER=http://<server>:8080 (scripts/package-wgt.sh or package-webos.sh)';
        missing.style.display = '';
        doc.getElementById('loading').style.display = 'none';
        return;
    }
    var api = root.TvLive.Api.create(SERVER, function () { return new root.XMLHttpRequest(); }, root.localStorage);

    var app = null;
    var portrait = false; // the web player's layout (webSetup); the app is told when it changes
    var label = platform.label();
    // A channel that cannot start through go2rtc plays directly instead.
    mse.onError = function (what) {
        if (web) {
            // No direct playback to fall back to: a codec this browser lacks cannot play;
            // anything else (the provider, ffmpeg starting) is retried.
            if (app) {
                app.playerError(web.cannotPlay(what) ? 'unsupported: ' + what : what);
            }
            return;
        }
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
    if (file !== av) {
        file.onError = av.onError;
        file.onStarted = function () { if (app) { app.playerStarted(); } };
    }
    file.onEnded = function () { if (app) { app.fileEnded(); } };
    mse.onStarted = function () { engines.started(); if (app) { app.playerStarted(); } };
    // Live, once a minute: what the player and the TV did on their own (jumps, speed changes,
    // waits, seeks), for the server's Logs page.
    mse.onTrace = function (line) {
        api.log(label + ' ' + line).then(null, function () { /* best effort */ });
    };
    av.onStarted = function () { engines.started(); if (app) { app.playerStarted(); } };
    if (native) {
        native.onStarted = function () { engines.started(); if (app) { app.playerStarted(); } };
        native.onEnded = function () { if (app) { app.fileEnded(); } };
        native.onTrace = mse.onTrace;
        // Live failing natively before its first frame plays through MSE (the same go2rtc
        // stream); anything else is the app's to tell.
        native.onError = function (what) {
            if (engines.fallback()) {
                api.log(label + ' native player failed (' + what + '): plays through MSE', 'warn')
                    .then(null, function () { /* best effort */ });
                showEngine();
            } else if (app) {
                app.playerError(what);
            }
        };
    }

    // While the search box has the on-screen keyboard, keys belong to it.
    var search = doc.getElementById('search-input');
    var IME_DONE = 65376;
    var IME_CANCEL = 65385;
    // searchDone(): typing is over (once, though a key and the keyboard closing both tell it).
    var searchDone = function () {
        if (app && search.style.display !== 'none') {
            app.searchDone();
        }
    };
    search.addEventListener('input', function () { if (app) { app.searchInput(search.value); } });
    search.addEventListener('keydown', function (ev) {
        var done = web ? web.searchDoneKey(ev.keyCode) : // Backspace edits the text there
            platform.searchDoneKey ? platform.searchDoneKey(ev.keyCode) :
            ev.keyCode === IME_DONE || ev.keyCode === 13 || ev.keyCode === IME_CANCEL || platform.isBackKey(ev.keyCode);
        if (done) {
            ev.preventDefault();
            searchDone();
        }
        ev.stopPropagation();
    });
    if (platform.onKeyboardHidden) {
        platform.onKeyboardHidden(searchDone); // webOS: Back closing the keyboard ends the search at once
    }
    search.addEventListener('keyup', function (ev) { ev.stopPropagation(); });

    var keyName = platform.keyName;
    doc.addEventListener('keydown', function (ev) {
        if (web && !web.keyAllowed(ev)) { // a text field's keys, or a browser shortcut
            return;
        }
        var name = keyName(ev.keyCode);
        if (name === 'Fullscreen') {
            ev.preventDefault();
            toggleFullscreen();
            return;
        }
        if (name) {
            ev.preventDefault();
            if (app) {
                if (holdOk().down(name)) {
                    return; // OK on a home card: acts when let go, or held: the card's menu
                }
                app.key(name);
            }
        }
    });
    // OK held on a home card (Google TV's options): main.js holds OK back until it is let go.
    var hold = null;
    function holdOk() {
        if (!hold) {
            hold = root.TvLive.Home.holdKeys(function () { return !!(app && app.holdable && app.holdable()); },
                function (k) { if (app) { app.key(k); } }, function () { return new Date().getTime(); }, timeout);
        }
        return hold;
    }
    doc.addEventListener('keyup', function (ev) {
        var name = keyName(ev.keyCode);
        if (name && app && holdOk().up(name)) {
            ev.preventDefault();
        }
    });
    // A right-click (the web player, the Magic Remote's) on a home card: its menu.
    doc.addEventListener('contextmenu', function (ev) {
        if (app && app.holdable && app.holdable()) {
            ev.preventDefault();
            app.key('EnterHold');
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
        if (web || keyName(ev.keyCode) || platform.ignoredKey(ev.keyCode) || !api.hasToken() || ev.timeStamp - lastReport < 300) {
            return;
        }
        lastReport = ev.timeStamp;
        api.log(label + ' unmapped key ' + ev.keyCode + ' ' + (supported[ev.keyCode] || '?')).then(null, function () { /* best effort */ });
    });

    // The LG Magic Remote's pointer (or a mouse): hovering moves the cursor to the row under
    // it (reported once per row), a click acts like OK, the wheel scrolls the open list.
    var lastPointed = '';
    var lastWheel = 0;
    var lastScreenMove = 0;
    doc.addEventListener('mousemove', function (ev) {
        var p = root.TvLive.Ui.pointerTarget(ev.target);
        var at = p.target + ':' + p.index;
        // Over the picture, moves count every half second (they show a movie's bar).
        if (app && p.target === 'screen' && at === lastPointed && ev.timeStamp - lastScreenMove > 500) {
            lastScreenMove = ev.timeStamp;
            app.point('screen', 0, false);
            return;
        }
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
        // The bar's Legendas button opens the subtitles; a click on its timeline jumps there.
        var cc = doc.getElementById('vodbar-cc');
        if (cc && (ev.target === cc || cc.contains(ev.target))) {
            app.openSubtitles();
            return;
        }
        var track = doc.getElementById('vodbar-track');
        if (track && (ev.target === track || track.contains(ev.target))) {
            var box = track.getBoundingClientRect();
            if (box.width > 0) {
                app.fileSeekTo((ev.clientX - box.left) / box.width);
            }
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
        if (!app || web) { // a hidden browser tab keeps playing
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
    var startChannelId = null; // the web player: the channel in ?channel= (web.startChannel)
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
            // TVs only: a newer interface on the server is offered (the web player updates on reload).
            offerUpdates: platform.name !== 'browser',
            notes: root.TvLive.Notes || [], // src/notes.js: what changed in each version
            reload: function () { root.location.reload(); },
            device: platform.device,
            numberEntry: root.TvLive.NumberEntry,
            storage: root.localStorage,
            linkOnly: !!web, // a browser is linked by the page, never with a code
            homeFirst: HOME_FIRST,
            startChannelId: startChannelId,
            setTimeout: timeout,
            clearTimeout: clear,
            exit: platform.exit,
            label: label
        });
        root.setInterval(function () { app.refresh(); }, REFRESH_MS);
        if (web) {
            app.pinList(portrait); // portrait: the list stays open under the video
        }
        app.start();
        if (typeof root.TvLiveStarted === 'function') {
            root.TvLiveStarted(); // the loader: the server's interface runs (no fallback)
        }
        probe();
    }
    if (web) {
        webSetup();
        // Opened from "Watch here" on the TVs page: start on that channel, once (a reload
        // keeps what is on, so the address forgets it).
        startChannelId = web.startChannel(root.location && root.location.search);
        if (startChannelId !== null && root.history && root.history.replaceState) {
            root.history.replaceState(null, '', root.location.pathname);
        }
        // The browser links itself to the signed-in account (the page's session) first;
        // a token another account linked is dropped first.
        web.forAccount(root.localStorage, root.TvLiveWatch && root.TvLiveWatch.account);
        var go = function () { platform.start().then(boot, boot); };
        if (api.hasToken()) {
            go();
        } else {
            api.link(platform.label()).then(go, function () {
                var m = doc.getElementById('message');
                m.textContent = t('msg.offline');
                m.style.display = '';
                doc.getElementById('loading').style.display = 'none';
            });
        }
    } else {
        platform.start().then(boot, boot);
        timeout(boot, PLATFORM_WAIT_MS);
    }

    // Full screen on or off (F, a double tap, the button); phones turn sideways where
    // allowed, and are free to turn again once out of it.
    function toggleFullscreen() {
        var el = doc.documentElement;
        var exit = doc.exitFullscreen || doc.webkitExitFullscreen;
        var enter = el.requestFullscreen || el.webkitRequestFullscreen;
        var o = root.screen && root.screen.orientation;
        try {
            if (web.isFullscreen(doc)) {
                if (o && o.unlock) {
                    o.unlock();
                }
                exit.call(doc);
                return;
            }
            if (!enter) {
                return; // iPhone: no full screen for pages
            }
            var p = enter.call(el);
            var lock = function () {
                if (o && o.lock) {
                    o.lock('landscape').then(null, function () { /* not allowed here */ });
                }
            };
            if (p && p.then) {
                p.then(lock, function () { /* refused */ });
            } else {
                lock();
            }
        } catch (e) { /* not supported */ }
    }

    // A class on <html> on or off (the layout's "portrait", the button's "fullscreen").
    function markHtml(name, on) {
        var html = doc.documentElement;
        var names = (html.className || '').split(/\s+/).filter(function (n) { return n && n !== name; });
        if (on) {
            names.push(name);
        }
        html.className = names.join(' ');
    }

    // The web player's page: the canvas laid out on the window (web.layout: fluid in
    // landscape, video over a pinned list in portrait), touch gestures, the fullscreen
    // button, and the sound button when the browser made playback start muted.
    function webSetup() {
        var body = doc.body;
        var laidOut = '';
        function fit() {
            // While a text field is typed in (search), the phone's keyboard shrinks the
            // visible area: the layout stays (else portrait would turn landscape mid-search).
            var active = doc.activeElement;
            if (laidOut && active && (active.tagName === 'INPUT' || active.tagName === 'TEXTAREA')) {
                return;
            }
            // The visible area (phones: the visual viewport, without the browser's bars).
            var vv = root.visualViewport;
            var l = web.layout(vv ? vv.width : root.innerWidth, vv ? vv.height : root.innerHeight);
            body.style.width = l.width + 'px';
            body.style.height = l.height + 'px';
            body.style.transform = 'scale(' + l.scale + ')';
            markHtml('portrait', l.portrait);
            portrait = l.portrait;
            var now = l.width + 'x' + l.height;
            if (now !== laidOut) {
                laidOut = now;
                if (app) {
                    app.pinList(portrait); // the list's rows follow the new size
                }
            }
        }
        fit();
        root.addEventListener('resize', fit);
        root.addEventListener('orientationchange', fit);
        if (root.visualViewport) {
            root.visualViewport.addEventListener('resize', fit);
        }

        // The fullscreen button (YouTube-like): in the video's corner, shown on any touch,
        // mouse move or key and faded after a quiet while; not where pages cannot go
        // fullscreen (iPhone: there the page added to the home screen has no bars).
        var fsButton = doc.getElementById('fullscreen');
        if (web.canFullscreen(doc)) {
            var shown = function () {
                var on = web.isFullscreen(doc);
                markHtml('fullscreen', on);
                fsButton.title = t(on ? 'fullscreen.exit' : 'fullscreen.enter');
                fsButton.setAttribute('aria-label', fsButton.title);
            };
            shown();
            doc.addEventListener('fullscreenchange', shown);
            doc.addEventListener('webkitfullscreenchange', shown);
            fsButton.style.display = '';
            var controlsOn = false;
            var tappedHidden = false; // a tap on the faded button only brings it back
            var controls = web.controls(function (on) { controlsOn = on; markHtml('controls', on); },
                function (fn, ms) { return root.setTimeout(fn, ms); }, function (id) { root.clearTimeout(id); });
            var poke = function () { controls.poke(); };
            doc.addEventListener('touchstart', function () {
                tappedHidden = !controlsOn;
                poke();
            }, { capture: true, passive: true });
            doc.addEventListener('mousemove', poke, true);
            doc.addEventListener('keydown', poke, true);
            poke();
            fsButton.addEventListener('click', function (ev) {
                ev.stopPropagation(); // the click is for the button, not the list
                if (tappedHidden) {
                    tappedHidden = false;
                    return;
                }
                toggleFullscreen();
                poke();
            });
            // Its taps are not the page's gestures (two quick ones would be a double tap).
            var mine = function (ev) { ev.stopPropagation(); };
            fsButton.addEventListener('touchstart', mine, { passive: true });
            fsButton.addEventListener('touchend', mine, { passive: true });
        }

        // The Back button (a phone has no remote): past the home (a page, an actor, a picture
        // playing, the strip, a dialog), it does what the remote's Back does.
        var backButton = doc.getElementById('back');
        backButton.title = t('back');
        backButton.setAttribute('aria-label', backButton.title);
        backButton.addEventListener('click', function (ev) {
            ev.stopPropagation(); // the click is for the button, not what is under it
            if (app) {
                app.key('Back');
            }
        });
        var stopHere = function (ev) { ev.stopPropagation(); };
        backButton.addEventListener('touchstart', stopHere, { passive: true });
        backButton.addEventListener('touchend', stopHere, { passive: true });
        root.setInterval(function () {
            var on = !!(app && app.backUseful && app.backUseful());
            if ((backButton.style.display !== 'none') !== on) {
                backButton.style.display = on ? '' : 'none';
            }
        }, 300);

        var listEl = doc.getElementById('list');
        var arrows = function () { return !!(app && app.touchMode && app.touchMode() === 'arrows'); };
        var touch = web.gestures({
            tap: function () { /* the click that follows acts */ },
            doubleTap: toggleFullscreen,
            swipe: function (dy) { if (app) { app.key(dy < 0 ? 'ChannelUp' : 'ChannelDown'); } },
            scroll: function (dy) { if (app) { app.wheel(-dy); } },
            // home first: the old list is never seen (its drags would scroll nothing visible)
            listOpen: function () { return !HOME_FIRST && listEl.style.display !== 'none'; },
            // a screen up (the home, a page): drags are arrow keys, as the remote's
            arrows: arrows,
            arrow: function (name) { if (app) { app.key(name); } }
        }, function () { return new Date().getTime(); });
        function one(ev) { return ev.touches && ev.touches.length === 1 ? ev.touches[0] : null; }
        var tracking = false;
        doc.addEventListener('touchstart', function (ev) {
            var p = one(ev);
            tracking = !!p;
            if (p) {
                if (arrows()) { // a drag moves the row it starts on: that card first
                    var at = root.TvLive.Ui.pointerTarget(ev.target);
                    if (at.target === 'shelf') {
                        app.point('shelf', at.index, false);
                    }
                }
                touch.start(p.clientX, p.clientY);
            }
        }, { passive: true });
        doc.addEventListener('touchmove', function (ev) {
            var p = one(ev);
            if (tracking && p) {
                touch.move(p.clientX, p.clientY);
            } else {
                tracking = false; // a second finger: not a gesture of ours
            }
        }, { passive: true });
        doc.addEventListener('touchend', function (ev) {
            var p = ev.changedTouches && ev.changedTouches[0];
            if (tracking && p) {
                touch.end(p.clientX, p.clientY);
            }
            tracking = false;
        }, { passive: true });

        var sound = doc.getElementById('sound');
        mse.onMuted = function () { sound.style.display = ''; };
        function unmute() {
            if (sound.style.display === 'none') {
                return;
            }
            sound.style.display = 'none';
            mse.unmute();
        }
        sound.addEventListener('click', function (ev) {
            ev.stopPropagation(); // the click is for the sound, not the list
            unmute();
        });
        // Any click, tap or key counts as the interaction browsers wait for.
        doc.addEventListener('mousedown', unmute, true);
        doc.addEventListener('touchend', unmute, true);
        doc.addEventListener('keydown', unmute, true);
    }

    // Decoder probe: only when the server lists probe tiles (TVLIVE_PROBE_TILES).
    function probe() {
        if (!web && api.hasToken()) {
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
                        return root.TvLive.MsePlayer.create(video, root.WebSocket, media.ctor, codecs, media.attach);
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
