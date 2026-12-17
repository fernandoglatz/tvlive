/* The web player (the app in a browser, /watch/ on the server): the canvas layout, touch
 * gestures, the media source to use, and the direct engine browsers lack. Only main.js
 * uses it, and only on the browser platform. ES5. */
(function (root) {
    'use strict';

    var WIDTH = 1920;          // the app's canvas (ui.css)
    var HEIGHT = 1080;
    var TAP_MOVE = 10;         // px a tap may wander
    var DOUBLE_TAP_MS = 300;   // a second tap within this is a double tap
    var SWIPE_MIN = 60;        // px of vertical travel for a swipe
    var SCROLL_STEP = 40;      // px of travel per list row scrolled
    var ARROW_STEP_X = 90;     // px of sideways travel per card (a screen: the home, a page)
    var ARROW_STEP_Y = 110;    // px of upward or downward travel per row

    var PORTRAIT_WIDTH = 1080; // the canvas width in portrait (ui.css: html.portrait)
    var PORTRAIT_RATIO = 1.25; // a window this much taller than wide is portrait
    var CONTROLS_MS = 3000;    // the fullscreen button fades after this long untouched

    // layout(w, h): how the canvas covers a w×h window: {scale, width, height, portrait}.
    // Landscape keeps the TV's scale (the 1920×1080 canvas fits whole) and grows the
    // canvas in the window's extra direction instead of leaving black bars; portrait is
    // PORTRAIT_WIDTH wide (video on top, the list under it) and as tall as the window.
    function layout(w, h) {
        if (!(w > 0 && h > 0)) {
            return { scale: 1, width: WIDTH, height: HEIGHT, portrait: false };
        }
        var portrait = h >= w * PORTRAIT_RATIO;
        var k = portrait ? w / PORTRAIT_WIDTH : Math.min(w / WIDTH, h / HEIGHT);
        return { scale: k, width: portrait ? PORTRAIT_WIDTH : Math.round(w / k), height: Math.round(h / k), portrait: portrait };
    }

    // controls(show, setTimeout, clearTimeout): on-screen controls (the fullscreen button)
    // that show(true) on poke() and show(false) after CONTROLS_MS without another poke.
    function controls(show, setTimeout, clearTimeout) {
        var shown = false;
        var timer = null;
        return {
            poke: function () {
                if (timer !== null) {
                    clearTimeout(timer);
                }
                if (!shown) {
                    shown = true;
                    show(true);
                }
                timer = setTimeout(function () {
                    timer = null;
                    shown = false;
                    show(false);
                }, CONTROLS_MS);
            }
        };
    }

    // canFullscreen(doc): the page can go fullscreen (not on iPhone).
    function canFullscreen(doc) {
        var el = doc.documentElement;
        return !!(el && (el.requestFullscreen || el.webkitRequestFullscreen));
    }

    // isFullscreen(doc): the page is fullscreen now.
    function isFullscreen(doc) {
        return !!(doc.fullscreenElement || doc.webkitFullscreenElement);
    }

    // gestures(h, now): one finger's touches as taps, double taps, swipes (list closed:
    // vertical travel ≥ SWIPE_MIN, h.swipe(dy), negative = up) and list scrolling (list
    // open: h.scroll(±SCROLL_STEP) per step while moving). With a screen up (h.arrows()
    // true: the home, a page) a drag is arrow keys instead, h.arrow(name), one per step of
    // travel the way content follows the finger, on the first clear direction only.
    // h: {tap, doubleTap, swipe, scroll, listOpen, arrows, arrow}. Returns {start(x, y),
    // move(x, y), end(x, y)}.
    function gestures(h, now) {
        var sx = 0;
        var sy = 0;
        var ly = 0;        // where the last scroll step happened
        var moved = false;
        var scrolled = false;
        var lastTap = null;
        var axis = '';     // arrows: 'x' or 'y', once the drag is clear
        var stepped = 0;   // arrows: keys sent this drag

        function arrowsOn() {
            return !!(h.arrows && h.arrows());
        }

        function arrowsTo(x, y) {
            var dx = x - sx;
            var dy = y - sy;
            if (!axis) {
                if (!far(x, y)) {
                    return;
                }
                axis = Math.abs(dx) > Math.abs(dy) ? 'x' : 'y';
            }
            var d = axis === 'x' ? dx : dy;
            var n = Math.floor(Math.abs(d) / (axis === 'x' ? ARROW_STEP_X : ARROW_STEP_Y));
            var name = axis === 'x' ? (d < 0 ? 'ArrowRight' : 'ArrowLeft') : (d < 0 ? 'ArrowDown' : 'ArrowUp');
            while (stepped < n) {
                stepped++;
                h.arrow(name);
            }
        }

        function far(x, y) {
            return Math.abs(x - sx) > TAP_MOVE || Math.abs(y - sy) > TAP_MOVE;
        }

        return {
            start: function (x, y) {
                sx = x;
                sy = y;
                ly = y;
                moved = false;
                scrolled = false;
                axis = '';
                stepped = 0;
            },
            move: function (x, y) {
                if (far(x, y)) {
                    moved = true;
                }
                if (arrowsOn()) {
                    arrowsTo(x, y);
                    return;
                }
                if (!h.listOpen() || Math.abs(y - sy) <= Math.abs(x - sx)) {
                    return;
                }
                while (Math.abs(y - ly) >= SCROLL_STEP) {
                    var step = y > ly ? SCROLL_STEP : -SCROLL_STEP;
                    ly += step;
                    scrolled = true;
                    h.scroll(step);
                }
            },
            end: function (x, y) {
                var dx = x - sx;
                var dy = y - sy;
                if (!moved && !far(x, y)) {
                    var t = now();
                    h.tap();
                    if (lastTap !== null && t - lastTap <= DOUBLE_TAP_MS) {
                        lastTap = null;
                        h.doubleTap();
                    } else {
                        lastTap = t;
                    }
                    return;
                }
                if (arrowsOn()) {
                    arrowsTo(x, y); // the last bit of travel
                    return;
                }
                if (!scrolled && !h.listOpen() && Math.abs(dy) >= SWIPE_MIN && Math.abs(dy) > Math.abs(dx)) {
                    h.swipe(dy);
                }
            }
        };
    }

    // noDirect(setTimeout): the direct engine of a browser, which cannot play playlist
    // addresses itself (.ts streams, http on https pages): every play fails with
    // 'unsupported' on the next tick. Same interface as HtmlPlayer.
    function noDirect(setTimeout) {
        var self = { onError: null, onStarted: null };
        var session = 0;
        self.play = function () {
            var id = ++session;
            setTimeout(function () {
                if (id === session && typeof self.onError === 'function') {
                    self.onError('unsupported');
                }
            }, 0);
        };
        self.stop = function () { session++; };
        self.stats = function () { return null; };
        return self;
    }

    // cannotPlay(what): the player error says this browser can never play the channel:
    // go2rtc found no codec it decodes ("streams: codecs not matched: <source> =>
    // <browser>"), or the browser refused the stream's source buffer ("unsupported
    // <mime>"); not a passing failure (the provider, ffmpeg starting) worth retrying.
    function cannotPlay(what) {
        what = String(what || '');
        return /codecs not matched/.test(what) || /^unsupported /.test(what);
    }

    // keyAllowed(ev): keys typed into a text field stay there, and shortcuts with Ctrl,
    // Cmd or Alt stay the browser's (Find, Back, switching tabs).
    function keyAllowed(ev) {
        if (!ev) {
            return true;
        }
        if (ev.ctrlKey || ev.metaKey || ev.altKey) {
            return false;
        }
        var tag = ev.target && ev.target.tagName;
        return tag !== 'INPUT' && tag !== 'TEXTAREA';
    }

    // forAccount(storage, account): the browser's token belongs to the account that
    // linked it; when another one is signed in now (account: the page's tag of it), the
    // token is dropped so the browser links again for it. True when it was dropped.
    function forAccount(storage, account) {
        if (!account || storage.getItem('tvlive.account') === account) {
            return false;
        }
        storage.removeItem('tvlive.token');
        storage.setItem('tvlive.account', account);
        return true;
    }

    // searchDoneKey(code): keys that finish typing a search in a browser (Enter, Escape);
    // Backspace edits the text.
    function searchDoneKey(code) {
        return code === 13 || code === 27;
    }

    // mediaSource(w): {ctor, attach(video, ms)}: MediaSource on a blob URL, else Safari's
    // ManagedMediaSource (iPhone, iOS 17.1+) through srcObject; null without either.
    function mediaSource(w) {
        if (w.MediaSource) {
            return {
                ctor: w.MediaSource,
                attach: function (video, ms) { video.src = w.URL.createObjectURL(ms); }
            };
        }
        if (w.ManagedMediaSource) {
            return {
                ctor: w.ManagedMediaSource,
                attach: function (video, ms) {
                    video.disableRemotePlayback = true;
                    video.srcObject = ms;
                }
            };
        }
        return null;
    }

    // startChannel(search): the channel id in "?channel=<id>" (the TVs page's "Watch here"),
    // null when there is none.
    function startChannel(search) {
        var m = /[?&]channel=(\d+)(?:&|$)/.exec(String(search || ''));
        var id = m ? parseInt(m[1], 10) : 0;
        return id > 0 ? id : null;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Web = { startChannel: startChannel, layout: layout, controls: controls, canFullscreen: canFullscreen,
        isFullscreen: isFullscreen, gestures: gestures, noDirect: noDirect,
        cannotPlay: cannotPlay, keyAllowed: keyAllowed, forAccount: forAccount, searchDoneKey: searchDoneKey, mediaSource: mediaSource };
})(typeof window !== 'undefined' ? window : this);
