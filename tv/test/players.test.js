'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['msePlayer.js', 'avPlayer.js', 'htmlPlayer.js', 'player.js']);
const { MsePlayer, AvPlayer, HtmlPlayer, Player } = W.TvLive;

const CODECS = ['hvc1.1.6.L153.B0', 'avc1.640029', 'mp4a.40.2'];

function fakes() {
    const sockets = [];
    function FakeWS(url) {
        this.url = url; this.sent = []; this.closed = false;
        sockets.push(this);
    }
    FakeWS.prototype.send = function (m) { this.sent.push(m); };
    FakeWS.prototype.close = function () { this.closed = true; };

    const sources = [];
    function FakeSB() { this.updating = false; this.appended = []; this.removed = []; this.listeners = {}; }
    FakeSB.prototype.addEventListener = function (n, fn) { this.listeners[n] = fn; };
    FakeSB.prototype.appendBuffer = function (d) { this.appended.push(d); this.updating = true; };
    FakeSB.prototype.remove = function (a, b) { this.removed.push([a, b]); this.updating = true; };
    FakeSB.prototype.finish = function () { this.updating = false; this.listeners.updateend(); };

    function FakeMS() { this.readyState = 'closed'; this.listeners = {}; this.buffers = []; sources.push(this); }
    FakeMS.prototype.addEventListener = function (n, fn) { this.listeners[n] = fn; };
    FakeMS.prototype.addSourceBuffer = function (mime) { const sb = new FakeSB(); sb.mime = mime; this.buffers.push(sb); return sb; };
    FakeMS.prototype.endOfStream = function () { this.ended = true; };
    FakeMS.prototype.open = function () { this.readyState = 'open'; this.listeners.sourceopen(); };

    const video = {
        currentTime: 0, plays: 0, src: '', listeners: {}, paused: false,
        pause() { this.paused = true; },
        addEventListener(n, fn) { this.listeners[n] = fn; },
        buffered: { length: 0, start: () => 0, end: () => 0 },
        play() { this.plays++; this.paused = false; return { catch() {} }; },
        removeAttribute(n) { if (n === 'src') this.src = ''; },
        load() {},
        playbackRate: 1
    };
    let urlCount = 0;
    const clock = { t: 1000 };
    const attached = [];
    const attach = (v, ms) => { attached.push([v, ms]); v.src = 'blob:' + (++urlCount); };
    const player = MsePlayer.create(video, FakeWS, FakeMS, CODECS, attach, () => clock.t);
    return { player, sockets, sources, video, clock, attached };
}

const msg = (o) => ({ data: JSON.stringify(o) });
// shift(st): a status's rewind fields (live, behind, max), without how much played.
const shift = (st) => { const o = plain(st); delete o.played; return o; };

test('mse handshake announces the supported codecs', () => {
    const f = fakes();
    f.player.play('wss://lan/api/ws?src=cam01_sd&token=t');
    const ws = f.sockets[0];
    assert.equal(ws.url, 'wss://lan/api/ws?src=cam01_sd&token=t');
    assert.equal(ws.binaryType, 'arraybuffer');
    ws.onopen();
    assert.deepEqual(JSON.parse(ws.sent[0]), { type: 'mse', value: CODECS.join(',') });
    assert.equal(f.video.src, 'blob:1');
});

test('source buffer uses the codec string from the server, even before sourceopen', () => {
    const f = fakes();
    f.player.play('wss://x');
    const ws = f.sockets[0];
    ws.onopen();
    ws.onmessage(msg({ type: 'mse', value: 'video/mp4; codecs="hvc1.1.6.L153.B0,mp4a.40.2"' }));
    assert.equal(f.sources[0].buffers.length, 0);
    f.sources[0].open();
    assert.equal(f.sources[0].buffers[0].mime, 'video/mp4; codecs="hvc1.1.6.L153.B0,mp4a.40.2"');
});

test('binary frames are appended in order, queued while updating, and playback starts', () => {
    const f = fakes();
    f.player.play('wss://x');
    const ws = f.sockets[0];
    f.sources[0].open();
    ws.onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    const sb = f.sources[0].buffers[0];
    ws.onmessage({ data: 'A-bytes-not-string'.length && new ArrayBuffer(1) });
    ws.onmessage({ data: new ArrayBuffer(2) });
    ws.onmessage({ data: new ArrayBuffer(3) });
    assert.equal(sb.appended.length, 1);
    sb.finish();
    sb.finish();
    assert.deepEqual(sb.appended.map((b) => b.byteLength), [1, 2, 3]);
    assert.ok(f.video.plays >= 1);
});

test('jumps to the live edge when far behind', () => {
    const f = fakes();
    f.player.play('wss://x');
    f.sources[0].open();
    f.sockets[0].onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    const sb = f.sources[0].buffers[0];
    f.video.buffered = { length: 1, start: () => 0, end: () => 20 };
    f.video.currentTime = 2;
    f.sockets[0].onmessage({ data: new ArrayBuffer(1) });
    sb.finish();
    assert.equal(f.video.currentTime, 19.5);
});

// Media that arrives in bursts (go2rtc sends a channel a few seconds at a time): grows the
// buffered end by `media` seconds after `wall` ms.
function burst(f, wall, media) {
    f.clock.t += wall;
    const end = f.video.buffered.end() + media;
    const start = f.video.buffered.start();
    f.video.buffered = { length: 1, start: () => start, end: () => end };
    frame(f);
    f.sb.finish(); // the append done: the player looks at the edge again
}

test('live with media in bursts: stays one burst behind instead of chasing the edge', () => {
    const f = started(0, 4, 0.5);
    frame(f);
    f.sb.finish();
    let seeks = 0;
    let t = f.video.currentTime;
    Object.defineProperty(f.video, 'currentTime', { get: () => t, set: (v) => { seeks++; t = v; } });
    for (let i = 0; i < 4; i++) {
        if (!f.video.paused) t += 5.9; // it played in real time meanwhile (held: it waited)
        burst(f, 100, 0.3); // a small append, then the rest of the burst
        burst(f, 5800, 5.7); // ~6 s apart: the edge moves 6 s at once
    }
    assert.equal(seeks, 0, 'no jump at every burst (each jump stalls the decoder)');
    assert.equal(f.video.playbackRate, 1);
    assert.deepEqual(shift(f.player.status()), { live: true, behind: 0, max: 28 });
});

test('live with HBO 2\'s blocks: never pauses or changes speed on its own; a late block makes it wait once', () => {
    // Measured 2026-12-09 on go2rtc's restream of HBO 2: blocks of video 4.4-6.7 s apart.
    const f = started(0, 6.7, 0);
    frame(f);
    f.sb.finish();
    let t = f.video.currentTime;
    let rates = 0;
    let rate = 1;
    Object.defineProperty(f.video, 'currentTime', { get: () => t, set: (v) => { t = v; } });
    Object.defineProperty(f.video, 'playbackRate', { get: () => rate, set: (v) => { rates++; rate = v; } });
    const stalls = [];
    const gaps = [6.7, 4.4, 6.7, 4.8, 5.7, 9.7, 6.7, 4.4, 9.7, 6.7, 5.7]; // 9.7: 3 s late, twice
    gaps.forEach((gap) => {
        const ahead = f.video.buffered.end() - t;
        stalls.push(Math.max(0, gap - ahead)); // ran out before the block: waited this long
        t += Math.min(gap, ahead); // it played in real time until the block came (or ran dry)
        burst(f, 100, 0.2); // the block's small first piece...
        burst(f, gap * 1000 - 100, gap - 0.2); // ...and the rest
    });
    assert.equal(f.video.paused, false, 'never paused on its own');
    assert.equal(rates, 0, 'never changed speed');
    const late = stalls.map((w, i) => (gaps[i] === 9.7 ? w : 0));
    assert.ok(late[5] > 0, 'the first late block makes it wait');
    assert.equal(late[8], 0, 'the same lateness again finds video left: the wait was the reserve');
});

test('a camera (media arriving all the time) stays half a second behind live', () => {
    const f = started(0, 1, 0.5, { camera: true });
    frame(f);
    f.sb.finish();
    for (let i = 0; i < 40; i++) {
        f.video.currentTime += 0.2;
        burst(f, 200, 0.2); // every 200 ms: no gap counts as a burst
    }
    const behind = f.video.buffered.end() - f.video.currentTime;
    assert.ok(behind <= 1, 'behind ' + behind.toFixed(2) + ' s: a camera stays close to live');
});

test('a camera a little behind: catches up by playing faster, not by jumping', () => {
    const f = started(0, 4, 3.5, { camera: true });
    frame(f);
    f.sb.finish();
    for (let i = 0; i < 21; i++) {
        f.video.currentTime += 1;
        burst(f, 1000, 1); // ~1 s apart for 21 s: a camera-like reserve of 1.6 s
    }
    f.video.currentTime = 21.5; // 3.5 s behind (a stall)
    frame(f);
    f.sb.finish();
    assert.equal(f.video.currentTime, 21.5, 'no jump');
    assert.equal(f.video.playbackRate, 1.1);
    f.video.currentTime = 23.8; // caught up (within a quarter second of the reserve)
    frame(f);
    f.sb.finish();
    assert.equal(f.video.playbackRate, 1);
});

test('a channel in blocks far behind (a long stall) jumps to the reserve before the edge', () => {
    const f = started(0, 4, 3.5);
    frame(f);
    f.sb.finish();
    burst(f, 4000, 4); // blocks ~4 s apart: the reserve is 4 + 60% = 6.4 s
    f.video.currentTime = 0; // 8 s behind: waits, no speed change
    frame(f);
    f.sb.finish();
    assert.equal(f.video.playbackRate, 1);
    assert.equal(f.video.currentTime, 0);
    f.video.currentTime = -10; // far behind: a jump to the reserve before the edge
    f.video.buffered = { length: 1, start: () => -20, end: () => 8 };
    frame(f);
    f.sb.finish();
    assert.ok(Math.abs(f.video.currentTime - 1.6) < 1e-9, 'at ' + f.video.currentTime);
});

test('back to live from a rewind lands one burst before the edge, at normal speed', () => {
    const f = started(0, 4, 3.5);
    frame(f);
    f.sb.finish();
    burst(f, 5000, 5);
    burst(f, 5000, 5); // ~5 s bursts
    f.player.seekBy(-30);
    assert.equal(f.player.status().live, false);
    const st = plain(f.player.seekBy(28)); // within a burst of the edge counts as live
    assert.equal(st.live, true);
    assert.equal(f.video.currentTime, 14 - 8, 'the reserve of 5 s blocks: 5 + 3 s');
    assert.equal(f.video.playbackRate, 1);
});

// started: a session with a source buffer and `buffered` spanning [start, end].
function started(start, end, currentTime, opts) {
    const f = fakes();
    f.player.play('wss://x', opts);
    f.sources[0].open();
    f.sockets[0].onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    f.sb = f.sources[0].buffers[0];
    f.video.buffered = { length: 1, start: () => start, end: () => end };
    f.video.currentTime = currentTime;
    return f;
}
const frame = (f) => f.sockets[0].onmessage({ data: new ArrayBuffer(1) });

test('keeps the last 5 minutes to rewind into, trimming what is older', () => {
    let f = started(0, 30, 29.5);
    frame(f);
    assert.equal(f.sb.removed.length, 0, '30 s is kept');
    f = started(0, 320, 319.5);
    frame(f);
    assert.deepEqual(f.sb.removed[0], [0, 20]);
});

test('seekBy rewinds inside the window and goes back to live near the edge', () => {
    const f = started(0, 100, 99.5);
    assert.deepEqual(shift(f.player.status()), { live: true, behind: 0, max: 100 });
    let st = shift(f.player.seekBy(-30));
    assert.equal(f.video.currentTime, 69.5);
    assert.deepEqual(st, { live: false, behind: 31, max: 100 });
    frame(f);
    assert.equal(f.video.currentTime, 69.5, 'rewound: no jump to the live edge');
    st = plain(f.player.seekBy(-1000));
    assert.equal(f.video.currentTime, 0.5, 'not before the oldest kept media');
    assert.equal(st.behind, 100);
    st = plain(f.player.seekBy(90));
    assert.equal(st.live, false);
    st = shift(f.player.seekBy(10));
    assert.deepEqual(st, { live: true, behind: 0, max: 100 });
    assert.equal(f.video.currentTime, 99.5);
});

test('rewound, trimming never reaches the playhead and a trimmed playhead catches up', () => {
    const f = started(0, 400, 399.5);
    f.player.seekBy(-295);
    frame(f);
    assert.deepEqual(f.sb.removed[0], [0, 100], 'the window, not the playhead (104.5)');
    f.video.buffered = { length: 1, start: () => 110, end: () => 420 }; // trimmed past the playhead
    f.video.currentTime = 105;
    f.sb.finish();
    assert.equal(f.video.currentTime, 110.5);
});

test('out of buffer memory: keeps less, drops the oldest media and retries the chunk', () => {
    const f = started(0, 200, 199.5);
    let refuse = true;
    const append = f.sb.appendBuffer;
    f.sb.appendBuffer = function (d) {
        if (refuse) {
            refuse = false;
            const e = new Error('full');
            e.name = 'QuotaExceededError';
            throw e;
        }
        append.call(this, d);
    };
    let error = null;
    f.player.onError = (e) => { error = e; };
    frame(f);
    assert.equal(error, null);
    assert.deepEqual(f.sb.removed[0], [0, 30]);
    f.video.buffered = { length: 1, start: () => 30, end: () => 200 };
    assert.equal(f.player.status().max, 140, 'keeps 70% of what fitted');
    f.sb.finish();
    assert.deepEqual(f.sb.removed[1], [30, 60], 'down to the smaller window');
    f.video.buffered = { length: 1, start: () => 60, end: () => 200 };
    f.sb.finish();
    assert.equal(f.sb.appended.length, 1, 'the refused chunk is appended after the trim');
});

test('seekBy and status are null before anything plays', () => {
    const f = fakes();
    assert.equal(f.player.seekBy(-10), null);
    assert.equal(f.player.status(), null);
});

test('stop closes the socket and ignores late messages from it', () => {
    const f = fakes();
    f.player.play('wss://one');
    const first = f.sockets[0];
    f.sources[0].open();
    f.player.play('wss://two');
    assert.equal(first.closed, true);
    assert.equal(f.sources[0].ended, true);
    first.onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    assert.equal(f.sources[0].buffers.length, 0, 'old socket must not create buffers');
    assert.equal(f.sockets[1].url, 'wss://two');
});

test('socket close reports the error to the listener', () => {
    const f = fakes();
    const errors = [];
    f.player.onError = (e) => errors.push(e);
    f.player.play('wss://x');
    f.sockets[0].onclose({ code: 1006 });
    assert.deepEqual(errors, ['closed 1006']);
    f.player.stop();
    f.sockets[0].onclose && f.sockets[0].onclose({ code: 1000 });
    assert.equal(errors.length, 1, 'no error after stop');
});

function fakeAvplay() {
    const calls = [];
    const av = {
        calls,
        open: (u) => calls.push('open ' + u),
        setDisplayRect: (x, y, w, h) => calls.push(['rect', x, y, w, h].join(' ')),
        setListener: (l) => { av.listener = l; calls.push('listener'); },
        prepareAsync: (ok, err) => { av.ok = ok; av.err = err; calls.push('prepareAsync'); },
        play: () => calls.push('play'),
        stop: () => calls.push('stop'),
        close: () => calls.push('close'),
        getState: () => 'IDLE'
    };
    return av;
}

test('avplay opens, sizes, prepares and then plays', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.play('http://iptv/1.ts');
    assert.deepEqual(av.calls, ['open http://iptv/1.ts', 'rect 0 0 1920 1080', 'listener', 'prepareAsync']);
    av.ok();
    assert.equal(av.calls[av.calls.length - 1], 'play');
});

test('avplay ignores a prepare callback from a stream it already left', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.play('http://iptv/1.ts');
    const staleOk = av.ok;
    p.play('http://iptv/2.ts');
    const plays = av.calls.filter((c) => c === 'play').length;
    staleOk();
    assert.equal(av.calls.filter((c) => c === 'play').length, plays);
    assert.ok(av.calls.indexOf('stop') > 0 && av.calls.indexOf('close') > 0);
});

test('player stops the other engine before switching kind', () => {
    const log = [];
    const mse = { play: (u) => log.push('mse.play ' + u), stop: () => log.push('mse.stop') };
    const av = { play: (u) => log.push('av.play ' + u), stop: () => log.push('av.stop') };
    const p = Player.create(mse, av);
    p.play({ kind: 'camera', url: 'wss://c' });
    p.play({ kind: 'stream', url: 'http://s' });
    assert.deepEqual(log, ['av.stop', 'mse.play wss://c', 'mse.stop', 'av.play http://s']);
    assert.equal(p.kind(), 'stream');
});

test('avplay sets a small buffer before preparing', () => {
    const av = fakeAvplay();
    av.setBufferingParam = function () { av.calls.push('buffer ' + Array.prototype.join.call(arguments, ' ')); };
    const p = AvPlayer.create(av, { width: 1920, height: 1080 }, { bufferSeconds: 2 });
    p.play('http://iptv/1.ts');
    assert.ok(av.calls.indexOf('buffer PLAYER_BUFFER_FOR_PLAY PLAYER_BUFFER_SIZE_IN_SECOND 2') >= 0, 'sets play buffer: ' + av.calls);
    assert.ok(av.calls.indexOf('buffer PLAYER_BUFFER_FOR_PLAY PLAYER_BUFFER_SIZE_IN_SECOND 2') < av.calls.indexOf('prepareAsync'),
        'buffer set before prepareAsync');
});

test('avplay without setBufferingParam still plays', () => {
    const av = fakeAvplay(); // no setBufferingParam
    const p = AvPlayer.create(av, { width: 1920, height: 1080 }, { bufferSeconds: 2 });
    p.play('http://iptv/1.ts');
    av.ok();
    assert.equal(av.calls[av.calls.length - 1], 'play');
});

test('camera video element is not muted in the page', () => {
    const html = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    const tag = html.match(/<video[^>]*id="cam"[^>]*>/);
    assert.ok(tag, 'video#cam present');
    assert.ok(!/\bmuted\b/.test(tag[0]), 'video#cam must not be muted: ' + tag[0]);
});

// Starts a session and runs it until playback begins.
function startPlayback(f) {
    f.player.play('wss://x');
    f.sources[f.sources.length - 1].open();
    f.sockets[f.sockets.length - 1].onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    f.sockets[f.sockets.length - 1].onmessage({ data: new ArrayBuffer(1) });
    const ms = f.sources[f.sources.length - 1];
    ms.buffers[0].finish();
}

test('plays with sound when the TV allows it', () => {
    const f = fakes();
    f.video.muted = true; // left over from an earlier fallback
    startPlayback(f);
    assert.equal(f.video.plays, 1);
    assert.equal(f.video.muted, false);
});

test('falls back to muted playback when play with sound is refused', () => {
    const f = fakes();
    f.video.play = function () {
        this.plays++;
        const muted = this.muted;
        return { catch(fn) { if (!muted) fn(new Error('NotAllowedError')); } };
    };
    startPlayback(f);
    assert.equal(f.video.plays, 2, 'retries once');
    assert.equal(f.video.muted, true);
});

test('a refused play from a stopped session does not retry', () => {
    const f = fakes();
    let reject = null;
    f.video.play = function () { this.plays++; return { catch(fn) { reject = fn; } }; };
    startPlayback(f);
    f.player.stop();
    reject(new Error('AbortError'));
    assert.equal(f.video.plays, 1);
});

test('mse stats: codecs from the server, size from the video, fps and Mbps from the counters', () => {
    const f = fakes();
    assert.equal(f.player.stats(), null, 'nothing playing');
    f.player.play('wss://x');
    const ws = f.sockets[0];
    f.sources[0].open();
    ws.onmessage(msg({ type: 'mse', value: 'video/mp4; codecs="hvc1.1.6.L153.B0,mp4a.40.2"' }));
    ws.onmessage({ data: new ArrayBuffer(250000) });
    ws.onmessage({ data: new ArrayBuffer(250000) });
    f.video.videoWidth = 3840;
    f.video.videoHeight = 2160;
    f.video.getVideoPlaybackQuality = () => ({ totalVideoFrames: 20 });
    f.clock.t = 3000; // 2 s after the start
    let st = plain(f.player.stats());
    assert.equal(st.video, 'HEVC');
    assert.equal(st.audio, 'AAC');
    assert.equal(st.width, 3840);
    assert.equal(st.height, 2160);
    assert.equal(st.fps, 10);
    assert.equal(st.mbps, 2); // 500 000 bytes in 2 s
    // Next sample measures only the last interval.
    ws.onmessage({ data: new ArrayBuffer(125000) });
    f.video.getVideoPlaybackQuality = () => ({ totalVideoFrames: 30 });
    f.clock.t = 4000;
    st = plain(f.player.stats());
    assert.equal(st.fps, 10);
    assert.equal(st.mbps, 1);
    f.player.stop();
    assert.equal(f.player.stats(), null);
});

test('mse stats fall back to the webkit frame counter and survive a missing one', () => {
    const f = fakes();
    f.player.play('wss://x');
    f.sockets[0].onmessage(msg({ type: 'mse', value: 'video/mp4; codecs="avc1.640029"' }));
    f.video.webkitDecodedFrameCount = 50;
    f.clock.t = 3000;
    let st = plain(f.player.stats());
    assert.equal(st.video, 'H.264');
    assert.equal(st.audio, null);
    assert.equal(st.fps, 25);
    delete f.video.webkitDecodedFrameCount;
    f.clock.t = 4000;
    st = plain(f.player.stats());
    assert.equal(st.fps, null);
});

test('avplay stats come from the stream info and the bandwidth property', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    assert.equal(p.stats(), null, 'nothing playing');
    p.play('http://iptv/1.ts');
    av.getCurrentStreamInfo = () => [
        { type: 'VIDEO', extra_info: JSON.stringify({ fourCC: 'H264', Width: '1920', Height: '1080', Bit_rate: '4500000', framerate: '30' }) },
        { type: 'AUDIO', extra_info: JSON.stringify({ fourCC: 'AAC', channels: '2' }) }
    ];
    let st = plain(p.stats());
    assert.deepEqual(st, { video: 'H.264', audio: 'AAC', width: 1920, height: 1080, fps: 30, mbps: 4.5 });
    av.getStreamingProperty = (k) => (k === 'CURRENT_BANDWIDTH' ? '6000000' : '');
    assert.equal(plain(p.stats()).mbps, 6, 'measured bandwidth wins over the declared bitrate');
    av.getCurrentStreamInfo = () => { throw new Error('not ready'); };
    st = plain(p.stats());
    assert.equal(st.video, null, 'no info yet: empty, no throw');
});

test('player stats come from the engine of the playing channel', () => {
    const mse = { play() {}, stop() {}, stats: () => ({ video: 'HEVC' }) };
    const av = { play() {}, stop() {}, stats: () => ({ video: 'H.264' }) };
    const p = Player.create(mse, av);
    assert.equal(p.stats(), null);
    p.play({ kind: 'camera', url: 'wss://c' });
    assert.equal(p.stats().video, 'HEVC');
    p.play({ kind: 'stream', url: 'http://s' });
    assert.equal(p.stats().video, 'H.264');
    p.stop();
    assert.equal(p.stats(), null);
});

test('mse reports started once per session when the video starts playing', () => {
    const f = fakes();
    let started = 0;
    f.player.onStarted = () => started++;
    f.player.play('wss://one');
    f.video.listeners.playing();
    f.video.listeners.playing();
    assert.equal(started, 1);
    f.player.play('wss://two');
    f.video.listeners.playing();
    assert.equal(started, 2);
    f.player.stop();
    f.video.listeners.playing();
    assert.equal(started, 2, 'nothing after stop');
});

test('avplay reports started when the stream is prepared, not for a stream it already left', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    let started = 0;
    p.onStarted = () => started++;
    p.play('http://iptv/1.ts');
    const first = av.ok;
    p.play('http://iptv/2.ts');
    first();
    assert.equal(started, 0);
    av.ok();
    assert.equal(started, 1);
});

test('avplay names MPEG audio plainly', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.play('http://iptv/1.ts');
    av.getCurrentStreamInfo = () => [
        { type: 'VIDEO', extra_info: '{"fourCC":"h264","Width":"1920","Height":"1080","Bit_rate":"0"}' },
        { type: 'AUDIO', extra_info: '{"language":"po","channels":"2","bit_rate":"258750","fourCC":"mpeg"}' }
    ];
    const st = plain(p.stats());
    assert.equal(st.video, 'H.264');
    assert.equal(st.audio, 'MPEG');
    assert.equal(st.fps, null, 'AVPlay reports no frame rate');
    assert.equal(st.mbps, null, 'a zero bitrate is unknown, not 0');
});

function engines() {
    const log = [];
    const mse = { play: (u) => log.push('mse ' + u), stop: () => log.push('mse stop'), stats: () => ({ video: 'HEVC' }),
        seekBy: (s) => ({ live: false, behind: -s, max: 300 }) };
    const av = { play: (u) => log.push('av ' + u), stop: () => log.push('av stop'), stats: () => ({ video: 'H.264' }) };
    return { log, p: Player.create(mse, av) };
}

test('a channel offered through go2rtc plays with MSE and can rewind', () => {
    const { log, p } = engines();
    p.play({ kind: 'stream', url: 'http://iptv/1', mse: 'wss://lan/api/ws?src=tvlive_ch_1' });
    assert.deepEqual(log, ['av stop', 'mse wss://lan/api/ws?src=tvlive_ch_1']);
    assert.equal(p.engine(), 'mse');
    assert.equal(p.canSeek(), true);
    assert.deepEqual(shift(p.seekBy(-10)), { live: false, behind: 10, max: 300 });
    assert.equal(p.stats().video, 'HEVC');
    p.play({ kind: 'stream', url: 'http://iptv/2' });
    assert.equal(p.engine(), 'av', 'no go2rtc address: AVPlay');
    assert.equal(p.canSeek(), false);
    assert.equal(p.seekBy(-10), null);
});

test('a go2rtc channel that fails before its first frame falls back to AVPlay for good', () => {
    const { log, p } = engines();
    const ch = { kind: 'stream', url: 'http://iptv/1', mse: 'wss://m1' };
    p.play(ch);
    log.length = 0;
    assert.equal(p.fallback(), true);
    assert.deepEqual(log, ['mse stop', 'av http://iptv/1']);
    assert.equal(p.fallback(), false, 'already on AVPlay');
    p.play({ kind: 'camera', url: 'wss://c' });
    p.play(ch);
    assert.equal(p.engine(), 'av', 'remembered for this session');
});

test('no fallback once a channel started, nor for cameras', () => {
    const { p } = engines();
    p.play({ kind: 'stream', url: 'http://iptv/1', mse: 'wss://m1' });
    p.started();
    assert.equal(p.fallback(), false, 'a stream that played retries through go2rtc');
    p.play({ kind: 'camera', url: 'wss://c' });
    assert.equal(p.fallback(), false);
    p.stop();
    assert.equal(p.fallback(), false);
    assert.equal(p.kind(), null);
});

// A source buffer whose memory is full: every append throws QuotaExceededError (or the
// legacy code 22) until `room` is set.
function fullMemory(f, legacy) {
    const append = f.sb.appendBuffer;
    f.full = true;
    f.sb.appendBuffer = function (d) {
        if (f.full) {
            const e = new Error('full');
            if (legacy) e.code = 22; else e.name = 'QuotaExceededError';
            throw e;
        }
        append.call(this, d);
    };
}

test('rewound to the oldest media with the memory full: stops taking new media instead of failing', () => {
    for (const legacy of [false, true]) {
        const f = started(0, 200, 199.5);
        let error = null;
        f.player.onError = (e) => { error = e; };
        f.player.seekBy(-1000); // the oldest kept media: nothing behind the playhead to drop
        assert.equal(f.video.currentTime, 0.5);
        fullMemory(f, legacy);
        frame(f);
        assert.equal(error, null, 'no error, so no restart that would lose the buffer');
        f.full = false; // even with room again, it does not take media while rewound into what it has
        frame(f);
        frame(f);
        assert.equal(f.sb.appended.length, 0, 'new media is dropped, not appended after a gap');
        assert.deepEqual(f.sb.removed, [], 'what was kept stays');
        f.video.currentTime = 120;
        frame(f);
        assert.deepEqual(shift(f.player.status()), { live: false, behind: 80, max: 200 }, 'the kept media plays on');
    }
});

test('when the rewound picture reaches the end of what was kept, it goes back to live', () => {
    const f = started(0, 200, 199.5);
    f.player.seekBy(-1000);
    fullMemory(f);
    frame(f);
    f.full = false;
    f.video.currentTime = 199.4; // the buffer to the right is over
    frame(f);
    assert.deepEqual(f.sb.removed, [[0, 200]], 'the old media goes: the new media does not continue it');
    f.video.buffered = { length: 0, start: () => 0, end: () => 0 };
    f.sb.finish();
    frame(f);
    assert.equal(f.sb.appended.length, 1, 'new media is taken again');
    f.video.buffered = { length: 1, start: () => 260, end: () => 262 };
    f.sb.finish();
    assert.equal(f.video.currentTime, 261.5, 'at the live edge');
    assert.equal(f.player.status().live, true);
});

test('going forward to live while the memory was full takes new media again', () => {
    const f = started(0, 200, 199.5);
    f.player.seekBy(-1000);
    fullMemory(f);
    frame(f);
    f.full = false;
    const st = plain(f.player.seekBy(1000));
    assert.equal(st.live, true);
    frame(f);
    assert.deepEqual(f.sb.removed, [[0, 200]]);
    f.video.buffered = { length: 0, start: () => 0, end: () => 0 };
    f.sb.finish();
    frame(f);
    assert.equal(f.sb.appended.length, 1);
});

test('live with the memory full and nothing to drop is still an error', () => {
    const f = fakes();
    f.player.play('wss://x');
    f.sources[0].open();
    f.sockets[0].onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    f.sb = f.sources[0].buffers[0];
    let error = null;
    f.player.onError = (e) => { error = e; };
    fullMemory(f);
    frame(f);
    assert.match(error, /^append failed/);
});

// A <video> for the HTML5 engine: records src changes and plays; events fired by hand.
function fakeVideo() {
    const v = {
        src: '', plays: 0, loads: 0, listeners: {}, videoWidth: 0, videoHeight: 0, webkitDecodedFrameCount: 0, error: null,
        addEventListener(n, fn) { (this.listeners[n] = this.listeners[n] || []).push(fn); },
        fire(n) { (this.listeners[n] || []).forEach((fn) => fn()); },
        play() { this.plays++; return { catch() {} }; },
        removeAttribute(n) { if (n === 'src') this.src = ''; },
        load() { this.loads++; }
    };
    return v;
}

test('html player plays a URL in the video element and reports its first frame once', () => {
    const video = fakeVideo();
    const p = HtmlPlayer.create(video, () => 1000);
    let started = 0;
    p.onStarted = () => { started++; };
    p.play('http://iptv/1.ts');
    assert.equal(video.src, 'http://iptv/1.ts');
    assert.equal(video.plays, 1);
    video.fire('playing');
    video.fire('playing'); // after a stall
    assert.equal(started, 1);
});

test('html player reports errors of the stream it plays, not of one it left', () => {
    const video = fakeVideo();
    const p = HtmlPlayer.create(video, () => 1000);
    const errors = [];
    p.onError = (e) => errors.push(e);
    p.play('http://iptv/1.ts');
    video.error = { code: 4 };
    video.fire('error');
    assert.deepEqual(errors, ['video error 4']);
    p.stop();
    assert.equal(video.src, '');
    video.fire('error'); // the cleared source "fails": not the app's business
    assert.deepEqual(errors, ['video error 4']);
});

test('html player stats: size and fps from the video, nothing while stopped', () => {
    const video = fakeVideo();
    const clock = { t: 1000 };
    const p = HtmlPlayer.create(video, () => clock.t);
    assert.equal(p.stats(), null);
    p.play('http://iptv/1.ts');
    video.videoWidth = 1920;
    video.videoHeight = 1080;
    clock.t = 2000;
    video.webkitDecodedFrameCount = 30;
    assert.deepEqual(plain(p.stats()), { video: null, audio: null, width: 1920, height: 1080, fps: 30, mbps: null });
});

test('on webOS a channel that fails through go2rtc falls back to the html engine', () => {
    const f = fakes();
    const video = fakeVideo();
    const html = HtmlPlayer.create(video, () => 1000);
    const engines = Player.create(f.player, html);
    engines.play({ kind: 'stream', url: 'http://iptv/1.ts', mse: 'wss://srv/api/ws?src=tvlive_ch_1' });
    assert.equal(engines.engine(), 'mse');
    assert.equal(engines.fallback(), true);
    assert.equal(engines.engine(), 'av');
    assert.equal(video.src, 'http://iptv/1.ts');
});

test('attach receives the video and the media source it plays', () => {
    const f = fakes();
    f.player.play('wss://x/api/ws?src=cam');
    assert.equal(f.attached.length, 1);
    assert.equal(f.attached[0][0], f.video);
    assert.equal(f.attached[0][1], f.sources[0]);
});

test('a source attached through srcObject (iPhone) is let go on stop', () => {
    const f = fakes();
    f.video.srcObject = null;
    f.attached.length = 0;
    const p = MsePlayer.create(f.video, function () { this.send = () => {}; this.close = () => {}; },
        function () { this.addEventListener = () => {}; }, CODECS, (v, ms) => { v.srcObject = ms; }, () => 0);
    p.play('wss://x/api/ws?src=cam');
    assert.ok(f.video.srcObject, 'attached');
    p.stop();
    assert.equal(f.video.srcObject, null);
});

test('onMuted fires when sound is refused, and unmute brings the sound back', () => {
    const f = fakes();
    let muted = 0;
    f.player.onMuted = () => muted++;
    f.video.play = function () {
        this.plays++;
        const wasMuted = this.muted;
        return { catch(fn) { if (!wasMuted) fn(new Error('NotAllowedError')); } };
    };
    startPlayback(f);
    assert.equal(muted, 1);
    assert.equal(f.video.muted, true);
    const plays = f.video.plays;
    f.player.unmute();
    assert.equal(f.video.muted, false);
    assert.equal(f.video.plays, plays + 1, 'plays again, now with sound');
});

test('no onMuted when sound plays', () => {
    const f = fakes();
    let muted = 0;
    f.player.onMuted = () => muted++;
    startPlayback(f);
    assert.equal(muted, 0);
});

// IPTV seen 2026-12-04 (channel 608 in Chrome): media in ~1 s bursts with a ~2 s hole now
// and then. The cushion behind the edge must remember such a hole for minutes, not for
// five bursts, or the next hole drains the buffer (a stutter).
function steadyBursts(f, n) {
    for (let i = 0; i < n; i++) {
        f.video.currentTime += 1; // it played in real time meanwhile
        burst(f, 1000, 1);
    }
}
// Where a jump from far behind lands: the live picture's distance behind the edge.
function cushion(f) {
    const end = f.video.buffered.end();
    f.video.currentTime = end - 30;
    frame(f);
    f.sb.finish();
    return Math.round((end - f.video.currentTime) * 10) / 10;
}

test('a hole in the bursts keeps the live cushion wide long after it, not only for five bursts', () => {
    const f = started(0, 4, 3);
    frame(f);
    f.sb.finish();
    steadyBursts(f, 5);
    f.video.currentTime += 2;
    burst(f, 2000, 2); // a 2 s hole
    steadyBursts(f, 30); // 30 ordinary bursts later
    assert.ok(Math.abs(cushion(f) - 3.2) < 1e-9, 'still one hole (2 s) plus 60% of it behind: ' + cushion(f));
});

test('the live cushion narrows again after two minutes without a hole', () => {
    const f = started(0, 4, 3);
    frame(f);
    f.sb.finish();
    steadyBursts(f, 2);
    f.video.currentTime += 2;
    burst(f, 2000, 2);
    steadyBursts(f, 125);
    assert.ok(Math.abs(cushion(f) - 1.6) < 1e-9, 'back to one ordinary burst (1 s) plus 60% of it: ' + cushion(f));
});

// --- Files (movies and episodes): from a point, pause, seek, the end ---

function fakeFileAvplay() {
    const av = fakeAvplay();
    av.state = 'IDLE';
    av.time = 0;
    av.dur = 6000000;
    av.seekTo = (ms, ok) => { av.calls.push('seekTo ' + ms); av.time = ms; if (ok) ok(); };
    av.pause = () => { av.calls.push('pause'); av.state = 'PAUSED'; };
    const play = av.play;
    av.play = () => { play(); av.state = 'PLAYING'; };
    av.getState = () => av.state;
    av.getCurrentTime = () => av.time;
    av.getDuration = () => av.dur;
    return av;
}

test('avplay plays a file from a point, then pauses, seeks and tells its position', () => {
    const av = fakeFileAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    let started = 0;
    p.onStarted = () => started++;
    p.playFile('http://h/movie/1.mp4', 2470);
    av.ok();
    assert.deepEqual(av.calls.slice(-2), ['seekTo 2470000', 'play'], 'seeks before playing');
    assert.equal(started, 1);
    assert.deepEqual(plain([p.position(), p.duration()]), [2470, 6000]);
    assert.equal(p.togglePause(), true, 'paused');
    assert.equal(p.togglePause(), false, 'playing again');
    assert.deepEqual(plain(p.seekBy(-3000)), { position: 0, duration: 6000 }, 'never before the start');
    assert.deepEqual(plain(p.seekBy(9000)), { position: 5999, duration: 6000 }, 'never past the end');
});

test('avplay: a file that ends says ended, a live stream that ends is an error', () => {
    const av = fakeFileAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    const seen = [];
    p.onEnded = () => seen.push('ended');
    p.onError = (w) => seen.push('error ' + w);
    p.playFile('http://h/movie/1.mp4', 0);
    av.ok();
    assert.ok(!av.calls.includes('seekTo 0'), 'from the start: no seek');
    av.listener.onstreamcompleted();
    p.play('http://iptv/1.ts');
    av.ok();
    av.listener.onstreamcompleted();
    assert.deepEqual(seen, ['ended', 'error stream ended']);
});

function fakeFileVideo() {
    const v = fakeVideo();
    v.currentTime = 0;
    v.duration = NaN;
    v.paused = true;
    v.play = function () { this.plays++; this.paused = false; return { catch() {} }; };
    v.pause = function () { this.paused = true; };
    return v;
}

test('video element plays a file from a point once it knows its length, and seeks', () => {
    const v = fakeFileVideo();
    const p = HtmlPlayer.create(v, () => 0);
    p.playFile('/api/tv/vod/stream/movie/1?token=t', 600);
    assert.equal(v.src, '/api/tv/vod/stream/movie/1?token=t');
    assert.equal(p.duration(), 0, 'unknown until the metadata arrive');
    v.duration = 3000;
    v.fire('loadedmetadata');
    assert.equal(v.currentTime, 600);
    assert.deepEqual(plain(p.seekBy(60)), { position: 660, duration: 3000 });
    assert.equal(p.togglePause(), true);
    assert.equal(p.togglePause(), false);
    let ended = 0;
    p.onEnded = () => ended++;
    v.fire('ended');
    assert.equal(ended, 1);
    p.stop();
    v.fire('ended');
    assert.equal(ended, 1, 'a stopped file says nothing');
});

test('player plays files on the file engine (through the server in the web player) and stops the others', () => {
    const log = [];
    const mse = { play: (u) => log.push('mse.play ' + u), stop: () => log.push('mse.stop') };
    const av = { play: (u) => log.push('av.play ' + u), stop: () => log.push('av.stop') };
    const file = {
        playFile: (u, at) => log.push('file.play ' + u + ' @' + at), stop: () => log.push('file.stop'),
        position: () => 12, duration: () => 100, seekBy: (s) => ({ position: 12 + s, duration: 100 }), togglePause: () => true
    };
    const p = Player.create(mse, av, file);
    p.playFile({ url: 'http://h/1.mp4', proxy: '/api/x' }, 30);
    assert.deepEqual(log, ['mse.stop', 'av.stop', 'file.play http://h/1.mp4 @30']);
    assert.equal(p.engine(), 'file');
    assert.deepEqual(plain(p.fileSeekBy(10)), { position: 22, duration: 100 });
    assert.deepEqual(plain(p.fileStatus()), { position: 12, duration: 100 });
    assert.equal(p.fileTogglePause(), true);
    log.length = 0;
    p.play({ kind: 'stream', url: 'http://s' });
    assert.deepEqual(log, ['file.stop', 'mse.stop', 'av.play http://s'], 'a channel stops the file');
    const web = Player.create(mse, av, file, { proxy: true });
    log.length = 0;
    web.playFile({ url: 'http://h/1.mp4', proxy: '/api/x' }, 0);
    assert.equal(log[log.length - 1], 'file.play /api/x @0');
});

test('mse pause: the picture stops on its frame and the stream closes (nothing more downloads)', () => {
    const f = started(0, 30, 29.5);
    f.video.paused = false;
    f.video.pause = function () { this.paused = true; };
    const errors = [];
    f.player.onError = (e) => errors.push(e);
    const appended = f.sb.appended.length;
    assert.equal(f.player.pause(), true);
    assert.equal(f.video.paused, true, 'the video pauses');
    assert.equal(f.sockets[0].closed, true, 'the socket closes: go2rtc stops sending');
    assert.equal(f.video.src, 'blob:1', 'the frame stays on screen');
    f.sockets[0].onmessage({ data: new ArrayBuffer(1) });
    f.sb.finish();
    assert.equal(f.sb.appended.length, appended, 'late media is not appended');
    f.sockets[0].onclose({ code: 1000 });
    assert.deepEqual(errors, [], 'closing it is not an error');
    assert.equal(f.player.pause(), false, 'already paused');
    f.player.stop();
    assert.equal(f.video.src, '', 'stop clears the picture');
});

test('mse hold: the picture stops on its frame while the stream goes on arriving; resume plays on from it', () => {
    const f = started(0, 30, 29.5);
    f.video.paused = false;
    f.video.pause = function () { this.paused = true; };
    const plays = f.video.plays;
    assert.equal(f.player.hold(), true);
    assert.equal(f.video.paused, true, 'the video pauses');
    assert.equal(f.sockets[0].closed, false, 'the socket stays open');
    const appended = f.sb.appended.length;
    f.sockets[0].onmessage({ data: new ArrayBuffer(1) });
    f.sb.finish();
    assert.ok(f.sb.appended.length > appended, 'media still kept');
    assert.equal(f.video.plays, plays, 'its first media does not start a held picture');
    f.video.currentTime = 29.5;
    assert.equal(f.player.status().live, false, 'behind live from now on');
    assert.equal(f.player.resume(), true);
    assert.equal(f.video.plays, plays + 1, 'plays again');
    assert.equal(f.video.currentTime, 29.5, 'from the frame it held');
    f.player.hold();
    f.player.unmute(); // a key after a muted start
    assert.equal(f.video.plays, plays + 1, 'unmuting does not play a held picture');
    f.player.stop();
    assert.equal(f.player.hold(), false, 'nothing playing: nothing to hold');
    assert.equal(f.player.resume(), false);
});

test('mse pause with nothing playing does nothing', () => {
    const f = fakes();
    assert.equal(f.player.pause(), false);
});

test('player pauseStream pauses the MSE stream only while MSE plays', () => {
    const log = [];
    const mse = { play: () => log.push('mse.play'), stop: () => {}, pause: () => { log.push('mse.pause'); return true; } };
    const av = { play: () => {}, stop: () => {} };
    const p = Player.create(mse, av, av);
    assert.equal(p.pauseStream(), false, 'nothing playing');
    p.play({ kind: 'stream', url: '', mse: 'wss://g/vod_2_0' });
    assert.equal(p.pauseStream(), true);
    assert.deepEqual(log, ['mse.play', 'mse.pause']);
    p.play({ kind: 'stream', url: 'http://s' });
    assert.equal(p.pauseStream(), false, 'not on AVPlay');
});

test('player holdStream / resumeStream hold and resume the MSE picture only while MSE plays', () => {
    const log = [];
    const mse = { play: () => log.push('mse.play'), stop: () => {}, hold: () => { log.push('mse.hold'); return true; },
        resume: () => { log.push('mse.resume'); return true; } };
    const av = { play: () => {}, stop: () => {} };
    const p = Player.create(mse, av, av);
    assert.equal(p.holdStream(), false, 'nothing playing');
    assert.equal(p.resumeStream(), false);
    p.play({ kind: 'stream', url: '', mse: 'wss://g/vod_2_0' });
    assert.equal(p.holdStream(), true);
    assert.equal(p.resumeStream(), true);
    assert.deepEqual(log, ['mse.play', 'mse.hold', 'mse.resume']);
    p.play({ kind: 'stream', url: 'http://s' });
    assert.equal(p.holdStream(), false, 'not on AVPlay');
});

test('mse status: how much media played since the session\'s first frame', () => {
    const f = started(10, 13, 12);
    frame(f);
    f.sb.finish();
    assert.equal(f.player.status().played, 2, 'from the first media kept (10 s), the picture is at 12 s');
    f.video.buffered = { length: 1, start: () => 25, end: () => 60 }; // old media trimmed
    f.video.currentTime = 55;
    assert.equal(f.player.status().played, 45, 'counted from the first media, not from what is kept now');
    f.player.play('wss://y'); // a new session starts over
    f.video.buffered = { length: 0, start: () => 0, end: () => 0 }; // load() emptied the video
    assert.equal(f.player.status(), null, 'no media yet: nothing to tell');
    f.sources[1].open();
    f.sockets[1].onmessage(msg({ type: 'mse', value: 'video/mp4' }));
    f.video.buffered = { length: 1, start: () => 100, end: () => 104 };
    f.video.currentTime = 100;
    f.sockets[1].onmessage({ data: new ArrayBuffer(1) });
    f.video.currentTime = 101;
    assert.equal(f.player.status().played, 1, 'from its own first media');
});

test('live, once a minute, the player reports what it and the TV did on their own', () => {
    const f = started(0, 1, 0.5);
    const lines = [];
    f.player.onTrace = (line) => lines.push(line);
    frame(f);
    f.sb.finish();
    f.video.listeners.waiting(); // the TV waits for media
    f.video.currentTime = -20; // a long stall: a jump
    f.video.buffered = { length: 1, start: () => -30, end: () => 1 };
    burst(f, 30000, 0.2);
    assert.deepEqual(lines, [], 'not before a minute');
    burst(f, 30000, 0.2);
    assert.equal(lines.length, 1);
    assert.match(lines[0], /^live: jumps=1 rate changes=0 waits=1 seeks=0 behind=[0-9.]+ s reserve=[0-9.]+ s$/);
    burst(f, 61000, 0.2); // a quiet minute: nothing to say
    assert.equal(lines.length, 1);
});

test('live on a channel in blocks: Left rewinds 10 s and Right never goes back in time', () => {
    const f = started(-30, 6.7, 6.2); // half a minute kept to rewind into
    frame(f);
    f.sb.finish();
    burst(f, 6700, 6.7); // 6.7 s blocks: the reserve is ~10.7 s
    f.video.currentTime = 10.4; // live, 3 s behind the edge (13.4)
    let st = plain(f.player.seekBy(10));
    assert.equal(f.video.currentTime, 10.4, 'Right at live: stays, never back');
    assert.equal(st.live, true);
    st = plain(f.player.seekBy(-10));
    assert.ok(Math.abs(f.video.currentTime - 0.4) < 1e-9, 'Left: 10 s back, at ' + f.video.currentTime);
    assert.equal(st.live, false);
    st = plain(f.player.seekBy(10)); // forward again: back to live, at the reserve
    assert.ok(f.video.currentTime > 0.4, 'forward, at ' + f.video.currentTime);
    assert.ok(Math.abs(f.video.buffered.end() - f.video.currentTime - 10.72) < 0.01, 'the reserve behind the edge');
    assert.equal(st.live, true);
});

test('the first seconds of a channel, before its rhythm is known: no speed change', () => {
    const f = started(0, 6.7, 0); // the first block: 6.7 s ahead, no gap seen yet
    frame(f);
    f.sb.finish();
    assert.equal(f.video.playbackRate, 1, 'the first block alone does not look like a camera');
    f.video.currentTime = 1;
    burst(f, 300, 0.1);
    assert.equal(f.video.playbackRate, 1);
});

test('a camera, after its first 20 s, still catches up by playing faster', () => {
    const f = started(0, 1, 0.5, { camera: true });
    frame(f);
    f.sb.finish();
    for (let i = 0; i < 100; i++) {
        f.video.currentTime += 0.2;
        burst(f, 200, 0.2); // 20 s of media arriving all the time
    }
    f.video.currentTime -= 3; // a stall: 3.5 s behind
    burst(f, 200, 0.2);
    assert.equal(f.video.playbackRate, 1.1);
});

test('avplay keeps the picture\'s shape (letterbox): a 2.4:1 4K film is not stretched to 16:9', () => {
    const av = fakeAvplay();
    av.setDisplayMethod = (m) => av.calls.push('method ' + m);
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.playFile('http://h/007.mkv', 0);
    assert.ok(av.calls.includes('method PLAYER_DISPLAY_MODE_LETTER_BOX'), av.calls.join(', '));
    assert.ok(av.calls.indexOf('method PLAYER_DISPLAY_MODE_LETTER_BOX') > av.calls.indexOf('rect 0 0 1920 1080'), 'after the rect');
});

test('avplay without setDisplayMethod (older TVs) still plays', () => {
    const av = fakeAvplay();
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.play('http://iptv/1.ts');
    assert.ok(av.calls.includes('prepareAsync'));
});

test('avplay pause: the state the player reports decides, even when pause() complains', () => {
    const av = fakeAvplay();
    let state = 'PLAYING';
    av.getState = () => state;
    av.pause = () => { state = 'PAUSED'; throw new Error('InvalidStateError'); }; // paused, but it threw
    av.play = () => { state = 'PLAYING'; };
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    assert.equal(p.togglePause(), true, 'it is paused: say so');
    assert.equal(p.togglePause(), false);
    av.pause = () => { throw new Error('refused'); }; // did not pause
    assert.equal(p.togglePause(), false);
});

// A picture that does not move while media arrives (CNN Brasil 4K, 2026-12-10: 168 jumps a
// minute, the seeks never taking): the channel is out, said once.
test('a picture that never moves (jump after jump) is reported as stalled, once', () => {
    const f = started(0, 20, 2);
    f.clock.t += 10000; // past the start (its first seeks)
    const errors = [];
    f.player.onError = (e) => errors.push(e);
    Object.defineProperty(f.video, 'currentTime', { get: () => 2, set: () => {} }); // seeks do not take
    for (let i = 0; i < 12; i++) {
        f.clock.t += 400;
        frame(f);
        f.sb.finish();
    }
    assert.deepEqual(errors, ['stalled: the picture does not move']);
});

test('a few jumps after hiccups are not a stall', () => {
    const f = started(0, 20, 2);
    const errors = [];
    f.player.onError = (e) => errors.push(e);
    let t = 2;
    Object.defineProperty(f.video, 'currentTime', { get: () => t, set: (v) => { t = v; } });
    for (let i = 0; i < 9; i++) { // 9 jumps in 20 s: under the line
        f.clock.t += 2000;
        t -= 7; // fell far behind again (a long stall each time)
        frame(f);
        f.sb.finish();
    }
    assert.deepEqual(errors, []);
});

// 2026-12-10: CNN INTERNACIONAL (HD) "stalled" 5 s after tuning: while a stream starts, every
// append jumps again until the first seek is done. That is not a frozen picture.
test('jumps while a stream starts (its first 10 s) are not a stall', () => {
    const f = started(0, 20, 2);
    const errors = [];
    f.player.onError = (e) => errors.push(e);
    Object.defineProperty(f.video, 'currentTime', { get: () => 2, set: () => {} });
    for (let i = 0; i < 20; i++) { // 20 jumps in its first 8 s
        f.clock.t += 400;
        frame(f);
        f.sb.finish();
    }
    assert.deepEqual(errors, []);
    for (let i = 0; i < 12; i++) { // still not moving after that: a stall
        f.clock.t += 400;
        frame(f);
        f.sb.finish();
    }
    assert.deepEqual(errors, ['stalled: the picture does not move']);
});

// --- A start point that did not take (2026-12-14: resumed movies started from 0) ---

// stubbornVideo(ignored): a file video that drops its first `ignored` jumps (the TV's player
// not ready for them yet).
function stubbornVideo(ignored) {
    const v = fakeFileVideo();
    let at = 0;
    v.sets = 0;
    Object.defineProperty(v, 'currentTime', {
        get: () => at,
        set: (x) => { v.sets++; if (v.sets > ignored) at = x; }
    });
    return v;
}

test('video element: a start point the TV dropped is set again when it can play, then left alone', () => {
    const v = stubbornVideo(1);
    const p = HtmlPlayer.create(v, () => 0);
    p.playFile('/f/1.mp4', 2470);
    v.duration = 6000;
    v.fire('loadedmetadata');
    assert.equal(v.currentTime, 0, 'dropped');
    v.fire('canplay');
    assert.equal(v.currentTime, 2470, 'set again');
    const sets = v.sets;
    v.fire('playing');
    v.fire('canplay');
    assert.equal(v.sets, sets, 'there: no more jumps');
});

test('video element: a start point that never takes is tried a few times, not forever', () => {
    const v = stubbornVideo(1000);
    const p = HtmlPlayer.create(v, () => 0);
    p.playFile('/f/1.mp4', 2470);
    v.duration = 6000;
    v.fire('loadedmetadata');
    for (let i = 0; i < 10; i++) {
        v.fire('canplay');
        v.fire('playing');
    }
    assert.ok(v.sets <= 4, 'at most a few tries: ' + v.sets);
});

test('video element: a file from the start is never moved', () => {
    const v = stubbornVideo(0);
    const p = HtmlPlayer.create(v, () => 0);
    p.playFile('/f/1.mp4', 0);
    v.fire('loadedmetadata');
    v.fire('canplay');
    assert.equal(v.sets, 0);
});

test('avplay: a start point the seek refused before playing is asked again once it plays', () => {
    const av = fakeFileAvplay();
    let refused = 0;
    av.seekTo = (ms, ok, fail) => {
        av.calls.push('seekTo ' + ms);
        if (!refused++) { if (fail) fail(); return; }
        av.time = ms;
        if (ok) ok();
    };
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.playFile('http://h/movie/1.mp4', 2470);
    av.ok();
    assert.deepEqual(av.calls.slice(-3), ['seekTo 2470000', 'play', 'seekTo 2470000'], 'plays, then tries again');
    assert.equal(p.position(), 2470);
});

test('avplay: a seek that throws before playing is asked again once it plays', () => {
    const av = fakeFileAvplay();
    let thrown = 0;
    av.seekTo = (ms, ok) => {
        av.calls.push('seekTo ' + ms);
        if (!thrown++) throw new Error('not now');
        av.time = ms;
        if (ok) ok();
    };
    const p = AvPlayer.create(av, { width: 1920, height: 1080 });
    p.playFile('http://h/movie/1.mp4', 2470);
    av.ok();
    assert.deepEqual(av.calls.slice(-3), ['seekTo 2470000', 'play', 'seekTo 2470000']);
});

// --- The engine table (platform.engines): Android plays everything native ------------

function fakeEngine(name, log) {
    const e = { name, onError: null, onStarted: null };
    for (const m of ['play', 'playFile', 'stop', 'seekBy', 'status', 'pause', 'hold', 'resume', 'togglePause']) {
        e[m] = (...a) => { log.push([name, m, ...a]); return m === 'status' ? { live: true, behind: 0, max: 30, played: 1 } : m === 'seekBy' ? { live: false } : true; };
    }
    e.position = () => 12;
    e.duration = () => 100;
    e.stats = () => ({ video: name });
    return e;
}
const ANDROID = { camera: 'native', channel: 'native', sharedFile: 'native', file: 'native', fallback: 'mse' };

function androidEngines() {
    const log = [];
    const mse = fakeEngine('mse', log);
    const av = fakeEngine('av', log);
    const native = fakeEngine('native', log);
    return { log, native, p: Player.create(mse, av, native, { native, policy: ANDROID }) };
}

test('the Android table plays cameras, channels, shared movies and files natively', () => {
    const { log, p } = androidEngines();
    p.play({ kind: 'camera', url: 'wss://s/api/ws?src=cam01&token=t' });
    assert.equal(p.engine(), 'native');
    p.play({ kind: 'stream', url: 'http://iptv/1.ts', mse: 'wss://s/api/ws?src=tvlive_ch_1&token=t' });
    assert.equal(p.engine(), 'native');
    p.play({ kind: 'stream', url: '', mse: 'wss://s/api/ws?src=tvlive_vod_m1_0&token=t' }); // a shared movie
    p.playFile({ url: 'http://iptv/movie.mkv', proxy: '/p' }, 30);
    assert.equal(p.engine(), 'file');
    const plays = log.filter((l) => l[1] === 'play' || l[1] === 'playFile').map((l) => l[1] === 'play' ? l.slice(0, 3) : l.slice(0, 4));
    assert.deepEqual(plays, [
        ['native', 'play', 'wss://s/api/ws?src=cam01&token=t'],
        ['native', 'play', 'wss://s/api/ws?src=tvlive_ch_1&token=t'],
        ['native', 'play', 'wss://s/api/ws?src=tvlive_vod_m1_0&token=t'],
        ['native', 'playFile', 'http://iptv/movie.mkv', 30]
    ]);
});

test('Android: live control goes to the native engine (rewind, status, hold, pause)', () => {
    const { log, p } = androidEngines();
    p.play({ kind: 'stream', url: 'http://iptv/1.ts', mse: 'wss://s/api/ws?src=tvlive_ch_1&token=t' });
    assert.equal(p.canSeek(), true);
    assert.deepEqual(plain(p.status()), { live: true, behind: 0, max: 30, played: 1 });
    p.seekBy(-10);
    assert.equal(p.holdStream(), true);
    assert.equal(p.resumeStream(), true);
    assert.equal(p.pauseStream(), true);
    assert.deepEqual(log.filter((l) => l[0] === 'native' && l[1] !== 'play').map((l) => l[1]), ['status', 'seekBy', 'hold', 'resume', 'pause']);
    assert.deepEqual(plain(p.stats()), { video: 'native' });
});

test('Android: a native live start that fails falls back to MSE; after the first frame it does not', () => {
    const { log, p } = androidEngines();
    p.play({ kind: 'stream', url: 'http://iptv/1.ts', mse: 'wss://s/api/ws?src=tvlive_ch_1&token=t' });
    assert.equal(p.fallback(), true);
    assert.equal(p.engine(), 'mse');
    assert.deepEqual(log.filter((l) => l[1] === 'play').map((l) => l[0] + ' ' + l[2]),
        ['native wss://s/api/ws?src=tvlive_ch_1&token=t', 'mse wss://s/api/ws?src=tvlive_ch_1&token=t']);
    p.play({ kind: 'camera', url: 'wss://s/api/ws?src=cam01&token=t' });
    p.started();
    assert.equal(p.fallback(), false, 'started: the error is the app\'s to tell');
    assert.equal(p.engine(), 'native');
});

test('Android: a camera failing natively falls back to MSE too', () => {
    const { p } = androidEngines();
    p.play({ kind: 'camera', url: 'wss://s/api/ws?src=cam01&token=t' });
    assert.equal(p.fallback(), true);
    assert.equal(p.engine(), 'mse');
});

// 2026-12-23: Samsungs logged up to 34 speed changes a minute on channels (a reserve of
// 1.5-1.7 s looked like a camera's, and 1.1x flipped on and off around one threshold).

test('a channel never changes speed, even with a camera-like reserve: a stall waits, a long one jumps', () => {
    const f = started(0, 4, 3.5, { camera: false });
    frame(f);
    f.sb.finish();
    let rates = 0;
    let rate = 1;
    Object.defineProperty(f.video, 'playbackRate', { get: () => rate, set: (v) => { rates++; rate = v; } });
    for (let i = 0; i < 21; i++) {
        f.video.currentTime += 1;
        burst(f, 1000, 1); // ~1 s apart for 21 s: the reserve of a camera (1.6 s)
    }
    f.video.currentTime = 21.5; // 3.5 s behind (a stall)
    frame(f);
    f.sb.finish();
    assert.equal(rates, 0, 'no speed change');
    assert.equal(f.video.currentTime, 21.5, 'no jump either: the delay is its reserve now');
});

test('a camera catching up changes speed twice per drift, not at every append', () => {
    const f = started(0, 4, 3.5, { camera: true });
    frame(f);
    f.sb.finish();
    for (let i = 0; i < 21; i++) {
        f.video.currentTime += 1;
        burst(f, 1000, 1); // reserve 1.6 s
    }
    f.video.currentTime -= 3; // a stall: 3.5 s behind
    let changes = 0;
    let rate = f.video.playbackRate;
    Object.defineProperty(f.video, 'playbackRate', { get: () => rate, set: (v) => { if (v !== rate) changes++; rate = v; } });
    // Media in uneven pieces (0.5 s, then 0.1 s) while the picture plays at its speed: the
    // distance to live wobbles by ±0.2 s as it closes in.
    for (let i = 0; i < 300; i++) {
        const piece = i % 2 ? 0.1 : 0.5;
        f.video.currentTime += piece * rate;
        burst(f, piece * 1000, piece);
    }
    const behind = f.video.buffered.end() - f.video.currentTime;
    assert.ok(behind < 1.6 + 0.5, 'caught up: ' + behind.toFixed(2) + ' s behind');
    assert.equal(rate, 1);
    assert.equal(changes, 2, 'one 1.1x and one 1x, not one per wobble');
});

test('the router tells the MSE player whether it plays a camera or a channel', () => {
    const calls = [];
    const mse = { play: (u, o) => calls.push([u, JSON.parse(JSON.stringify(o || null))]), stop() {} };
    const av = { play() {}, stop() {} };
    const p = Player.create(mse, av, av);
    p.play({ kind: 'camera', url: 'wss://s/api/ws?src=cam01&token=t' });
    p.play({ kind: 'stream', url: 'http://iptv/1.ts', mse: 'wss://s/api/ws?src=tvlive_ch_1&token=t' });
    assert.deepEqual(calls, [['wss://s/api/ws?src=cam01&token=t', { camera: true }], ['wss://s/api/ws?src=tvlive_ch_1&token=t', { camera: false }]]);
});
