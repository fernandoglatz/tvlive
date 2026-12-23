'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['platform.js']);
const { Platform } = W.TvLive;

// A fake webOS service bridge: answers each luna call from `answers` by its address.
function bridgeFor(answers, calls) {
    return function PalmServiceBridge() {
        this.call = function (uri, params) {
            calls.push([uri, JSON.parse(params)]);
            const answer = answers[uri];
            const cb = this.onservicecallback;
            setImmediate(() => cb(JSON.stringify(answer || { returnValue: false })));
        };
    };
}

const LG = {
    'luna://com.webos.service.tv.systemproperty/getSystemInfo': { returnValue: true, modelName: 'HU70LA', firmwareVersion: '04.00.16', sdkVersion: '5.2.0', UHD: 'true' },
    'luna://com.palm.connectionmanager/getStatus': { returnValue: true, isInternetConnectionAvailable: true,
        wired: { state: 'disconnected' },
        wifi: { state: 'connected', ipAddress: '192.168.1.22', gateway: '192.168.1.1', dns1: '192.168.1.1', ssid: 'Casa' } },
    'luna://com.palm.connectionmanager/getinfo': { returnValue: true, wifiInfo: { macAddress: 'a8:23:fe:00:11:22' }, wiredInfo: { macAddress: 'a8:23:fe:00:11:23' } }
};

test('detects the platform from the TV runtime', () => {
    assert.equal(Platform.detect({ tizen: {}, webapis: {} }).name, 'tizen');
    assert.equal(Platform.detect({ PalmSystem: {}, PalmServiceBridge: function () {} }).name, 'webos');
    assert.equal(Platform.detect({ webOSSystem: {} }).name, 'webos');
    assert.equal(Platform.detect({}), null, 'not a TV (tests, a browser)');
});

test('webOS keys: Back, channel up/down, arrows, OK and digits', () => {
    const p = Platform.detect({ PalmSystem: {} });
    const names = [461, 33, 34, 37, 38, 39, 40, 13, 48, 57, 96, 105, 403].map((c) => p.keyName(c));
    assert.deepEqual(names, ['Back', 'ChannelUp', 'ChannelDown', 'ArrowLeft', 'ArrowUp', 'ArrowRight', 'ArrowDown', 'Enter', '0', '9', '0', '9', undefined]);
    assert.equal(p.isBackKey(461), true);
    assert.equal(p.isBackKey(10009), false);
});

test('webOS remote Play and Pause keys (415, 19) are named', () => {
    const p = Platform.detect({ PalmSystem: {} });
    assert.deepEqual([415, 19].map((c) => p.keyName(c)), ['Play', 'Pause']);
});

test('Tizen remote media keys are registered and named: Play, Pause, Play/Pause', () => {
    const registered = [];
    const p = Platform.detect({ tizen: { tvinputdevice: { registerKey(n) { registered.push(n); } } } });
    p.setup();
    for (const name of ['MediaPlay', 'MediaPause', 'MediaPlayPause']) {
        assert.ok(registered.includes(name), name + ' registered');
    }
    assert.deepEqual([415, 19, 10252].map((c) => p.keyName(c)), ['Play', 'Pause', 'PlayPause']);
});

test('Tizen keys stay as they were', () => {
    const p = Platform.detect({ tizen: { tvinputdevice: { registerKey() {} } } });
    assert.deepEqual([10009, 427, 428, 458, 10073, 13, 50].map((c) => p.keyName(c)),
        ['Back', 'ChannelUp', 'ChannelDown', 'Guide', 'ChannelList', 'Enter', '2']);
    assert.equal(p.isBackKey(10009), true);
});

test('webOS device details come from the system services, the label from the model', async () => {
    const calls = [];
    const root = { PalmSystem: {}, PalmServiceBridge: bridgeFor(LG, calls), navigator: { language: 'pt-BR' }, TvLive: { Config: { version: '0.19.0' } } };
    const p = Platform.detect(root);
    assert.equal(p.label(), 'LG webOS', 'before the services answer');
    await p.start();
    assert.deepEqual(plain(p.device()), {
        model: 'HU70LA', firmware: '04.00.16', platform: 'webOS 5.2.0', panel: '4K', ip: '192.168.1.22', mac: 'a8:23:fe:00:11:22',
        network: 'Wi-Fi', ssid: 'Casa', gateway: '192.168.1.1', dns: '192.168.1.1', language: 'pt-BR'
    });
    assert.equal(p.label(), 'LG HU70LA');
    assert.equal(p.appVersion(), '0.19.0', 'the version written into the build');
});

test('webOS device details survive services that fail or are missing', async () => {
    const wired = Object.assign({}, LG, {
        'luna://com.webos.service.tv.systemproperty/getSystemInfo': undefined,
        'luna://com.palm.connectionmanager/getStatus': { returnValue: true, wired: { state: 'connected', ipAddress: '192.168.1.30' }, wifi: { state: 'disconnected' } }
    });
    const p = Platform.detect({ PalmSystem: {}, PalmServiceBridge: bridgeFor(wired, []), navigator: {} });
    await p.start();
    assert.deepEqual(plain(p.device()), { ip: '192.168.1.30', mac: 'a8:23:fe:00:11:23', network: 'Ethernet' });
    const none = Platform.detect({ PalmSystem: {} }); // no bridge at all
    await none.start();
    assert.deepEqual(plain(none.device()), {});
});

test('webOS exit closes the app window', () => {
    let closed = 0;
    Platform.detect({ PalmSystem: {}, close: () => { closed++; } }).exit();
    assert.equal(closed, 1);
});

test('webOS pointer show/hide events are not keys to report', () => {
    const lg = Platform.detect({ PalmSystem: {} });
    assert.deepEqual([1536, 1537, 412].map((c) => lg.ignoredKey(c)), [true, true, false]);
    assert.equal(Platform.detect({ tizen: {} }).ignoredKey(1536), false);
});

const UA = {
    chromeAndroid: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36',
    safariIphone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1',
    firefoxLinux: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0',
    edgeWindows: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0',
    chromeMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36'
};

const browserRoot = (extra) => Object.assign({ TvLiveWatch: { version: '0.9.0' }, navigator: { userAgent: UA.firefoxLinux, language: 'pt-BR' },
    location: { href: '/watch/' } }, extra || {});

test('detects the browser only on the web player page', () => {
    assert.equal(Platform.detect({ navigator: { userAgent: UA.firefoxLinux } }), null, 'a plain page is not the player');
    assert.equal(Platform.detect(browserRoot()).name, 'browser');
    assert.equal(Platform.detect(browserRoot({ tizen: {} })).name, 'tizen', 'a TV stays a TV');
});

test('browser keys', () => {
    const p = Platform.detect(browserRoot());
    assert.deepEqual([33, 34, 27, 8, 70, 71, 49, 37, 13, 65].map((c) => p.keyName(c)),
        ['ChannelUp', 'ChannelDown', 'Back', 'Back', 'Fullscreen', 'Guide', '1', 'ArrowLeft', 'Enter', undefined]);
    assert.equal(p.isBackKey(27), true);
    assert.equal(p.isBackKey(8), true);
    assert.equal(p.isBackKey(13), false);
    assert.equal(p.ignoredKey(27), false);
});

test('browser label from the user agent', () => {
    const label = Platform.browserLabel;
    assert.equal(label(UA.chromeAndroid), 'Chrome · Android');
    assert.equal(label(UA.safariIphone), 'Safari · iOS');
    assert.equal(label(UA.firefoxLinux), 'Firefox · Linux');
    assert.equal(label(UA.edgeWindows), 'Edge · Windows');
    assert.equal(label(UA.chromeMac), 'Chrome · Mac');
    assert.equal(label(''), 'Browser · Browser');
    assert.equal(Platform.detect(browserRoot({ navigator: { userAgent: UA.chromeAndroid } })).label(), 'Chrome · Android');
});

test('browser device, version, start and exit', async () => {
    const root = browserRoot();
    const p = Platform.detect(root);
    assert.equal(p.appVersion(), '0.9.0');
    assert.deepEqual(plain(p.device()), { platform: 'Browser', model: 'Firefox · Linux', language: 'pt-BR' });
    p.setup();
    await p.start();
    p.exit();
    assert.equal(root.location.href, '/', 'exit goes back to the admin');
    assert.equal(Platform.detect(browserRoot({ TvLiveWatch: {} })).appVersion(), null);
});

test('the version told is the interface running: the server\'s when it came from there', () => {
    const tizen = { tizen: { application: { getCurrentApplication: () => ({ appInfo: { version: '0.37.1' } }) } } };
    assert.equal(Platform.detect(tizen).appVersion(), '0.37.1', 'packaged');
    tizen.TvLive = { Running: { version: '0.38.0', remote: true } };
    assert.equal(Platform.detect(tizen).appVersion(), '0.38.0', 'from the server');
    const webos = { PalmSystem: {}, TvLive: { Config: { version: '0.37.1' }, Running: { version: '0.38.0', remote: true } } };
    assert.equal(Platform.detect(webos).appVersion(), '0.38.0');
});

// 2026-12-21, the LG projector: Back first closes webOS's on-screen keyboard (no key event
// for the page) and the search box kept every key: a second Back was needed. The keyboard
// closing is told by keyboardStateChange; ↑/↓ in the box leave it too.
test('webOS: the on-screen keyboard closing is told, once per close, and only a close', () => {
    const listeners = {};
    const target = (name) => ({ addEventListener: (type, fn) => { (listeners[name + ' ' + type] = listeners[name + ' ' + type] || []).push(fn); } });
    const w = Object.assign(target('window'), { PalmSystem: {}, document: target('document') });
    const p = Platform.detect(w);
    let hidden = 0;
    p.onKeyboardHidden(() => { hidden++; });
    const fire = (where, detail) => (listeners[where + ' keyboardStateChange'] || []).forEach((fn) => fn({ detail }));
    fire('window', { visibility: true });
    assert.equal(hidden, 0, 'shown: nothing');
    fire('window', { visibility: false });
    assert.equal(hidden, 1);
    fire('document', { visibility: false });
    assert.equal(hidden, 2, 'heard on the document too (main.js acts once: the box is gone)');
    fire('window', {});
    assert.equal(hidden, 2, 'no detail: nothing');
});

test('the keys that finish typing a search: webOS Back, OK, ↑/↓; Tizen Back, OK, the IME\'s Done and Cancel', () => {
    const lg = Platform.detect({ PalmSystem: {} });
    assert.deepEqual([461, 13, 38, 40, 37, 39, 65, 8].map((c) => lg.searchDoneKey(c)), [true, true, true, true, false, false, false, false]);
    const tv = Platform.detect({ tizen: { tvinputdevice: { registerKey: () => {} } }, webapis: {} });
    assert.deepEqual([10009, 13, 65376, 65385, 38, 40, 65].map((c) => tv.searchDoneKey(c)), [true, true, true, true, false, false, false]);
    assert.equal(typeof tv.onKeyboardHidden, 'undefined', 'Tizen: its IME sends Done / Cancel keys');
});
