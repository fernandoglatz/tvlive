/* go2rtc MSE over WebSocket (fMP4) into a <video>, for cameras and for channels played
 * through go2rtc; keeps the last minutes to rewind into. ES5.
 * Protocol: send {"type":"mse","value":"<codecs>"}; go2rtc answers
 * {"type":"mse","value":"<mime>"} and then streams binary fMP4 segments. */
(function (root) {
    'use strict';

    var LIVE_GAP_S = 3;      // a rewind target this close to the edge counts as live
    // Live, the picture stays about one burst behind the newest media: go2rtc may send a
    // channel a few seconds at a time, and chasing the very edge would jump at every burst
    // (each jump stalls the decoder until a keyframe).
    var LAG_MARGIN_S = 0.5;  // ... plus this (media arriving all the time: cameras)
    // ... or, for a channel sent in blocks, this share of the longest gap: a block arriving
    // later than any seen lately must still find video left to play (HBO 2, 2026-12-09:
    // blocks 4-7 s apart, ±3 s; a 0.5 s reserve ran dry at live, not 10 s behind).
    var LAG_SHARE = 0.6;
    var MAX_LAG_S = 15;      // ... but never more than this
    var STEADY_LAG_S = 2;    // a reserve up to this: media arriving all the time (cameras)
    var RHYTHM_MS = 20000;   // ... known only after watching the media arrive this long
    var TRACE_MS = 60000;    // live, report what the player did once a minute
    var BURST_GAP_MS = 500;  // appends closer than this belong to one burst
    // The lag follows the longest gap of the last two minutes: IPTV sends ~1 s bursts with
    // a ~2 s hole now and then, and forgetting a hole after a few bursts let the next one
    // drain the buffer (a stutter).
    var GAP_MEMORY_MS = 120000;
    var CATCHUP_S = 1.5;     // a camera further behind than the lag by this: play faster...
    var CATCHUP_RATE = 1.1;
    var CATCHUP_DONE_S = 0.25; // ... until this close to it (one switch each way per drift;
    // one threshold both ways flipped the speed at every uneven piece of media: 34 changes a
    // minute on a Samsung, 2026-12-23)
    var JUMP_S = 6;          // further behind than the lag by this (a long stall): jump
    // STALL_JUMPS jumps within STALL_MS: the picture does not move while media arrives (the
    // decoder stuck; CNN Brasil 4K, 2026-12-10: 168 jumps a minute): reported as an error,
    // so the app can play another quality of the channel.
    var STALL_JUMPS = 10;
    var STALL_MS = 20000;
    var STALL_GRACE_MS = 10000; // a stream's first seconds jump until its first seek is done: not counted
    var MAX_BACK_S = 300;    // keep this much behind the live edge, to rewind into
    var MIN_BACK_S = 30;     // ... shrunk on QuotaExceededError, but never below this
    var TRIM_STEP_S = 10;    // trim in steps of at least this much
    var PLAYHEAD_KEEP_S = 2; // never trim this close behind the playhead
    var HOLD_END_S = 1;      // holding: back to live when this close to the end of what was kept

    var CODEC_NAMES = { hvc1: 'HEVC', hev1: 'HEVC', avc1: 'H.264', avc3: 'H.264', mp4a: 'AAC', opus: 'Opus', flac: 'FLAC' };
    var AUDIO = { mp4a: true, opus: true, flac: true };

    // codecsOf(mime): {video, audio} names from a 'video/mp4; codecs="hvc1...,mp4a..."' string.
    function codecsOf(mime) {
        var out = { video: null, audio: null };
        var m = /codecs="([^"]+)"/.exec(mime || '');
        if (!m) {
            return out;
        }
        var list = m[1].split(',');
        for (var i = 0; i < list.length; i++) {
            var tag = list[i].replace(/^\s+/, '').split('.')[0];
            var name = CODEC_NAMES[tag] || tag;
            if (AUDIO[tag]) {
                out.audio = out.audio || name;
            } else {
                out.video = out.video || name;
            }
        }
        return out;
    }

    // create(video, WebSocketCtor, MediaSourceCtor, codecs, attach, now): attach(video, ms)
    // puts the media source on the video (a blob URL; srcObject for iPhone's
    // ManagedMediaSource). onMuted() is called when playback had to start muted (sound
    // refused until the person interacts); unmute() then brings the sound back.
    function create(video, WebSocketCtor, MediaSourceCtor, codecs, attach, now) {
        now = now || function () { return new Date().getTime(); };
        var session = null;
        var self = { onError: null, onStarted: null, onMuted: null };

        // The first frame of a session is on screen: tell the app once per session.
        if (typeof video.addEventListener === 'function') {
            // For the trace: the TV waiting for media, and seeks (its own or ours), live.
            video.addEventListener('waiting', function () {
                if (session && !session.stopped && !session.shifted) {
                    note(session, 'waits');
                }
            });
            video.addEventListener('seeking', function () {
                if (session && !session.stopped && !session.shifted) {
                    note(session, 'seeks');
                }
            });
            video.addEventListener('playing', function () {
                var s = session;
                if (s && !s.stopped && !s.announced) {
                    s.announced = true;
                    if (typeof self.onStarted === 'function') {
                        self.onStarted();
                    }
                }
            });
        }

        function report(s, error) {
            if (s === session && !s.stopped && typeof self.onError === 'function') {
                self.onError(error);
            }
        }

        function range() {
            var b = video.buffered;
            if (!b || !b.length) {
                return null;
            }
            return { start: b.start(0), end: b.end(b.length - 1) };
        }

        // Keeps the newest maxBack seconds (the rewind window); live, it also stays at
        // the live edge. Rewound (shifted), playback goes on from where it was put.
        function pump(s) {
            var sb = s.sb;
            if (s.stopped || !sb || sb.updating) {
                return;
            }
            var r = range();
            // Back to live after holding: what was kept goes, since the new media does not
            // continue it (a gap the picture would stop at).
            if (s.purge) {
                s.purge = false;
                s.gaps = [];
                s.grewAt = null;
                s.lastEnd = null;
                if (r) {
                    sb.remove(r.start, r.end);
                    return; // updateend pumps again
                }
            }
            if (r) {
                noteGrowth(s, r);
                if (s.origin === null) {
                    s.origin = r.start; // the session's first media: where "played" counts from
                }
            }
            // Holding (rewound with the memory full): new media is dropped while the kept
            // media plays; when it runs out, back to live.
            if (s.holding) {
                s.queue = [];
                if (!r || r.end - video.currentTime <= HOLD_END_S) {
                    s.holding = false;
                    s.shifted = false;
                    s.purge = true;
                    pump(s);
                }
                return;
            }
            if (r) {
                if (!s.shifted) {
                    followLive(s, r);
                    reportTrace(s, r);
                } else if (video.currentTime < r.start) {
                    video.currentTime = r.start + 0.5; // its media was trimmed: catch up
                }
                var cut = Math.min(r.end - s.maxBack, video.currentTime - PLAYHEAD_KEEP_S);
                if (cut - r.start >= TRIM_STEP_S) {
                    sb.remove(r.start, cut);
                    return; // updateend pumps again
                }
            }
            if (s.queue.length) {
                var chunk = s.queue.shift();
                try {
                    sb.appendBuffer(chunk);
                } catch (e) {
                    var full = e && (e.name === 'QuotaExceededError' || e.code === 22);
                    if (full && makeRoom(s, chunk, r)) {
                        return;
                    }
                    if (full && s.shifted) {
                        // Rewound to the oldest media: nothing behind the picture can go.
                        // Keep playing what was kept rather than fail and lose it.
                        s.holding = true;
                        s.queue = [];
                        return;
                    }
                    report(s, 'append failed: ' + (e && (e.name || '') + ' ' + (e.message || '')));
                }
            }
        }

        // noteGrowth: how long the media takes to arrive, burst to burst (wall clock).
        function noteGrowth(s, r) {
            if (s.lastEnd !== null && r.end <= s.lastEnd) {
                return;
            }
            var t = now();
            if (s.grewAt !== null && t - s.grewAt > BURST_GAP_MS) {
                s.gaps.push({ at: t, gap: (t - s.grewAt) / 1000 });
            }
            while (s.gaps.length && t - s.gaps[0].at > GAP_MEMORY_MS) {
                s.gaps.shift();
            }
            s.grewAt = t;
            s.lastEnd = r.end;
        }

        // liveLag: how far behind the newest media the live picture stays.
        function liveLag(s) {
            var gap = 0;
            for (var i = 0; i < s.gaps.length; i++) {
                gap = Math.max(gap, s.gaps[i].gap);
            }
            return Math.min(MAX_LAG_S, gap + Math.max(LAG_MARGIN_S, gap * LAG_SHARE));
        }

        function setRate(s, rate) {
            if (video.playbackRate !== rate) {
                note(s, 'rates');
                try { video.playbackRate = rate; } catch (e) { /* fixed rate on this TV */ }
            }
        }

        function newTrace() {
            return { jumps: 0, rates: 0, waits: 0, seeks: 0 };
        }

        // Live: stay about one burst behind the edge; far behind (a long stall), jump. A
        // camera (media arriving all the time) catches up a little behind by playing faster;
        // a channel never changes speed or pauses on its own, whatever its rhythm: older
        // Samsungs answer each change by decoding again from the last keyframe (the picture
        // runs back and forward, 2026-12-09), and IPTV with a short reserve looked like a
        // camera (2026-12-23). There a late block makes the picture wait once, and that wait
        // is the reserve the next late block finds.
        function followLive(s, r) {
            var lag = liveLag(s);
            var behind = r.end - video.currentTime;
            if (behind > lag + JUMP_S) {
                video.currentTime = Math.max(r.start, r.end - lag);
                note(s, 'jumps');
                setRate(s, 1);
                stallCheck(s);
                return;
            }
            // Only once the channel's rhythm is known: before its second block arrives a
            // channel sent in blocks looks like a camera (2026-12-09: two speed changes in
            // HBO's first seconds).
            if (s.bornAt === null) {
                s.bornAt = now();
            }
            var steady = s.camera && lag <= STEADY_LAG_S && now() - s.bornAt >= RHYTHM_MS;
            if (!steady || behind <= lag + CATCHUP_DONE_S) {
                setRate(s, 1);
            } else if (behind > lag + CATCHUP_S) {
                setRate(s, CATCHUP_RATE);
            } // in between: the speed it has (catching up, or not yet needing to)
        }

        // stallCheck(s): one more jump; too many of them in a row of STALL_MS is a stall
        // (reported once per session).
        function stallCheck(s) {
            var t = now();
            if (t - s.openedAt < STALL_GRACE_MS) {
                return;
            }
            s.jumpTimes = (s.jumpTimes || []).filter(function (at) { return t - at < STALL_MS; });
            s.jumpTimes.push(t);
            if (s.jumpTimes.length >= STALL_JUMPS && !s.stallSaid) {
                s.stallSaid = true;
                report(s, 'stalled: the picture does not move');
            }
        }

        // note(s, what): counts what the player did on its own, for the trace.
        function note(s, what) {
            if (s && s.trace) {
                s.trace[what]++;
            }
        }

        // reportTrace(s): once a minute, live, what the player did on its own (jumps, speed
        // changes) and what the TV did (waits for media, seeks), when anything happened.
        function reportTrace(s, r) {
            var t = now();
            if (s.traceAt === null) {
                s.traceAt = t;
                return;
            }
            if (t - s.traceAt < TRACE_MS) {
                return;
            }
            var c = s.trace;
            if ((c.jumps || c.rates || c.waits || c.seeks) && typeof self.onTrace === 'function') {
                self.onTrace('live: jumps=' + c.jumps + ' rate changes=' + c.rates + ' waits=' + c.waits +
                    ' seeks=' + c.seeks + ' behind=' + (r.end - video.currentTime).toFixed(1) +
                    ' s reserve=' + liveLag(s).toFixed(1) + ' s');
            }
            s.traceAt = t;
            s.trace = newTrace();
        }

        // The TV ran out of buffer memory: keep less to rewind into and drop the oldest
        // media, then try the chunk again. False when nothing can be dropped.
        function makeRoom(s, chunk, r) {
            if (!r) {
                return false;
            }
            var cut = Math.min(r.start + TRIM_STEP_S * 3, video.currentTime - PLAYHEAD_KEEP_S);
            if (cut <= r.start) {
                return false;
            }
            s.maxBack = Math.max(MIN_BACK_S, Math.floor((r.end - r.start) * 0.7));
            s.queue.unshift(chunk);
            s.sb.remove(r.start, cut);
            return true;
        }

        // status(): how far behind live the picture is (0 when live), how far back it can
        // go now, and how much media played since the session's first (a movie's timeline
        // follows the picture, not the clock); null while nothing is buffered.
        function status() {
            var s = session;
            var r = range();
            if (!s || s.stopped || !r) {
                return null;
            }
            return {
                live: !s.shifted,
                behind: s.shifted ? Math.max(0, Math.round(r.end - video.currentTime)) : 0,
                max: Math.max(0, Math.floor(Math.min(r.end - r.start, s.maxBack))),
                played: Math.max(0, video.currentTime - (s.origin === null ? r.start : s.origin))
            };
        }

        // seekBy(seconds): rewind (negative) or go forward inside the kept window; close
        // enough to the live edge goes back to live. Returns status().
        function seekBy(seconds) {
            var s = session;
            var r = range();
            if (!s || s.stopped || !r) {
                return null;
            }
            var target = video.currentTime + seconds;
            var lag = liveLag(s);
            setRate(session, 1);
            // Forward into the live reserve is live again; Left always rewinds (the reserve of
            // a channel in blocks is ~10 s: "live" must not swallow a 10 s rewind), and the
            // way back to live never moves the picture back in time.
            if (seconds > 0 && target >= r.end - Math.max(LIVE_GAP_S, lag + 1)) {
                s.shifted = false;
                video.currentTime = Math.max(video.currentTime, Math.min(target, r.end - lag));
                if (s.holding) {
                    s.holding = false; // new media again, from the live edge
                    s.purge = true;
                }
            } else {
                var oldest = Math.max(r.start + 0.5, r.end - s.maxBack);
                s.shifted = true;
                video.currentTime = Math.max(oldest, target);
            }
            return status();
        }

        function createBuffer(s) {
            if (s.stopped || s.sb || !s.mime || s.ms.readyState !== 'open') {
                return;
            }
            try {
                s.sb = s.ms.addSourceBuffer(s.mime);
            } catch (e) {
                report(s, 'unsupported ' + s.mime);
                return;
            }
            s.sb.addEventListener('updateend', function () {
                if (!s.started && !s.stopped) {
                    s.started = true;
                    if (s.held) {
                        pump(s); // paused before its first frame: it stays paused
                        return;
                    }
                    var p = video.play();
                    if (p && p.catch) {
                        p.catch(function () {
                            // Play with sound refused: play muted rather than show no picture.
                            if (s.stopped || video.muted) {
                                return;
                            }
                            video.muted = true;
                            if (typeof self.onMuted === 'function') {
                                self.onMuted();
                            }
                            var retry = video.play();
                            if (retry && retry.catch) {
                                retry.catch(function () { /* surfaces as no picture */ });
                            }
                        });
                    }
                }
                pump(s);
            });
            pump(s);
        }

        function stop() {
            var s = session;
            session = null;
            if (!s) {
                return;
            }
            s.stopped = true;
            try { s.ws.close(); } catch (e) { /* already closed */ }
            if (s.ms.readyState === 'open') {
                try { s.ms.endOfStream(); } catch (e) { /* ignore */ }
            }
            video.removeAttribute('src');
            if (video.srcObject) {
                video.srcObject = null;
            }
            try { video.load(); } catch (e) { /* ignore */ }
        }

        // play(url, opts): opts.camera: media arriving all the time, which may catch up by
        // playing faster (a channel never changes speed).
        function play(url, opts) {
            stop();
            var s = { stopped: false, started: false, queue: [], sb: null, mime: null, bytes: 0,
                sample: { t: now(), bytes: 0, frames: 0 }, shifted: false, maxBack: MAX_BACK_S,
                holding: false, purge: false, gaps: [], grewAt: null, lastEnd: null, origin: null,
                trace: newTrace(), traceAt: null, bornAt: null, openedAt: now(), camera: !!(opts && opts.camera) };
            setRate(session, 1);
            session = s;
            video.muted = false; // cameras carry audio (AAC from go2rtc)

            s.ms = new MediaSourceCtor();
            s.ms.addEventListener('sourceopen', function () { createBuffer(s); });
            attach(video, s.ms);

            s.ws = new WebSocketCtor(url);
            s.ws.binaryType = 'arraybuffer';
            s.ws.onopen = function () {
                if (!s.stopped) {
                    s.ws.send(JSON.stringify({ type: 'mse', value: codecs.join(',') }));
                }
            };
            s.ws.onmessage = function (ev) {
                if (s.stopped) {
                    return;
                }
                if (typeof ev.data === 'string') {
                    var m;
                    try { m = JSON.parse(ev.data); } catch (e) { return; }
                    if (m && m.type === 'mse') {
                        s.mime = m.value;
                        createBuffer(s);
                    } else if (m && m.type === 'error') {
                        report(s, 'go2rtc: ' + m.value);
                    }
                    return;
                }
                s.bytes += ev.data.byteLength || 0;
                if (!s.holding) {
                    s.queue.push(ev.data);
                }
                pump(s);
            };
            s.ws.onclose = function (ev) { report(s, 'closed ' + (ev && ev.code)); };
            s.ws.onerror = function () { report(s, 'socket error'); };
        }

        function decodedFrames() {
            if (typeof video.getVideoPlaybackQuality === 'function') {
                return video.getVideoPlaybackQuality().totalVideoFrames;
            }
            return typeof video.webkitDecodedFrameCount === 'number' ? video.webkitDecodedFrameCount : null;
        }

        // stats(): what is playing, with fps and Mbps measured since the previous call
        // (or since the start); null while stopped.
        function stats() {
            var s = session;
            if (!s || s.stopped) {
                return null;
            }
            var c = codecsOf(s.mime);
            var t = now();
            var frames = decodedFrames();
            var dt = (t - s.sample.t) / 1000;
            var out = { video: c.video, audio: c.audio, width: video.videoWidth || null, height: video.videoHeight || null,
                fps: null, mbps: null };
            if (dt > 0) {
                out.mbps = Math.round((s.bytes - s.sample.bytes) * 8 / dt / 1e4) / 100;
                if (frames !== null && s.sample.frames !== null) {
                    out.fps = Math.round((frames - s.sample.frames) / dt * 10) / 10;
                }
            }
            s.sample = { t: t, bytes: s.bytes, frames: frames };
            return out;
        }

        self.play = play;
        self.stop = stop;
        // unmute(): sound on after a muted start (call it from a click, tap or key).
        self.unmute = function () {
            video.muted = false;
            if (session && session.held) {
                return; // held: it plays (with sound) when resumed
            }
            var p = video.play();
            if (p && p.catch) {
                p.catch(function () { /* still refused: stays as it was */ });
            }
        };
        self.stats = stats;
        self.seekBy = seekBy;
        self.status = status;
        // hold(): the picture stops on its frame while the stream goes on arriving, kept
        // behind it (never trimmed past the picture; a full buffer stops taking more):
        // resume() plays on from that very frame, behind live by the pause. True when done.
        self.hold = function () {
            var s = session;
            if (!s || s.stopped) {
                return false;
            }
            s.shifted = true; // stays behind live: not pulled back to the edge
            s.held = true;
            setRate(session, 1);
            video.pause();
            return true;
        };
        self.resume = function () {
            var s = session;
            if (!s || s.stopped) {
                return false;
            }
            s.held = false;
            var p = video.play();
            if (p && p.catch) {
                p.catch(function () { /* refused: stays on its frame */ });
            }
            return true;
        };
        // pause(): the picture stops on its frame and the stream closes. A movie through
        // go2rtc comes in real time: left open, it kept downloading (and filled the
        // buffer) while paused. To go on, play() a stream again. True when it paused.
        self.pause = function () {
            var s = session;
            if (!s || s.stopped) {
                return false;
            }
            s.stopped = true; // late media and the socket's close are ignored
            s.queue = [];
            setRate(session, 1);
            video.pause();
            try { s.ws.close(); } catch (e) { /* already closed */ }
            return true;
        };
        return self;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.MsePlayer = { create: create };
})(typeof window !== 'undefined' ? window : this);
