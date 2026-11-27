'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load } = require('./helpers');

const Probe = load(['probe.js']).TvLive.Probe;

function fakeDoc() {
    const body = { children: [], appendChild(n) { this.children.push(n); n.parentNode = this; },
        removeChild(n) { this.children = this.children.filter((c) => c !== n); } };
    return {
        body,
        createElement(tag) {
            return { tag, style: {}, children: [], appendChild(n) { this.children.push(n); n.parentNode = this; },
                removeChild(n) { this.children = this.children.filter((c) => c !== n); } };
        }
    };
}

test('the probe plays 1, then 4 tiles, reports decoded frames per tile and cleans up', () => {
    const doc = fakeDoc();
    const timers = [];
    const reports = [];
    const players = [];
    let done = 0;
    Probe.run({
        doc,
        tiles: ['wss://t/1', 'wss://t/2', 'wss://t/3', 'wss://t/4', 'wss://t/5'],
        stages: [1, 4],
        stageMs: 12000,
        setTimeout: (fn, ms) => timers.push({ fn, ms }),
        createPlayer: (video) => {
            const p = { video, url: null, stopped: false, play(u) { this.url = u; }, stop() { this.stopped = true; } };
            players.push(p);
            return p;
        },
        report: (line) => reports.push(line),
        done: () => done++
    });
    assert.equal(players.length, 1);
    assert.equal(players[0].url, 'wss://t/1');
    assert.equal(players[0].video.muted, true);
    players[0].video.getVideoPlaybackQuality = () => ({ totalVideoFrames: 120, droppedVideoFrames: 2 });
    players[0].video.videoWidth = 704;
    players[0].video.videoHeight = 480;
    timers.shift().fn();
    assert.match(reports[0], /tiles=1 .*frames=120 .*dropped=2 .*sizes=704x480/);
    assert.equal(players[0].stopped, true);
    assert.equal(players.length, 5, 'second stage: 4 more players');
    players[2].onError('socket error');
    timers.shift().fn();
    assert.match(reports[1], /tiles=4 /);
    assert.match(reports[1], /errors=.*socket error/);
    assert.ok(players.slice(1).every((p) => p.stopped));
    assert.equal(done, 1);
    assert.equal(doc.body.children.length, 0, 'probe overlay removed');
});
