/* Direct playback in a plain <video> (the TV's own media player behind it), for TVs
 * without Samsung's AVPlay (LG webOS). Same interface as AvPlayer: play(url), stop(),
 * stats(), onError, onStarted. ES5. */
(function (root) {
    'use strict';

    // create(video, now): video is the <video> element; now() in ms (for fps).
    function create(video, now) {
        now = now || function () { return new Date().getTime(); };
        var self = { onError: null, onStarted: null, onEnded: null };
        var session = 0;    // bumps on every play/stop; events of an older one are ignored
        var playing = null; // {id, announced, sample, startAt, tries}
        var START_TRIES = 3;     // a start point the TV keeps dropping is not chased forever
        var START_NEAR_S = 5;    // close enough to the start point: it took

        function frames() {
            if (typeof video.getVideoPlaybackQuality === 'function') {
                return video.getVideoPlaybackQuality().totalVideoFrames;
            }
            return typeof video.webkitDecodedFrameCount === 'number' ? video.webkitDecodedFrameCount : null;
        }

        // toStart(): the file is not yet where it should start: jump there (some TVs drop a
        // jump made too early, and the file would play from 0); once there, or after a few
        // tries, never again.
        function toStart() {
            if (!playing || playing.id !== session || !(playing.startAt > 0)) {
                return;
            }
            if (Math.abs((video.currentTime || 0) - playing.startAt) <= START_NEAR_S || playing.tries >= START_TRIES) {
                playing.startAt = 0;
                return;
            }
            playing.tries++;
            try { video.currentTime = playing.startAt; } catch (e) { /* not seekable yet: the next event tries again */ }
        }

        video.addEventListener('canplay', toStart);
        video.addEventListener('playing', function () {
            toStart();
            if (playing && playing.id === session && !playing.announced) {
                playing.announced = true;
                if (typeof self.onStarted === 'function') {
                    self.onStarted();
                }
            }
        });
        // A file starts where it was left once the video knows its length.
        video.addEventListener('loadedmetadata', toStart);
        video.addEventListener('ended', function () {
            if (playing && playing.id === session && typeof self.onEnded === 'function') {
                self.onEnded();
            }
        });
        video.addEventListener('error', function () {
            if (playing && playing.id === session && typeof self.onError === 'function') {
                self.onError('video error ' + (video.error && video.error.code));
            }
        });

        self.play = function (url, startAt) {
            session++;
            playing = { id: session, announced: false, sample: { t: now(), frames: 0 }, startAt: startAt || 0, tries: 0 };
            video.src = url;
            var p = video.play();
            if (p && p.catch) {
                p.catch(function () { /* surfaces as an error event or no picture */ });
            }
        };

        // Files (movies, episodes): from startAt seconds; pause, seek, position.
        self.playFile = function (url, startAt) { self.play(url, startAt); };
        self.position = function () { return playing ? video.currentTime || 0 : 0; };
        self.duration = function () {
            var d = video.duration;
            return playing && d > 0 && d !== Infinity ? d : 0;
        };
        self.seekBy = function (seconds) {
            if (playing) {
                playing.startAt = 0; // the viewer moves it: the start point no longer matters
            }
            var d = self.duration();
            var to = Math.max(0, self.position() + seconds);
            if (d > 0) {
                to = Math.min(to, d - 1);
            }
            try { video.currentTime = to; } catch (e) { /* not seekable now */ }
            return { position: to, duration: d };
        };
        self.togglePause = function () {
            if (video.paused) {
                var p = video.play();
                if (p && p.catch) {
                    p.catch(function () { /* stays paused */ });
                }
                return false;
            }
            video.pause();
            return true;
        };

        self.stop = function () {
            session++;
            playing = null;
            video.removeAttribute('src');
            try { video.load(); } catch (e) { /* ignore */ }
        };

        // stats(): size from the video, fps since the previous call; codecs and bitrate
        // are not known here.
        self.stats = function () {
            if (!playing) {
                return null;
            }
            var t = now();
            var f = frames();
            var dt = (t - playing.sample.t) / 1000;
            var fps = null;
            if (dt > 0 && f !== null && playing.sample.frames !== null) {
                fps = Math.round((f - playing.sample.frames) / dt * 10) / 10;
            }
            playing.sample = { t: t, frames: f };
            return { video: null, audio: null, width: video.videoWidth || null, height: video.videoHeight || null, fps: fps, mbps: null };
        };

        return self;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.HtmlPlayer = { create: create };
})(typeof window !== 'undefined' ? window : this);
