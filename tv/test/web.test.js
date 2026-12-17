'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const Web = load(['web.js']).TvLive.Web;

test('layout: a 16:9 window shows the canvas as before', () => {
    assert.deepEqual(plain(Web.layout(1280, 720)), { scale: 2 / 3, width: 1920, height: 1080, portrait: false });
    assert.deepEqual(plain(Web.layout(1920, 1080)), { scale: 1, width: 1920, height: 1080, portrait: false });
});

test('layout: a wide window grows the canvas sideways instead of black bars', () => {
    // A phone on its side with the browser's bars: 770×185.
    const l = plain(Web.layout(770, 185));
    assert.equal(l.scale, 185 / 1080);
    assert.equal(l.height, 1080);
    assert.equal(l.width, Math.round(770 / (185 / 1080)));
    assert.equal(l.portrait, false);
});

test('layout: a 4:3 window grows the canvas downwards', () => {
    assert.deepEqual(plain(Web.layout(1024, 768)), { scale: 1024 / 1920, width: 1920, height: 1440, portrait: false });
});

test('layout: a tall window is portrait, 1080 wide and as tall as it needs', () => {
    assert.deepEqual(plain(Web.layout(390, 844)), { scale: 390 / 1080, width: 1080, height: Math.round(844 * 1080 / 390), portrait: true });
});

test('layout: a nearly square window keeps the landscape layout', () => {
    assert.equal(Web.layout(800, 900).portrait, false);
    assert.equal(Web.layout(800, 1000).portrait, true);
});

test('layout: no size yet (hidden page) keeps the TV canvas', () => {
    assert.deepEqual(plain(Web.layout(0, 0)), { scale: 1, width: 1920, height: 1080, portrait: false });
});

test('controls show on a poke and hide after a quiet while', () => {
    const shown = [];
    const timers = [];
    const c = Web.controls((on) => shown.push(on), (fn, ms) => { timers.push({ fn, ms, live: true }); return timers.length; },
        (id) => { if (timers[id - 1]) timers[id - 1].live = false; });
    c.poke();
    assert.deepEqual(shown, [true]);
    assert.equal(timers[0].ms, 3000);
    c.poke(); // still shown: not told again, the hide starts over
    assert.deepEqual(shown, [true]);
    assert.equal(timers[0].live, false, 'the first hide timer is cancelled');
    timers[1].fn();
    assert.deepEqual(shown, [true, false]);
    c.poke();
    assert.deepEqual(shown, [true, false, true]);
});

test('fullscreen is offered only where the page can go fullscreen', () => {
    assert.equal(Web.canFullscreen({ documentElement: { requestFullscreen: () => {} } }), true);
    assert.equal(Web.canFullscreen({ documentElement: { webkitRequestFullscreen: () => {} } }), true);
    assert.equal(Web.canFullscreen({ documentElement: {} }), false, 'iPhone: no fullscreen for pages');
    assert.equal(Web.isFullscreen({ fullscreenElement: {} }), true);
    assert.equal(Web.isFullscreen({ webkitFullscreenElement: {} }), true);
    assert.equal(Web.isFullscreen({ fullscreenElement: null }), false);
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

// 2026-12-16, the phone: the home (and every screen over the picture) scrolls by touch: a
// drag is arrow keys, one per step of travel, the way content follows the finger (finger
// left → the next cards: ArrowRight; finger up → the next rows: ArrowDown).
function arrowRecorder() {
    const calls = [];
    const clock = { t: 0 };
    const g = Web.gestures({
        tap: () => calls.push('tap'), doubleTap: () => calls.push('doubleTap'),
        swipe: (dy) => calls.push('swipe ' + dy), scroll: (dy) => calls.push('scroll ' + dy),
        listOpen: () => false, arrows: () => true, arrow: (k) => calls.push(k)
    }, () => clock.t);
    return { g, calls };
}

test('on a screen, a horizontal drag moves along the row, one card per step, as the finger goes', () => {
    const r = arrowRecorder();
    r.g.start(400, 300);
    r.g.move(330, 305);
    r.g.move(220, 310);
    r.g.end(200, 310);
    assert.deepEqual(r.calls, ['ArrowRight', 'ArrowRight'], 'finger left 200 px: two cards on');
    const back = arrowRecorder();
    back.g.start(100, 300); back.g.move(290, 300); back.g.end(290, 300);
    assert.deepEqual(back.calls, ['ArrowLeft', 'ArrowLeft']);
});

test('on a screen, a vertical drag moves between rows; the first clear direction holds', () => {
    const r = arrowRecorder();
    r.g.start(300, 600);
    r.g.move(310, 480); // up, a little sideways
    r.g.move(380, 370); // more sideways later: still rows
    r.g.end(380, 370);
    assert.deepEqual(r.calls, ['ArrowDown', 'ArrowDown']);
    const down = arrowRecorder();
    down.g.start(300, 100); down.g.move(300, 220); down.g.end(300, 220);
    assert.deepEqual(down.calls, ['ArrowUp']);
});

test('on a screen, a tap is still a tap and a drag never swipes channels', () => {
    const r = arrowRecorder();
    r.g.start(50, 50); r.g.end(52, 51);
    assert.deepEqual(r.calls, ['tap']);
    r.g.start(300, 600); r.g.move(300, 400); r.g.end(300, 400);
    assert.ok(!r.calls.some((c) => c.startsWith('swipe')), r.calls.join(','));
});
