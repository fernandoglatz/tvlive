'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['nativePlayer.js']);
const { NativePlayer } = W.TvLive;

// A fake TvLiveAndroid bridge: records the commands; the test plays the app's events.
function setup() {
    const sent = [];
    const bridge = { player: (json) => sent.push(JSON.parse(json)) };
    const root = {};
    const p = NativePlayer.create(bridge, root);
    const calls = [];
    p.onStarted = () => calls.push('started');
    p.onError = (m) => calls.push('error ' + m);
    p.onEnded = () => calls.push('ended');
    p.onTrace = (l) => calls.push('trace ' + l);
    const event = (o) => root.TvLiveNative.event(JSON.stringify(o));
    return { p, sent, calls, event };
}

const status = (seq, extra) => Object.assign({ seq, type: 'status', position: 0, duration: 0, paused: false, live: true, behind: 0, max: 0, played: 0,
    stats: { video: 'H.264', audio: 'AAC', width: 1920, height: 1080, fps: 30, mbps: 6.1 } }, extra || {});

test('live and file plays are sent to the app with a new sequence each', () => {
    const { p, sent } = setup();
    p.play('wss://s/api/ws?src=tvlive_ch_1&token=t', { kind: 'stream' });
    p.playFile('http://iptv/m.mkv', 42);
    p.stop();
    assert.deepEqual(sent, [
        { cmd: 'live', seq: 1, url: 'wss://s/api/ws?src=tvlive_ch_1&token=t', kind: 'stream' },
        { cmd: 'file', seq: 2, url: 'http://iptv/m.mkv', at: 42 },
        { cmd: 'stop' }
    ]);
});

test('the app\'s events reach the callbacks; an older play\'s are dropped', () => {
    const { p, calls, event } = setup();
    p.play('wss://s/a', { kind: 'camera' });
    p.play('wss://s/b', { kind: 'camera' });
    event({ seq: 1, type: 'started' });
    event({ seq: 1, type: 'error', message: 'old' });
    event({ seq: 2, type: 'started' });
    event({ seq: 2, type: 'trace', line: 'native live: rebuffers=0' });
    event({ seq: 2, type: 'error', message: 'tunnel refused (404)' });
    p.playFile('http://f', 0);
    event({ seq: 3, type: 'ended' });
    assert.deepEqual(calls, ['started', 'trace native live: rebuffers=0', 'error tunnel refused (404)', 'ended']);
});

test('bad events from the app are ignored', () => {
    const { p, calls, event } = setup();
    p.play('wss://s/a', { kind: 'camera' });
    W.TvLive.NativePlayer; // the module stays usable
    assert.doesNotThrow(() => event('nonsense'));
    assert.doesNotThrow(() => setup().event({}));
    assert.deepEqual(calls, []);
});

test('live status, position and stats answer from the last status the app pushed', () => {
    const { p, event } = setup();
    p.play('wss://s/a', { kind: 'stream' });
    assert.equal(p.status(), null, 'nothing pushed yet');
    event(status(1, { live: false, behind: 12, max: 240, played: 300 }));
    assert.deepEqual(plain(p.status()), { live: false, behind: 12, max: 240, played: 300 });
    assert.deepEqual(plain(p.stats()), { video: 'H.264', audio: 'AAC', width: 1920, height: 1080, fps: 30, mbps: 6.1 });
    p.playFile('http://f', 0);
    event(status(2, { live: false, position: 61.5, duration: 5400 }));
    assert.equal(p.status(), null, 'a file has no live status');
    assert.equal(p.position(), 61.5);
    assert.equal(p.duration(), 5400);
    p.stop();
    assert.equal(p.stats(), null);
    assert.equal(p.position(), 0);
});

test('rewinding live asks the app and answers the expected status at once', () => {
    const { p, sent, event } = setup();
    p.play('wss://s/a', { kind: 'stream' });
    event(status(1, { live: true, behind: 0, max: 120, played: 130 }));
    assert.deepEqual(plain(p.seekBy(-30)), { live: false, behind: 30, max: 120, played: 130 });
    assert.deepEqual(sent[sent.length - 1], { cmd: 'seek', seconds: -30 });
    assert.deepEqual(plain(p.seekBy(-300)), { live: false, behind: 120, max: 120, played: 130 }, 'never past what is kept');
    assert.deepEqual(plain(p.seekBy(118)), { live: true, behind: 0, max: 120, played: 130 }, 'close to live is live');
});

test('seeking a file is clamped to its length; toggling pause tells the new state', () => {
    const { p, sent, event } = setup();
    p.playFile('http://f', 0);
    event(status(1, { live: false, position: 100, duration: 200 }));
    assert.deepEqual(plain(p.seekBy(500)), { position: 199, duration: 200 });
    assert.deepEqual(plain(p.seekBy(-500)), { position: 0, duration: 200 });
    assert.equal(p.togglePause(), true, 'it was playing: now paused');
    assert.equal(p.togglePause(), false);
    assert.deepEqual(sent.slice(1), [{ cmd: 'seek', seconds: 500 }, { cmd: 'seek', seconds: -500 }, { cmd: 'toggle' }, { cmd: 'toggle' }]);
});

test('hold, resume and pause are sent while live plays, refused otherwise', () => {
    const { p, sent } = setup();
    assert.equal(p.hold(), false, 'nothing plays');
    p.play('wss://s/a', { kind: 'stream' });
    assert.equal(p.hold(), true);
    assert.equal(p.resume(), true);
    assert.equal(p.pause(), true);
    p.playFile('http://f', 0);
    assert.equal(p.hold(), false, 'a file pauses with togglePause');
    assert.deepEqual(sent.filter((c) => c.cmd !== 'live' && c.cmd !== 'file').map((c) => c.cmd), ['hold', 'resume', 'pause']);
});

test('a bridge that throws does not break the page', () => {
    const p = NativePlayer.create({ player: () => { throw new Error('gone'); } }, {});
    assert.doesNotThrow(() => p.play('wss://s/a', { kind: 'camera' }));
    assert.doesNotThrow(() => p.stop());
});
