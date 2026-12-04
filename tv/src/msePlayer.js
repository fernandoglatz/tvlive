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
    var LAG_MARGIN_S = 0.5;  // ... plus this
    var MAX_LAG_S = 8;       // ... but never more than this
    var BURST_GAP_MS = 500;  // appends closer than this belong to one burst
    // The lag follows the longest gap of the last two minutes: IPTV sends ~1 s bursts with
    // a ~2 s hole now and then, and forgetting a hole after a few bursts let the next one
    // drain the buffer (a stutter).
    var GAP_MEMORY_MS = 120000;
    var CATCHUP_S = 1.5;     // further behind than the lag by this: play faster
    var CATCHUP_RATE = 1.1;
    var JUMP_S = 6;          // further behind than the lag by this (a long stall): jump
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
            return Math.min(MAX_LAG_S, gap + LAG_MARGIN_S);
        }

        function setRate(rate) {
            if (video.playbackRate !== rate) {
                try { video.playbackRate = rate; } catch (e) { /* fixed rate on this TV */ }
            }
        }

        // Live: stay about one burst behind the edge; a little further behind, catch up by
        // playing faster; far behind (a long stall), jump.
        function followLive(s, r) {
            var lag = liveLag(s);
            var behind = r.end - video.currentTime;
            if (behind > lag + JUMP_S) {
                video.currentTime = Math.max(r.start, r.end - lag);
                setRate(1);
            } else {
                setRate(behind > lag + CATCHUP_S ? CATCHUP_RATE : 1);
            }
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

        // status(): how far behind live the picture is (0 when live) and how far back it
        // can go now; null while nothing is buffered.
        function status() {
            var s = session;
            var r = range();
            if (!s || s.stopped || !r) {
                return null;
            }
            return {
                live: !s.shifted,
                behind: s.shifted ? Math.max(0, Math.round(r.end - video.currentTime)) : 0,
                max: Math.max(0, Math.floor(Math.min(r.end - r.start, s.maxBack)))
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
            setRate(1);
            if (target >= r.end - Math.max(LIVE_GAP_S, lag + 1)) {
                s.shifted = false;
                video.currentTime = r.end - lag;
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

        function play(url) {
            stop();
            var s = { stopped: false, started: false, queue: [], sb: null, mime: null, bytes: 0,
                sample: { t: now(), bytes: 0, frames: 0 }, shifted: false, maxBack: MAX_BACK_S,
                holding: false, purge: false, gaps: [], grewAt: null, lastEnd: null };
            setRate(1);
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
            var p = video.play();
            if (p && p.catch) {
                p.catch(function () { /* still refused: stays as it was */ });
            }
        };
        self.stats = stats;
        self.seekBy = seekBy;
        self.status = status;
        return self;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.MsePlayer = { create: create };
})(typeof window !== 'undefined' ? window : this);
