/* The Android app's native player (ExoPlayer on a video layer under the page), driven
 * through its bridge: TvLiveAndroid.player(json) takes commands, and the app answers by
 * calling TvLiveNative.event(json). Live media (cameras, go2rtc channels, shared movies)
 * comes through tvlive's RTSP tunnel with the app's own rewind buffer; files play from
 * their address. The getters answer from the last status the app pushed (every second
 * while playing, and after each command). ES5. */
(function (root) {
    'use strict';

    var LIVE_GAP_S = 3; // a rewind target this close to live counts as live (as msePlayer)

    // create(bridge, root): bridge = TvLiveAndroid; root gets TvLiveNative (the events).
    function create(bridge, win) {
        var seq = 0;
        var mode = null;    // 'live' | 'file' | null
        var last = null;    // the last status pushed for the current play
        var paused = false; // a file paused by togglePause
        var self = { onError: null, onStarted: null, onEnded: null, onTrace: null };

        function send(cmd) {
            try {
                bridge.player(JSON.stringify(cmd));
            } catch (e) { /* the app is going away */ }
        }

        function call(fn, arg) {
            if (typeof fn === 'function') {
                fn(arg);
            }
        }

        // event(json): what the app tells; events of an older play are dropped.
        function event(json) {
            var e = null;
            try { e = JSON.parse(json); } catch (x) { e = null; }
            if (!e || typeof e !== 'object' || e.seq !== seq || !mode) {
                return;
            }
            if (e.type === 'status') {
                last = e;
                paused = !!e.paused;
            } else if (e.type === 'started') {
                call(self.onStarted);
            } else if (e.type === 'error') {
                call(self.onError, String(e.message || 'native player error'));
            } else if (e.type === 'ended') {
                call(self.onEnded);
            } else if (e.type === 'trace') {
                call(self.onTrace, String(e.line || ''));
            }
        }
        win.TvLiveNative = { event: event };

        function start(m, cmd) {
            seq++;
            mode = m;
            last = null;
            paused = false;
            cmd.seq = seq;
            send(cmd);
        }

        function liveStatus() {
            if (mode !== 'live' || !last) {
                return null;
            }
            return { live: !!last.live, behind: last.behind || 0, max: last.max || 0, played: last.played || 0 };
        }

        self.play = function (addr, channel) {
            start('live', { cmd: 'live', seq: 0, url: addr, kind: channel && channel.kind || 'stream' });
        };
        self.playFile = function (url, startAt) {
            start('file', { cmd: 'file', seq: 0, url: url, at: startAt || 0 });
        };
        self.stop = function () {
            if (mode) {
                seq++; // late events of the stopped play are dropped
            }
            mode = null;
            last = null;
            send({ cmd: 'stop' });
        };
        self.position = function () { return mode === 'file' && last ? last.position || 0 : 0; };
        self.duration = function () { return mode === 'file' && last ? last.duration || 0 : 0; };
        self.status = liveStatus;

        // seekBy(seconds): files move inside their length; live moves inside what the app
        // keeps (close to live is live). Answers at once with the expected result.
        self.seekBy = function (seconds) {
            if (!mode) {
                return null;
            }
            send({ cmd: 'seek', seconds: seconds });
            if (mode === 'file') {
                var d = self.duration();
                var to = Math.max(0, self.position() + seconds);
                if (d > 0) {
                    to = Math.min(to, d - 1);
                }
                if (last) {
                    last.position = to;
                }
                return { position: to, duration: d };
            }
            var st = liveStatus();
            if (!st) {
                return null;
            }
            var behind = Math.min(st.max, Math.max(0, st.behind - seconds));
            st.live = behind <= LIVE_GAP_S;
            st.behind = st.live ? 0 : behind;
            last.live = st.live;
            last.behind = st.behind;
            return st;
        };
        // togglePause(): a file pauses or plays on; true when it is now paused.
        self.togglePause = function () {
            if (!mode) {
                return false;
            }
            send({ cmd: 'toggle' });
            paused = !paused;
            return paused;
        };
        function liveCommand(name) {
            if (mode !== 'live') {
                return false;
            }
            send({ cmd: name });
            return true;
        }
        self.hold = function () { return liveCommand('hold'); };
        self.resume = function () { return liveCommand('resume'); };
        self.pause = function () { return liveCommand('pause'); };
        self.stats = function () {
            var s = mode && last && last.stats;
            if (!s) {
                return null;
            }
            return { video: s.video || null, audio: s.audio || null, width: s.width || null, height: s.height || null,
                fps: s.fps == null ? null : s.fps, mbps: s.mbps == null ? null : s.mbps };
        };
        return self;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.NativePlayer = { create: create };
})(typeof window !== 'undefined' ? window : this);
