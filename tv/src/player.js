/* Picks the engine per channel: cameras, and channels the server offers through go2rtc
 * (channel.mse), play with MSE, which can rewind; other channels play with AVPlay. A
 * channel that fails through go2rtc before its first frame falls back to AVPlay. ES5. */
(function (root) {
    'use strict';

    function create(mse, av) {
        var engine = null;   // 'mse' | 'av' | null
        var current = null;  // the channel playing
        var started = false; // its first frame is on screen
        var direct = {};     // channel URLs that only play with AVPlay (this session)

        function useAv(channel) {
            mse.stop();
            av.play(channel.url);
            engine = 'av';
        }

        return {
            play: function (channel) {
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
            stop: function () {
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
                if (engine !== 'mse' || started || !current || current.kind === 'camera') {
                    return false;
                }
                direct[current.url] = true;
                useAv(current);
                return true;
            },
            engine: function () { return engine; },
            kind: function () { return current ? current.kind : null; },
            canSeek: function () { return engine === 'mse'; },
            seekBy: function (seconds) { return engine === 'mse' ? mse.seekBy(seconds) : null; },
            stats: function () {
                if (!engine) {
                    return null;
                }
                return engine === 'mse' ? mse.stats() : av.stats();
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Player = { create: create };
})(typeof window !== 'undefined' ? window : this);
