/* Picks the engine per channel: cameras, and channels the server offers through go2rtc
 * (channel.mse), play with MSE, which can rewind; other channels play with AVPlay. A
 * channel that fails through go2rtc before its first frame falls back to AVPlay. ES5. */
(function (root) {
    'use strict';

    // create(mse, av, file, opts): file plays movies and episodes (the TVs: av itself; the
    // web player: a video element); opts.proxy: files play through the server (web).
    function create(mse, av, file, opts) {
        var proxy = !!(opts && opts.proxy);
        var engine = null;   // 'mse' | 'av' | 'file' | null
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

        return {
            play: function (channel) {
                stopFile();
                current = channel;
                started = false;
                if (channel.kind === 'camera') {
                    av.stop();
                    mse.play(channel.url);
                    engine = 'mse';
                } else if (channel.mse && !direct[channel.url]) {
                    av.stop();
                    mse.play(channel.mse);
                    engine = 'mse';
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
                engine = null;
                current = null;
            },
            // started(): the first frame is on screen (from either engine).
            started: function () { started = true; },
            // fallback(): after an MSE error. A channel that never started through go2rtc
            // plays directly from now on; true when that happened (the error is handled).
            fallback: function () {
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
            canSeek: function () { return engine === 'mse'; },
            // status(): how far behind live the MSE picture is (null otherwise).
            status: function () { return engine === 'mse' && mse.status ? mse.status() : null; },
            // pauseStream(): the MSE picture stops on its frame and its stream closes (a
            // shared movie resumes by joining it again); true when it paused.
            pauseStream: function () { return engine === 'mse' && mse.pause ? mse.pause() : false; },
            // holdStream(): the MSE picture stops on its frame while its stream goes on
            // arriving; resumeStream() plays on from that frame. True when done.
            holdStream: function () { return engine === 'mse' && mse.hold ? mse.hold() : false; },
            resumeStream: function () { return engine === 'mse' && mse.resume ? mse.resume() : false; },
            seekBy: function (seconds) { return engine === 'mse' ? mse.seekBy(seconds) : null; },
            stats: function () {
                if (!engine) {
                    return null;
                }
                return engine === 'mse' ? mse.stats() : engine === 'file' ? file.stats() : av.stats();
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Player = { create: create };
})(typeof window !== 'undefined' ? window : this);
