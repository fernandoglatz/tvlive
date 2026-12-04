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
        currentTime: 0, plays: 0, src: '', listeners: {},
        addEventListener(n, fn) { this.listeners[n] = fn; },
        buffered: { length: 0, start: () => 0, end: () => 0 },
        play() { this.plays++; return { catch() {} }; },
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
        t += 5.9; // it played in real time meanwhile
        burst(f, 100, 0.3); // a small append, then the rest of the burst
        burst(f, 5800, 5.7); // ~6 s apart: the edge moves 6 s at once
    }
    assert.equal(seeks, 0, 'no jump at every burst (each jump stalls the decoder)');
    assert.equal(f.video.playbackRate, 1);
    assert.deepEqual(plain(f.player.status()), { live: true, behind: 0, max: 28 });
});

test('live a little more than a burst behind: catches up by playing faster, not by jumping', () => {
    const f = started(0, 4, 3.5);
    frame(f);
    f.sb.finish();
    burst(f, 4000, 4); // bursts ~4 s apart: stays ~4.5 s behind
    f.video.currentTime = 1; // 7 s behind (a stall)
    frame(f);
    f.sb.finish();
    assert.equal(f.video.currentTime, 1, 'no jump');
    assert.equal(f.video.playbackRate, 1.1);
    f.video.currentTime = 4; // caught up to ~4 s behind
    frame(f);
    f.sb.finish();
    assert.equal(f.video.playbackRate, 1);
    f.video.currentTime = -10; // far behind: a jump to one burst before the edge
    f.video.buffered = { length: 1, start: () => -20, end: () => 8 };
    frame(f);
    f.sb.finish();
    assert.equal(f.video.currentTime, 3.5);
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
    assert.equal(f.video.currentTime, 14 - 5.5);
    assert.equal(f.video.playbackRate, 1);
});

// started: a session with a source buffer and `buffered` spanning [start, end].
function started(start, end, currentTime) {
    const f = fakes();
    f.player.play('wss://x');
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
    assert.deepEqual(plain(f.player.status()), { live: true, behind: 0, max: 100 });
    let st = plain(f.player.seekBy(-30));
    assert.equal(f.video.currentTime, 69.5);
    assert.deepEqual(st, { live: false, behind: 31, max: 100 });
    frame(f);
    assert.equal(f.video.currentTime, 69.5, 'rewound: no jump to the live edge');
    st = plain(f.player.seekBy(-1000));
    assert.equal(f.video.currentTime, 0.5, 'not before the oldest kept media');
    assert.equal(st.behind, 100);
    st = plain(f.player.seekBy(90));
    assert.equal(st.live, false);
    st = plain(f.player.seekBy(10));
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
    const html = require('fs').readFileSync(require('path').join(__dirname, '..', 'index.html'), 'utf8');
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
    assert.deepEqual(plain(p.seekBy(-10)), { live: false, behind: 10, max: 300 });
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
        assert.deepEqual(plain(f.player.status()), { live: false, behind: 80, max: 200 }, 'the kept media plays on');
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
    assert.equal(cushion(f), 2.5, 'still one hole (2 s) plus the margin behind');
});

test('the live cushion narrows again after two minutes without a hole', () => {
    const f = started(0, 4, 3);
    frame(f);
    f.sb.finish();
    steadyBursts(f, 2);
    f.video.currentTime += 2;
    burst(f, 2000, 2);
    steadyBursts(f, 125);
    assert.equal(cushion(f), 1.5, 'back to one ordinary burst (1 s) plus the margin');
});
