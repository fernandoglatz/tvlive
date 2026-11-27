/* Decoder probe: how many camera streams can this TV decode at once? Plays the tiles
 * the server lists in stages (1, 2, 4, 9 by default) in a grid of muted <video>s and
 * reports, per stage, the frames each tile decoded. Diagnostic only. ES5. */
(function (root) {
    'use strict';

    function decoded(video) {
        if (typeof video.getVideoPlaybackQuality === 'function') {
            var q = video.getVideoPlaybackQuality();
            return { frames: q.totalVideoFrames, dropped: q.droppedVideoFrames };
        }
        if (typeof video.webkitDecodedFrameCount === 'number') {
            return { frames: video.webkitDecodedFrameCount, dropped: video.webkitDroppedFrameCount || 0 };
        }
        return { frames: -1, dropped: -1 };
    }

    // run(o): o.doc, o.tiles (stream URLs), o.createPlayer(video) → MsePlayer-like,
    // o.setTimeout, o.report(line), o.done(); optional o.stages, o.stageMs.
    function run(o) {
        var stages = o.stages || [1, 2, 4, 9];
        var stageMs = o.stageMs || 12000;
        var overlay = o.doc.createElement('div');
        overlay.id = 'probe';
        o.doc.body.appendChild(overlay);
        var next = 0;

        function stage() {
            if (next >= stages.length) {
                o.doc.body.removeChild(overlay);
                o.done();
                return;
            }
            var n = Math.min(stages[next++], o.tiles.length);
            var cols = Math.ceil(Math.sqrt(n));
            var w = Math.floor(1920 / cols);
            var h = Math.floor(1080 / cols);
            var videos = [];
            var players = [];
            var errors = [];
            for (var i = 0; i < n; i++) {
                var video = o.doc.createElement('video');
                video.muted = true;
                video.style.position = 'absolute';
                video.style.width = w + 'px';
                video.style.height = h + 'px';
                video.style.left = (i % cols) * w + 'px';
                video.style.top = Math.floor(i / cols) * h + 'px';
                overlay.appendChild(video);
                var p = o.createPlayer(video);
                p.onError = (function (k) {
                    return function (e) { errors.push(k + ':' + e); };
                })(i);
                p.play(o.tiles[i]);
                videos.push(video);
                players.push(p);
            }
            o.setTimeout(function () {
                var frames = [];
                var dropped = [];
                var sizes = [];
                for (var k = 0; k < videos.length; k++) {
                    var d = decoded(videos[k]);
                    frames.push(d.frames);
                    dropped.push(d.dropped);
                    sizes.push((videos[k].videoWidth || 0) + 'x' + (videos[k].videoHeight || 0));
                    players[k].stop();
                    overlay.removeChild(videos[k]);
                }
                o.report('probe tiles=' + n + ' secs=' + stageMs / 1000 + ' frames=' + frames.join(',') +
                    ' dropped=' + dropped.join(',') + ' sizes=' + sizes.join(',') + ' errors=' + (errors.join(';') || 'none'));
                stage();
            }, stageMs);
        }
        stage();
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Probe = { run: run };
})(typeof window !== 'undefined' ? window : this);
