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
