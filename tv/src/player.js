/* Picks the engine per channel: cameras, and channels the server offers through go2rtc
 * (channel.mse), play with MSE, which can rewind; other channels play with AVPlay. A
 * channel that fails through go2rtc before its first frame falls back to AVPlay. A
 * platform whose table (platform.engines) names the native engine (Android) plays
 * cameras, go2rtc channels and shared movies with it, falling back to MSE. ES5. */
(function (root) {
    'use strict';

    // create(mse, av, file, opts): file plays movies and episodes (the TVs: av itself; the
    // web player: a video element; Android: the native engine); opts.proxy: files play
    // through the server (web); opts.native and opts.policy (the platform's engines table):
    // live media the table gives to 'native' plays with opts.native.
    function create(mse, av, file, opts) {
        var proxy = !!(opts && opts.proxy);
        var native = opts && opts.native || null;
        var policy = opts && opts.policy || {};
        var engine = null;   // 'mse' | 'native' | 'av' | 'file' | null
        var current = null;  // the channel playing
        var started = false; // its first frame is on screen
        var direct = {};     // channel URLs that only play with AVPlay (this session)

        function useAv(channel) {
            mse.stop();
            av.play(channel.url);
            engine = 'av';
        }

        // A file engine of its own (the web player) is stopped when a channel plays.
        function stopFile() {
            if (engine === 'file' && file && file !== av) {
                file.stop();
            }
        }

        // nativeFor(channel): the table gives this live media to the native engine.
        function nativeFor(channel) {
            var row = channel.kind === 'camera' ? 'camera' : channel.url ? 'channel' : 'sharedFile';
            return !!native && policy[row] === 'native';
        }

        // live(name): the engine playing live media now (MSE or native), else null.
        function live() {
            return engine === 'mse' ? mse : engine === 'native' ? native : null;
        }

        // useMse(addr, camera): MSE plays it; a camera may catch up by playing faster.
        function useMse(addr, camera) {
            if (native) {
                native.stop();
            }
            av.stop();
            mse.play(addr, { camera: !!camera });
            engine = 'mse';
        }

        return {
            play: function (channel) {
                stopFile();
                current = channel;
                started = false;
                var addr = channel.kind === 'camera' ? channel.url : channel.mse;
                if (addr && (channel.kind === 'camera' || !direct[channel.url]) && nativeFor(channel)) {
                    mse.stop();
                    av.stop();
                    native.play(addr, channel);
                    engine = 'native';
                } else if (channel.kind === 'camera') {
                    useMse(channel.url, true);
                } else if (channel.mse && !direct[channel.url]) {
                    useMse(channel.mse, false);
                } else {
                    useAv(channel);
                }
            },
            // playFile(info, startAt): a movie or episode ({url, proxy}) from startAt seconds.
            playFile: function (info, startAt) {
                current = null;
                started = false;
                mse.stop();
                if (file !== av) {
                    av.stop();
                }
                if (native && file !== native) {
                    native.stop();
                }
                file.playFile(proxy ? info.proxy : info.url, startAt || 0);
                engine = 'file';
            },
            // The file playing: where it is, seek, pause (null/false when none plays).
            fileStatus: function () {
                return engine === 'file' ? { position: file.position(), duration: file.duration() } : null;
            },
            fileSeekBy: function (seconds) { return engine === 'file' ? file.seekBy(seconds) : null; },
            fileTogglePause: function () { return engine === 'file' ? file.togglePause() : false; },
            stop: function () {
                stopFile();
                mse.stop();
                av.stop();
                if (native) {
                    native.stop();
                }
                engine = null;
                current = null;
            },
            // started(): the first frame is on screen (from either engine).
            started: function () { started = true; },
            // fallback(): after an MSE error. A channel that never started through go2rtc
            // plays directly from now on; true when that happened (the error is handled).
            fallback: function () {
                // Native failing before its first frame: the same stream through MSE (the
                // same go2rtc restream: no second provider connection).
                if (engine === 'native' && !started && current && policy.fallback === 'mse') {
                    useMse(current.kind === 'camera' ? current.url : current.mse, current.kind === 'camera');
                    return true;
                }
                // A shared movie (no direct address) never falls back: that would open a
                // second connection to the provider.
                if (engine !== 'mse' || started || !current || current.kind === 'camera' || !current.url) {
                    return false;
                }
                direct[current.url] = true;
                useAv(current);
                return true;
            },
            engine: function () { return engine; },
            kind: function () { return current ? current.kind : null; },
            canSeek: function () { return !!live(); },
            // status(): how far behind live the picture is (MSE or native; null otherwise).
            status: function () { var e = live(); return e && e.status ? e.status() : null; },
            // pauseStream(): the live picture stops on its frame and its stream closes (a
            // shared movie resumes by joining it again); true when it paused.
            pauseStream: function () { var e = live(); return e && e.pause ? e.pause() : false; },
            // holdStream(): the live picture stops on its frame while its stream goes on
            // arriving; resumeStream() plays on from that frame. True when done.
            holdStream: function () { var e = live(); return e && e.hold ? e.hold() : false; },
            resumeStream: function () { var e = live(); return e && e.resume ? e.resume() : false; },
            seekBy: function (seconds) { var e = live(); return e ? e.seekBy(seconds) : null; },
            stats: function () {
                if (!engine) {
                    return null;
                }
                var e = live() || (engine === 'file' ? file : av);
                return e.stats();
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Player = { create: create };
})(typeof window !== 'undefined' ? window : this);
