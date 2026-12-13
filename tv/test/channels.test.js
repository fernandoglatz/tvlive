'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, memoryStorage } = require('./helpers');

const W = load(['channels.js']);
const Channels = W.TvLive.Channels;
const NumberEntry = W.TvLive.NumberEntry;

const LIST = [
    { number: 1, name: 'Câmera 01', kind: 'camera', url: 'wss://x/1' },
    { number: 2, name: 'Câmera 02', kind: 'camera', url: 'wss://x/2' },
    { number: 3, name: 'News', kind: 'stream', url: 'http://x/3.ts' }
];

test('starts on the first channel without memory', () => {
    const c = Channels.create(LIST, memoryStorage());
    assert.equal(c.current().number, 1);
});

test('next and prev wrap around and are remembered', () => {
    const storage = memoryStorage();
    const c = Channels.create(LIST, storage);
    assert.equal(c.prev().number, 3);
    assert.equal(storage.getItem('tvlive.lastChannel'), '3');
    assert.equal(c.next().number, 1);
    assert.equal(c.next().number, 2);
    assert.equal(storage.getItem('tvlive.lastChannel'), '2');
});

test('restores the last channel from storage', () => {
    const c = Channels.create(LIST, memoryStorage({ 'tvlive.lastChannel': '3' }));
    assert.equal(c.current().name, 'News');
});

test('byNumber selects existing channels only', () => {
    const c = Channels.create(LIST, memoryStorage());
    assert.equal(c.byNumber(2).name, 'Câmera 02');
    assert.equal(c.byNumber(9), null);
    assert.equal(c.current().number, 2);
});

test('load keeps the current channel when its number still exists, else goes to the first', () => {
    const c = Channels.create(LIST, memoryStorage());
    c.byNumber(2);
    c.load([{ number: 1, name: 'A' }, { number: 2, name: 'B renamed' }]);
    assert.equal(c.current().name, 'B renamed');
    c.load([{ number: 1, name: 'Only' }]);
    assert.equal(c.current().name, 'Only');
});

test('empty list has no current channel and navigation returns null', () => {
    const c = Channels.create([], memoryStorage());
    assert.equal(c.current(), null);
    assert.equal(c.next(), null);
    assert.equal(c.prev(), null);
});

function fakeTimers() {
    const timers = [];
    return {
        set: (fn, ms) => { timers.push({ fn, ms, alive: true }); return timers.length - 1; },
        clear: (id) => { if (timers[id]) timers[id].alive = false; },
        fire: () => timers.filter((t) => t.alive).forEach((t) => { t.alive = false; t.fn(); }),
        timers
    };
}

test('number entry commits after three digits', () => {
    const t = fakeTimers();
    const commits = [];
    const n = NumberEntry.create((v) => commits.push(v), t.set, t.clear);
    n.press(1); n.press(0);
    assert.equal(n.pending(), '10');
    n.press(5);
    assert.deepEqual(commits, [105]);
    assert.equal(n.pending(), '');
});

test('number entry commits after the idle timeout', () => {
    const t = fakeTimers();
    const commits = [];
    const n = NumberEntry.create((v) => commits.push(v), t.set, t.clear);
    n.press(7);
    assert.equal(t.timers[0].ms, 1500);
    t.fire();
    assert.deepEqual(commits, [7]);
});

test('number entry restarts the timeout on each digit', () => {
    const t = fakeTimers();
    const commits = [];
    const n = NumberEntry.create((v) => commits.push(v), t.set, t.clear);
    n.press(1);
    n.press(2);
    assert.equal(t.timers.filter((x) => x.alive).length, 1);
    t.fire();
    assert.deepEqual(commits, [12]);
});

const GROUPED = [
    { number: 1, name: 'Câmera 01', group: 'Câmeras' },
    { number: 2, name: 'Câmera 02', group: 'Câmeras' },
    { number: 3, name: 'News', group: 'Notícias' },
    { number: 4, name: 'Kids', group: 'Infantil' },
    { number: 5, name: 'News 2', group: 'Notícias' }
];

test('groups lists group names in order of first appearance', () => {
    const c = Channels.create(GROUPED, memoryStorage());
    assert.equal(c.groups().join('|'), 'Câmeras|Notícias|Infantil');
});

test('nextGroup/prevGroup jump to the first channel of the neighbouring group and wrap', () => {
    const c = Channels.create(GROUPED, memoryStorage());
    c.byNumber(2);
    assert.equal(c.nextGroup().number, 3);
    assert.equal(c.nextGroup().number, 4);
    assert.equal(c.nextGroup().number, 1);
    assert.equal(c.prevGroup().number, 4);
    c.byNumber(5);
    assert.equal(c.prevGroup().number, 1, 'from News 2 (Notícias) back to Câmeras');
});

test('groupStart returns the index of the first channel of the group after/before an index', () => {
    const c = Channels.create(GROUPED, memoryStorage());
    assert.equal(c.groupStart(1, 1), 2);
    assert.equal(c.groupStart(2, -1), 0);
    assert.equal(c.groupStart(3, 1), 0);
});

test('a single group or empty list keeps the selection', () => {
    const c = Channels.create([{ number: 1, group: 'A' }, { number: 2, group: 'A' }], memoryStorage());
    c.byNumber(2);
    assert.equal(c.nextGroup().number, 1);
    assert.equal(Channels.create([], memoryStorage()).nextGroup(), null);
});

// Zapping that stays among some channels: the cameras, or everything but the cameras.
const MIXED = [
    { number: 1, name: 'Jardim', group: 'Câmeras', kind: 'camera', url: 'wss://x/1' },
    { number: 2, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/2.ts' },
    { number: 3, name: 'Garagem', group: 'Câmeras', kind: 'camera', url: 'wss://x/3' },
    { number: 4, name: 'SBT', group: 'Abertos', kind: 'stream', url: 'http://x/4.ts' },
    { number: 5, name: 'CNN', group: 'Notícias', kind: 'stream', url: 'http://x/5.ts' }
];
const camera = (c) => c.kind === 'camera';
const notCamera = (c) => c.kind !== 'camera';

test('next and prev with a filter skip the channels it leaves out, wrapping', () => {
    const c = Channels.create(MIXED, memoryStorage());
    c.byNumber(2);
    assert.equal(c.next(notCamera).number, 4);
    assert.equal(c.next(notCamera).number, 5);
    assert.equal(c.next(notCamera).number, 2, 'wraps past the camera at the start');
    assert.equal(c.prev(notCamera).number, 5);
    c.byNumber(1);
    assert.equal(c.next(camera).number, 3);
    assert.equal(c.next(camera).number, 1);
    assert.equal(c.prev(camera).number, 3);
});

test('a filter nothing matches leaves the channel as it is', () => {
    const c = Channels.create(MIXED, memoryStorage());
    c.byNumber(2);
    assert.equal(c.next(() => false), null);
    assert.equal(c.current().number, 2);
});

test('group jumps with a filter skip the groups it leaves out', () => {
    const list = [
        { number: 1, name: 'Jardim', group: 'Câmeras', kind: 'camera', url: 'wss://x/1' },
        { number: 2, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/2.ts' },
        { number: 3, name: 'CNN', group: 'Notícias', kind: 'stream', url: 'http://x/3.ts' }
    ];
    const c = Channels.create(list, memoryStorage());
    c.byNumber(3);
    assert.equal(c.nextGroup(notCamera).number, 2, 'Notícias → (Câmeras skipped) → Abertos');
    assert.equal(c.prevGroup(notCamera).number, 3);
    assert.equal(c.nextGroup(() => false), null);
    assert.equal(c.current().number, 3);
});

test('a reload keeps the same channel when the numbers shift (by id)', () => {
    const storage = memoryStorage();
    const chs = Channels.create([{ id: 10, number: 1, name: 'Band' }, { id: 20, number: 2, name: 'Globo' }], storage);
    chs.byNumber(2); // Globo
    // A new channel sorts before Globo: Globo is number 3 now.
    chs.load([{ id: 10, number: 1, name: 'Band' }, { id: 30, number: 2, name: 'CNN' }, { id: 20, number: 3, name: 'Globo' }]);
    assert.equal(chs.current().name, 'Globo');
});

test('the TV starts on the channel it played last, by id when the numbers moved', () => {
    const storage = memoryStorage();
    Channels.create([{ id: 10, number: 1, name: 'Band' }, { id: 20, number: 2, name: 'Globo' }], storage).byNumber(2);
    const again = Channels.create([{ id: 10, number: 1, name: 'Band' }, { id: 30, number: 2, name: 'CNN' }, { id: 20, number: 3, name: 'Globo' }], storage);
    assert.equal(again.current().name, 'Globo');
    const old = Channels.create([{ id: 10, number: 1, name: 'A' }, { id: 20, number: 2, name: 'B' }], memoryStorage({ 'tvlive.lastChannel': '2' }));
    assert.equal(old.current().name, 'B', 'a TV that saved only a number still starts on it');
});
