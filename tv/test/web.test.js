'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const Web = load(['web.js']).TvLive.Web;

test('fitScale fills a 16:9 window', () => {
    assert.equal(Web.fitScale(1280, 720), 2 / 3);
    assert.equal(Web.fitScale(1920, 1080), 1);
});

test('fitScale letterboxes portrait phones, centered', () => {
    assert.equal(Web.fitScale(390, 844), 390 / 1920);
    const f = plain(Web.fit(390, 844));
    assert.equal(f.scale, 390 / 1920);
    assert.equal(f.x, 0);
    assert.equal(f.y, Math.round((844 - 1080 * 390 / 1920) / 2), 'black bars above and below');
    assert.deepEqual(plain(Web.fit(2560, 1080)), { scale: 1, x: 320, y: 0 }, 'a wide window: bars at the sides');
});

function recorder(listOpen) {
    const calls = [];
    const clock = { t: 0 };
    const g = Web.gestures({
        tap: () => calls.push('tap'),
        doubleTap: () => calls.push('doubleTap'),
        swipe: (dy) => calls.push('swipe ' + dy),
        scroll: (dy) => calls.push('scroll ' + dy),
        listOpen: () => !!listOpen
    }, () => clock.t);
    return { g, calls, clock };
}

test('a short touch is a tap and two quick taps a double tap', () => {
    const r = recorder();
    r.g.start(100, 100); r.g.end(103, 102);
    r.clock.t = 200;
    r.g.start(100, 100); r.g.end(100, 100);
    assert.deepEqual(r.calls, ['tap', 'tap', 'doubleTap']);
    const slow = recorder();
    slow.g.start(5, 5); slow.g.end(5, 5);
    slow.clock.t = 500;
    slow.g.start(5, 5); slow.g.end(5, 5);
    assert.deepEqual(slow.calls, ['tap', 'tap'], 'too slow for a double tap');
    slow.clock.t = 600;
    slow.g.start(5, 5); slow.g.end(5, 5);
    assert.deepEqual(slow.calls, ['tap', 'tap', 'tap', 'doubleTap']);
});

test('a vertical swipe changes channel with the list closed and scrolls it when open', () => {
    const closed = recorder(false);
    closed.g.start(100, 500); closed.g.move(100, 450); closed.g.end(100, 400);
    assert.deepEqual(closed.calls, ['swipe -100']);
    const open = recorder(true);
    open.g.start(100, 500); open.g.move(100, 460); open.g.move(100, 415); open.g.end(100, 400);
    assert.deepEqual(open.calls, ['scroll -40', 'scroll -40'], 'one row per 40 px, no channel change');
    const down = recorder(true);
    down.g.start(100, 100); down.g.move(100, 190);
    assert.deepEqual(down.calls, ['scroll 40', 'scroll 40']);
});

test('a short or sideways drag is neither', () => {
    const r = recorder(false);
    r.g.start(100, 100); r.g.move(300, 120); r.g.end(300, 120);
    r.g.start(100, 100); r.g.end(100, 140);
    assert.deepEqual(r.calls, []);
});

test('the direct engine refuses every stream', () => {
    const timers = [];
    const e = Web.noDirect((fn) => timers.push(fn));
    const errors = [];
    e.onError = (w) => errors.push(w);
    e.play('http://x/1.ts');
    assert.deepEqual(errors, [], 'on the next tick');
    timers.splice(0).forEach((fn) => fn());
    assert.deepEqual(errors, ['unsupported']);
    e.play('http://x/2.ts');
    e.stop();
    timers.splice(0).forEach((fn) => fn());
    assert.deepEqual(errors, ['unsupported'], 'a stopped play says nothing');
    assert.equal(e.stats(), null);
});

test('codec mismatch is told apart from other go2rtc errors', () => {
    assert.equal(Web.cannotPlay('go2rtc: mse: streams: codecs not matched: video:MPEG2 => video:H264, audio:AAC'), true);
    assert.equal(Web.cannotPlay('go2rtc: mse: streams: exec: timeout'), false);
    assert.equal(Web.cannotPlay('go2rtc: mse: streams: exec/rtsp\n[http @ 0x1] Error reading HTTP response: Connection reset by peer'), false);
    assert.equal(Web.cannotPlay('closed 1006'), false);
    assert.equal(Web.cannotPlay(undefined), false);
});

test('browser keys ignore events from inputs', () => {
    assert.equal(Web.keyAllowed({ target: { tagName: 'INPUT' } }), false);
    assert.equal(Web.keyAllowed({ target: { tagName: 'TEXTAREA' } }), false);
    assert.equal(Web.keyAllowed({ target: { tagName: 'BODY' } }), true);
    assert.equal(Web.keyAllowed({}), true);
});

test('in the search box Backspace edits: only Enter and Escape finish', () => {
    assert.equal(Web.searchDoneKey(13), true);
    assert.equal(Web.searchDoneKey(27), true);
    assert.equal(Web.searchDoneKey(8), false);
    assert.equal(Web.searchDoneKey(65), false);
});

test('the media source: MediaSource with a blob URL, else iPhone ManagedMediaSource through srcObject', () => {
    function MS() {}
    function MMS() {}
    const blob = Web.mediaSource({ MediaSource: MS, ManagedMediaSource: MMS, URL: { createObjectURL: () => 'blob:1' } });
    assert.equal(blob.ctor, MS, 'MediaSource first');
    const v = {};
    blob.attach(v, {});
    assert.equal(v.src, 'blob:1');
    const managed = Web.mediaSource({ ManagedMediaSource: MMS });
    assert.equal(managed.ctor, MMS);
    const ms = {};
    const iv = {};
    managed.attach(iv, ms);
    assert.equal(iv.srcObject, ms);
    assert.equal(iv.disableRemotePlayback, true, 'Safari needs it for ManagedMediaSource');
    assert.equal(Web.mediaSource({}), null, 'no MSE at all');
});

test('a different signed-in account drops the stored token, so the browser links again', () => {
    const { memoryStorage } = require('./helpers');
    const s = memoryStorage({ 'tvlive.token': 'ana-token' });
    assert.equal(Web.forAccount(s, 'a1'), true, 'no account kept yet: link again');
    assert.equal(s.getItem('tvlive.token'), null);
    assert.equal(s.getItem('tvlive.account'), 'a1');
    s.setItem('tvlive.token', 'a1-token');
    assert.equal(Web.forAccount(s, 'a1'), false, 'same account: keep it');
    assert.equal(s.getItem('tvlive.token'), 'a1-token');
    assert.equal(Web.forAccount(s, 'b2'), true, 'another account');
    assert.equal(s.getItem('tvlive.token'), null);
    assert.equal(Web.forAccount(s, ''), false, 'no account from the server: leave it');
});

test('only errors that can never play end the retries', () => {
    assert.equal(Web.cannotPlay('go2rtc: mse: streams: codecs not matched: video:MPEG2 => video:H264'), true);
    assert.equal(Web.cannotPlay('unsupported video/mp4; codecs="hvc1.1.6.L153.B0"'), true, 'the browser refused the source buffer');
    assert.equal(Web.cannotPlay('go2rtc: mse: streams: exec: timeout'), false);
    assert.equal(Web.cannotPlay('closed 1006'), false);
});

test('shortcuts with Ctrl, Cmd or Alt stay the browser\'s', () => {
    assert.equal(Web.keyAllowed({ target: { tagName: 'BODY' }, ctrlKey: true }), false);
    assert.equal(Web.keyAllowed({ target: { tagName: 'BODY' }, metaKey: true }), false);
    assert.equal(Web.keyAllowed({ target: { tagName: 'BODY' }, altKey: true }), false);
    assert.equal(Web.keyAllowed({ target: { tagName: 'BODY' }, shiftKey: true }), true);
});

test('the channel to start on comes from ?channel= in the page address', () => {
    assert.equal(Web.startChannel('?channel=14'), 14);
    assert.equal(Web.startChannel('?x=1&channel=7'), 7);
    assert.equal(Web.startChannel(''), null);
    assert.equal(Web.startChannel('?channel='), null);
    assert.equal(Web.startChannel('?channel=abc'), null);
    assert.equal(Web.startChannel('?channel=-3'), null);
    assert.equal(Web.startChannel(undefined), null);
});
