/* Stream player: Samsung AVPlay (webapis.avplay) for M3U URLs (HLS, MPEG-TS over HTTP). ES5. */
(function (root) {
    'use strict';

    var FOURCC = { H264: 'H.264', AVC1: 'H.264', H265: 'HEVC', HEVC: 'HEVC', HVC1: 'HEVC', MPEG2: 'MPEG-2', MP2V: 'MPEG-2',
        AAC: 'AAC', MP4A: 'AAC', AC3: 'AC-3', EAC3: 'E-AC-3', MP3: 'MP3', MPEG: 'MPEG' };

    // pick(obj, names): first value of obj whose key matches one of names, ignoring case.
    function pick(obj, names) {
        for (var k in obj) {
            if (obj.hasOwnProperty(k) && names.indexOf(k.toLowerCase()) >= 0) {
                return obj[k];
            }
        }
        return null;
    }

    function number(v) {
        var n = parseFloat(v);
        return isNaN(n) || n <= 0 ? null : n;
    }

    function codecName(fourcc) {
        if (!fourcc) {
            return null;
        }
        var key = String(fourcc).toUpperCase();
        return FOURCC[key] || key;
    }

    // create(avplay, screen, opts): screen = {width, height} of the full-screen display
    // rect; opts.bufferSeconds sets a small AVPlay buffer (default 2 s) so M3U channels
    // start quickly and stay close to live, at the cost of less cushion against hiccups.
    function create(avplay, screen, opts) {
        var current = 0; // id of the active stream; callbacks from older ones are ignored
        var active = false;
        var file = false; // a movie or episode (it ends; it can pause and seek) rather than live
        var bufferSeconds = opts && opts.bufferSeconds != null ? opts.bufferSeconds : 2;
        var self = { onError: null, onStarted: null, onEnded: null };

        function setSmallBuffer() {
            if (typeof avplay.setBufferingParam !== 'function' || bufferSeconds <= 0) {
                return;
            }
            try {
                avplay.setBufferingParam('PLAYER_BUFFER_FOR_PLAY', 'PLAYER_BUFFER_SIZE_IN_SECOND', bufferSeconds);
                avplay.setBufferingParam('PLAYER_BUFFER_FOR_RESUME', 'PLAYER_BUFFER_SIZE_IN_SECOND', bufferSeconds);
            } catch (e) { /* not supported on this model */ }
        }

        function stop() {
            current++;
            if (!active) {
                return;
            }
            active = false;
            try { avplay.stop(); } catch (e) { /* not playing yet */ }
            try { avplay.close(); } catch (e) { /* already closed */ }
        }

        function fail(id, what) {
            if (id === current && typeof self.onError === 'function') {
                self.onError(what);
            }
        }

        // open(url, startAt, isFile): plays a live stream, or a file from startAt seconds.
        function open(url, startAt, isFile) {
            stop();
            var id = current;
            active = true;
            file = isFile;
            function go() {
                if (id !== current) {
                    return;
                }
                avplay.play();
                if (typeof self.onStarted === 'function') {
                    self.onStarted();
                }
            }
            try {
                avplay.open(url);
                avplay.setDisplayRect(0, 0, screen.width, screen.height);
                // Keep the picture's shape: a film wider than 16:9 (2.4:1 4K) gets black bars
                // instead of being stretched to the screen.
                if (typeof avplay.setDisplayMethod === 'function') {
                    try {
                        avplay.setDisplayMethod('PLAYER_DISPLAY_MODE_LETTER_BOX');
                    } catch (e) { /* this TV only stretches */ }
                }
                if (!isFile) {
                    setSmallBuffer();
                }
                avplay.setListener({
                    onerror: function (e) { fail(id, 'avplay error ' + e); },
                    onstreamcompleted: function () {
                        if (!isFile) {
                            fail(id, 'stream ended');
                        } else if (id === current && typeof self.onEnded === 'function') {
                            self.onEnded();
                        }
                    }
                });
                avplay.prepareAsync(function () {
                    if (id !== current) {
                        return;
                    }
                    if (startAt > 0) {
                        // A seek refused before playing (some files, some TVs) is asked once
                        // more once it plays: never from 0 when it should continue.
                        var again = function () {
                            go();
                            if (id === current) {
                                try { avplay.seekTo(Math.floor(startAt * 1000)); } catch (e2) { /* from the start after all */ }
                            }
                        };
                        try {
                            avplay.seekTo(Math.floor(startAt * 1000), go, again);
                            return;
                        } catch (e) {
                            again();
                            return;
                        }
                    }
                    go();
                }, function (e) { fail(id, 'prepare failed ' + (e && e.name)); });
            } catch (e) {
                fail(id, 'open failed ' + e.message);
            }
        }

        function play(url) { open(url, 0, false); }

        // Files: where it is and how long it is (seconds; 0 when unknown).
        function position() {
            try { return active ? avplay.getCurrentTime() / 1000 : 0; } catch (e) { return 0; }
        }
        function duration() {
            try { return active ? avplay.getDuration() / 1000 : 0; } catch (e) { return 0; }
        }

        // stats(): codecs, size, fps and Mbps of the playing stream as AVPlay reports
        // them (measured bandwidth over the declared bitrate); null while stopped.
        function stats() {
            if (!active) {
                return null;
            }
            var out = { video: null, audio: null, width: null, height: null, fps: null, mbps: null };
            try {
                var infos = avplay.getCurrentStreamInfo() || [];
                for (var i = 0; i < infos.length; i++) {
                    var x = {};
                    try { x = JSON.parse(infos[i].extra_info || '{}'); } catch (e) { /* not JSON */ }
                    if (infos[i].type === 'VIDEO') {
                        out.video = codecName(pick(x, ['fourcc']));
                        out.width = number(pick(x, ['width']));
                        out.height = number(pick(x, ['height']));
                        out.fps = number(pick(x, ['framerate', 'fps', 'frame_rate']));
                        var bitrate = number(pick(x, ['bit_rate', 'bitrate']));
                        out.mbps = bitrate ? Math.round(bitrate / 1e4) / 100 : null;
                    } else if (infos[i].type === 'AUDIO') {
                        out.audio = codecName(pick(x, ['fourcc']));
                    }
                }
            } catch (e) { /* no stream info yet */ }
            try {
                var bw = number(avplay.getStreamingProperty('CURRENT_BANDWIDTH'));
                if (bw) {
                    out.mbps = Math.round(bw / 1e4) / 100;
                }
            } catch (e) { /* not an adaptive stream */ }
            return out;
        }

        self.play = play;
        self.stop = stop;
        self.stats = stats;
        // playFile(url, startAt): a movie or episode from startAt seconds (0: the start).
        self.playFile = function (url, startAt) { open(url, startAt || 0, true); };
        self.position = position;
        self.duration = duration;
        // seekBy(seconds): moves inside the file; {position, duration} where it lands.
        self.seekBy = function (seconds) {
            var d = duration();
            var to = Math.max(0, position() + seconds);
            if (d > 0) {
                to = Math.min(to, d - 1);
            }
            try { avplay.seekTo(Math.floor(to * 1000)); } catch (e) { /* not seekable now */ }
            return { position: to, duration: d };
        };
        // togglePause(): pauses or resumes; true when it is paused now.
        // The player's own state after the call decides: some TVs pause and still throw.
        self.togglePause = function () {
            var wasPaused = false;
            try {
                wasPaused = avplay.getState() === 'PAUSED';
                if (wasPaused) {
                    avplay.play();
                } else {
                    avplay.pause();
                }
            } catch (e) { /* the state below says what happened */ }
            try {
                return avplay.getState() === 'PAUSED';
            } catch (e2) {
                return !wasPaused;
            }
        };
        return self;
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.AvPlayer = { create: create };
})(typeof window !== 'undefined' ? window : this);
