/* Direct playback in a plain <video> (the TV's own media player behind it), for TVs
 * without Samsung's AVPlay (LG webOS). Same interface as AvPlayer: play(url), stop(),
 * stats(), onError, onStarted. ES5. */
(function (root) {
    'use strict';

    // create(video, now): video is the <video> element; now() in ms (for fps).
    function create(video, now) {
        now = now || function () { return new Date().getTime(); };
        var self = { onError: null, onStarted: null };
        var session = 0;    // bumps on every play/stop; events of an older one are ignored
        var playing = null; // {id, announced, sample}

        function frames() {
            if (typeof video.getVideoPlaybackQuality === 'function') {
                return video.getVideoPlaybackQuality().totalVideoFrames;
            }
            return typeof video.webkitDecodedFrameCount === 'number' ? video.webkitDecodedFrameCount : null;
        }

        video.addEventListener('playing', function () {
            if (playing && playing.id === session && !playing.announced) {
                playing.announced = true;
                if (typeof self.onStarted === 'function') {
                    self.onStarted();
                }
            }
        });
        video.addEventListener('error', function () {
            if (playing && playing.id === session && typeof self.onError === 'function') {
                self.onError('video error ' + (video.error && video.error.code));
            }
        });

        self.play = function (url) {
            session++;
            playing = { id: session, announced: false, sample: { t: now(), frames: 0 } };
            video.src = url;
            var p = video.play();
            if (p && p.catch) {
                p.catch(function () { /* surfaces as an error event or no picture */ });
            }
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
