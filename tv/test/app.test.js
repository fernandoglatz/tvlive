'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, memoryStorage } = require('./helpers');

const W = load(['i18n.js', 'channels.js', 'app.js']);
const App = W.TvLive.App;

const LIST = [
    { number: 1, name: 'Câmera 01', kind: 'camera', url: 'wss://x/1' },
    { number: 2, name: 'Câmera 02', kind: 'camera', url: 'wss://x/2' },
    { number: 3, name: 'News', kind: 'stream', url: 'http://x/3.ts' }
];

const tick = () => new Promise((r) => setImmediate(r));

// The same channels as TV channels, for tests about zapping and the list in general
// (cameras have their own list and zapping).
const asStreams = (list) => list.map((c) => Object.assign({}, c, { kind: 'stream', url: c.url.replace('wss://', 'http://') }));

function harness(opts) {
    opts = opts || {};
    const log = [];
    const timers = [];
    const clock = { t: 0 };
    const ui = {
        listOpen: false, view: null,
        showPairing: (c, qr) => { log.push('pairing ' + c); if (qr) log.push('pairing qr ' + qr); },
        hidePairing: () => log.push('hide pairing'),
        banner: (ch) => log.push('banner ' + ch.number),
        digits: (d) => log.push('digits ' + d),
        message: (m) => log.push('message ' + m),
        notice: (m) => log.push('notice ' + m),
        clearNotice: () => log.push('clear notice'),
        clearMessage: () => log.push('clear message'),
        showList: (view) => { ui.listOpen = true; ui.view = JSON.parse(JSON.stringify(view)); log.push('list open'); },
        hideList: () => { ui.listOpen = false; log.push('list closed'); },
        isListOpen: () => ui.listOpen,
        info: null, stats: [],
        showInfo: (info) => { ui.info = JSON.parse(JSON.stringify(info)); },
        showStats: (st) => { ui.stats.push(st); },
        loading: null,
        showLoading: (ch) => { ui.loading = ch ? ch.number : 'app'; },
        hideLoading: () => { ui.loading = null; },
        exit: null,
        showExit: (choice) => { ui.exit = choice; },
        epg: null,
        showEpg: (v) => { ui.epg = JSON.parse(JSON.stringify(v)); },
        hideEpg: () => { ui.epg = null; },
        search: null,
        showSearch: (q) => { ui.search = q; },
        hideSearch: () => { ui.search = null; },
        hideExit: () => { ui.exit = null; },
        clock: null,
        showClock: (d) => { ui.clock = d.getHours() * 60 + d.getMinutes(); },
        choice: null,
        showChoice: (d, i) => { ui.choice = JSON.parse(JSON.stringify({ title: d.title, text: d.text, options: d.options.map((o) => o.label), index: i })); },
        hideChoice: () => { ui.choice = null; },
        shift: null,
        showShift: (st) => { ui.shift = JSON.parse(JSON.stringify(st)); },
        hideShift: () => { ui.shift = null; }
    };
    const player = { played: [], play: (ch) => player.played.push(ch.number), stop: () => log.push('player stop'),
        statsCalls: 0, stats: () => ({ video: 'HEVC', mbps: ++player.statsCalls }),
        // Rewind: only when a test says what is playing can seek.
        seekable: false, seeks: [],
        canSeek: () => player.seekable,
        seekBy: (s) => { player.seeks.push(s); return { live: false, behind: -player.seeks.reduce((a, b) => a + b, 0), max: 300 }; } };
    const api = {
        token: opts.token || null,
        pollAnswers: opts.pollAnswers || [],
        channelAnswers: opts.channelAnswers || [LIST],
        hasToken: () => !!api.token,
        pairCalls: 0,
        pair: () => { api.pairCalls++; return Promise.resolve({ code: '654321', qr: 'data:qr' }); },
        pollPair: () => {
            const a = api.pollAnswers.shift();
            if (a instanceof Error) return Promise.reject(a);
            if (a) api.token = a;
            return Promise.resolve(a || null);
        },
        channels: () => {
            const a = api.channelAnswers.length > 1 ? api.channelAnswers.shift() : api.channelAnswers[0];
            if (a instanceof Error) { api.token = null; return Promise.reject(a); }
            return Promise.resolve(a);
        },
        infoAnswer: opts.infoAnswer || { serverVersion: '0.5.0', adminUrl: 'https://admin.test/', adminQr: 'data:image/png;base64,AAA' },
        info: () => (api.infoAnswer instanceof Error ? Promise.reject(api.infoAnswer) : Promise.resolve(api.infoAnswer)),
        epgCalls: [],
        epgAnswer: null,
        epg: (id) => { api.epgCalls.push(id); return api.epgAnswer instanceof Error ? Promise.reject(api.epgAnswer) : Promise.resolve(api.epgAnswer || []); },
        favoriteCalls: [],
        favoriteAnswer: null,
        favorite: (id, on) => { api.favoriteCalls.push([id, on]); return api.favoriteAnswer ? Promise.reject(api.favoriteAnswer) : Promise.resolve(); },
        changeCalls: [],
        changeAnswers: opts.changeAnswers || null,
        changes: (since) => {
            api.changeCalls.push(since);
            if (!api.changeAnswers || !api.changeAnswers.length) return new Promise(() => {}); // held open
            const a = api.changeAnswers.shift();
            if (a instanceof Error) return Promise.reject(a);
            return Promise.resolve(typeof a === 'string' ? { version: a, notice: null } : a);
        },
        // tune answers at once (a synchronous thenable), so tunes stay in step with keys.
        tuneCalls: [],
        tuneAnswers: [],
        tune: (id, force) => {
            api.tuneCalls.push([id, !!force]);
            const a = api.tuneAnswers.length ? api.tuneAnswers.shift() : { ok: true };
            return { then: (ok, fail) => (a instanceof Error ? fail && fail(a) : ok && ok(a)) };
        },
        watchingAnswer: [],
        watching: () => Promise.resolve(api.watchingAnswer),
        // Every other TV, on or off; by default the ones in watchingAnswer, all playing.
        othersAnswer: null,
        others: () => Promise.resolve(api.othersAnswer ||
            api.watchingAnswer.map((w) => Object.assign({ online: true, playing: true }, w))),
        // The channels this TV played last (ids, newest first).
        recentCalls: 0,
        recentAnswer: [],
        recent: () => { api.recentCalls++; return api.recentAnswer instanceof Error ? Promise.reject(api.recentAnswer) : Promise.resolve(api.recentAnswer); },
        logs: [],
        logLevels: [],
        log: (text, level) => { api.logs.push(text); api.logLevels.push(level || 'info'); return Promise.resolve(); },
        deviceCalls: [],
        deviceAnswers: [],
        device: (d) => {
            api.deviceCalls.push(JSON.parse(JSON.stringify(d)));
            const a = api.deviceAnswers.shift();
            return a instanceof Error ? Promise.reject(a) : Promise.resolve();
        }
    };
    const exits = [];
    const app = App.create({
        ui, player, api,
        channels: W.TvLive.Channels,
        listNav: W.TvLive.ListNav,
        numberEntry: W.TvLive.NumberEntry,
        storage: memoryStorage(opts.storage),
        setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
        clearTimeout: () => {},
        exit: () => exits.push(1),
        linkOnly: !!opts.linkOnly,
        startChannelId: opts.startChannelId || null,
        label: 'Samsung TV',
        now: () => clock.t,
        appVersion: '0.5.0-tv',
        device: () => ({ model: 'UN50DU8000GXZD', ip: '192.168.1.21' }),
        t: W.TvLive.I18n.create(opts.lang || 'pt')
    });
    return { app, ui, player, api, log, timers, exits, clock, runTimers: async (ms) => {
        const due = timers.splice(0).filter((t) => t.ms === ms);
        due.forEach((t) => t.fn());
        await tick();
    } };
}

// press: one key press.
function press(h, name) {
    h.app.key(name);
}

function err(code) { const e = new Error(code); e.code = code; return e; }

test('unpaired TV shows the pairing code and polls until approved', async () => {
    const h = harness({ pollAnswers: [null, 'tok'] });
    h.app.start();
    await tick();
    assert.ok(h.log.includes('pairing 654321'));
    assert.ok(h.log.includes('pairing qr data:qr'), 'the QR to link the TV is shown');
    await h.runTimers(3000);
    assert.deepEqual(h.player.played, []);
    await h.runTimers(3000);
    await tick();
    assert.ok(h.log.includes('hide pairing'));
    assert.deepEqual(h.player.played, [1]);
});

test('expired pairing code starts a new pairing', async () => {
    const h = harness({ pollAnswers: [err('expired')] });
    h.app.start();
    await tick();
    await h.runTimers(3000);
    assert.equal(h.log.filter((l) => l === 'pairing 654321').length, 2);
});

test('paired TV plays the remembered channel with its banner', async () => {
    const h = harness({ token: 't', storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, [3]);
    assert.ok(h.log.includes('banner 3'));
});

test('channel up/down and arrows switch channels (arrow up goes to the lower number)', async () => {
    const h = harness({ token: 't', channelAnswers: [asStreams(LIST)] });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('ArrowUp');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    h.app.key('ChannelDown');
    assert.deepEqual(h.player.played, [1, 2, 1, 2, 3, 2]);
});

test('digits select a channel by number', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('3');
    assert.ok(h.log.includes('digits 3'));
    await h.runTimers(1500);
    assert.deepEqual(h.player.played, [1, 3]);
    h.app.key('9');
    await h.runTimers(1500);
    assert.ok(h.log.some((l) => l.startsWith('message') && l.includes('9')));
});

test('Enter opens the list and tunes the highlighted channel, keeping the list open; Back closes it before exiting', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true, 'stays open after tuning');
    assert.deepEqual(h.player.played, [1, 2]);
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), false, 'Enter on the playing channel closes it');
    assert.deepEqual(h.player.played, [1, 2], 'and does not re-tune');
    press(h, 'Enter');
    h.app.key('Back');
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.exits.length, 0);
});

test('401 during a refresh returns to pairing', async () => {
    const h = harness({ token: 't', channelAnswers: [LIST, err('unpaired')] });
    h.app.start();
    await tick();
    await h.app.refresh();
    await tick();
    assert.ok(h.log.includes('player stop'));
    assert.ok(h.log.includes('pairing 654321'));
});

test('refresh replays only when the current channel URL changed', async () => {
    const changed = LIST.map((c) => (c.number === 1 ? Object.assign({}, c, { url: 'wss://x/1-new' }) : c));
    const h = harness({ token: 't', channelAnswers: [LIST, LIST, changed] });
    h.app.start();
    await tick();
    await h.app.refresh();
    assert.deepEqual(h.player.played, [1]);
    await h.app.refresh();
    assert.deepEqual(h.player.played, [1, 1]);
});

test('network failure shows a message and retries', async () => {
    const h = harness({ token: 't', channelAnswers: [err('network'), LIST] });
    h.app.start();
    await tick();
    assert.ok(h.log.some((l) => l.startsWith('message')));
    await h.runTimers(10000);
    await tick();
    assert.deepEqual(h.player.played, [1]);
});

test('player error shows a message and retries the same channel', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.playerError('closed 1006');
    assert.ok(h.log.some((l) => l.startsWith('message')));
    await h.runTimers(5000);
    assert.deepEqual(h.player.played, [1, 1]);
});

test('empty list shows a message and plays nothing', async () => {
    const h = harness({ token: 't', channelAnswers: [[]] });
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, []);
    assert.ok(h.log.some((l) => l.startsWith('message')));
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, []);
});

test('suspend stops playback and resume plays the current channel again', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.suspend();
    assert.ok(h.log.includes('player stop'));
    h.app.resume();
    assert.deepEqual(h.player.played, [1, 2, 2]);
});

test('resume while unpaired does nothing', () => {
    const h = harness({ pollAnswers: [] });
    h.app.resume();
    assert.deepEqual(h.player.played, []);
});

test('a typed number missing from the list refreshes the list and retries once', async () => {
    const withEleven = LIST.concat([{ number: 11, name: 'Câmera 01 4K', kind: 'camera', url: 'wss://x/11' }]);
    const h = harness({ token: 't', channelAnswers: [LIST, withEleven] });
    h.app.start();
    await tick();
    h.app.key('1');
    h.app.key('1');
    await h.runTimers(1500);
    await tick();
    assert.deepEqual(h.player.played, [1, 11]);
    assert.ok(!h.log.some((l) => l.startsWith('message')), 'no error once the refresh finds it');
});

test('opening the channel list refreshes it', async () => {
    const withEleven = LIST.concat([{ number: 11, name: 'Câmera 01 4K', kind: 'camera', url: 'wss://x/11' }]);
    const h = harness({ token: 't', channelAnswers: [asStreams(LIST), asStreams(withEleven)] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.total, 3, 'opens at once with the list it has');
    await tick();
    assert.equal(h.ui.view.total, 4, 'then redraws with the refreshed list');
});


const GROUPED = [
    { number: 1, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/1.ts' },
    { number: 2, name: 'SBT', group: 'Abertos', kind: 'stream', url: 'http://x/2.ts' },
    { number: 3, name: 'News', group: 'Notícias', kind: 'stream', url: 'http://x/3.ts' }
];

test('left and right arrows switch groups', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    h.app.key('ArrowRight');
    h.app.key('ArrowRight');
    h.app.key('ArrowLeft');
    assert.deepEqual(h.player.played, [1, 3, 1, 3]);
});

test('in the open list right moves to the groups column and left back to the channels', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.focus, 'channels');
    assert.equal(h.ui.view.group, 'Abertos');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Abertos', 'Notícias']);
    h.app.key('ArrowRight');
    assert.equal(h.ui.view.focus, 'groups');
    h.app.key('ArrowDown');
    assert.equal(h.ui.view.group, 'Notícias');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['News']);
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'channels');
    assert.deepEqual(h.player.played, [1], 'moving around does not tune');
});

test('enter on a group returns to its channels, enter on a channel tunes it', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowRight');
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.view.focus, 'channels');
    assert.deepEqual(h.player.played, [1]);
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true);
    assert.deepEqual(h.player.played, [1, 3]);
    assert.equal(h.ui.view.channels.items[0].playing, true, 'the playing channel is marked');
});

test('the list opens on the playing channel and renders a window of rows', async () => {
    const big = [];
    for (let i = 1; i <= 200; i++) big.push({ number: i, name: 'Ch ' + i, group: 'All', kind: 'stream', url: 'http://x/' + i });
    const h = harness({ token: 't', channelAnswers: [big], storage: { 'tvlive.lastChannel': '150' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.ok(h.ui.view.channels.items.length <= 15, 'only a screenful is rendered');
    assert.equal(h.ui.view.position, 150);
    assert.ok(h.ui.view.channels.items.some((c) => c.selected && c.number === 150));
});

test('the watcher reloads the list when the server version changes', async () => {
    const changed = LIST.map((c) => (c.number === 1 ? Object.assign({}, c, { url: 'wss://x/1-new' }) : c));
    const h = harness({ token: 't', channelAnswers: [LIST, changed], changeAnswers: ['v1', 'v1', 'v2'] });
    h.app.start();
    await tick();
    assert.equal(h.api.changeCalls[0], '0', 'first call has no version yet');
    await h.runTimers(0); // second poll, same version
    await h.runTimers(0); // third poll, new version → reload
    await tick();
    assert.deepEqual(h.api.changeCalls, ['0', 'v1', 'v1']);
    assert.deepEqual(h.player.played, [1, 1], 'replayed channel 1 with its new URL');
});

test('the watcher retries after a network error', async () => {
    const h = harness({ token: 't', changeAnswers: [err('network'), 'v1'] });
    h.app.start();
    await tick();
    assert.ok(h.timers.some((x) => x.ms === 5000), 'retry scheduled');
    await h.runTimers(5000);
    assert.deepEqual(h.api.changeCalls, ['0', '0']);
});

test('the watcher sends the TV back to pairing when the token is revoked', async () => {
    const h = harness({ token: 't', changeAnswers: [err('unpaired')] });
    h.app.start();
    await tick();
    await tick();
    assert.ok(h.log.includes('pairing 654321'));
});

test('opening the list shows the versions and the admin QR', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.info.appVersion, '0.5.0-tv', 'app version at once');
    await tick();
    assert.deepEqual(h.ui.info, { appVersion: '0.5.0-tv', serverVersion: '0.5.0', adminUrl: 'https://admin.test/', adminQr: 'data:image/png;base64,AAA' });
});

test('without the server info the panel still shows the app version', async () => {
    const h = harness({ token: 't', infoAnswer: err('network') });
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.info.appVersion, '0.5.0-tv');
    assert.equal(h.ui.info.serverVersion, null);
    assert.equal(h.ui.isListOpen(), true);
});

test('stream stats show while the list is open and refresh every second until it closes', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.stats.length, 1);
    assert.equal(h.ui.stats[0].video, 'HEVC');
    await h.runTimers(1000);
    assert.equal(h.ui.stats.length, 2);
    h.app.key('Back');
    await h.runTimers(1000);
    assert.equal(h.ui.stats.length, 2, 'no refresh after closing');
    press(h, 'Enter');
    h.app.key('Back');
    press(h, 'Enter');
    await h.runTimers(1000);
    assert.equal(h.ui.stats.length, 5, 'one loop only, from the latest open');
});

test('a loading screen shows while a channel starts and hides once it plays', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    assert.equal(h.ui.loading, 1, 'loading channel 1');
    h.app.playerStarted();
    assert.equal(h.ui.loading, null);
    h.app.key('ChannelUp');
    assert.equal(h.ui.loading, 2);
});

test('a player error replaces the loading screen with the message', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.playerError('closed 1006');
    assert.equal(h.ui.loading, null);
    assert.ok(h.log.some((l) => l.startsWith('message Sem sinal')));
});

test('pairing hides the loading screen', async () => {
    const h = harness({});
    h.ui.loading = 'app';
    h.app.start();
    await tick();
    assert.equal(h.ui.loading, null);
});

test('the loading screen gives up after 20 s even without a started signal', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    assert.equal(h.ui.loading, 1);
    h.app.key('ChannelUp');
    const stale = h.timers.filter((t) => t.ms === 20000);
    assert.equal(stale.length, 2);
    stale[0].fn(); // channel 1's timer: channel 2 is still loading
    assert.equal(h.ui.loading, 2);
    stale[1].fn();
    assert.equal(h.ui.loading, null);
});

test('messages follow the TV language', async () => {
    const h = harness({ token: 't', lang: 'en' });
    h.app.start();
    await tick();
    h.app.playerError('closed 1006');
    assert.ok(h.log.some((l) => l === 'message No signal (closed 1006), retrying…'), h.log.join('\n'));
});

// fire runs the pending timers of one delay (others stay queued).
function fire(h, ms) {
    const due = h.timers.filter((t) => t.ms === ms);
    h.timers.splice(0, h.timers.length, ...h.timers.filter((t) => t.ms !== ms));
    due.forEach((t) => t.fn());
}

test('Back goes to the previous channel and toggles between the last two', async () => {
    const h = harness({ token: 't', channelAnswers: [asStreams(LIST)] });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('ChannelUp'); // 1 → 2 → 3
    h.app.key('Back');
    assert.deepEqual(h.player.played, [1, 2, 3], 'waits to see if a second Back comes');
    fire(h, 400);
    assert.deepEqual(h.player.played, [1, 2, 3, 2]);
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played, [1, 2, 3, 2, 3], 'two-channel loop');
    assert.equal(h.exits.length, 0);
});

test('Back with no previous channel does nothing', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played, [1]);
    assert.equal(h.exits.length, 0);
    assert.equal(h.ui.exit, null);
});

test('a typed number and the list also count as the previous channel', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('3');
    await h.runTimers(1500);
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played, [1, 3, 1]);
});

test('two quick Backs ask before exiting: Cancel by default, Exit with left/right and OK', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('Back');
    h.app.key('Back');
    assert.equal(h.ui.exit, 'no', 'dialog open with Cancel selected');
    fire(h, 400);
    assert.deepEqual(h.player.played, [1, 2], 'no channel change for a double Back');
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [1, 2], 'the dialog takes the keys');
    press(h, 'Enter');
    assert.equal(h.ui.exit, null, 'Cancel closes it');
    assert.equal(h.exits.length, 0);
    h.app.key('Back');
    h.app.key('Back');
    h.app.key('ArrowLeft');
    assert.equal(h.ui.exit, 'yes');
    h.app.key('ArrowRight');
    assert.equal(h.ui.exit, 'no');
    h.app.key('ArrowRight');
    assert.equal(h.ui.exit, 'yes');
    press(h, 'Enter');
    assert.equal(h.exits.length, 1);
});

test('Back in the exit dialog closes it', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('Back');
    h.app.key('Back');
    assert.equal(h.ui.exit, 'no');
    h.app.key('Back');
    assert.equal(h.ui.exit, null);
    assert.equal(h.exits.length, 0);
});

test('the list closes itself after 5 s without a key; keys restart the wait', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowDown'); // a key 4 s in: the first timer is stale now
    const first = h.timers.filter((t) => t.ms === 5000);
    assert.equal(first.length, 2);
    first[0].fn();
    assert.equal(h.ui.isListOpen(), true, 'an older idle timer does nothing');
    first[1].fn();
    assert.equal(h.ui.isListOpen(), false);
});

const FAVS = [
    { id: 11, number: 1, name: 'Jardim', group: 'Câmeras', kind: 'camera', url: 'wss://x/1', favorite: true },
    { id: 12, number: 2, name: 'Garagem', group: 'Câmeras', kind: 'camera', url: 'wss://x/2' },
    { id: 13, number: 3, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/3.ts', favorite: true },
    { id: 14, number: 4, name: 'Globo News', group: 'Notícias', kind: 'stream', url: 'http://x/4.ts' }
];
const copyFavs = () => FAVS.map((c) => Object.assign({}, c));

test('the middle button (Guide / Channel List) jumps to the first group and channel without tuning', async () => {
    for (const key of ['Guide', 'ChannelList']) {
        const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '4' } });
        h.app.start();
        await tick();
        h.app.key(key);
        assert.equal(h.ui.isListOpen(), true, key + ' opens the list');
        assert.equal(h.ui.view.group, 'Abertos', 'the first group of Todos os canais (no cameras there)');
        assert.equal(h.ui.view.position, 1);
        h.app.key('ArrowDown');
        h.app.key(key);
        assert.equal(h.ui.view.position, 1, key + ' with the list open jumps back');
        assert.deepEqual(h.player.played, [4], 'nothing tunes');
    }
});

test('OK acts on key-down: the list opens at once', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('Enter');
    assert.equal(h.ui.isListOpen(), true);
});

test('menu: Favorites lists the starred channels, All channels goes back', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    assert.equal(h.ui.view.focus, 'menu');
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'favorites');
    assert.equal(h.ui.view.focus, 'channels');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Favoritos'], 'one plain list, not grouped');
    assert.equal(h.ui.view.total, 2);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [1, 3]);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.deepEqual(h.player.played, [1, 3], 'tunes from the favorites');
    toMenu(h);
    h.app.key('ArrowDown'); // menu: recent
    h.app.key('ArrowDown'); // menu: cameras
    h.app.key('ArrowDown'); // menu: other TVs
    h.app.key('ArrowDown'); // menu: all
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'all');
    assert.equal(h.ui.view.groups.items.length, 2, 'the cameras are not in Todos os canais');
});

test('← on a channel reaches its star; OK there stars or unstars it on the server', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.current.favorite, false);
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'star');
    press(h, 'Enter');
    assert.deepEqual(h.api.favoriteCalls, [[12, true]]);
    assert.equal(h.ui.view.current.favorite, true, 'shown at once');
    assert.equal(h.ui.view.focus, 'star', 'the cursor stays on the star');
    assert.deepEqual(h.player.played, [2], 'nothing tunes');
    press(h, 'Enter');
    assert.deepEqual(h.api.favoriteCalls, [[12, true], [12, false]]);
    assert.equal(h.ui.view.current.favorite, false);
    h.app.key('ArrowUp'); // the star of the row above: Jardim
    assert.equal(h.ui.view.focus, 'star');
    assert.equal(h.ui.view.current.number, 1);
    h.app.key('ArrowRight');
    assert.equal(h.ui.view.focus, 'channels');
});

test('a star the server refuses is undone with a message', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.favoriteAnswer = err('network');
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.view.current.favorite, false);
    assert.ok(h.log.some((l) => l.startsWith('message ')));
});

test('unstarring inside Favoritos drops the row at once and keeps the cursor on that row', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos (hover)
    h.app.key('ArrowRight'); // into the favorites, on the first: Jardim
    assert.equal(h.ui.view.mode, 'favorites');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [1, 3]);
    assert.equal(h.ui.view.current.number, 1);
    h.app.key('ArrowLeft'); // Jardim's star
    press(h, 'Enter'); // unstar Jardim
    assert.deepEqual(h.api.favoriteCalls, [[11, false]]);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3], 'gone from the favorites');
    assert.equal(h.ui.view.current.number, 3, 'the cursor is on the next favorite');
    assert.equal(h.ui.view.focus, 'star');
    press(h, 'Enter'); // unstar Globo too
    assert.equal(h.ui.view.total, 0);
    assert.equal(h.ui.view.focus, 'channels', 'no stars left to stand on');
    assert.deepEqual(h.player.played, [2], 'nothing tunes');
});

test('a refused unstar in Favoritos brings the row back', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.api.favoriteAnswer = err('network');
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos, on Jardim (playing)
    h.app.key('ArrowRight');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3]);
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [1, 3]);
    assert.ok(h.log.some((l) => l.startsWith('message ')));
});

test('menu: Search filters by name as you type, ignoring accents and case', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    press(h, 'Enter'); // search is the first item
    assert.equal(h.ui.search, '');
    h.app.searchInput('GLO');
    assert.equal(h.ui.view.mode, 'search');
    assert.equal(h.ui.view.query, 'GLO');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Abertos', 'Notícias']);
    h.app.searchInput('noticias');
    assert.equal(h.ui.view.total, 0, 'names only, not groups');
    h.app.searchInput('garagém');
    assert.equal(h.ui.view.current.number, 2);
    const idle = h.timers.filter((t) => t.ms === 5000);
    idle.forEach((t) => t.fn());
    assert.equal(h.ui.isListOpen(), true, 'the list does not close itself while typing');
    h.app.searchDone();
    assert.equal(h.ui.search, null);
    assert.equal(h.ui.view.focus, 'channels');
    press(h, 'Enter');
    assert.deepEqual(h.player.played, [1, 2]);
});

test('an empty search shows every channel again', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    press(h, 'Enter');
    h.app.searchInput('glo');
    h.app.searchInput('');
    assert.equal(h.ui.view.mode, 'all');
    assert.equal(h.ui.view.groups.items.length, 2, 'every channel again (the cameras have their own list)');
});

const PROGS = [
    { start: 1000, stop: 2000, title: 'Mais Você', desc: 'Culinária' },
    { start: 2000, stop: 3000, title: 'Encontro' }
];

test('the guide of the highlighted channel shows as soon as the list opens', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    let answer;
    h.api.epg = (id) => { h.api.epgCalls.push(id); return new Promise((r) => { answer = r; }); };
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.deepEqual(h.api.epgCalls, [13]);
    assert.equal(h.ui.view.guide.name, 'Globo');
    assert.equal(h.ui.view.guide.loading, true);
    answer(PROGS);
    await tick();
    assert.equal(h.ui.view.guide.loading, false);
    assert.equal(h.ui.view.guide.programmes.length, 2);
    assert.deepEqual(h.player.played, [3]);
});

test('the guide follows the cursor, waiting until it rests, and remembers answers', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.api.epgAnswer = PROGS;
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowDown'); // Garagem
    assert.equal(h.ui.view.guide.name, 'Garagem');
    assert.equal(h.ui.view.guide.loading, true);
    assert.deepEqual(h.api.epgCalls, [11], 'not asked yet: the cursor may keep moving');
    fire(h, 300);
    assert.deepEqual(h.api.epgCalls, [11, 12]);
    await tick();
    h.app.key('ArrowUp'); // back to Jardim: answer kept
    assert.equal(h.ui.view.guide.loading, false);
    fire(h, 300);
    assert.deepEqual(h.api.epgCalls, [11, 12]);
});

test('a failed guide says so; a late answer for another channel is ignored', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    const pending = [];
    h.api.epg = (id) => new Promise((resolve, reject) => pending.push({ id, resolve, reject }));
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowDown');
    fire(h, 300);
    pending[0].resolve(PROGS); // Jardim answers late: the cursor is on Garagem
    await tick();
    assert.equal(h.ui.view.guide.name, 'Garagem');
    assert.equal(h.ui.view.guide.loading, true);
    pending[1].reject(err('network'));
    await tick();
    assert.equal(h.ui.view.guide.failed, true);
});

// toMenu: from the channels, ← to the star column and ← again to the menu.
function toMenu(h) {
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft');
}

// tuneFavorite: open the favorites and tune the one at index i of that list.
function tuneFavorite(h, i) {
    press(h, 'Enter');
    toMenu(h);
    h.app.key('ArrowDown'); // menu: favorites
    press(h, 'Enter');
    h.app.key('Guide'); // the cursor on the first favorite
    for (let k = 0; k < i; k++) h.app.key('ArrowDown');
    press(h, 'Enter');
    h.app.key('Back');
}

test('a channel tuned from the favorites makes CH+/CH- and the arrows step through favorites only', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    tuneFavorite(h, 1); // Globo (3)
    assert.deepEqual(h.player.played, [2, 3]);
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [2, 3, 1], 'wraps to the first favorite, skipping 4');
    assert.ok(h.log.includes('banner 1'));
    h.app.key('ArrowUp'); // up = previous
    assert.deepEqual(h.player.played, [2, 3, 1, 3]);
    h.app.key('ChannelDown');
    assert.deepEqual(h.player.played, [2, 3, 1, 3, 1]);
});

test('tuning any other way goes back to zapping every channel', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    tuneFavorite(h, 0); // Jardim (1)
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played.slice(-1), [3], 'favorites');
    h.app.key('4');
    await h.runTimers(1500);
    h.app.key('ChannelDown');
    assert.deepEqual(h.player.played.slice(-2), [4, 3], 'a typed number zaps every channel again');
    tuneFavorite(h, 1);
    press(h, 'Enter'); // the list (all channels) opens on Globo
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Globo News, from all channels
    h.app.key('Back');
    h.app.key('ChannelDown');
    assert.deepEqual(h.player.played.slice(-2), [4, 3]);
});

test('favorites zapping with no favorites left zaps every channel', async () => {
    const list = copyFavs();
    const h = harness({ token: 't', channelAnswers: [list], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    tuneFavorite(h, 0);
    list.forEach((c) => { c.favorite = false; });
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played.slice(-1), [2]);
});

// serverList: the list as the server sends it after a change (fresh objects).
const serverList = (changes) => copyFavs().map((c) => Object.assign(c, changes[c.number] || {}));

test('after the list reloads from the server, starring another channel shows at once', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter'); // on Jardim, a favorite
    await tick(); // the list's refresh on opening is done
    h.app.key('ArrowLeft'); // Jardim's star
    press(h, 'Enter'); // unstar Jardim
    assert.equal(h.ui.view.current.favorite, false);
    // The server change wakes the watcher: the list reloads with Jardim unstarred.
    h.api.channelAnswers = [serverList({ 1: { favorite: false } })];
    await h.app.refresh();
    await tick();
    h.app.key('ArrowDown'); // Garagem's star
    press(h, 'Enter'); // star Garagem
    assert.deepEqual(h.api.favoriteCalls, [[11, false], [12, true]]);
    assert.equal(h.ui.view.current.favorite, true, 'the new star is shown');
    assert.ok(h.ui.view.channels.items.find((c) => c.number === 2).favorite);
});

test('an open favorites list follows the server when favorites change', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    h.app.key('ArrowDown'); // menu: favorites
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.view.total, 2);
    h.api.channelAnswers = [serverList({ 4: { favorite: true }, 1: { favorite: false } })];
    await h.app.refresh();
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3, 4]);
    assert.equal(h.ui.view.groups.items[0].name, 'Favoritos', 'still one plain list');
});

test('hovering Favoritos or Todos os canais in the menu switches the list without OK', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h); // menu, on Buscar
    h.app.key('ArrowDown'); // Favoritos
    assert.equal(h.ui.view.mode, 'favorites');
    assert.equal(h.ui.view.focus, 'menu', 'the cursor stays in the menu');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [1, 3]);
    h.app.key('ArrowDown'); // Recentes
    assert.equal(h.ui.view.mode, 'recent');
    h.app.key('ArrowDown'); // Câmeras
    assert.equal(h.ui.view.mode, 'cameras');
    h.app.key('ArrowDown'); // Outras TVs
    assert.equal(h.ui.view.mode, 'tvs');
    h.app.key('ArrowDown'); // Todos os canais
    assert.equal(h.ui.view.mode, 'all');
    assert.equal(h.ui.view.focus, 'menu');
    h.app.key('ArrowDown'); // wraps to Buscar: no switch
    assert.equal(h.ui.view.mode, 'all');
    assert.deepEqual(h.ui.view.menu.items.map((m) => m.id), ['search', 'favorites', 'recent', 'cameras', 'tvs', 'all'], 'no star item');
    assert.deepEqual(h.player.played, [2], 'nothing tunes');
});

test('each list keeps its cursor while the menu is open; reopening starts on the playing channel', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    press(h, 'Enter'); // all channels, on Globo
    h.app.key('ArrowRight'); // groups: Abertos
    h.app.key('ArrowDown'); // Notícias
    h.app.key('ArrowLeft'); // channels: Globo News
    assert.equal(h.ui.view.current.number, 4);
    toMenu(h); // menu
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowRight'); // into the favorites, on the playing Globo
    h.app.key('ArrowUp'); // Jardim
    assert.equal(h.ui.view.current.number, 1);
    toMenu(h); // menu (Favoritos)
    h.app.key('ArrowDown'); // Recentes
    h.app.key('ArrowDown'); // Câmeras
    h.app.key('ArrowDown'); // Outras TVs
    h.app.key('ArrowDown'); // Todos os canais
    assert.equal(h.ui.view.current.number, 4, 'all channels: back on Globo News');
    h.app.key('ArrowUp'); // Outras TVs (none watching)
    h.app.key('ArrowUp'); // Câmeras
    h.app.key('ArrowUp'); // Recentes
    h.app.key('ArrowUp'); // Favoritos
    assert.equal(h.ui.view.current.number, 1, 'favorites: back on Jardim');
    h.app.key('Back');
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'all');
    assert.equal(h.ui.view.current.number, 3, 'reopened on the playing channel');
});

test('with a rewindable picture, left/right rewind and go forward 10 s instead of switching groups', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    h.player.seekable = true;
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft');
    assert.deepEqual(h.player.seeks, [-10, -10]);
    assert.deepEqual(h.ui.shift, { live: false, behind: 20, max: 300 });
    h.app.key('ArrowRight');
    assert.deepEqual(h.player.seeks, [-10, -10, 10]);
    assert.deepEqual(h.player.played, [1], 'no channel or group change');
    h.app.key('ChannelUp');
    assert.equal(h.ui.shift, null, 'a new channel starts live: the badge goes');
});

test('left/right still switch groups when the picture cannot rewind', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    h.app.key('ArrowRight');
    assert.deepEqual(h.player.seeks, []);
    assert.deepEqual(h.player.played, [1, 3]);
});

test('with the list open, left/right still move between its columns', async () => {
    const h = harness({ token: 't', channelAnswers: [GROUPED] });
    h.app.start();
    await tick();
    h.player.seekable = true;
    h.app.key('Enter');
    h.app.key('ArrowRight');
    assert.equal(h.ui.view.focus, 'groups');
    assert.deepEqual(h.player.seeks, []);
});

// Sharing the playlist with other TVs: Globo (13) and Globo News (14) are playlist channels.
const CONFLICT = { conflict: [{ tv: 'Sala', channelId: 13, channel: 'Globo' }] };

test('a playlist channel asks the server before playing; cameras play at once and are reported', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, [1]);
    assert.deepEqual(h.api.tuneCalls, [[11, false]], 'the camera is reported');
    h.app.key('ChannelUp');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[12, false]]);
    h.app.key('3');
    await h.runTimers(1500);
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[13, false]]);
    assert.deepEqual(h.player.played, [1, 2, 3]);
});

test('a full playlist asks: join the other TV, take the place, or go back', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    h.api.tuneAnswers.push(CONFLICT);
    h.app.key('4'); // Globo News
    fire(h, 1500); // number entry commits
    assert.deepEqual(h.player.played, [2], 'nothing plays while asking');
    assert.equal(h.ui.choice.title, 'Sala está assistindo Globo');
    assert.deepEqual(h.ui.choice.options, ['Assistir Globo junto', 'Trocar mesmo assim (Sala para)', 'Cancelar']);
    h.app.key('ArrowDown');
    assert.equal(h.ui.choice.index, 1);
    h.app.key('Enter'); // take the place
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, true]]);
    assert.deepEqual(h.player.played, [2, 4]);
});

test('joining plays the channel the other TV is on', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    h.api.tuneAnswers.push(CONFLICT);
    h.app.key('4');
    fire(h, 1500);
    h.app.key('Enter'); // first option: join
    assert.deepEqual(h.player.played, [2, 3]);
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[13, false]]);
});

test('cancel (or Back) goes back to what was on, and Back then still means the channel before it', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    h.app.key('ChannelUp'); // Garagem
    h.api.tuneAnswers.push(CONFLICT);
    h.app.key('4');
    fire(h, 1500);
    h.app.key('Back'); // cancel
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.player.played, [1, 2, 2], 'back on Garagem');
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played.slice(-1), [1], 'Back goes to Jardim, not to the refused channel');
});

test('when the server cannot be asked, the channel plays anyway', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.api.tuneAnswers.push(err('network'));
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [3, 4]);
});

test('a TV whose place was taken stops, frees it, does not retry, and may follow', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 14, channel: 'Globo News' } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    assert.ok(h.log.includes('player stop'));
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false]], 'the place is freed at once');
    assert.equal(h.ui.choice.title, 'Sala trocou para Globo News');
    assert.deepEqual(h.ui.choice.options, ['Assistir Globo News', 'OK']);
    h.app.playerError('closed 1006');
    fire(h, 5000);
    assert.deepEqual(h.player.played, [3], 'no retry that would take the place back');
    h.app.key('Enter'); // follow
    assert.deepEqual(h.player.played, [3, 4]);
});

test('OK on a taken notice stays stopped with a message', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 14, channel: 'Globo News' } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    h.app.key('ArrowDown');
    h.app.key('Enter');
    assert.ok(h.log.some((l) => l.startsWith('message Parado')));
    assert.deepEqual(h.player.played, [3]);
});

test('when a TV it shared the channel with changes it, this one follows and says who', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 14, channel: 'Globo News', follow: true } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    assert.equal(h.ui.choice, null, 'no question: it just follows');
    assert.ok(h.log.includes('player stop'), 'the old channel is let go first');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, false]]);
    await tick();
    assert.deepEqual(h.player.played, [3, 4]);
    const shown = h.log.lastIndexOf('notice Sala mudou o canal para Globo News');
    assert.ok(shown >= 0, h.log.join('\n'));
    assert.ok(h.log.lastIndexOf('clear notice') < shown, 'the message stays up for a while');
    fire(h, 6000);
    assert.ok(h.log.lastIndexOf('clear notice') > shown, 'and then goes away');
    assert.ok(!h.log.slice(shown).includes('clear message'), 'only the notice is cleared, never an error shown since');
});

test('following a channel this TV does not list stops like a take-over', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 999, channel: 'Hidden', follow: true } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false]], 'the place is freed');
    assert.equal(h.ui.choice.title, 'Sala trocou para Hidden');
});

test('a notice while on a camera changes nothing', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 14, channel: 'Globo News' } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    assert.equal(h.ui.choice, null);
    assert.ok(!h.log.includes('player stop'));
});

test('suspending tells the server this TV plays nothing', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.suspend();
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false]]);
});

test('the list tags channels other TVs are playing', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.api.watchingAnswer = [{ tv: 'Sala', channelId: 13, channel: 'Globo' }, { tv: 'Quarto', channelId: 13, channel: 'Globo' }];
    h.app.start();
    await tick();
    h.app.key('Enter');
    await tick();
    const row = h.ui.view.channels.items.find((c) => c.number === 3);
    assert.equal(row.watch, 'Sala, Quarto');
});

test('leaving the app tells the server this TV plays nothing', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.key('Back');
    h.app.key('Back'); // exit dialog
    h.app.key('ArrowLeft'); // Sair
    h.app.key('Enter');
    assert.equal(h.exits.length, 1);
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false]]);
});

test('the clock shows the server time in the server time zone while the list is open', async () => {
    // The TV's own clock says 1970 (clock.t = 0); the server says 23:30 UTC, at UTC-3.
    const h = harness({ token: 't', infoAnswer: { serverVersion: '1', time: Date.UTC(2026, 10, 26, 23, 30), utcOffset: -3 * 3600 } });
    h.app.start();
    await tick();
    h.app.key('Enter');
    assert.notEqual(h.ui.clock, null, 'a clock at once (the TV time until the server answers)');
    await tick();
    assert.equal(h.ui.clock, 20 * 60 + 30, '20:30 at the server');
    h.clock.t += 60 * 1000;
    fire(h, 1000); // the panel's refresh, every second
    assert.equal(h.ui.clock, 20 * 60 + 31);
});

test('the TV reports its details with the app version once per start', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', '6'], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    assert.deepEqual(h.api.deviceCalls, [{ model: 'UN50DU8000GXZD', ip: '192.168.1.21', app: '0.5.0-tv' }]);
    await h.runTimers(0); // the list changed on the server: reloaded
    await tick();
    await h.runTimers(0);
    await tick();
    assert.equal(h.api.deviceCalls.length, 1, 'not again on a reload');
});

test('a report the server did not take is sent again on the next load', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', '6'], storage: { 'tvlive.lastChannel': '3' } });
    h.api.deviceAnswers.push(err('network'));
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    await h.runTimers(0);
    await tick();
    assert.equal(h.api.deviceCalls.length, 2);
});

test('Outras TVs lists what each other TV watches; OK there watches the same', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.watchingAnswer = [
        { tv: 'Cozinha', channelId: 14, channel: 'Globo News' },
        { tv: 'Sala', channelId: 11, channel: 'Jardim' },
        { tv: 'Escritório', channelId: 14, channel: 'Globo News' },
        { tv: 'Quarto', channelId: 999, channel: 'Not in this list' }
    ];
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowDown'); // Recentes
    h.app.key('ArrowDown'); // Câmeras
    h.app.key('ArrowDown'); // Outras TVs
    await tick();
    assert.equal(h.ui.view.mode, 'tvs');
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.number, c.name, c.watch]),
        [[4, 'Globo News', 'Cozinha'], [1, 'Jardim', 'Sala'], [4, 'Globo News', 'Escritório']],
        'one row per TV, tagged with its name; a channel this TV lacks left out');
    assert.equal(h.ui.view.groups.items[0].name, 'Outras TVs', 'one plain list');
    h.app.key('ArrowRight'); // into the list, on Cozinha
    h.app.key('Enter');
    assert.deepEqual(h.player.played, [2, 4], 'plays what Cozinha watches');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, false]]);
});

test('Outras TVs with no other TV watching says so', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowDown'); // Recentes
    h.app.key('ArrowDown'); // Câmeras
    h.app.key('ArrowDown'); // Outras TVs
    await tick();
    assert.equal(h.ui.view.mode, 'tvs');
    assert.deepEqual(h.ui.view.channels.items, []);
});

test('the other TVs list follows the server while it is shown', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowDown'); // Recentes
    h.app.key('ArrowDown'); // Câmeras
    h.app.key('ArrowDown'); // Outras TVs
    await tick();
    assert.deepEqual(h.ui.view.channels.items, []);
    h.api.watchingAnswer = [{ tv: 'Cozinha', channelId: 13, channel: 'Globo' }];
    await h.runTimers(3000); // asked again while the list is open
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.watch]), [['Globo', 'Cozinha']]);
});

test('player errors go to the server log, with the channel', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.playerError('append failed: QuotaExceededError full');
    h.app.playerError('append failed: QuotaExceededError full'); // the retry failing the same way
    h.app.playerError('closed 1006');
    const errors = h.api.logs.map((l, i) => [l, h.api.logLevels[i]]).filter(([l]) => l.startsWith('player'));
    assert.deepEqual(errors, [['player error on 3 Globo: append failed: QuotaExceededError full', 'error'],
        ['player error on 3 Globo: closed 1006', 'error']]);
});

test('the app says it started, with its version, in the server log', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    assert.deepEqual(h.api.logs.filter((l) => l.startsWith('app ')), ['app 0.5.0-tv started']);
});

test('Outras TVs also lists the TVs that are off, with the channel they played last', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '4' } });
    h.api.othersAnswer = [
        { tv: 'Cozinha', online: true, playing: true, channelId: 14, channel: 'Globo News' },
        { tv: 'Escritório', online: true, playing: false, channelId: 14, channel: 'Globo News' },
        { tv: 'Sala', online: false, playing: false, channelId: 13, channel: 'Globo' },
        { tv: 'Varanda', online: false, playing: false, channelId: 0, channel: '' }
    ];
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight'); // groups, on Notícias
    h.app.key('ArrowUp'); // Abertos: Globo, last on the off Sala
    assert.deepEqual([h.ui.view.channels.items[0].number, h.ui.view.channels.items[0].watch, h.ui.view.channels.items[0].idle], [3, '', ''],
        'an off TV is no tag in the other lists');
    h.app.key('ArrowLeft');
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowDown'); // Recentes
    h.app.key('ArrowDown'); // Câmeras
    h.app.key('ArrowDown'); // Outras TVs
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.number, c.watch, c.idle]),
        [[4, 'Cozinha', ''], [4, '', 'Escritório'], [3, '', 'Sala']],
        'one row per TV: playing ones tagged as watching, the others as idle; a TV that never played has no row');
    h.app.key('ArrowRight');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Globo, last on Sala
    h.app.key('Enter');
    assert.deepEqual(h.player.played, [4, 3], 'OK plays the channel the off TV was on');
});

// --- The LG Magic Remote's pointer ----------------------------------------------------

test('pointer: hovering a row highlights it, clicking it plays it', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter'); // the list, on Garagem (Câmeras: Jardim, Garagem)
    h.app.point('channels', 0, false);
    assert.deepEqual([h.ui.view.focus, h.ui.view.current.number], ['channels', 1]);
    assert.deepEqual(h.player.played, [2], 'hovering tunes nothing');
    h.app.point('channels', 0, true);
    assert.deepEqual(h.player.played, [2, 1]);
});

test('pointer: groups show their channels on hover; a click goes back to them', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.point('groups', 1, false);
    assert.deepEqual([h.ui.view.focus, h.ui.view.group], ['groups', 'Notícias']);
    h.app.point('groups', 1, true);
    assert.deepEqual([h.ui.view.focus, h.ui.view.current.number], ['channels', 4]);
});

test('pointer: menu items switch the list on hover; the star toggles a favorite', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.point('star', 1, true); // Garagem's star
    assert.deepEqual(h.api.favoriteCalls, [[12, true]]);
    h.app.point('menu', 1, false); // Favoritos
    assert.deepEqual([h.ui.view.mode, h.ui.view.focus], ['favorites', 'menu']);
    h.app.point('menu', 5, true); // Todos os canais
    assert.equal(h.ui.view.mode, 'all');
});

test('pointer: a click outside the list closes it; with it closed, a click opens it', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    h.app.point('channels', 0, true); // the list is closed: rows are not there
    assert.equal(h.ui.isListOpen(), false);
    h.app.point('screen', 0, true);
    assert.equal(h.ui.isListOpen(), true);
    h.app.point('screen', 0, true);
    assert.equal(h.ui.isListOpen(), false);
    assert.deepEqual(h.player.played, [2]);
});

test('pointer: hovering the last row on screen does not scroll the list', async () => {
    const many = Array.from({ length: 30 }, (_, i) => ({ id: 100 + i, number: i + 1, name: 'Ch ' + (i + 1), group: 'All', kind: 'stream', url: 'http://x/' + i }));
    const h = harness({ token: 't', channelAnswers: [many], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    const start = h.ui.view.channels.start;
    const rows = h.ui.view.channels.items.length;
    h.app.point('channels', rows - 1, false);
    assert.equal(h.ui.view.channels.start, start, 'the window stays');
    assert.equal(h.ui.view.current.number, start + rows);
    h.app.wheel(1); // the controller's wheel scrolls
    assert.equal(h.ui.view.channels.start, start + 1);
    assert.equal(h.ui.view.current.number, start + rows + 1, 'the row under the pointer');
});

test('pointer: the wheel scrolls the open list and never zaps', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    h.app.wheel(1);
    assert.deepEqual(h.player.played, [1], 'the list is closed: no channel change');
    press(h, 'Enter');
    h.app.wheel(1);
    assert.equal(h.ui.view.current.number, 2);
    h.app.wheel(-1);
    assert.equal(h.ui.view.current.number, 1);
    assert.deepEqual(h.player.played, [1]);
});

test('pointer: dialog options highlight on hover and are picked by a click', async () => {
    const notice = { version: '5', notice: { by: 'Sala', channelId: 14, channel: 'Globo News' } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    h.app.point('choice', 1, false);
    assert.equal(h.ui.choice.index, 1);
    h.app.point('screen', 0, true); // a click beside the dialog: nothing
    assert.notEqual(h.ui.choice, null);
    h.app.point('choice', 0, true); // Assistir Globo News
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.player.played, [3, 4]);
});

test('pointer: the exit dialog buttons', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('Back');
    h.app.key('Back');
    assert.equal(h.ui.exit, 'no');
    h.app.point('exit-yes', 0, false);
    assert.equal(h.ui.exit, 'yes');
    h.app.point('exit-no', 0, true);
    assert.equal(h.ui.exit, null);
    assert.equal(h.exits.length, 0);
    h.app.key('Back');
    h.app.key('Back');
    h.app.point('exit-yes', 0, true);
    assert.equal(h.exits.length, 1);
});

// toRecent: open the list and hover Recentes in the menu (Buscar, Favoritos, Recentes).
async function toRecent(h) {
    press(h, 'Enter');
    await tick();
    toMenu(h);
    h.app.key('ArrowDown'); // Favoritos
    h.app.key('ArrowDown'); // Recentes
    await tick();
}

test('menu: Recentes lists the channels this TV played last, newest first, from the server', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.recentAnswer = [14, 999, 11, 13];
    h.app.start();
    await tick();
    await toRecent(h);
    assert.equal(h.api.recentCalls, 1);
    assert.equal(h.ui.view.mode, 'recent');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [4, 1, 3], 'newest first; a channel this TV lacks left out');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Recentes'], 'one plain list, not grouped');
    h.app.key('ArrowRight'); // into the list, on Globo News
    h.app.key('ArrowDown'); // Jardim
    h.app.key('Enter');
    assert.deepEqual(h.player.played, [2, 1], 'tunes from the recent channels');
    h.app.key('Back'); // the list closes
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [2, 1, 2], 'CH+ then zaps every channel, not the recent ones');
});

test('Recentes asks the server again each time it is shown', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.recentAnswer = [13];
    h.app.start();
    await tick();
    await toRecent(h);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3]);
    h.api.recentAnswer = [12, 13];
    h.app.key('ArrowUp'); // Favoritos
    h.app.key('ArrowDown'); // Recentes again
    await tick();
    assert.equal(h.api.recentCalls, 2);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [2, 3]);
});

test('Recentes is empty before anything was watched, and when the server cannot answer', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    await toRecent(h);
    assert.equal(h.ui.view.mode, 'recent');
    assert.deepEqual(h.ui.view.channels.items, []);
    h.api.recentAnswer = err('network');
    h.app.key('ArrowUp');
    h.app.key('ArrowDown');
    await tick();
    assert.deepEqual(h.ui.view.channels.items, [], 'no error, nothing listed');
});

// remoteNotice: the long-poll brings a channel change made in the admin.
function remoteHarness(lastChannel, notice) {
    const answer = { version: '5', notice: Object.assign({ by: 'ana@example.com', remote: true }, notice) };
    return harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', answer], storage: { 'tvlive.lastChannel': lastChannel } });
}

async function deliver(h) {
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
}

test('a channel changed from the panel tunes at once and says who changed it', async () => {
    const h = remoteHarness('3', { channelId: 14, channel: 'Globo News' });
    await deliver(h);
    assert.equal(h.ui.choice, null, 'no question');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, false]]);
    assert.deepEqual(h.player.played, [3, 4]);
    const shown = h.log.lastIndexOf('notice ana@example.com trocou o canal para Globo News');
    assert.ok(shown >= 0, h.log.join('\n'));
    fire(h, 6000);
    assert.ok(h.log.lastIndexOf('clear notice') > shown, 'the message goes away');
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played, [3, 4, 3], 'Back returns to what was on before');
});

test('a forced change from the panel takes the playlist place', async () => {
    const h = remoteHarness('3', { channelId: 14, channel: 'Globo News', force: true });
    await deliver(h);
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, true]]);
});

test('a change from the panel works on a camera too and closes the open list', async () => {
    const h = remoteHarness('1', { channelId: 13, channel: 'Globo' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true);
    await tick();
    await h.runTimers(0);
    await tick();
    assert.equal(h.ui.isListOpen(), false);
    assert.deepEqual(h.player.played, [1, 3]);
});

test('a change from the panel to the channel already on only says so', async () => {
    const h = remoteHarness('3', { channelId: 13, channel: 'Globo' });
    await deliver(h);
    assert.deepEqual(h.player.played, [3], 'no restart');
    assert.ok(h.log.includes('notice ana@example.com trocou o canal para Globo'));
});

test('a change from the panel to a channel this TV lacks says so and keeps playing', async () => {
    const h = remoteHarness('3', { channelId: 999, channel: 'Hidden' });
    await deliver(h);
    assert.deepEqual(h.player.played, [3]);
    assert.ok(h.log.includes('message Canal Hidden indisponível nesta TV'), h.log.join('\n'));
});

test('an unsupported channel says so and does not retry', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.timers.splice(0);
    h.app.playerError('unsupported');
    assert.ok(h.log.includes('message Este canal não toca neste navegador'), h.log.join('\n'));
    assert.equal(h.timers.filter((t) => t.ms === 5000).length, 0, 'no retry');
    assert.deepEqual(h.api.logs.slice(-1), ['player error on 3 Globo: unsupported'], 'told to the server log');
});

test('other player errors still retry', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.timers.splice(0);
    h.app.playerError('go2rtc: mse: streams: exec: timeout');
    assert.equal(h.timers.filter((t) => t.ms === 5000).length, 1);
});

test('unlinked browser shows the message and stops', async () => {
    const h = harness({ token: 't', linkOnly: true, channelAnswers: [err('unpaired')] });
    h.app.start();
    await tick();
    await tick();
    assert.ok(h.log.includes('message Este navegador foi desvinculado. Recarregue a página para vinculá-lo de novo.'), h.log.join('\n'));
    assert.equal(h.api.pairCalls, 0, 'no pairing code in a browser');
    assert.ok(!h.log.some((l) => l.indexOf('pairing') === 0));
    const changes = h.api.changeCalls.length;
    await h.runTimers(0);
    await h.runTimers(10000);
    assert.equal(h.api.changeCalls.length, changes, 'nothing asked of the server after');
});

test('a browser without a token stops at the unlinked message too', async () => {
    const h = harness({ linkOnly: true });
    h.app.start();
    await tick();
    assert.equal(h.api.pairCalls, 0);
    assert.ok(h.log.some((l) => l.indexOf('message Este navegador foi desvinculado') === 0));
});

test('a channel that cannot play stops its player and frees its place', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.playerError('unsupported: go2rtc: mse: streams: codecs not matched: video:MPEG2 => video:H264');
    assert.ok(h.log.includes('player stop'), 'its go2rtc socket closes');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false]], 'the playlist place is freed');
    assert.ok(h.log.includes('message Este canal não toca neste navegador'));
    assert.ok(h.api.logs.slice(-1)[0].indexOf('codecs not matched') > 0, 'the reason reaches the server log');
});

test('the web player opened on a channel (Watch here on the TVs page) plays it first', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' }, startChannelId: 14 });
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, [4], 'Globo News, not the remembered Garagem');
    h.app.key('Back');
    fire(h, 400);
    assert.deepEqual(h.player.played, [4], 'nothing before it to go back to');
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played.slice(-1), [3], 'zapping goes on from there (past the cameras)');
});

test('a start channel no longer listed says so and plays the remembered one', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' }, startChannelId: 999 });
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, [2]);
    assert.ok(h.log.includes('message O canal da TV não está nesta lista'), h.log.join('\n'));
});

test('the start channel only counts once: a reload keeps what is on', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' }, startChannelId: 14 });
    h.app.start();
    await tick();
    h.app.key('ChannelDown'); // 3
    h.app.refresh();
    await tick();
    assert.deepEqual(h.player.played, [4, 3]);
});

// The web player in portrait keeps the list open under the video ("pinned").
const bigList = (n) => {
    const big = [];
    for (let i = 1; i <= n; i++) big.push({ id: i, number: i, name: 'Ch ' + i, group: 'All', kind: 'stream', url: 'http://x/' + i });
    return big;
};

test('a pinned list opens as soon as the channels load', async () => {
    const h = harness({ token: 't' });
    h.app.pinList(true);
    assert.equal(h.ui.isListOpen(), false, 'no channels yet: nothing to show');
    h.app.start();
    await tick();
    assert.equal(h.ui.isListOpen(), true);
});

test('pinning opens a closed list at once', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    assert.equal(h.ui.isListOpen(), false);
    h.app.pinList(true);
    assert.equal(h.ui.isListOpen(), true);
});

test('a pinned list never closes: not after the idle time, not on Back, a tap on the video or OK on the playing channel', async () => {
    const h = harness({ token: 't' });
    h.app.pinList(true);
    h.app.start();
    await tick();
    await h.runTimers(5000);
    assert.equal(h.ui.isListOpen(), true, 'idle');
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), true, 'Back');
    h.app.point('screen', 0, true);
    assert.equal(h.ui.isListOpen(), true, 'a tap on the video');
    press(h, 'Enter'); // OK on the channel already playing
    assert.equal(h.ui.isListOpen(), true, 'OK on the playing channel');
    assert.ok(!h.log.includes('list closed'));
});

test('a pinned list still tunes the channel picked in it', async () => {
    const h = harness({ token: 't' });
    h.app.pinList(true);
    h.app.start();
    await tick();
    press(h, 'ArrowDown');
    press(h, 'Enter');
    assert.deepEqual(h.player.played, [1, 2]);
    assert.equal(h.ui.isListOpen(), true);
});

test('unpinning (back to landscape) lets the list close after the idle time again', async () => {
    const h = harness({ token: 't' });
    h.app.pinList(true);
    h.app.start();
    await tick();
    h.app.pinList(false);
    assert.equal(h.ui.isListOpen(), true, 'it stays until the idle time');
    await h.runTimers(5000);
    assert.equal(h.ui.isListOpen(), false);
});

test('a pinned list stays open when someone changes the channel from the TVs page', async () => {
    const notice = { version: '5', notice: { by: 'ana', remote: true, channelId: 13, channel: 'Globo' } };
    const h = harness({ token: 't', channelAnswers: [copyFavs()], changeAnswers: ['5', notice], storage: { 'tvlive.lastChannel': '1' } });
    h.app.pinList(true);
    h.app.start();
    await tick();
    await tick();
    await h.runTimers(0);
    await tick();
    assert.deepEqual(h.player.played, [1, 3], 'the remote change tuned');
    assert.equal(h.ui.isListOpen(), true);
    assert.ok(!h.log.includes('list closed'));
});

test('the list draws as many rows as the ui says fit, once it is on screen', async () => {
    const h = harness({ token: 't', channelAnswers: [bigList(40)] });
    h.ui.fitRows = () => (h.ui.listOpen ? 20 : null); // measured only while shown
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.channels.items.length, 20);
});

test('without a measure (the TVs) the list keeps 12 rows', async () => {
    const h = harness({ token: 't', channelAnswers: [bigList(40)] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.channels.items.length, 12);
});

test('relayout redraws an open list with the rows that fit now', async () => {
    const h = harness({ token: 't', channelAnswers: [bigList(40)] });
    let rows = 20;
    h.ui.fitRows = () => (h.ui.listOpen ? rows : null);
    h.app.start();
    await tick();
    press(h, 'Enter');
    rows = 8; // the phone turned
    h.app.pinList(false);
    assert.equal(h.ui.view.channels.items.length, 8);
});

// Cameras: their own menu entry (Câmeras), left out of Todos os canais; zapping stays
// among cameras on a camera and skips them on a channel. FAVS: cameras 1, 2; channels 3, 4.

test('the menu has Câmeras after Recentes', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.deepEqual(h.ui.view.menu.items.map((m) => m.id), ['search', 'favorites', 'recent', 'cameras', 'tvs', 'all']);
});

test('Todos os canais leaves the cameras out', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'all');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Abertos', 'Notícias']);
});

test('Câmeras lists every camera in one plain list and tunes from it', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    h.app.key('ArrowDown'); // favorites
    h.app.key('ArrowDown'); // recent
    h.app.key('ArrowDown'); // cameras
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'cameras');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Câmeras'], 'one plain list');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [1, 2]);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.deepEqual(h.player.played, [3, 2]);
});

test('the list opens on Câmeras while a camera plays', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'cameras');
    assert.ok(h.ui.view.channels.items.some((c) => c.selected && c.number === 2), 'on the playing camera');
});

test('on a camera, CH+/CH- and the arrows step through the cameras only', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('ChannelUp');
    h.app.key('ArrowUp');
    assert.deepEqual(h.player.played, [1, 2, 1, 2]);
});

test('on a channel, CH+/CH- skip the cameras', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('ChannelUp');
    h.app.key('ChannelDown');
    assert.deepEqual(h.player.played, [3, 4, 3, 4]);
});

test('on a channel, group jumps skip the cameras group', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '4' } });
    h.app.start();
    await tick();
    h.app.key('ArrowRight'); // Notícias → (Câmeras skipped) → Abertos
    h.app.key('ArrowLeft');
    assert.deepEqual(h.player.played, [4, 3, 4]);
});

test('a camera number typed on a channel still tunes it', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.key('2');
    await h.runTimers(1500);
    assert.deepEqual(h.player.played, [3, 2]);
});
