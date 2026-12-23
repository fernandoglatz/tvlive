/* What differs between Samsung (Tizen), LG (webOS) and Android TVs: remote keys, exiting, the
 * app version, the TV's name and details. main.js wires the rest the same way. ES5. */
(function (root) {
    'use strict';

    function digit(code) {
        if (code >= 48 && code <= 57) {
            return String(code - 48);
        }
        if (code >= 96 && code <= 105) {
            return String(code - 96);
        }
        return undefined;
    }

    // remoteVersion(w): the interface's version when it came from the server (the loader
    // says so in TvLive.Running), else null: the package's version is the one running.
    function remoteVersion(w) {
        var r = w.TvLive && w.TvLive.Running;
        return r && r.remote && r.version || null;
    }

    function keyNamer(keys) {
        return function (code) {
            return keys[code] || digit(code);
        };
    }

    // --- Samsung Tizen -----------------------------------------------------------

    var TIZEN_KEYS = { 458: 'Guide', 10073: 'ChannelList', 427: 'ChannelUp', 428: 'ChannelDown', 37: 'ArrowLeft', 38: 'ArrowUp',
        39: 'ArrowRight', 40: 'ArrowDown', 13: 'Enter', 10009: 'Back', 415: 'Play', 19: 'Pause', 10252: 'PlayPause' };
    var TIZEN_REGISTER = ['Guide', 'ChannelList', 'ChannelUp', 'ChannelDown', 'MediaPlay', 'MediaPause', 'MediaPlayPause',
        '0', '1', '2', '3', '4', '5', '6', '7', '8', '9'];

    function tizen(w) {
        var info = function () { return w.webapis && w.webapis.productinfo; };
        // Each value read on its own: one the model lacks (or a missing privilege) leaves
        // only that one out.
        function device() {
            var d = {};
            function read(key, fn) {
                try {
                    var v = fn();
                    if (v !== undefined && v !== null && v !== '') {
                        d[key] = String(v);
                    }
                } catch (e) { /* not on this model */ }
            }
            var pi = info();
            var net = w.webapis && w.webapis.network;
            read('model', function () { return pi.getRealModel(); });
            read('modelCode', function () { return pi.getModelCode(); });
            read('firmware', function () { return pi.getFirmware(); });
            read('duid', function () { return pi.getDuid(); });
            read('platform', function () { return w.tizen.systeminfo.getCapability('http://tizen.org/feature/platform.version'); });
            read('panel', function () {
                return pi.is8KPanelSupported && pi.is8KPanelSupported() ? '8K' : (pi.isUdPanelSupported() ? '4K' : 'Full HD');
            });
            read('ip', function () { return net.getIp(); });
            read('mac', function () { return net.getMac(); });
            read('gateway', function () { return net.getGateway(); });
            read('dns', function () { return net.getDns(); });
            read('network', function () {
                var type = net.getActiveConnectionType();
                var types = net.NetworkActiveConnectionType || { WIFI: 1, ETHERNET: 3 }; // Samsung's values
                return type === types.WIFI ? 'Wi-Fi' : type === types.ETHERNET ? 'Ethernet' : null;
            });
            read('ssid', function () { return d.network === 'Wi-Fi' ? net.getWiFiSsid() : null; });
            read('language', function () { return w.navigator.language; });
            return d;
        }
        var label = 'Samsung TV';
        try { label = 'Samsung ' + info().getModel(); } catch (e) { /* keep default */ }
        return {
            name: 'tizen',
            // What plays what (player.js): go2rtc media with MSE, files and direct channels with AVPlay.
            // Reviewed 2026-12-23 (Escritório, URU7100): with channels at one speed (0.69.1)
            // MSE plays smoothly, starts fast, rewinds; AVPlay through HLS would add seconds
            // of delay for nothing. Files stay in AVPlay, Samsung's own player.
            engines: { camera: 'mse', channel: 'mse', sharedFile: 'mse', file: 'av', fallback: 'av' },
            keyName: keyNamer(TIZEN_KEYS),
            isBackKey: function (code) { return code === 10009; },
            // searchDoneKey(code): keys that finish typing a search: Back, OK and the IME's
            // Done (65376) and Cancel (65385).
            searchDoneKey: function (code) { return code === 10009 || code === 13 || code === 65376 || code === 65385; },
            ignoredKey: function () { return false; },
            // The TV hands these keys to the app only once registered.
            setup: function () {
                for (var i = 0; i < TIZEN_REGISTER.length; i++) {
                    try { w.tizen.tvinputdevice.registerKey(TIZEN_REGISTER[i]); } catch (e) { /* key not on this model */ }
                }
            },
            start: function () { return Promise.resolve(); },
            exit: function () { w.tizen.application.getCurrentApplication().exit(); },
            appVersion: function () {
                var running = remoteVersion(w);
                if (running) {
                    return running;
                }
                try {
                    return w.tizen.application.getCurrentApplication().appInfo.version;
                } catch (e) {
                    return null;
                }
            },
            label: function () { return label; },
            device: device
        };
    }

    // --- LG webOS ------------------------------------------------------------------

    // LG's remote: Back is 461 (with disableBackHistoryAPI in appinfo.json), CH+/CH−
    // arrive as Page Up/Down, Play is 415 and Pause 19.
    var WEBOS_KEYS = { 461: 'Back', 33: 'ChannelUp', 34: 'ChannelDown', 37: 'ArrowLeft', 38: 'ArrowUp', 39: 'ArrowRight',
        40: 'ArrowDown', 13: 'Enter', 458: 'Guide', 415: 'Play', 19: 'Pause' };

    function webos(w) {
        var details = {};
        var label = 'LG webOS';
        var bridges = []; // a bridge must outlive its call

        // luna(uri, params): a webOS system service call through the built-in bridge;
        // resolves with its answer, or null when it fails or is not there.
        function luna(uri, params) {
            return new Promise(function (resolve) {
                var Bridge = w.PalmServiceBridge;
                if (typeof Bridge !== 'function') {
                    resolve(null);
                    return;
                }
                try {
                    var bridge = new Bridge();
                    bridges.push(bridge);
                    bridge.onservicecallback = function (msg) {
                        bridges.splice(bridges.indexOf(bridge), 1);
                        var answer = null;
                        try { answer = JSON.parse(msg); } catch (e) { /* not JSON */ }
                        resolve(answer && answer.returnValue !== false ? answer : null);
                    };
                    bridge.call(uri, JSON.stringify(params || {}));
                } catch (e) {
                    resolve(null);
                }
            });
        }

        function put(key, value) {
            if (value !== undefined && value !== null && value !== '') {
                details[key] = String(value);
            }
        }

        // Fills the TV's details and name (asked once, at start).
        function start() {
            if (w.navigator && w.navigator.language) {
                put('language', w.navigator.language);
            }
            return Promise.all([
                luna('luna://com.webos.service.tv.systemproperty/getSystemInfo', { keys: ['modelName', 'firmwareVersion', 'sdkVersion', 'UHD'] }),
                luna('luna://com.palm.connectionmanager/getStatus', {}),
                luna('luna://com.palm.connectionmanager/getinfo', {})
            ]).then(function (r) {
                var sys = r[0] || {};
                var status = r[1] || {};
                var info = r[2] || {};
                var wired = status.wired && status.wired.state === 'connected' ? status.wired : null;
                var wifi = !wired && status.wifi && status.wifi.state === 'connected' ? status.wifi : null;
                var link = wired || wifi || {};
                put('model', sys.modelName);
                put('firmware', sys.firmwareVersion);
                put('platform', sys.sdkVersion ? 'webOS ' + sys.sdkVersion : null);
                put('panel', sys.UHD === 'true' || sys.UHD === true ? '4K' : sys.UHD ? 'Full HD' : null);
                put('ip', link.ipAddress);
                var macs = (wired ? info.wiredInfo : wifi ? info.wifiInfo : null) || {};
                put('mac', macs.macAddress);
                put('network', wired ? 'Ethernet' : wifi ? 'Wi-Fi' : null);
                put('ssid', wifi && wifi.ssid);
                put('gateway', link.gateway);
                put('dns', link.dns1);
                if (sys.modelName) {
                    label = 'LG ' + sys.modelName;
                }
            });
        }

        return {
            name: 'webos',
            // go2rtc media with MSE; files and direct channels in a <video> (webOS's media pipeline).
            // Reviewed 2026-12-23 (Projetor HU70LA, webOS 4.7): MSE plays a 1080p channel at
            // its source rate and a 4K HEVC camera at 10 fps, 0 dropped frames, settled after
            // its first minutes; files already play in LG's own pipeline.
            engines: { camera: 'mse', channel: 'mse', sharedFile: 'mse', file: 'html', fallback: 'html' },
            keyName: keyNamer(WEBOS_KEYS),
            isBackKey: function (code) { return code === 461; },
            // searchDoneKey(code): keys that finish typing a search: Back, OK, and ↑/↓ (Back
            // closing the on-screen keyboard leaves the box focused: the arrows leave it).
            searchDoneKey: function (code) { return code === 461 || code === 13 || code === 38 || code === 40; },
            // onKeyboardHidden(fn): the on-screen keyboard closed; Back closes it without a key
            // event for the page (2026-12-21: the projector needed Back twice). webOS tells
            // it on the window or the document: fn may hear one close twice.
            onKeyboardHidden: function (fn) {
                var heard = function (e) {
                    if (e && e.detail && e.detail.visibility === false) {
                        fn();
                    }
                };
                w.addEventListener('keyboardStateChange', heard, false);
                if (w.document && w.document.addEventListener) {
                    w.document.addEventListener('keyboardStateChange', heard, false);
                }
            },
            // The Magic Remote's pointer appearing / hiding (1536 / 1537): not a button.
            ignoredKey: function (code) { return code === 1536 || code === 1537; },
            setup: function () { /* webOS hands every key to the app */ },
            start: start,
            exit: function () { w.close(); },
            // Written into src/config.js by the webOS package script (appinfo.json has it too).
            appVersion: function () {
                var c = w.TvLive && w.TvLive.Config;
                return remoteVersion(w) || c && c.version || null;
            },
            label: function () { return label; },
            device: function () {
                var d = {};
                for (var k in details) {
                    if (details.hasOwnProperty(k)) {
                        d[k] = details[k];
                    }
                }
                return d;
            }
        };
    }

    // --- Android TV / Fire TV (the APK in tv/android) -----------------------------

    // The WebView hands D-pad, OK and digits on as they are; the app injects the rest
    // with these codes (RemoteKeys.kt): Back, CH+/CH−, Play, Pause, Play/Pause, Menu/Guide.
    var ANDROID_KEYS = { 461: 'Back', 427: 'ChannelUp', 428: 'ChannelDown', 33: 'ChannelUp', 34: 'ChannelDown',
        415: 'Play', 19: 'Pause', 10252: 'PlayPause', 179: 'PlayPause', 458: 'Guide', 37: 'ArrowLeft', 38: 'ArrowUp',
        39: 'ArrowRight', 40: 'ArrowDown', 13: 'Enter' };

    function android(w) {
        var bridge = w.TvLiveAndroid;
        var details = {};
        var label = 'Android TV';

        // Fills the device's details and name from the app (asked once, at start).
        function start() {
            var d = null;
            try { d = JSON.parse(bridge.device()); } catch (e) { d = null; }
            if (d && typeof d === 'object') {
                for (var k in d) {
                    if (d.hasOwnProperty(k) && d[k] !== undefined && d[k] !== null && d[k] !== '') {
                        details[k] = String(d[k]);
                    }
                }
            }
            if (w.navigator && w.navigator.language && !details.language) {
                details.language = String(w.navigator.language);
            }
            if (details.model) {
                label = details.model;
            }
            return Promise.resolve();
        }

        return {
            name: 'android',
            // Everything in the app's native player (ExoPlayer on a video layer); MSE when it fails.
            engines: { camera: 'native', channel: 'native', sharedFile: 'native', file: 'native', fallback: 'mse' },
            keyName: keyNamer(ANDROID_KEYS),
            isBackKey: function (code) { return code === 461; },
            searchDoneKey: function (code) { return code === 461 || code === 13 || code === 38 || code === 40; },
            ignoredKey: function () { return false; },
            setup: function () { /* the app hands every key to the page */ },
            start: start,
            exit: function () { bridge.exit(); },
            appVersion: function () {
                var c = w.TvLive && w.TvLive.Config;
                var own = null;
                try { own = bridge.version(); } catch (e) { own = null; }
                return remoteVersion(w) || c && c.version || own || null;
            },
            label: function () { return label; },
            device: function () {
                var d = {};
                for (var k in details) {
                    if (details.hasOwnProperty(k)) {
                        d[k] = details[k];
                    }
                }
                return d;
            }
        };
    }

    // --- A web browser (the web player, /watch/ on the server) -------------------

    var BROWSER_KEYS = { 37: 'ArrowLeft', 38: 'ArrowUp', 39: 'ArrowRight', 40: 'ArrowDown', 13: 'Enter',
        27: 'Back', 8: 'Back', 33: 'ChannelUp', 34: 'ChannelDown', 71: 'Guide', 70: 'Fullscreen' };

    // browserLabel(ua): "Chrome · Android" from a user agent, as the browser's TV name.
    function browserLabel(ua) {
        ua = String(ua || '');
        var name = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' :
            /Safari\//.test(ua) ? 'Safari' : 'Browser';
        var os = /Android/.test(ua) ? 'Android' : /iPhone|iPad|iPod/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' :
            /Macintosh|Mac OS X/.test(ua) ? 'Mac' : /Linux|X11/.test(ua) ? 'Linux' : 'Browser';
        return name + ' · ' + os;
    }

    function browser(w) {
        var nav = w.navigator || {};
        var label = browserLabel(nav.userAgent);
        return {
            name: 'browser',
            // go2rtc media with MSE, files through the server in a <video>; nothing plays direct.
            engines: { camera: 'mse', channel: 'mse', sharedFile: 'mse', file: 'html', fallback: null },
            keyName: keyNamer(BROWSER_KEYS),
            isBackKey: function (code) { return code === 27 || code === 8; },
            ignoredKey: function () { return false; },
            setup: function () { /* the page gets every key */ },
            start: function () { return Promise.resolve(); },
            exit: function () { w.location.href = '/'; }, // back to the admin
            // The server writes its version into the page (window.TvLiveWatch).
            appVersion: function () { return w.TvLiveWatch && w.TvLiveWatch.version || null; },
            label: function () { return label; },
            device: function () {
                var d = { platform: 'Browser', model: label };
                if (nav.language) {
                    d.language = String(nav.language);
                }
                return d;
            }
        };
    }

    // detect(w): the platform the app runs on: a TV, else the browser when the server
    // served the page as the web player (window.TvLiveWatch); null otherwise (tests).
    function detect(w) {
        if (w.tizen) {
            return tizen(w);
        }
        if (w.PalmSystem || w.webOSSystem || w.PalmServiceBridge) {
            return webos(w);
        }
        if (w.TvLiveAndroid) {
            return android(w);
        }
        if (w.TvLiveWatch) {
            return browser(w);
        }
        return null;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Platform = { detect: detect, browserLabel: browserLabel };
})(typeof window !== 'undefined' ? window : this);
