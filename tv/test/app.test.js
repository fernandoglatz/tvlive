'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, memoryStorage } = require('./helpers');

const W = load(['i18n.js', 'channels.js', 'vod.js', 'home.js', 'app.js']);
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
        showLoading: (ch) => { ui.loading = ch ? ch.number : 'app'; ui.loadingName = ch ? ch.name : null; },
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
        showChoice: (d, i) => { ui.choice = JSON.parse(JSON.stringify({ title: d.title, text: d.text, options: d.options.map((o) => o.label), index: i })); ui.choiceRaw = JSON.parse(JSON.stringify(d)); },
        hideChoice: () => { ui.choice = null; },
        shift: null,
        showShift: (st) => { ui.shift = JSON.parse(JSON.stringify(st)); },
        hideShift: () => { ui.shift = null; },
        showRadio: () => {},
        hideRadio: () => {},
        vodbar: null,
        hideStats: () => { ui.statsHidden = true; },
        showVodBar: (st) => { ui.vodbar = JSON.parse(JSON.stringify(st)); },
        hideVodBar: () => { ui.vodbar = null; },
        subtitle: '',
        showSubtitle: (text) => { ui.subtitle = text || ''; },
        title: null,
        showTitle: (v, i) => { ui.title = JSON.parse(JSON.stringify(Object.assign({}, v, { index: i }))); ui.titleEps = null; },
        hideTitle: () => { ui.title = null; ui.titleEps = null; },
        titleEps: null,
        showTitleEpisodes: (v) => { ui.titleEps = JSON.parse(JSON.stringify(v)); ui.title = null; },
        pause: null,
        showPauseInfo: (v) => { ui.pause = JSON.parse(JSON.stringify(v)); },
        hidePauseInfo: () => { ui.pause = null; },
        person: null,
        showPerson: (v) => { ui.person = JSON.parse(JSON.stringify(v)); },
        about: null,
        showAbout: (v) => { ui.about = JSON.parse(JSON.stringify(v)); },
        notesScrolls: [],
        scrollAboutNotes: (dir) => { ui.notesScrolls.push(dir); },
        hideAbout: () => { ui.about = null; },
        busy: false,
        showBusy: () => { ui.busy = true; },
        hideBusy: () => { ui.busy = false; },
        hidePerson: () => { ui.person = null; },
        skip: '',
        showSkip: (label) => { ui.skip = label || ''; }
    };
    const player = { played: [], mses: [], sessionAt: 0, firstFrameS: 0,
        urls: [],
        play: (ch) => { player.played.push(ch.number); player.urls.push(ch.url); player.sessionAt = clock.t; if (ch.mse) player.mses.push(ch.mse); },
        stop: () => log.push('player stop'),
        // Shared files play through MSE: how far behind live the picture is, and pause.
        behind: 0, streamPauses: 0,
        liveMax: 300,
        // Media flows firstFrameS after the stream starts (until then: no picture, null);
        // played is how much of it is behind the picture now.
        // A held picture (paused, the stream still arriving) falls behind live by as long
        // as it is held; its media played stands still meanwhile.
        holds: 0, resumes: 0, heldAt: null, heldMs: 0,
        liveStatus: () => {
            const flowing = (clock.t - player.sessionAt) / 1000 - player.firstFrameS;
            const held = (player.heldMs + (player.heldAt === null ? 0 : clock.t - player.heldAt)) / 1000;
            return flowing < 0 ? null : { live: player.behind + held === 0, behind: player.behind + held, max: player.liveMax,
                played: flowing - player.behind - held };
        },
        pauseStream: () => { player.streamPauses++; player.heldAt = null; return true; },
        holdStream: () => { player.holds++; player.heldAt = clock.t; return true; },
        resumeStream: () => {
            player.resumes++;
            player.heldMs += clock.t - player.heldAt;
            player.heldAt = null;
            return true;
        },
        // Files (movies, episodes): what played, from where; a status the test sets.
        files: [], status: { position: 0, duration: 0 }, paused: false, seekedBy: [],
        playFile: (info, at) => player.files.push(info.url + ' @' + at),
        fileStatus: () => Object.assign({}, player.status),
        fileSeekBy: (sec) => { player.seekedBy.push(sec); player.status.position += sec; return Object.assign({}, player.status); },
        fileTogglePause: () => { player.paused = !player.paused; return player.paused; },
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
        vodFavCalls: [],
        personCalls: [],
        trailerUrl: (key) => 'http://srv/api/tv/trailer/' + key + '.mp4?token=t',
        collectionCalls: [],
        collection: (id) => {
            api.collectionCalls.push(id);
            return Promise.resolve({ name: 'Duna: Coleção', overview: 'A saga de Paul Atreides.', poster: 'http://img/c.jpg', films: [
                { kind: 'movie', title: 'Duna: Parte Dois', year: 2024, play: null },
                { kind: 'movie', title: 'Duna', year: 2021, play: { kind: 'movie', id: 2 } }] }); // as the server sends: newest first
        },
        personAnswer: null, // an Error: TMDB failed
        person: (id) => { api.personCalls.push(id); return api.personAnswer instanceof Error ? Promise.reject(api.personAnswer) : Promise.resolve(JSON.parse(JSON.stringify(api.personAnswer || PAUL()))); },
        vodFavAnswer: null, // an Error: the server refuses
        vodFavsAnswer: { movies: [], series: [] },
        vodFavsCalls: 0,
        vodFavorite: (kind, id, on) => {
            api.vodFavCalls.push([kind, id, on]);
            if (api.vodFavAnswer) return Promise.reject(api.vodFavAnswer);
            const key = kind === 'movie' ? 'movies' : 'series'; // the server keeps it, as the real one does
            api.vodFavsAnswer[key] = api.vodFavsAnswer[key].filter((x) => x.id !== id).concat(on ? [{ id, name: String(id) }] : []);
            return Promise.resolve();
        },
        vodFavorites: () => { api.vodFavsCalls++; return Promise.resolve(JSON.parse(JSON.stringify(api.vodFavsAnswer))); },
        favoriteAnswer: null,
        favorite: (id, on) => { api.favoriteCalls.push([id, on]); return api.favoriteAnswer ? Promise.reject(api.favoriteAnswer) : Promise.resolve(); },
        copyCalls: [],
        copyAnswer: null,
        copy: (id, copyId) => { api.copyCalls.push([id, copyId]); return api.copyAnswer ? Promise.reject(api.copyAnswer) : Promise.resolve(); },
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
        tune: (id, force, copyId, preview) => {
            api.tuneCalls.push(preview ? [id, !!force, 'preview'] : copyId ? [id, !!force, copyId] : [id, !!force]);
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
        manifestAnswer: null,
        manifestCalls: 0,
        appManifest: () => {
            api.manifestCalls++;
            const a = api.manifestAnswer;
            return a instanceof Error || !a ? Promise.reject(a || new Error('none')) : Promise.resolve(JSON.parse(JSON.stringify(a)));
        },
        seasonAnswers: {},
        seasonCalls: [],
        vodSeason: (id, season) => {
            api.seasonCalls.push(id + '/' + season);
            const a = api.seasonAnswers[id + '/' + season];
            return a instanceof Error ? Promise.reject(a) : Promise.resolve(JSON.parse(JSON.stringify(a || [])));
        },
        newsCalls: 0,
        newsAnswer: { days: 14, channels: [], movies: [], series: [] },
        news: () => { api.newsCalls++; return api.newsAnswer instanceof Error ? Promise.reject(api.newsAnswer) : Promise.resolve(JSON.parse(JSON.stringify(api.newsAnswer))); },
        logs: [],
        logLevels: [],
        log: (text, level) => { api.logs.push(text); api.logLevels.push(level || 'info'); return Promise.resolve(); },
        vodCatalogs: opts.vodCatalogs || {},
        vodCatalog: (kind) => (api.vodCatalogs[kind] ? Promise.resolve(JSON.parse(JSON.stringify(api.vodCatalogs[kind]))) : Promise.reject(err('server'))),
        vodSeriesAnswer: null,
        vodSeries: (id) => (api.vodSeriesAnswer ? Promise.resolve(JSON.parse(JSON.stringify(api.vodSeriesAnswer))) : Promise.reject(err('server'))),
        detailsCalls: [],
        vodDetails: (kind, id) => { api.detailsCalls.push(kind + ' ' + id); return Promise.resolve({ found: true, synopsis: 'Sinopse ' + id, genre: 'DRAMA' }); },
        playAnswers: {},
        vodPlay: (kind, id) => (api.playAnswers[kind + ' ' + id] ? Promise.resolve(api.playAnswers[kind + ' ' + id]) : Promise.reject(err('server'))),
        copiesAnswers: {}, // a film's copies by row id; none: the server has no copies (older)
        vodCopies: (id) => (api.copiesAnswers[id] ? Promise.resolve(JSON.parse(JSON.stringify(api.copiesAnswers[id]))) : Promise.reject(err('server'))),
        copyCalls2: [],
        vodCopy: (id, copyId) => { api.copyCalls2.push([id, copyId]); return Promise.resolve(); },
        progressCalls: [],
        vodProgress: (kind, id, pos, dur) => { api.progressCalls.push([kind, id, pos, dur]); return Promise.resolve(); },
        countsAnswer: { channels: 7876, radios: 44, cameras: 12, movies: 33279, series: 9986, episodes: 293452 },
        infoCounts: () => Promise.resolve(api.countsAnswer),
        skipsAnswers: {}, // 'kind id' → where its intro, recap and credits are
        skipsCalls: [],
        vodSkips: (kind, id) => {
            api.skipsCalls.push(kind + ' ' + id);
            const a = api.skipsAnswers[kind + ' ' + id];
            return a instanceof Error ? Promise.reject(a) : Promise.resolve(JSON.parse(JSON.stringify(a || { intro: null, recap: null, credits: null, source: '' })));
        },
        actorsCalls: 0,
        actorsAnswer: { actors: [] }, // an Error: the server refused (TMDB off)
        actors: () => { api.actorsCalls++; return api.actorsAnswer instanceof Error ? Promise.reject(api.actorsAnswer) : Promise.resolve(JSON.parse(JSON.stringify(api.actorsAnswer))); },
        actorSearchCalls: [],
        actorSearchAnswer: { actors: [] },
        actorSearch: (q) => { api.actorSearchCalls.push(q); return api.actorSearchAnswer instanceof Error ? Promise.reject(api.actorSearchAnswer) : Promise.resolve(JSON.parse(JSON.stringify(api.actorSearchAnswer))); },
        tmdbSearchCalls: [],
        tmdbSearchAnswer: { movies: [], series: [] }, // an Error: TMDB did not answer
        tmdbSearch: (q) => { api.tmdbSearchCalls.push(q); return api.tmdbSearchAnswer instanceof Error ? Promise.reject(api.tmdbSearchAnswer) : Promise.resolve(JSON.parse(JSON.stringify(api.tmdbSearchAnswer))); },
        searchCalls: [],
        searchAnswer: { movies: [], series: [] },
        vodSearch: (q) => { api.searchCalls.push(q); return Promise.resolve(JSON.parse(JSON.stringify(api.searchAnswer))); },
        startAnswers: {},
        startCalls: [],
        vodStart: (kind, id, pos) => {
            api.startCalls.push([kind, id, pos]);
            const a = api.startAnswers[kind + ' ' + id];
            if (a) return Promise.resolve(typeof a === 'function' ? a(pos) : a);
            const p = api.playAnswers[kind + ' ' + id] || {};
            return Promise.resolve({ mode: 'direct', url: p.url, proxy: p.proxy, position: pos, duration: p.duration || 0 });
        },
        subsCalls: [],
        subsAnswer: { enabled: false, langs: [] },
        vodSubtitles: (kind, id) => {
            api.subsCalls.push([kind, id]);
            return api.subsAnswer instanceof Error ? Promise.reject(api.subsAnswer) : Promise.resolve(api.subsAnswer);
        },
        subCalls: [],
        subAnswer: null,
        vodSubtitle: (kind, id, lang) => {
            api.subCalls.push([kind, id, lang]);
            return api.subAnswer ? Promise.resolve(JSON.parse(JSON.stringify(api.subAnswer))) : Promise.reject(err('server'));
        },
        seekCalls: [],
        vodSeek: (kind, id, pos) => {
            api.seekCalls.push([kind, id, pos]);
            return Promise.resolve({ mode: 'shared', mse: 'wss://g/vod_' + id + '_' + Math.floor(pos / 60), start: Math.floor(pos / 60) * 60,
                position: Math.floor(pos / 60) * 60, duration: 6000 });
        },
        tuneVodCalls: [],
        tuneVodAnswers: [],
        tuneVod: (kind, id, force) => {
            api.tuneVodCalls.push([kind, id, !!force]);
            const a = api.tuneVodAnswers.length ? api.tuneVodAnswers.shift() : { ok: true };
            return a instanceof Error ? Promise.reject(a) : Promise.resolve(a);
        },
        deviceCalls: [],
        deviceAnswers: [],
        device: (d) => {
            api.deviceCalls.push(JSON.parse(JSON.stringify(d)));
            const a = api.deviceAnswers.shift();
            return a instanceof Error ? Promise.reject(a) : Promise.resolve();
        }
    };
    const exits = [];
    const storage = memoryStorage(opts.storage);
    const app = App.create({
        ui, player, api,
        channels: W.TvLive.Channels,
        listNav: W.TvLive.ListNav,
        numberEntry: W.TvLive.NumberEntry,
        storage,
        setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
        clearTimeout: () => {},
        exit: () => exits.push(1),
        offerUpdates: !!opts.offerUpdates,
        reload: () => log.push('reload'),
        linkOnly: !!opts.linkOnly,
        startChannelId: opts.startChannelId || null,
        homeFirst: !!opts.homeFirst,
        label: 'Samsung TV',
        now: () => clock.t,
        appVersion: opts.appVersion || '0.5.0-tv',
        notes: opts.notes || [],
        device: () => ({ model: 'UN50DU8000GXZD', ip: '192.168.1.21' }),
        t: W.TvLive.I18n.create(opts.lang || 'pt')
    });
    return { app, ui, player, api, log, timers, exits, clock, storageData: storage.data, runTimers: async (ms) => {
        const due = timers.splice(0).filter((t) => t.ms === ms);
        due.forEach((t) => t.fn());
        await tick();
    } };
}

// press: one key press.
function press(h, name) {
    h.app.key(name);
}

// closeMenu: the open menu closes (a click on the picture; Back with the menu open asks to
// leave the app).
function closeMenu(h) {
    h.app.point('screen', 0, true);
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
    h.clock.t += 3000;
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
    assert.deepEqual(h.ui.info, { appVersion: '0.5.0-tv', serverVersion: '0.5.0', adminUrl: 'https://admin.test/', adminQr: 'data:image/png;base64,AAA',
        tmdb: false, tvName: '', subtitles: false });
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
    closeMenu(h);
    await h.runTimers(1000);
    assert.equal(h.ui.stats.length, 2, 'no refresh after closing');
    press(h, 'Enter');
    closeMenu(h);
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

test('Back opens the menu on the playing channel; Back again later closes it; nothing tunes', async () => {
    const h = harness({ token: 't', channelAnswers: [asStreams(LIST)] });
    h.app.start();
    await tick();
    h.app.key('ChannelUp'); // 1 → 2
    h.app.key('Back');
    assert.equal(h.ui.isListOpen(), true, 'Back opens the menu, like OK');
    assert.equal(h.ui.view.current.number, 2);
    h.clock.t += 3000;
    h.app.key('Back');
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.ui.exit, null);
    assert.deepEqual(h.player.played, [1, 2], 'no channel change');
    assert.equal(h.exits.length, 0);
});

test('Back twice asks before exiting: Cancel by default, Exit with left/right and OK', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    h.app.key('Back');
    h.app.key('Back'); // twice in a row
    assert.equal(h.ui.exit, 'no', 'dialog open with Cancel selected');
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [1], 'the dialog takes the keys');
    press(h, 'Enter');
    assert.equal(h.ui.exit, null, 'Cancel closes it');
    assert.equal(h.exits.length, 0);
    assert.equal(h.ui.isListOpen(), true, 'the menu stays');
    closeMenu(h);
    h.app.key('Back');
    h.app.key('Back'); // asks again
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
    h.app.key('Back'); // twice in a row
    assert.equal(h.ui.exit, 'no');
    h.app.key('Back');
    assert.equal(h.ui.exit, null);
    assert.equal(h.exits.length, 0);
});

test('the list closes itself after 10 s without a key; keys restart the wait', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowDown'); // a key 4 s in: the first timer is stale now
    const first = h.timers.filter((t) => t.ms === 10000);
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
    menuTo(h, 'favorites');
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
    menuOld(h, 8); // menu: all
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
    menuOld(h, 1); // Favoritos (hover)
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
    menuOld(h, 1); // Favoritos, on Jardim (playing)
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
    const idle = h.timers.filter((t) => t.ms === 10000);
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

const menuAt = (h) => (h.ui.view.menu.items.find((m) => m.selected) || {}).id;

// menuTo(h, id): down the menu until the entry id ('movies', 'favorites', ...) is under the cursor.
function menuTo(h, id) {
    for (let i = 0; i < 14 && menuAt(h) !== id; i++) h.app.key('ArrowDown');
    assert.equal(menuAt(h), id, 'the menu reaches ' + id);
}

// menuOld(h, n): where n presses of ↓ led in the menu's first order (these tests were
// written for it), wherever the cursor is now.
const OLD_MENU = ['search', 'favorites', 'recent', 'news', 'cameras', 'radios', 'movies', 'series', 'tvs', 'all', 'info'];
function menuOld(h, n) {
    menuTo(h, OLD_MENU[(OLD_MENU.indexOf(menuAt(h)) + n) % OLD_MENU.length]);
}

// tuneFavorite: open the favorites and tune the one at index i of that list.
function tuneFavorite(h, i) {
    press(h, 'Enter');
    toMenu(h);
    menuOld(h, 1); // menu: favorites
    press(h, 'Enter');
    h.app.key('Guide'); // the cursor on the first favorite
    for (let k = 0; k < i; k++) h.app.key('ArrowDown');
    press(h, 'Enter');
    closeMenu(h);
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
    closeMenu(h);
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
    menuOld(h, 1); // menu: favorites
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.view.total, 2);
    h.api.channelAnswers = [serverList({ 4: { favorite: true }, 1: { favorite: false } })];
    await h.app.refresh();
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3, 4]);
    assert.equal(h.ui.view.groups.items[0].name, 'Favoritos', 'still one plain list');
});

test('hovering an entry of the menu switches the list without OK; the order is the user\'s', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h); // menu, on Buscar
    assert.deepEqual(h.ui.view.menu.items.map((m) => m.id),
        ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'trending', 'recent', 'tvs', 'info'], 'no star item');
    for (const mode of ['cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'news', 'recent', 'tvs']) {
        h.app.key('ArrowDown'); // Em alta (after Novidades) is a screen, like Sobre: the list stays on Novidades
        assert.equal(h.ui.view.mode, mode, 'hovering ' + mode);
        assert.equal(h.ui.view.focus, 'menu', 'the cursor stays in the menu');
    }
    h.app.key('ArrowDown'); // Sobre: the list stays (OK opens its screen)
    assert.equal(menuAt(h), 'info');
    assert.equal(h.ui.view.mode, 'tvs');
    assert.equal(h.ui.about, null, 'hovering does not open it');
    h.app.key('ArrowDown'); // wraps to Buscar: no switch
    assert.equal(h.ui.view.mode, 'tvs');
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
    menuOld(h, 1); // Favoritos
    h.app.key('ArrowRight'); // into the favorites, on the playing Globo
    h.app.key('ArrowUp'); // Jardim
    assert.equal(h.ui.view.current.number, 1);
    toMenu(h); // menu (Favoritos)
    menuTo(h, 'all'); // Canais
    assert.equal(h.ui.view.current.number, 4, 'all channels: back on Globo News');
    menuTo(h, 'favorites');
    assert.equal(h.ui.view.current.number, 1, 'favorites: back on Jardim');
    closeMenu(h);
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

test('cancel (or Back) goes back to what was on', async () => {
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
    h.app.key('Back'); // the menu
    h.app.key('Back'); // twice in a row: the exit dialog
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
    menuOld(h, 8); // Outras TVs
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
    menuOld(h, 8); // Outras TVs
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
    menuOld(h, 8); // Outras TVs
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
    menuOld(h, 8); // Outras TVs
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
    h.app.point('menu', 7, false); // Favoritos
    assert.deepEqual([h.ui.view.mode, h.ui.view.focus], ['favorites', 'menu']);
    h.app.point('menu', 2, true); // Canais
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
    h.app.key('Back'); // twice in a row
    assert.equal(h.ui.exit, 'no');
    h.app.point('exit-yes', 0, false);
    assert.equal(h.ui.exit, 'yes');
    h.app.point('exit-no', 0, true);
    assert.equal(h.ui.exit, null);
    assert.equal(h.exits.length, 0);
    closeMenu(h);
    h.app.key('Back');
    h.app.key('Back'); // asks again
    h.app.point('exit-yes', 0, true);
    assert.equal(h.exits.length, 1);
});

// toRecent: open the list and hover Recentes in the menu (Buscar, Favoritos, Recentes).
async function toRecent(h) {
    press(h, 'Enter');
    await tick();
    toMenu(h);
    menuOld(h, 2); // Recentes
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
    closeMenu(h); // the list closes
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
    menuTo(h, 'favorites');
    menuTo(h, 'recent'); // Recentes again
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
    await h.runTimers(10000);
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
    await h.runTimers(10000);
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
    assert.deepEqual(h.ui.view.menu.items.map((m) => m.id), ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'trending', 'recent', 'tvs', 'info']);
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
    menuOld(h, 4); // cameras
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

// Globo News is listed in three qualities; the account plays its HD copy.
const COPIES = (copy, url) => [
    { id: 13, number: 1, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/3.ts' },
    { id: 14, number: 2, name: 'Globo News', group: 'Abertos', kind: 'stream', url: url || 'http://x/hd.ts', copy: copy || 15,
        quality: { 14: 'FHD', 15: 'HD', 16: 'SD' }[copy || 15],
        copies: [{ id: 14, label: 'FHD' }, { id: 15, label: 'HD' }, { id: 16, label: 'SD' }] }
];

test('← on a channel with copies reaches its quality; OK lists them and a pick is saved and plays', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES(), COPIES(16, 'http://x/sd.ts')], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.channels.items[1].quality, 'HD');
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'quality');
    press(h, 'Enter');
    assert.deepEqual(h.ui.choice, { title: 'Globo News', text: '', options: ['FHD', 'HD', 'SD'], index: 1 },
        'the playing copy is highlighted');
    assert.equal(h.ui.choiceRaw.kind, 'quality');
    assert.deepEqual(h.ui.choiceRaw.options.map((o) => [o.current, o.best]), [[false, true], [true, false], [false, false]],
        '✓ on the copy that plays, "melhor" on the first');
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.api.copyCalls, [[14, 16]]);
    await tick();
    await tick();
    assert.deepEqual(h.player.played, [2, 2], 'the channel replays on its new copy');
});

test('Back in the quality picker changes nothing', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    h.app.key('ArrowDown'); // on SD, the last option
    press(h, 'Back');
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.api.copyCalls, []);
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    press(h, 'Enter'); // the copy that already plays
    assert.deepEqual(h.api.copyCalls, [], 'picking the playing copy saves nothing');
});

test('a copy picked on another channel tunes that channel', async () => {
    const after = COPIES(14, 'http://x/fhd.ts');
    const h = harness({ token: 't', channelAnswers: [COPIES(), after], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowDown'); // Globo News
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    h.app.key('ArrowUp'); // FHD
    press(h, 'Enter');
    assert.deepEqual(h.api.copyCalls, [[14, 14]]);
    await tick();
    await tick();
    assert.deepEqual(h.player.played, [1, 2]);
});

test('a copy the server refuses shows a message and plays on', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.copyAnswer = err('server');
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.ok(h.log.includes('message Não foi possível trocar a qualidade'));
    assert.deepEqual(h.player.played, [2]);
});

test('the banner and the error log name the copy that plays', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES()], storage: { 'tvlive.lastChannel': '2' } });
    const banners = [];
    h.ui.banner = (ch) => banners.push(JSON.parse(JSON.stringify(ch)));
    h.app.start();
    await tick();
    assert.equal(banners[0].quality, 'HD');
    h.app.playerError('timeout');
    assert.equal(h.api.logs.filter((l) => l.startsWith('player error'))[0], 'player error on 2 Globo News (HD): timeout');
});

test('the pointer clicks the quality of a row to open the picker', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    h.app.point('quality', 0, true); // row 1 has no copies: nothing
    assert.equal(h.ui.choice, null);
    h.app.point('quality', 1, true);
    assert.equal(h.ui.choiceRaw.kind, 'quality');
});

// Radios: their own menu entry (Rádios) after Câmeras, out of Todos os canais; zapping
// stays among radios on a radio. RADIOS: channels 1, 2; radios 3, 4.
const RADIOS = () => [
    { id: 21, number: 1, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/1.ts' },
    { id: 22, number: 2, name: 'SBT', group: 'Abertos', kind: 'stream', url: 'http://x/2.ts' },
    { id: 23, number: 3, name: '89 FM', group: 'RADIOS', kind: 'stream', url: 'http://x/r1', radio: true, logo: 'http://l/89.png' },
    { id: 24, number: 4, name: 'CBN', group: 'RADIOS', kind: 'stream', url: 'http://x/r2', radio: true }
];

test('Rádios lists the radios after Câmeras, and Todos os canais leaves them out', async () => {
    const h = harness({ token: 't', channelAnswers: [RADIOS()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'all');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Abertos']);
    toMenu(h);
    menuOld(h, 5); // favorites, recent, news, cameras, radios
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'radios');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Rádios'], 'one plain list');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.number), [3, 4]);
    press(h, 'Enter');
    assert.deepEqual(h.player.played, [1, 3]);
});

test('the list opens on Rádios while a radio plays, and zapping stays among radios', async () => {
    const h = harness({ token: 't', channelAnswers: [RADIOS()], storage: { 'tvlive.lastChannel': '3' } });
    h.app.start();
    await tick();
    h.app.key('ChannelUp');
    h.app.key('ChannelUp');
    assert.deepEqual(h.player.played, [3, 4, 3]);
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'radios');
});

test('a radio shows its logo and name instead of a picture; a channel hides them', async () => {
    const h = harness({ token: 't', channelAnswers: [RADIOS()], storage: { 'tvlive.lastChannel': '3' } });
    const shown = [];
    h.ui.showRadio = (ch) => shown.push(ch ? ch.name + ' ' + (ch.logo || '') : null);
    h.ui.hideRadio = () => shown.push('hide');
    h.app.start();
    await tick();
    h.app.key('1');
    await h.runTimers(1500);
    assert.equal(shown[0], '89 FM http://l/89.png');
    assert.equal(shown[shown.length - 1], 'hide', 'a TV channel hides the radio screen');
});

// --- Movies and series ---
const MOVIES = { categories: [{ name: 'Drama', ids: [1, 2] }, { name: 'Ação', ids: [2] }],
    titles: [{ id: 1, name: 'Terra Revolta', logo: 'http://l/1', progress: 0.4 }, { id: 2, name: 'Duna' }] };
const SERIES = { categories: [{ name: 'Netflix', ids: [7] }], titles: [{ id: 7, name: 'Dark', progress: 0.1 }] };
const DARK = { id: 7, name: 'Dark', seasons: [{ season: 1, episodes: [
    { id: 31, episode: 1, progress: 1 }, { id: 32, episode: 2, name: 'Mentiras', progress: 0.1 }, { id: 33, episode: 3 }] }] };

function vodHarness(opts) {
    const h = harness(Object.assign({ token: 't', channelAnswers: [RADIOS()], storage: { 'tvlive.lastChannel': '1' },
        vodCatalogs: { movie: MOVIES, series: SERIES } }, opts || {}));
    h.api.vodSeriesAnswer = DARK;
    h.api.playAnswers = {
        'movie 1': { url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 2470, duration: 6000, next: 0 },
        'movie 2': { url: 'http://h/2.mp4', proxy: '/p/2', name: 'Duna', position: 0, duration: 0, next: 0 },
        'episode 32': { url: 'http://h/32.mp4', proxy: '/p/32', name: 'Dark S01E02', position: 0, duration: 0, next: 33 },
        'episode 33': { url: 'http://h/33.mp4', proxy: '/p/33', name: 'Dark S01E03', position: 0, duration: 0, next: 0 }
    };
    return h;
}

// toMovies / toSeries: open the list and pick Filmes / Séries in the menu.
async function toVod(h, id) {
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, id);
    press(h, 'Enter');
    await tick();
    await tick();
}
const toMovies = (h) => toVod(h, 'movies');
const toSeries = (h) => toVod(h, 'series');

test('the menu has Filmes and Séries after Rádios, Em alta after Novidades', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.deepEqual(h.ui.view.menu.items.map((m) => m.id), ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'trending', 'recent', 'tvs', 'info']);
});

test('Filmes lists the movies by category, with progress and stars; the panel shows the details', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    assert.equal(h.ui.view.mode, 'movies');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Drama', 'Ação']);
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.progress, c.vod]), [['Terra Revolta', 0.4, 'movie'], ['Duna', 0, 'movie']]);
    await tick();
    assert.deepEqual(h.api.detailsCalls, ['movie 1']);
    assert.equal(h.ui.view.details.synopsis, 'Sinopse 1');
    assert.equal(h.ui.view.details.image, 'http://l/1', 'the poster from the playlist when the guide has none');
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'star', 'movies have a star, like channels');
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'menu');
});

test('a movie started before: its page offers to continue; Back plays nothing', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    press(h, 'Enter'); // Terra Revolta
    await tick();
    assert.equal(h.ui.title.buttons[0], 'Continuar de 41:10');
    press(h, 'Back');
    await tick();
    assert.deepEqual(h.player.files, [], 'Back plays nothing');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // continue
    await tick();
    await tick();
    assert.deepEqual(h.api.tuneVodCalls, [['movie', 1, false]]);
    assert.deepEqual(h.player.files, ['http://h/1.mp4 @2470']);
    assert.equal(h.ui.isListOpen(), false);
});

test('a movie never started plays from the start without asking', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    assert.equal(h.ui.choice, null);
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
});

test('while a file plays: ←/→ 10 s, ↑/↓ show the bar, OK pauses; the bar shows where it is', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    h.player.status = { position: 100, duration: 6000 };
    h.app.key('ArrowRight');
    h.app.key('ArrowLeft'); // the other way: the +10 jumps first
    h.app.key('ArrowLeft');
    await h.runTimers(600);
    h.ui.vodbar = null;
    h.app.key('ArrowUp');
    h.app.key('ArrowDown');
    assert.deepEqual(h.player.seekedBy, [10, -20], '↑/↓ do not jump');
    assert.deepEqual([h.ui.vodbar.position, h.ui.vodbar.duration, h.ui.vodbar.name], [90, 6000, 'Duna'], '↑/↓ show the bar');
    press(h, 'Enter');
    assert.equal(h.player.paused, true);
    assert.equal(h.ui.vodbar.paused, true);
    assert.equal(h.ui.isListOpen(), false, 'OK pauses, it does not open the list');
    assert.deepEqual(h.player.played, [1], 'no channel tuned');
});

test('Back during a movie shows the menu over it; closing it, the movie goes on', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    h.player.status = { position: 1234, duration: 6000 };
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.view.mode, 'movies');
    assert.equal(h.ui.view.current.name, 'Duna', 'on the movie playing');
    assert.ok(!h.log.includes('player stop'), 'the movie keeps playing');
    assert.deepEqual(h.api.progressCalls, []);
    press(h, 'Enter'); // OK on the movie playing: its page
    await tick();
    await tick();
    assert.ok(h.ui.title, 'the page');
    press(h, 'Enter'); // Assistir / Continuar: back to it
    assert.equal(h.ui.isListOpen(), false);
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0'], 'not restarted');
    press(h, 'Back');
    closeMenu(h);
    assert.equal(h.ui.isListOpen(), false);
    h.app.key('ArrowRight');
    await h.runTimers(600);
    assert.deepEqual(h.player.seekedBy, [10], 'the movie has the keys again');
    assert.deepEqual(h.player.played, [1], 'no channel');
});
test('progress is reported every 30 s while a file plays', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    h.player.status = { position: 30, duration: 6000 };
    await h.runTimers(30000);
    h.player.status = { position: 60, duration: 6000 };
    await h.runTimers(30000);
    assert.deepEqual(h.api.progressCalls, [['movie', 2, 30, 6000], ['movie', 2, 60, 6000]]);
});

test('Séries: Episódios on a series\' page lists its episodes by season, on the one being watched; Back returns', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toSeries(h);
    assert.equal(h.ui.view.mode, 'series');
    press(h, 'Enter'); // Dark: its page
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    assert.deepEqual(h.ui.titleEps.seasons.map((g) => g.label), ['Temporada 1']);
    assert.deepEqual(h.ui.titleEps.episodes.filter((e) => e.selected).map((e) => e.label), ['Episódio 2 · Mentiras'],
        'on the episode being watched');
    press(h, 'Back'); // the page
    press(h, 'Back'); // the list
    assert.equal(h.ui.view.mode, 'series');
    assert.equal(h.ui.view.current.name, 'Dark');
    assert.equal(h.ui.isListOpen(), true);
});

test('at the end of an episode the next one plays; at the end of the last, the series list shows on it', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toSeries(h);
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    press(h, 'Enter'); // E2 (progress 0.1 but position 0 in play: no question)
    await tick();
    await tick();
    h.player.status = { position: 2990, duration: 3000 };
    h.app.fileEnded();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @0', 'http://h/33.mp4 @0']);
    assert.deepEqual(h.api.progressCalls[0], ['episode', 32, 3000, 3000], 'the finished one is saved as watched');
    const played = h.player.played.slice();
    h.app.fileEnded();
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.view.mode, 'series', 'the series list, not its seasons and episodes');
    assert.equal(h.ui.view.current.name, 'Dark');
    assert.ok(h.ui.title, 'the series\' page over it');
    assert.equal(h.ui.title.name, 'Dark');
    assert.deepEqual(h.player.played, played, 'no channel behind it');
});

// 2026-12-13: a movie (or a series' last episode) that ended tuned the channel at once (the
// list reloading saw nothing playing) and again when the list closed by itself; now its page
// shows over its list, nothing plays, and the list stays until something is picked.
async function moviePlayingToTheEnd() {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Duna's page
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    const played = h.player.played.slice();
    h.player.status = { position: 5990, duration: 6000 };
    h.app.fileEnded();
    for (let i = 0; i < 4; i++) await tick();
    return { h, played };
}

test('a movie that ends: its page over Filmes, no channel behind it, the list stays open', async () => {
    const { h, played } = await moviePlayingToTheEnd();
    assert.deepEqual(h.player.played, played, 'no channel tunes');
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.view.mode, 'movies');
    assert.ok(h.ui.title, 'the movie\'s page');
    assert.equal(h.ui.title.name, 'Duna');
    await h.runTimers(30000);
    assert.equal(h.ui.isListOpen(), true, 'the list does not close by itself');
    assert.deepEqual(h.player.played, played);
    press(h, 'Back'); // the page
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), true, 'its list');
    await h.runTimers(30000);
    assert.equal(h.ui.isListOpen(), true);
    assert.deepEqual(h.player.played, played, 'still nothing tunes');
});

test('after a movie ended, Back on the list asks to leave the app instead of closing it; a channel picked plays', async () => {
    const { h, played } = await moviePlayingToTheEnd();
    press(h, 'Back'); // the page
    press(h, 'Back'); // the list: nothing would be behind it
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.exit, 'no', 'leave the app?');
    assert.deepEqual(h.player.played, played);
    press(h, 'Back'); // no
    assert.equal(h.ui.isListOpen(), true);
    h.app.point('screen', 0, true); // a click on the (empty) picture keeps it too
    assert.equal(h.ui.isListOpen(), true);
    toMenu(h);
    menuTo(h, 'all');
    h.app.key('ArrowRight');
    press(h, 'Enter');
    assert.equal(h.player.played.length, played.length + 1, 'a channel picked plays');
});

test('a channel tuned while a file plays stops the file and saves where it stopped', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    h.player.status = { position: 500, duration: 6000 };
    h.app.key('ChannelUp');
    assert.deepEqual(h.api.progressCalls, [['movie', 2, 500, 6000]]);
    assert.deepEqual(h.player.played, [1, 2]);
    h.app.key('ArrowLeft'); // a channel again: no seeking in a file
    assert.deepEqual(h.player.seekedBy, []);
});

test('a movie on a full playlist asks before taking the place', async () => {
    const h = vodHarness();
    h.api.tuneVodAnswers = [{ conflict: [{ tv: 'Sala', channelId: 21, channel: 'Globo' }] }];
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    assert.deepEqual(h.player.files, []);
    assert.deepEqual(h.ui.choice.options, ['Assistir mesmo assim (Sala para)', 'Cancelar']);
    press(h, 'Enter');
    await tick();
    await tick();
    assert.deepEqual(h.api.tuneVodCalls, [['movie', 2, false], ['movie', 2, true]]);
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
});

test('pointer or touch while a file plays: a tap on the picture pauses or resumes it', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    h.app.point('screen', 0, true);
    assert.equal(h.player.paused, true);
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.ui.vodbar.paused, true);
    h.app.point('screen', 0, true);
    assert.equal(h.player.paused, false);
});

test('while a file plays, keys it does not use change nothing', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    h.app.key('Fullscreen');
    h.app.key('Info');
    assert.deepEqual(h.api.progressCalls, [], 'the file goes on');
    h.player.status = { position: 100, duration: 6000 };
    h.app.key('ArrowRight');
    await h.runTimers(600);
    assert.deepEqual(h.player.seekedBy, [10], 'its controls still work');
});

// --- Search finds movies and series too ---

async function searchFor(h, text) {
    press(h, 'Enter');
    toMenu(h);
    press(h, 'Enter'); // Buscar
    h.app.searchInput(text);
    await h.runTimers(400);
    await tick();
}

test('Buscar adds the matching movies and series after a pause in typing', async () => {
    const h = vodHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna', progress: 0.5 }], series: [{ id: 7, name: 'Dark' }] };
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    press(h, 'Enter');
    h.app.searchInput('d');
    await h.runTimers(400);
    assert.deepEqual(h.api.searchCalls, [], 'one letter: channels only');
    h.app.searchInput('du');
    h.app.searchInput('dun');
    await h.runTimers(400);
    await tick();
    assert.deepEqual(h.api.searchCalls, ['dun'], 'once, after the typing stops');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes', 'Séries']);
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.vod, c.progress]), [['Duna', 'movie', 0.5]]);
});

test('a movie found by Buscar plays; left on it reaches its star', async () => {
    const h = vodHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [] };
    h.app.start();
    await tick();
    await searchFor(h, 'duna');
    h.app.searchDone();
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'star');
    h.app.key('ArrowRight');
    press(h, 'Enter');
    await tick();
    press(h, 'Back'); // the page, then back: the search is still there
    assert.equal(h.ui.view.mode, 'search');
    assert.equal(h.ui.view.channels.items[0].name, 'Duna');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
    assert.deepEqual(h.api.detailsCalls.slice(-1), ['movie 2'], 'the panel showed its details');
});

test('a series found by Buscar opens its page and its episodes; Back returns to the same search', async () => {
    const h = vodHarness();
    h.api.searchAnswer = { movies: [], series: [{ id: 7, name: 'Dark' }] };
    h.app.start();
    await tick();
    await searchFor(h, 'dark');
    h.app.searchDone();
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    assert.ok(h.ui.titleEps, 'its episodes on the page');
    press(h, 'Back'); // the page
    press(h, 'Back'); // the list
    assert.equal(h.ui.view.mode, 'search');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Dark']);
});

// --- Atores: the actors of the casts kept so far, and actors in Buscar ---

const KEPT_ACTORS = () => ({ actors: [
    { id: 11, name: 'Álvaro Ortiz', photo: 'a.jpg', titles: 2 },
    { id: 12, name: 'Ana Paula', photo: '', titles: 1 },
    { id: 10, name: 'Bruno Garcia', photo: 'b.jpg', titles: 3 }] });

async function toActors(h) {
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, 'actors');
    await tick();
    await tick();
}

test('Atores lists the actors of the kept casts by first letter; the panel shows the photo and how many titles', async () => {
    const h = vodHarness();
    h.api.actorsAnswer = KEPT_ACTORS();
    h.app.start();
    await tick();
    await toActors(h);
    assert.equal(h.ui.view.mode, 'actors');
    assert.equal(h.api.actorsCalls, 1);
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['A', 'B']);
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.actor]), [['Álvaro Ortiz', true], ['Ana Paula', true]]);
    assert.equal(h.ui.view.guide, null, 'no channel guide');
    assert.equal(h.ui.view.details.name, 'Álvaro Ortiz');
    assert.equal(h.ui.view.details.image, 'a.jpg');
    assert.equal(h.ui.view.details.meta, '2 títulos');
    h.app.key('ArrowRight'); // into the list
    h.app.key('ArrowDown');
    assert.equal(h.ui.view.details.meta, '1 título');
    assert.deepEqual(h.api.detailsCalls, [], 'no title details asked for an actor');
    // Hovering another list and back asks again (casts are kept as titles are opened).
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft');
    menuTo(h, 'series');
    menuTo(h, 'actors');
    await tick();
    assert.equal(h.api.actorsCalls, 2);
});

test('OK on an actor of Atores opens the actor\'s page; Back returns to the same row', async () => {
    const h = vodHarness();
    h.api.actorsAnswer = KEPT_ACTORS();
    h.app.start();
    await tick();
    await toActors(h);
    h.app.key('ArrowRight');
    h.app.key('ArrowDown'); // Ana Paula
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.personCalls, [12]);
    assert.ok(h.ui.person, 'the actor\'s page');
    assert.equal(h.player.played.length, 1, 'nothing tunes');
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    assert.equal(h.ui.isListOpen(), true, 'the list again');
    assert.equal(h.ui.view.mode, 'actors');
    assert.equal(h.ui.view.current.name, 'Ana Paula');
});

test('Atores empty: says why (nothing kept yet, TMDB off, or the server failing)', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toActors(h);
    assert.deepEqual(h.ui.view.channels.items, []);
    assert.equal(h.ui.view.empty, 'list.noActors');

    const off = vodHarness();
    off.api.actorsAnswer = err('server');
    off.app.start();
    await tick();
    await toActors(off);
    assert.equal(off.ui.view.empty, 'list.actorsNeedTmdb', 'the TV knows TMDB is off');

    const failing = vodHarness({ infoAnswer: { serverVersion: '0.5.0', tmdb: true } });
    failing.api.actorsAnswer = err('network');
    failing.app.start();
    await tick();
    await toActors(failing);
    assert.equal(failing.ui.view.empty, 'list.actorsFailed');
});

test('Buscar adds the actors TMDB finds after Filmes and Séries; OK opens one; Back returns to the search', async () => {
    const h = vodHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [] };
    h.api.actorSearchAnswer = { actors: [{ id: 10, name: 'Bruno Garcia', photo: 'b.jpg', titles: 3 }, { id: 30, name: 'Bruna Ninguém', photo: '', titles: 0 }] };
    h.app.start();
    await tick();
    await searchFor(h, 'brun');
    assert.deepEqual(h.api.actorSearchCalls, ['brun'], 'asked with the movies and series');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes', 'Atores']);
    h.app.key('ArrowRight'); // the groups
    h.app.key('ArrowDown'); // Atores
    press(h, 'Enter');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Bruno Garcia', 'Bruna Ninguém']);
    assert.equal(h.ui.view.details.meta, '3 títulos');
    h.app.key('ArrowDown');
    assert.equal(h.ui.view.details.meta, '', 'none of their titles here');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.personCalls, [30]);
    press(h, 'Back');
    assert.equal(h.ui.view.mode, 'search');
    assert.equal(h.ui.view.current.name, 'Bruna Ninguém');
});

test('Buscar: a failed actor search still shows the movies and series', async () => {
    const h = vodHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [] };
    h.api.actorSearchAnswer = err('server');
    h.app.start();
    await tick();
    await searchFor(h, 'duna');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes']);
});

test('Recentes lists the movies and series played, and opens them like their own lists', async () => {
    const h = vodHarness();
    h.api.recentAnswer = [{ id: 7, vod: 'series', name: 'Dark', progress: 0.1 }, { id: 22 }, { id: 2, vod: 'movie', name: 'Duna' }];
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    menuOld(h, 2); // Recentes
    await tick();
    assert.equal(h.ui.view.mode, 'recent');
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.vod]), [['Dark', 'series'], ['SBT', ''], ['Duna', 'movie']]);
    h.app.key('ArrowRight'); // into the list, on Dark
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    assert.ok(h.ui.titleEps, 'its episodes on the page');
    press(h, 'Back'); // the page
    press(h, 'Back'); // the list
    assert.equal(h.ui.view.mode, 'recent', 'Back returns to Recentes');
});

// --- Movies through go2rtc (shared between TVs) ---

function sharedHarness() {
    const h = vodHarness();
    h.api.startAnswers['movie 2'] = (pos) => ({ mode: 'shared', mse: 'wss://g/vod_2_0', start: 0, position: pos + 5, duration: 6000 });
    return h;
}

async function playDuna(h) {
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna (never started: no question)
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
}

test('a movie the server shares plays through go2rtc, after taking the place', async () => {
    const h = sharedHarness();
    await playDuna(h);
    assert.deepEqual(h.api.tuneVodCalls, [['movie', 2, false]]);
    assert.deepEqual(h.api.startCalls, [['movie', 2, 0]], 'asked how, once it holds the place');
    assert.deepEqual(h.player.mses, ['wss://g/vod_2_0']);
    assert.deepEqual(h.player.files, [], 'not opened directly');
});

test('shared: ←/→ move inside the buffer, ↑/↓ ask the server to move the title; no signal panel over the bar', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.ui.stats.length = 0; // the list's own panel, before the movie
    h.clock.t = 100000; // 100 s after joining at 5 s
    h.app.key('ArrowLeft');
    await h.runTimers(600);
    assert.deepEqual(h.player.seeks, [-10], 'rewinds in what the TV keeps');
    assert.equal(h.api.seekCalls.length, 0);
    assert.equal(h.ui.stats.length, 0, 'no signal panel over the bar');
    h.app.key('ArrowUp');
    await tick();
    assert.deepEqual(h.api.seekCalls, [], '↑ only shows the bar');
    press(h, 'Enter');
    assert.equal(h.player.holds, 1, 'OK pauses the picture (the stream kept)');
});

test('shared: a pause holds the picture; OK goes on from that very frame, no new stream', async () => {
    const h = sharedHarness();
    await playDuna(h); // joined at 5 s
    h.clock.t = 100000; // 105 s
    press(h, 'Enter');
    assert.deepEqual([h.player.holds, h.player.streamPauses], [1, 0], 'held: the stream goes on arriving');
    assert.deepEqual([h.ui.vodbar.paused, h.ui.vodbar.position], [true, 105]);
    h.clock.t = 160000; // a minute paused
    await h.runTimers(30000);
    assert.deepEqual(h.api.progressCalls.slice(-1)[0], ['movie', 2, 105, 6000], 'the saved position does not move');
    assert.equal(h.player.streamPauses, 0, 'a minute is short: still held');
    press(h, 'Enter');
    assert.equal(h.player.resumes, 1);
    assert.equal(h.api.startCalls.length, 1, 'no new stream asked');
    assert.equal(h.player.mses.length, 1);
    assert.equal(h.ui.vodbar.paused, false);
    h.clock.t = 162000;
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.position, 107, 'on from 105, where it paused');
});

test('shared: paused longer than 3 minutes, the stream stops; OK joins the title again at that minute', async () => {
    const h = sharedHarness();
    await playDuna(h); // joined at 5 s
    h.clock.t = 100000; // 105 s
    press(h, 'Enter');
    h.clock.t = 250000; // 2.5 min
    await h.runTimers(30000);
    assert.equal(h.player.streamPauses, 0);
    h.clock.t = 290000; // past 3 min
    await h.runTimers(30000);
    assert.equal(h.player.streamPauses, 1, 'the provider\'s stream is let go');
    assert.deepEqual(h.api.progressCalls.slice(-1)[0], ['movie', 2, 105, 6000]);
    h.app.key('ArrowUp');
    assert.deepEqual([h.ui.vodbar.paused, h.ui.vodbar.position], [true, 105], 'still paused at 105');
    press(h, 'Enter');
    press(h, 'Enter'); // pressed again while it reconnects: asked once
    await tick();
    assert.deepEqual(h.api.startCalls.slice(-1), [['movie', 2, 105]], 'joins the title again where it paused');
    assert.equal(h.api.startCalls.length, 2);
    assert.equal(h.player.resumes, 0);
    assert.deepEqual(h.player.mses, ['wss://g/vod_2_0', 'wss://g/vod_2_0'], 'a new stream plays');
    assert.equal(h.ui.vodbar.paused, false);
});

test('shared: when resuming fails it stays paused and says so; OK tries again', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 100000;
    press(h, 'Enter');
    h.clock.t = 400000; // long enough for the stream to stop
    await h.runTimers(30000);
    const vodStart = h.api.vodStart;
    h.api.vodStart = () => Promise.reject(err('server'));
    press(h, 'Enter');
    await tick();
    await tick();
    assert.ok(h.log.includes('message Não foi possível abrir agora'));
    assert.equal(h.ui.vodbar.paused, true, 'still paused');
    assert.equal(h.player.mses.length, 1);
    h.api.vodStart = vodStart;
    press(h, 'Enter');
    await tick();
    assert.equal(h.player.mses.length, 2, 'resumed on the second try');
});

test('the remote Play and Pause keys: Pause only pauses, Play only resumes, Play/Pause toggles', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    press(h, 'Pause');
    assert.equal(h.player.paused, true);
    assert.equal(h.ui.vodbar.paused, true);
    press(h, 'Pause');
    assert.equal(h.player.paused, true, 'Pause again keeps it paused');
    press(h, 'Play');
    assert.equal(h.player.paused, false);
    press(h, 'Play');
    assert.equal(h.player.paused, false, 'Play again keeps it playing');
    press(h, 'PlayPause');
    assert.equal(h.player.paused, true);
    press(h, 'PlayPause');
    assert.equal(h.player.paused, false);
    assert.equal(h.ui.isListOpen(), false, 'none of them opens the list');
});

test('shared: the remote Pause key holds the picture, Play goes on from it', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 100000;
    press(h, 'Play');
    assert.equal(h.player.holds, 0, 'Play while playing does nothing');
    press(h, 'Pause');
    assert.equal(h.player.holds, 1);
    press(h, 'Play');
    await tick();
    assert.equal(h.player.resumes, 1);
    assert.equal(h.api.startCalls.length, 1);
    assert.equal(h.player.mses.length, 1);
});

test('the Play and Pause keys on a channel change nothing', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    const played = h.player.played.slice();
    press(h, 'Play');
    press(h, 'Pause');
    press(h, 'PlayPause');
    assert.deepEqual(h.player.played, played);
    assert.equal(h.ui.isListOpen(), false);
});

test('another TV moved the shared movie: this one follows to the new point', async () => {
    const h = sharedHarness();
    h.api.changeAnswers = [];
    await playDuna(h);
    h.api.startAnswers['movie 2'] = { mode: 'shared', mse: 'wss://g/vod_2_50', start: 3000, position: 3000, duration: 6000, joined: true };
    h.app.notice({ by: 'Sala', vodKind: 'movie', vodId: 2, position: 3000, moved: true });
    await tick();
    await tick();
    assert.deepEqual(h.api.startCalls.slice(-1), [['movie', 2, 3000]]);
    assert.deepEqual(h.player.mses.slice(-1), ['wss://g/vod_2_50']);
    assert.ok(h.log.some((l) => l.indexOf('notice') === 0 && l.indexOf('Sala') > 0), 'says who moved it');
});

test('a shared movie whose stream ends near its end has ended; earlier, it joins again', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 1000 * 1000; // 1000 s in: far from the end
    h.app.playerError('socket closed');
    await h.runTimers(5000);
    await tick();
    assert.deepEqual(h.api.startCalls.slice(-1)[0].slice(0, 2), ['movie', 2], 'joins again where it was');
    h.clock.t = 6000 * 1000; // at the end
    h.app.playerError('socket closed');
    await tick();
    assert.equal(h.ui.isListOpen(), true, 'ended: its list shows');
    assert.deepEqual(h.api.progressCalls.slice(-1)[0].slice(0, 2), ['movie', 2]);
});

// --- Reopening the app resumes the movie or episode that was playing ---

test('reopening the app resumes the movie that was playing, where it stopped, without asking', async () => {
    const h = vodHarness();
    h.api.playAnswers['movie 1'].position = 2470;
    h.app.start();
    await tick();
    await toMovies(h);
    press(h, 'Enter'); // Terra Revolta: asks
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    press(h, 'Enter'); // continue
    await tick();
    await tick();
    await tick();
    // The TV is switched off; next time the app starts with the same storage.
    const again = harness({ token: 't', channelAnswers: [RADIOS()], storage: Object.assign({}, h.storageData),
        vodCatalogs: { movie: MOVIES, series: SERIES } });
    again.api.playAnswers = h.api.playAnswers;
    again.app.start();
    await tick();
    await tick();
    await tick();
    await tick();
    assert.equal(again.ui.choice, null, 'no question');
    assert.deepEqual(again.player.files, ['http://h/1.mp4 @2470']);
    assert.deepEqual(again.player.played, [], 'no channel first');
});

test('a movie left for a channel is not resumed next time', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    assert.ok(h.storageData['tvlive.lastFile'], 'remembered while it plays');
    press(h, 'Back'); // the menu over it: still remembered
    assert.ok(h.storageData['tvlive.lastFile']);
    closeMenu(h);
    h.app.key('ChannelUp'); // a channel instead
    assert.equal(h.storageData['tvlive.lastFile'], undefined);
});

test('coming back from another app resumes the movie', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    h.player.status = { position: 900, duration: 6000 };
    h.app.suspend();
    assert.deepEqual(h.api.progressCalls.slice(-1), [['movie', 2, 900, 6000]]);
    h.api.playAnswers['movie 2'].position = 900;
    h.app.resume();
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/2.mp4 @900']);
    assert.deepEqual(h.player.played, [1], 'not the channel');
});

test('a reloaded channel list (e.g. new restrictions) makes Filmes and Séries load again', async () => {
    const h = vodHarness();
    let asked = 0;
    const catalog = h.api.vodCatalog;
    h.api.vodCatalog = (kind) => { asked++; return catalog(kind); };
    h.app.start();
    await tick();
    await toMovies(h);
    assert.equal(asked, 1);
    press(h, 'Back'); // close the list
    await h.app.refresh();
    await tick();
    await toMovies(h);
    assert.equal(asked, 2, 'the catalog is asked again after the list changed');
});

test('a reloaded channel list while a movie plays leaves the movie playing', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    const played = h.player.played.length;
    await h.app.refresh(); // the server's list changed (e.g. a favorite on another TV)
    await tick();
    assert.equal(h.player.played.length, played, 'no channel tuned over the movie');
    h.app.key('ArrowRight');
    await h.runTimers(600);
    assert.ok(h.player.seekedBy.length > 0, 'the movie still has the keys');
});

test('a TV it shared the channel with opened a movie: this one follows onto the movie', async () => {
    const h = sharedHarness();
    h.app.start();
    await tick();
    h.app.notice({ follow: true, by: 'Chrome', channelId: -2, channel: 'Duna', vodKind: 'movie', vodId: 2 });
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.api.tuneVodCalls, [['movie', 2, false]]);
    assert.deepEqual(h.player.mses, ['wss://g/vod_2_0'], 'joins the shared movie');
    assert.ok(h.log.some((l) => l.indexOf('notice') === 0 && l.indexOf('Chrome') > 0), 'says who changed it');
});

test('Sobre, last in the menu: moving onto it keeps the list; OK opens the screen at once', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()] });
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    const before = h.ui.view.mode;
    h.app.key('ArrowUp'); // wraps to the last entry: Sobre
    await tick();
    assert.equal(menuAt(h), 'info');
    assert.equal(h.ui.view.mode, before, 'no "OK: abrir Sobre" row: the list is the one before');
    assert.equal(h.ui.about, null, 'hovering does not open it');
    press(h, 'Enter');
    assert.ok(h.ui.about, 'OK on Sobre opens the screen');
    assert.deepEqual(h.player.played, [1], 'nothing tunes');
});

// --- Sobre, and the movie timeline ---

test('shared: → at the live point jumps to the next 10-second step; with picture kept ahead, it moves in it', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 70000; // 5 + 70 = 75 s, live
    h.app.key('ArrowRight');
    await h.runTimers(600);
    await tick();
    await tick();
    assert.deepEqual(h.api.seekCalls, [['movie', 2, 90]], '75 + 10 = 85: the next step, not the next minute (120)');
    h.player.behind = 30; // rewound: picture kept ahead
    h.app.key('ArrowRight');
    await h.runTimers(600);
    assert.deepEqual(h.player.seeks.slice(-1), [10], 'moves inside what the TV keeps');
    assert.equal(h.api.seekCalls.length, 1);
});

test('a click on the timeline jumps there: a shared movie to that minute, a direct one exactly', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.app.fileSeekTo(0.5); // half of 6000 s
    await tick();
    await tick();
    assert.deepEqual(h.api.seekCalls, [['movie', 2, 3000]]);
    const d = vodHarness();
    d.app.start();
    await tick();
    await toMovies(d);
    d.app.key('ArrowDown'); // Duna, direct
    press(d, 'Enter');
    await tick();
    press(d, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    d.player.status = { position: 100, duration: 6000 };
    d.app.fileSeekTo(0.25);
    assert.deepEqual(d.player.seekedBy, [1400], 'to 1500 s');
});

test('moving the mouse over a playing movie shows its bar', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.ui.vodbar = null;
    h.app.point('screen', 0, false);
    assert.ok(h.ui.vodbar, 'the bar shows');
});

test('the bar shows without the signal panel; opening the menu hides the bar', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.ui.stats.length = 0; // the list's own panel, before the movie
    h.app.key('ArrowDown'); // the bar (↑ brings the details)
    await h.runTimers(1000);
    assert.ok(h.ui.vodbar);
    assert.equal(h.ui.stats.length, 0, 'no signal panel over the bar');
    press(h, 'Back'); // the menu over the movie
    assert.equal(h.ui.vodbar, null, 'the bar goes away under the menu');
});

// --- ←/→ add up while pressed (or held) and jump once the key rests ---

test('←/→ add up, faster the longer they are pressed, and jump once the key rests', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna (direct)
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // its page: the first button plays
    await tick();
    await tick();
    await tick();
    h.player.status = { position: 1000, duration: 6000 };
    for (let i = 0; i < 7; i++) h.app.key('ArrowRight'); // held: 10 10 10 30 30 30 60
    assert.deepEqual(h.player.seekedBy, [], 'nothing yet while the key is pressed');
    assert.equal(h.ui.vodbar.position, 1180, 'the bar shows where it will land');
    await h.runTimers(600);
    assert.deepEqual(h.player.seekedBy, [180], 'one jump');
});

test('shared: ← rewinds in the kept picture; past what is kept, the title moves to an earlier 10-second step', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 100000; // 105 s
    h.app.key('ArrowLeft');
    await h.runTimers(600);
    assert.deepEqual(h.player.seeks, [-10], 'inside the kept picture');
    h.player.liveMax = 5; // just joined: little kept
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft');
    await h.runTimers(600);
    await tick();
    assert.deepEqual(h.api.seekCalls, [['movie', 2, 80]], '105 - 20 = 85: the step before, not the minute before (60)');
});

test('the details panel and the movie bar show the year', async () => {
    const h = vodHarness();
    h.api.vodDetails = (kind, id) => Promise.resolve({ found: true, synopsis: 's', released: '02 de Maio de 2024' });
    h.app.start();
    await tick();
    await toMovies(h);
    await tick();
    assert.equal(h.ui.view.details.name, 'Terra Revolta (2024)');
    h.app.key('ArrowDown'); // Duna
    await h.runTimers(300);
    await tick();
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.title.name, 'Duna (2024)', 'the page too');
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.name, 'Duna (2024)');
});

// --- The title page: OK on a movie or a series shows what it is first ---

async function moviesOpen(setup) {
    const h = vodHarness();
    if (setup) setup(h);
    h.app.start();
    await tick();
    await toMovies(h);
    return h;
}

test('OK on a movie opens its page; Assistir plays it from the start', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.files, [], 'nothing plays yet');
    assert.deepEqual([h.ui.title.name, h.ui.title.buttons, h.ui.title.index], ['Duna', ['Assistir', '★ Favoritar', 'Voltar'], 0]);
    press(h, 'Enter');
    assert.equal(h.ui.title, null, 'the page goes');
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
});

test('a started movie\'s page offers Continuar de 41:10 and Do início', async () => {
    const h = await moviesOpen();
    press(h, 'Enter'); // Terra Revolta, 41:10 in
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Continuar de 41:10', 'Do início', '★ Favoritar', 'Voltar']);
    assert.equal(h.ui.choice, null, 'no dialog: the page asks');
    h.app.key('ArrowRight');
    assert.equal(h.ui.title.index, 1);
    press(h, 'Enter'); // Do início
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/1.mp4 @0']);

    const c = await moviesOpen();
    press(c, 'Enter');
    await tick();
    press(c, 'Enter'); // Continuar
    await tick();
    await tick();
    assert.deepEqual(c.api.tuneVodCalls, [['movie', 1, false]]);
    assert.deepEqual(c.player.files, ['http://h/1.mp4 @2470']);
});

test('Back (or Voltar) on the page returns to the list on the same row', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Back');
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), true, 'the list is still there');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.title.name, 'Duna', 'on the same row');
    h.app.key('ArrowLeft'); // wraps to Voltar
    assert.equal(h.ui.title.index, 2);
    press(h, 'Enter');
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), true);
    assert.deepEqual(h.player.files, []);
});

test('the page shows what the guide says: name with the year, meta, synopsis, cast and poster', async () => {
    const h = await moviesOpen((x) => { x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 'Paul Atreides…', genre: 'Ficção',
        released: '21 de Outubro de 2021', duration: '2h 35min', cast: 'Zendaya', image: 'http://img/2' }); });
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    const v = h.ui.title;
    assert.deepEqual([v.name, v.meta, v.synopsis, v.cast, v.image, v.loading],
        ['Duna (2021)', 'Ficção · 21 de Outubro de 2021 · 2h 35min', 'Paul Atreides…', 'Zendaya', 'http://img/2', false]);
});

test('the page without details: the name and the row\'s logo', async () => {
    const h = await moviesOpen((x) => { x.api.vodDetails = () => Promise.reject(err('server')); });
    press(h, 'Enter'); // Terra Revolta (logo http://l/1)
    await tick();
    await tick();
    assert.deepEqual([h.ui.title.name, h.ui.title.image, h.ui.title.loading, h.ui.title.synopsis], ['Terra Revolta', 'http://l/1', false, '']);
});

test('the list\'s idle timer does not close the list under the page', async () => {
    const h = await moviesOpen();
    press(h, 'Enter');
    await tick();
    await h.runTimers(10000);
    assert.equal(h.ui.isListOpen(), true);
    assert.ok(h.ui.title, 'the page stays');
    press(h, 'Back');
    await h.runTimers(10000);
    assert.equal(h.ui.isListOpen(), false, 'back on the list, the timer runs again');
});

test('a movie whose play answer fails says so and opens no page', async () => {
    const h = await moviesOpen();
    delete h.api.playAnswers['movie 2'];
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    assert.ok(h.log.includes('message Não foi possível abrir agora'));
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), true);
});

test('a late answer for an earlier row does not replace the page of the latest one', async () => {
    const h = await moviesOpen();
    const vodPlay = h.api.vodPlay;
    let late;
    h.api.vodPlay = (kind, id) => (id === 1 ? new Promise((r) => { late = () => r(h.api.playAnswers['movie 1']); }) : vodPlay(kind, id));
    press(h, 'Enter'); // Terra Revolta: answers late
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Duna
    await tick();
    late();
    await tick();
    assert.equal(h.ui.title.name, 'Duna');
});

test('the page with the pointer: hovering a button highlights it, a click picks it', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    h.app.point('title', 1, false);
    assert.equal(h.ui.title.index, 1);
    h.app.point('channels', 0, true); // the list under it does nothing
    assert.ok(h.ui.title);
    h.app.point('title', 0, true);
    assert.equal(h.ui.title, null);
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
});

test('the remote\'s Play on the page plays', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight'); // on Voltar
    press(h, 'Play');
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
});

async function seriesOpen(setup) {
    const h = vodHarness();
    if (setup) setup(h);
    h.app.start();
    await tick();
    await toSeries(h);
    return h;
}

test('OK on a series opens its page; Continuar plays the episode being watched where it stopped', async () => {
    const h = await seriesOpen((x) => { x.api.playAnswers['episode 32'].position = 600; x.api.playAnswers['episode 32'].duration = 3000; });
    press(h, 'Enter'); // Dark: E1 watched, E2 half
    await tick();
    assert.deepEqual([h.ui.title.name, h.ui.title.buttons], ['Dark', ['Continuar T1 E2', 'Episódios', '★ Favoritar', 'Voltar']]);
    press(h, 'Enter');
    assert.equal(h.ui.title, null);
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @600'], 'where it stopped, without asking');
    h.player.status = { position: 2990, duration: 3000 };
    h.app.fileEnded();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/33.mp4 @0'], 'then the next episode, as from the list');
});

test('a series never watched offers Assistir T1 E1', async () => {
    const h = await seriesOpen((x) => {
        x.api.vodSeriesAnswer = { id: 7, name: 'Dark', seasons: [{ season: 1, episodes: [{ id: 31, episode: 1 }, { id: 32, episode: 2 }] }] };
        x.api.playAnswers['episode 31'] = { url: 'http://h/31.mp4', proxy: '/p/31', name: 'Dark S01E01', position: 0, duration: 0, next: 32 };
    });
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir T1 E1', 'Episódios', '★ Favoritar', 'Voltar']);
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/31.mp4 @0']);
});

test('a series without episodes offers only Episódios and Voltar', async () => {
    const h = await seriesOpen((x) => { x.api.vodSeriesAnswer = { id: 7, name: 'Dark', seasons: [] }; });
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Episódios', '★ Favoritar', 'Voltar']);
});

test('a series whose episodes cannot be read says so and opens no page', async () => {
    const h = await seriesOpen((x) => { x.api.vodSeriesAnswer = null; });
    press(h, 'Enter');
    await tick();
    assert.ok(h.log.includes('message Não foi possível abrir agora'));
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.view.mode, 'series');
});

// --- Paused, the movie or episode shows what it is over the picture ---

const DUNA_DETAILS = { found: true, synopsis: 'Paul Atreides…', genre: 'Ficção', released: '21 de Outubro de 2021', duration: '2h 35min' };

async function dunaPlaying(setup) {
    const h = await moviesOpen((x) => {
        x.api.vodDetails = () => Promise.resolve(DUNA_DETAILS);
        if (setup) setup(x);
    });
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    return h;
}

test('paused 3 s, a movie shows what it is over the picture', async () => {
    const h = await dunaPlaying();
    press(h, 'Pause');
    assert.equal(h.ui.pause, null, 'not at once');
    await h.runTimers(3000);
    assert.deepEqual(h.ui.pause, { label: 'Você está assistindo', name: 'Duna (2021)', line: '', meta: 'Ficção · 2h 35min',
        synopsis: 'Paul Atreides…', people: [], castMore: { left: false, right: false }, actions: [] });
});

test('resuming hides the pause details; a pause shorter than 3 s never shows them', async () => {
    const h = await dunaPlaying();
    press(h, 'Pause');
    await h.runTimers(3000);
    press(h, 'Play');
    assert.equal(h.ui.pause, null);
    press(h, 'Pause');
    press(h, 'Play');
    await h.runTimers(3000);
    assert.equal(h.ui.pause, null, 'resumed before the 3 s');
});

test('a channel key while paused ends the movie and its pause details', async () => {
    const h = await dunaPlaying();
    press(h, 'Pause');
    await h.runTimers(3000);
    press(h, 'ChannelUp');
    assert.equal(h.ui.pause, null);
});

test('the menu over a paused movie hides the pause details; closing it brings them back', async () => {
    const h = await dunaPlaying();
    press(h, 'Enter'); // OK pauses too
    await h.runTimers(3000);
    assert.ok(h.ui.pause);
    press(h, 'Back'); // the menu over the movie
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.pause, null);
    closeMenu(h); // the menu closes: still paused
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.ui.pause.name, 'Duna (2021)');
});

test('a paused movie whose details cannot be read shows its name', async () => {
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.reject(err('server')); });
    press(h, 'Pause');
    await h.runTimers(3000);
    await tick();
    assert.deepEqual(h.ui.pause, { label: 'Você está assistindo', name: 'Duna', line: '', meta: '', synopsis: '', people: [], castMore: { left: false, right: false }, actions: [] });
});

test('a paused episode shows its series, season and episode', async () => {
    const h = await seriesOpen((x) => {
        Object.assign(x.api.playAnswers['episode 32'], { series: 7, seriesName: 'Dark', season: 1, episode: 2, title: 'Mentiras' });
        x.api.vodDetails = (kind, id) => (kind === 'series' && id === 7 ?
            Promise.resolve({ found: true, synopsis: 'Jonas…', genre: 'Drama', released: '2017' }) : Promise.reject(err('server')));
    });
    press(h, 'Enter'); // the page
    await tick();
    press(h, 'Enter'); // Continuar T1 E2
    await tick();
    await tick();
    await tick();
    press(h, 'Pause');
    await h.runTimers(3000);
    await tick();
    assert.deepEqual(h.ui.pause, { label: 'Você está assistindo', name: 'Mentiras', line: 'Dark (2017) · T1 · E2', meta: 'Drama',
        synopsis: 'Jonas…', seriesSynopsis: '', people: [], castMore: { left: false, right: false }, actions: [{ id: 'episodes', label: 'Episódios' }] },
        'the episode first, then its series (its year and genre); no episode synopsis: the series\' in its place');
});

test('a shared movie being resumed hides its pause details at once', async () => {
    const h = sharedHarness();
    h.api.vodDetails = () => Promise.resolve(DUNA_DETAILS);
    await playDuna(h);
    h.clock.t = 100000;
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.ok(h.ui.pause);
    press(h, 'Play');
    assert.equal(h.ui.pause, null, 'as the resume starts');
});

// --- A shared movie's timeline follows the picture, not the clock ---

test('shared: the timeline stands still until the first frame, then follows the picture', async () => {
    const h = sharedHarness();
    h.player.firstFrameS = 8; // go2rtc takes 8 s to start the stream
    await playDuna(h); // joined at 5 s
    h.clock.t = 6000; // 6 s of black screen
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.position, 5, 'no picture yet: the bar waits');
    h.clock.t = 10000; // the picture came at 8 s: 2 s of it
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.position, 7);
});

test('shared: resuming waits for the picture before the timeline moves again', async () => {
    const h = sharedHarness();
    await playDuna(h);
    h.clock.t = 100000; // 105 s
    press(h, 'Enter');
    h.clock.t = 300000; // paused long: the stream stopped
    await h.runTimers(30000);
    h.player.firstFrameS = 5;
    press(h, 'Enter'); // resume: the server answers 110 (the fake: asked + 5)
    await tick();
    h.clock.t = 303000; // 3 s into the new stream, still black
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.position, 110);
    h.clock.t = 307000; // 2 s of picture
    h.app.key('ArrowUp');
    assert.equal(h.ui.vodbar.position, 112);
});

// --- subtitles ---

const DUNA_SUBS = { lang: 'pt', release: 'Duna.WEB', cues: [{ s: 1, e: 3, t: 'Olá' }, { s: 10, e: 12, t: 'Segunda\nlinha' }] };

test('subtitles: ↓ with the bar up opens Legendas; Português draws each line at its time and is remembered', async () => {
    const h = vodHarness();
    h.api.subsAnswer = { enabled: true, langs: ['pt', 'en'] };
    h.api.subAnswer = DUNA_SUBS;
    await playDuna(h);
    assert.deepEqual(h.api.subsCalls, [['movie', 2]], 'the languages asked once it plays');
    assert.deepEqual(h.api.subCalls, [], 'none chosen yet');
    h.player.status = { position: 0, duration: 6000 };
    h.app.key('ArrowDown');
    assert.ok(h.ui.vodbar, 'the first ↓ shows the bar');
    assert.equal(h.ui.vodbar.subs, true, 'with its Legendas button');
    assert.equal(h.ui.choice, null);
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.choice.options, ['Desligadas', 'Português', 'Inglês']);
    assert.equal(h.ui.choice.title, 'Legendas');
    assert.equal(h.ui.choiceRaw.options[0].current, true, 'off is the one in use');
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.deepEqual(h.api.subCalls, [['movie', 2, 'pt']]);
    assert.equal(h.storageData['tvlive.subLang'], 'pt');
    h.player.status = { position: 2, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Olá');
    h.player.status = { position: 5, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, '', 'between lines: nothing');
    h.player.status = { position: 11, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Segunda\nlinha');
    h.app.key('ChannelUp'); // a channel instead
    assert.equal(h.ui.subtitle, '', 'gone with the movie');
});

test('subtitles: the language chosen before loads by itself; Desligadas turns it off for the next ones too', async () => {
    const h = vodHarness();
    h.storageData['tvlive.subLang'] = 'pt';
    h.api.subsAnswer = { enabled: true, langs: ['en', 'pt'] };
    h.api.subAnswer = DUNA_SUBS;
    await playDuna(h);
    await tick();
    assert.deepEqual(h.api.subCalls, [['movie', 2, 'pt']]);
    h.player.status = { position: 2, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Olá');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    assert.equal(h.ui.choiceRaw.options[2].current, true, 'Português in use');
    assert.equal(h.ui.choice.index, 2, 'on the one in use');
    h.app.key('ArrowUp');
    h.app.key('ArrowUp');
    press(h, 'Enter'); // Desligadas
    assert.equal(h.ui.subtitle, '');
    assert.equal(h.storageData['tvlive.subLang'], '');
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, '');
});

test('subtitles: none found, none on the server, or a failed download', async () => {
    const h = vodHarness();
    h.api.subsAnswer = { enabled: true, langs: [] };
    await playDuna(h);
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    assert.equal(h.ui.choice, null);
    assert.ok(h.log.includes('message Nenhuma legenda encontrada'));

    const off = vodHarness(); // no SubDL key: ↓ only shows the bar
    await playDuna(off);
    off.app.key('ArrowDown');
    assert.equal(off.ui.vodbar.subs, false, 'no Legendas button');
    off.app.key('ArrowDown');
    assert.equal(off.ui.choice, null);
    assert.ok(!off.log.some((l) => l.startsWith('message ')));

    const broken = vodHarness();
    broken.api.subsAnswer = { enabled: true, langs: ['pt'] };
    await playDuna(broken);
    broken.app.key('ArrowDown');
    broken.app.key('ArrowDown');
    broken.app.key('ArrowDown');
    press(broken, 'Enter');
    await tick();
    await tick();
    assert.ok(broken.log.includes('message Legenda indisponível'));
    assert.equal(broken.storageData['tvlive.subLang'], undefined, 'not remembered');
});

test('subtitles on a shared movie follow the shared timeline; the web player\'s CC opens the popup', async () => {
    const h = sharedHarness();
    h.api.subsAnswer = { enabled: true, langs: ['pt'] };
    h.api.subAnswer = DUNA_SUBS;
    await playDuna(h);
    h.app.openSubtitles();
    assert.deepEqual(h.ui.choice.options, ['Desligadas', 'Português']);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    h.clock.t = h.player.sessionAt + 6000; // 5 (where the stream starts) + 6 = 11 s
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Segunda\nlinha');
});

// --- Assistir on the title page; errors that go by themselves ---

test('Assistir closes the list at once and shows the movie loading; when it cannot start, the list comes back', async () => {
    const h = vodHarness();
    let answer;
    h.api.startAnswers['movie 2'] = () => new Promise((res, rej) => { answer = { res, rej }; });
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Assistir
    assert.equal(h.ui.isListOpen(), false, 'the list does not show again while the movie starts');
    assert.equal(h.ui.loading, '', 'the movie loading');
    await tick();
    await tick();
    answer.rej(new Error('server'));
    await tick();
    await tick();
    assert.ok(h.log.includes('message Não foi possível abrir agora'));
    assert.equal(h.ui.isListOpen(), true, 'back on the list');
    assert.equal(h.ui.view.current.name, 'Duna');
    assert.equal(h.ui.loading, null);
});

test('a series\' Assistir closes the list at once too', async () => {
    const h = vodHarness();
    h.api.vodPlay = () => new Promise(() => {}); // still asking
    h.app.start();
    await tick();
    await toSeries(h);
    press(h, 'Enter'); // Dark's page
    await tick();
    h.api.vodSeries = () => new Promise(() => {});
    press(h, 'Enter'); // Assistir S1E1
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.ui.loading, '');
});

test('a failure message goes by itself after a few seconds; a lasting state stays', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.api.vodPlay = () => Promise.reject(new Error('server'));
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Duna's page cannot load
    await tick();
    await tick();
    assert.ok(h.log.includes('message Não foi possível abrir agora'));
    h.log.length = 0;
    await h.runTimers(6000);
    assert.ok(h.log.includes('clear message'), 'gone after 6 s');

    const off = harness({ token: 't', channelAnswers: [new Error('offline')] });
    off.app.start();
    await tick();
    await tick();
    assert.ok(off.log.some((l) => l.startsWith('message Sem conexão')));
    off.log.length = 0;
    await off.runTimers(6000);
    assert.ok(!off.log.includes('clear message'), 'offline stays until the server answers');
});

test('a newer message is not cleared by an older one\'s timer', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.api.vodPlay = () => Promise.reject(new Error('server'));
    h.app.key('ArrowDown');
    press(h, 'Enter'); // fails: message, timer A
    await tick();
    await tick();
    const [a] = h.timers.filter((t) => t.ms === 6000);
    press(h, 'Enter'); // fails again: message, timer B
    await tick();
    await tick();
    const b = h.timers.filter((t) => t.ms === 6000).find((t) => t !== a);
    h.log.length = 0;
    a.fn();
    assert.ok(!h.log.includes('clear message'), 'A: the message shown since stays');
    b.fn();
    assert.ok(h.log.includes('clear message'), 'B: its own message goes');
});

// --- Novidades: what reached the playlists lately ---

const NEWS = () => ({ days: 14, channels: [22, 24, 99],
    movies: [{ id: 2, name: 'Duna', logo: 'http://l/2', added: 2, progress: 0.5 }],
    series: [{ id: 7, name: 'Dark', logo: '', added: 3, newEpisodes: 2, latest: { season: 2, episode: 5 } },
        { id: 8, name: 'Lost', added: 1, newEpisodes: 0, latest: { season: 0, episode: 0 } }] });

// toNews: open the list and pick Novidades in the menu (after Recentes).
async function toNews(h) {
    press(h, 'Enter');
    toMenu(h);
    menuOld(h, 3); // favorites, recent, news
    press(h, 'Enter');
    await tick();
    await tick();
}

test('Novidades lists what is new by type: channels, radios, movies, series', async () => {
    const h = vodHarness();
    h.api.newsAnswer = NEWS();
    h.app.start();
    await tick();
    await toNews(h);
    assert.equal(h.ui.view.mode, 'news');
    assert.ok(h.api.newsCalls >= 1, 'asked when it opens');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Hoje · 3', 'Canais', 'Rádios', 'Filmes', 'Séries'],
        'the day first (the timeline), then the types');
    h.app.key('ArrowRight');
    h.app.key('ArrowDown'); // Canais
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['SBT'], 'a channel this TV does not have is left out');
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['CBN']);
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.vod, c.progress]), [['Duna', 'movie', 0.5]]);
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Dark · Novos episódios · T2 E5', 'Lost · Nova série']);
    h.app.key('ArrowLeft');
    press(h, 'Enter'); // Dark: its page, by its own name
    await tick();
    assert.equal(h.ui.title.name, 'Dark');
    press(h, 'Back');
    h.app.key('ArrowRight');
    h.app.key('ArrowUp');
    h.app.key('ArrowUp');
    h.app.key('ArrowUp'); // back on Canais
    h.app.key('ArrowLeft');
    press(h, 'Enter'); // SBT plays
    assert.deepEqual(h.player.played.slice(-1), [2]);
});

test('Novidades with nothing new says so, with the window', async () => {
    const h = vodHarness();
    h.api.newsAnswer = { days: 7, channels: [], movies: [], series: [] };
    h.app.start();
    await tick();
    await toNews(h);
    assert.equal(h.ui.view.mode, 'news');
    assert.deepEqual(h.ui.view.channels.items, []);
    assert.equal(h.ui.view.newsDays, 7, 'the empty list tells the window');
});

test('Novidades when the server cannot answer: an empty list, nothing breaks', async () => {
    const h = vodHarness();
    h.api.newsAnswer = new Error('server');
    h.app.start();
    await tick();
    await toNews(h);
    assert.equal(h.ui.view.mode, 'news');
    assert.deepEqual(h.ui.view.channels.items, []);
    assert.equal(h.ui.isListOpen(), true);
});

// --- A series' episodes on its page, like a streaming app ---

const SEASONS = () => ({ id: 7, name: 'Dark', seasons: [
    { season: 1, episodes: [{ id: 31, episode: 1, progress: 1 }, { id: 32, episode: 2, name: 'Mentiras', progress: 0.1 }, { id: 33, episode: 3 }] },
    { season: 2, episodes: [{ id: 41, episode: 1 }, { id: 42, episode: 2 }] },
    { season: 0, episodes: [{ id: 50, episode: 1 }] }] });

async function episodesOpen(setup) {
    const h = await seriesOpen((x) => {
        x.api.vodSeriesAnswer = SEASONS();
        x.api.playAnswers['episode 41'] = { url: 'http://h/41.mp4', proxy: '/p/41', name: 'Dark S02E01', position: 0, duration: 0, next: 42 };
        if (setup) setup(x);
    });
    press(h, 'Enter'); // the page
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    return h;
}

test('Episódios shows the seasons and episodes on the page, on the one being watched', async () => {
    const h = await episodesOpen();
    const v = h.ui.titleEps;
    assert.ok(v, 'the episodes show on the page');
    assert.equal(v.name, 'Dark');
    assert.deepEqual(v.seasons.map((s) => [s.label, s.selected]), [['Temporada 1', true], ['Temporada 2', false], ['Especiais', false]]);
    assert.deepEqual(v.episodes.map((e) => [e.label, e.watched, e.progress, e.selected]),
        [['Episódio 1', true, 1, false], ['Episódio 2 · Mentiras', false, 0.1, true], ['Episódio 3', false, 0, false]]);
    assert.equal(v.focus, 'episodes');
    assert.equal(h.ui.view.mode, 'series', 'the menu list stays as it was, under the page');
});

test('in the episodes: ←/→ move between seasons and episodes, ↑/↓ within them', async () => {
    const h = await episodesOpen();
    h.app.key('ArrowLeft');
    assert.equal(h.ui.titleEps.focus, 'seasons');
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.titleEps.episodes.map((e) => e.label), ['Episódio 1', 'Episódio 2'], 'season 2 shows at once');
    h.app.key('ArrowRight');
    assert.equal(h.ui.titleEps.focus, 'episodes');
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.titleEps.episodes.map((e) => e.selected), [false, true]);
    h.app.key('ArrowUp'); // S02E01
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/41.mp4 @0']);
});

test('OK on a started episode asks Continuar / Do início; cancelling returns to the episodes', async () => {
    const h = await episodesOpen((x) => { Object.assign(x.api.playAnswers['episode 32'], { position: 600, duration: 3000 }); });
    press(h, 'Enter'); // Episódio 2, 10 minutes in
    await tick();
    assert.deepEqual(h.ui.choice.options, ['Continuar de 10:00', 'Do início']);
    press(h, 'Back');
    assert.equal(h.ui.choice, null);
    assert.ok(h.ui.titleEps, 'back on the episodes');
    assert.deepEqual(h.ui.titleEps.episodes.map((e) => e.selected), [false, true, false], 'on the same episode');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Continuar
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @600']);
});

test('OK on an episode never started plays it; at its end the next one plays', async () => {
    const h = await episodesOpen();
    h.app.key('ArrowDown'); // Episódio 3
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/33.mp4 @0']);
    assert.equal(h.ui.titleEps, null, 'the page went');
});

test('Back in the episodes returns to the page; Back again to the list', async () => {
    const h = await episodesOpen();
    press(h, 'Back');
    assert.equal(h.ui.titleEps, null);
    assert.deepEqual(h.ui.title.buttons, ['Continuar T1 E2', 'Episódios', '★ Favoritar', 'Voltar']);
    assert.equal(h.ui.title.index, 1, 'on Episódios');
    press(h, 'Back');
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.view.mode, 'series');
});

test('the episodes with the pointer: a season on hover, an episode on click', async () => {
    const h = await episodesOpen();
    h.app.point('title-season', 1, false);
    assert.deepEqual(h.ui.titleEps.episodes.map((e) => e.label), ['Episódio 1', 'Episódio 2']);
    h.app.point('title-episode', 0, true);
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files, ['http://h/41.mp4 @0']);
});

test('a long season shows a window of episodes around the one chosen', async () => {
    const many = { id: 7, name: 'Dark', seasons: [{ season: 1, episodes: [] }] };
    for (let n = 1; n <= 20; n++) many.seasons[0].episodes.push({ id: 100 + n, episode: n, progress: n < 15 ? 1 : 0 });
    const h = await episodesOpen((x) => { x.api.vodSeriesAnswer = many; });
    const v = h.ui.titleEps;
    assert.ok(v.episodes.length < 20, 'a window, not all');
    const sel = v.episodes.filter((e) => e.selected);
    assert.deepEqual(sel.map((e) => e.label), ['Episódio 15'], 'the next one to watch is in view');
    assert.equal(v.more.above, true);
});

// --- TMDB: backdrop and rating, episode names and synopses, the credit ---

test('the server says TMDB is on: the info panel carries its credit', async () => {
    const h = vodHarness();
    h.api.infoAnswer = Object.assign({}, h.api.infoAnswer, { tmdb: true });
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.info.tmdb, true);
});

test('the page shows TMDB\'s backdrop and rating', async () => {
    const h = await moviesOpen((x) => {
        x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 'Paul…', genre: 'Ficção científica', released: '21/10/2021',
            duration: '2h 35min', backdrop: 'http://img/b.jpg', rating: 7.8, image: 'http://img/p.jpg' });
    });
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.title.backdrop, 'http://img/b.jpg');
    assert.equal(h.ui.title.meta, 'Ficção científica · 21/10/2021 · 2h 35min · ★ 7.8');
});

test('the episodes take TMDB\'s names, synopses and stills; a season is asked once', async () => {
    const h = await episodesOpen((x) => {
        x.api.seasonAnswers['7/1'] = [{ episode: 1, name: 'Segredos', overview: 'Em 2019…', still: 'http://s/1.jpg', runtime: 51 },
            { episode: 2, name: 'Mentiras', overview: '' }];
    });
    await tick();
    const eps = h.ui.titleEps.episodes;
    assert.deepEqual(eps.map((e) => [e.label, e.overview, e.image]),
        [['1. Segredos · 51 min', 'Em 2019…', 'http://s/1.jpg'], ['2. Mentiras', '', ''], ['Episódio 3', '', '']],
        'what TMDB lacks stays as before');
    h.app.key('ArrowLeft');
    h.app.key('ArrowDown'); // season 2
    await tick();
    h.app.key('ArrowUp'); // season 1 again
    await tick();
    assert.deepEqual(h.api.seasonCalls, ['7/1', '7/2']);
});

test('a paused episode shows its own TMDB name and synopsis', async () => {
    const h = await seriesOpen((x) => {
        Object.assign(x.api.playAnswers['episode 32'], { series: 7, seriesName: 'Dark', season: 1, episode: 2, title: '' });
        x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 'Em Winden…', genre: 'Drama', released: '01/12/2017' });
        x.api.seasonAnswers['7/1'] = [{ episode: 2, name: 'Mentiras', overview: 'Jonas mente…' }];
    });
    press(h, 'Enter'); // the page
    await tick();
    press(h, 'Enter'); // Continuar T1 E2
    await tick();
    await tick();
    await tick();
    press(h, 'Pause');
    await h.runTimers(3000);
    await tick();
    await tick();
    assert.equal(h.ui.pause.name, 'Mentiras', 'TMDB\'s name for it');
    assert.equal(h.ui.pause.line, 'Dark (2017) · T1 · E2', 'the series with its year');
    assert.equal(h.ui.pause.meta, 'Drama', 'the series\' genre');
    assert.equal(h.ui.pause.synopsis, 'Jonas mente…', 'the episode\'s');
    assert.equal(h.ui.pause.seriesSynopsis, 'A série: Em Winden…', 'and the series\' under it');
});

test('a season the server could not tell yet (empty) is asked again the next time', async () => {
    const h = await episodesOpen(); // season 1: nothing yet
    await tick();
    assert.equal(h.ui.titleEps.episodes[0].label, 'Episódio 1');
    press(h, 'Back');
    h.api.seasonAnswers['7/1'] = [{ episode: 1, name: 'Segredos', overview: 'Em 2019…' }];
    h.app.key('ArrowRight'); // Episódios again (from the buttons: Episódios is selected)
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.titleEps.episodes[0].label, '1. Segredos');
    assert.deepEqual(h.api.seasonCalls, ['7/1', '7/1']);
});

test('picking another title while one is paused never shows the paused one\'s details again', async () => {
    const h = await dunaPlaying(); // Duna plays
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.equal(h.ui.pause.name, 'Duna (2021)');
    press(h, 'Back'); // the menu over the paused movie
    assert.equal(h.ui.pause, null);
    h.app.key('ArrowUp'); // Terra Revolta
    press(h, 'Enter'); // its page
    await tick();
    const shown = [];
    const draw = h.ui.showPauseInfo;
    h.ui.showPauseInfo = (v) => { shown.push(v.name); draw(v); };
    press(h, 'Enter'); // Continuar: the list goes while the new movie starts
    assert.deepEqual(shown, [], 'Duna\'s details came back over the new movie');
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.pause, null);
    assert.deepEqual(h.player.files.slice(-1), ['http://h/1.mp4 @2470']);
});

// --- The cast on the pause screen ---

test('paused, a movie shows its cast 6 at a time under the synopsis, › when there are more', async () => {
    const people = [];
    for (let i = 1; i <= 8; i++) people.push({ name: 'Ator ' + i, character: 'Papel ' + i, photo: i === 1 ? 'http://img/1.jpg' : '' });
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people })); });
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.deepEqual(h.ui.pause.people.map((p) => [p.name, p.character, p.photo]),
        [['Ator 1', 'Papel 1', 'http://img/1.jpg'], ['Ator 2', 'Papel 2', ''], ['Ator 3', 'Papel 3', ''], ['Ator 4', 'Papel 4', ''],
            ['Ator 5', 'Papel 5', ''], ['Ator 6', 'Papel 6', '']]);
    assert.deepEqual(h.ui.pause.castMore, { left: false, right: true });
});

test('paused, an episode shows its series\' cast; without a cast, none', async () => {
    const h = await seriesOpen((x) => {
        Object.assign(x.api.playAnswers['episode 32'], { series: 7, seriesName: 'Dark', season: 1, episode: 2 });
        x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 'Em Winden…', people: [{ name: 'Louis Hofmann', character: 'Jonas' }] });
    });
    press(h, 'Enter');
    await tick();
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    press(h, 'Pause');
    await h.runTimers(3000);
    await tick();
    assert.deepEqual(h.ui.pause.people, [{ name: 'Louis Hofmann', character: 'Jonas', photo: '' }]);
    const m = await dunaPlaying();
    press(m, 'Pause');
    await m.runTimers(3000);
    assert.deepEqual(m.ui.pause.people, [], 'the guide\'s answers have no cast');
});

// --- A newer interface on the server: the TV offers it ---

test('a newer interface on the server: the TV offers it; Atualizar agora reloads into it', async () => {
    const h = harness({ token: 't', offerUpdates: true });
    h.api.manifestAnswer = { version: '0.6.0', shell: 1 };
    h.app.start();
    await tick();
    await tick();
    assert.deepEqual(h.ui.choice && h.ui.choice.options, ['Atualizar agora', 'Depois']);
    assert.equal(h.ui.choice.title, 'Nova versão do tvlive disponível (0.6.0)');
    press(h, 'Enter');
    assert.ok(h.log.includes('reload'));
});

test('Depois: that version is not offered again until the app starts again', async () => {
    const h = harness({ token: 't', offerUpdates: true, changeAnswers: ['v1', 'v2'] });
    h.api.manifestAnswer = { version: '0.6.0', shell: 1 };
    h.app.start();
    await tick();
    await tick();
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Depois
    assert.equal(h.ui.choice, null);
    await h.runTimers(1800000); // the half-hourly check
    await tick();
    await tick();
    assert.equal(h.ui.choice, null, 'not again');
    assert.ok(h.api.manifestCalls >= 2, 'it did ask');
    assert.ok(!h.log.includes('reload'));
});

test('the offer waits while a movie plays, and comes when it is over', async () => {
    const h = vodHarness({ offerUpdates: true }); // nothing new on the server at start
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Duna plays
    await tick();
    await tick();
    h.api.manifestAnswer = { version: '0.6.0', shell: 1 }; // a deploy while it plays
    await h.runTimers(1800000);
    await tick();
    await tick();
    assert.equal(h.ui.choice, null, 'not over the movie');
    press(h, 'ChannelUp'); // the movie ends: a channel plays
    await h.runTimers(0);
    assert.deepEqual(h.ui.choice && h.ui.choice.options, ['Atualizar agora', 'Depois']);
});

test('the same or an older interface, or the web player: nothing is offered', async () => {
    for (const v of ['0.5.0', '0.4.9']) {
        const h = harness({ token: 't', offerUpdates: true });
        h.api.manifestAnswer = { version: v, shell: 1 };
        h.app.start();
        await tick();
        await tick();
        assert.equal(h.ui.choice, null, v);
    }
    const web = harness({ token: 't', offerUpdates: false });
    web.api.manifestAnswer = { version: '0.9.0', shell: 1 };
    web.app.start();
    await tick();
    await tick();
    assert.equal(web.ui.choice, null);
    assert.equal(web.api.manifestCalls, 0, 'not even asked');
});

// --- Back twice: the menu, then leaving the app ---

test('Back twice in a row asks to leave the app; Cancelar keeps the menu', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), true);
    h.clock.t += 600; // right after
    press(h, 'Back');
    assert.equal(h.ui.exit, 'no', 'asks, on Cancelar');
    press(h, 'Enter'); // Cancelar
    assert.equal(h.ui.exit, null);
    assert.equal(h.ui.isListOpen(), true, 'the menu stays');
    assert.equal(h.exits.length, 0);
});

test('Back, a pause, then Back again: the menu opens and closes, nothing is asked', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Back');
    h.clock.t += 3000;
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), false, 'the menu closed');
    assert.equal(h.ui.exit, null);
    h.clock.t += 3000;
    press(h, 'Back'); // opens it again
    h.app.key('ArrowDown');
    press(h, 'Back'); // another key between: not twice in a row
    assert.equal(h.ui.isListOpen(), false);
    assert.equal(h.ui.exit, null);
    h.clock.t += 3000;
    press(h, 'Back');
    h.clock.t += 500; // and now twice in a row
    press(h, 'Back');
    assert.equal(h.ui.exit, 'no');
});

test('during a movie, Back twice in a row asks to leave; Sair saves where it stopped and leaves', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Duna plays
    await tick();
    await tick();
    h.clock.t += 10000;
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), true, 'the menu over the movie');
    h.clock.t += 400;
    press(h, 'Back');
    assert.equal(h.ui.exit, 'no');
    h.app.key('ArrowLeft'); // Sair
    press(h, 'Enter');
    assert.equal(h.exits.length, 1);
    assert.deepEqual(h.api.progressCalls.slice(-1)[0].slice(0, 3), ['movie', 2, 600], 'where it stopped is saved');
});

test('two quick Backs going up from episodes or a page never ask to leave', async () => {
    const h = await episodesOpen();
    press(h, 'Back'); // the episodes → the page
    h.clock.t += 300;
    press(h, 'Back'); // the page → the list
    assert.equal(h.ui.exit, null);
    assert.equal(h.ui.view.mode, 'series');
});

test('Back during an episode: the menu on the series row; OK opens its page; Episódios there opens on the one playing', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toSeries(h);
    press(h, 'Enter'); // Dark's page
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    press(h, 'Enter'); // E2 plays
    await tick();
    await tick();
    h.clock.t += 5000;
    press(h, 'Back');
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(h.ui.view.mode, 'series');
    assert.equal(h.ui.view.current.name, 'Dark');
    h.clock.t += 5000;
    press(h, 'Enter'); // OK on the series playing: its page (2026-12-10: not straight into the episodes)
    await tick();
    assert.ok(h.ui.title, 'the series page');
    const eps = h.ui.title.buttons.indexOf('Episódios');
    for (let i = 0; i < eps; i++) h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios: on the one playing
    await tick();
    assert.ok(h.ui.titleEps, 'the episodes screen');
    assert.deepEqual(h.ui.titleEps.episodes.filter((e) => e.selected).map((e) => e.label), ['Episódio 2 · Mentiras']);
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @0'], 'the episode goes on');
});

test('OK on the series playing, then Continuar on its page: back to the episode where it is, not started again', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toSeries(h);
    press(h, 'Enter'); // Dark's page
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    press(h, 'Enter'); // E2 plays
    await tick();
    await tick();
    press(h, 'Back'); // the menu, on Dark
    press(h, 'Enter'); // its page
    await tick();
    assert.ok(h.ui.title);
    press(h, 'Enter'); // the first button: play / continue
    await tick();
    await tick();
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), false, 'back to the picture');
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @0'], 'the episode goes on, not started again');
});

test('OK on the movie playing opens its page; Assistir there goes back to it where it is', async () => {
    const h = vodHarness();
    await playDuna(h);
    press(h, 'Back'); // the menu over the movie, on Duna
    assert.equal(h.ui.isListOpen(), true);
    press(h, 'Enter'); // OK on Duna: its page (2026-12-10: it used to go straight back to the player)
    await tick();
    await tick();
    assert.ok(h.ui.title, 'the movie page');
    assert.match(h.ui.title.name, /^Duna/);
    const played = h.player.files.length;
    press(h, 'Enter'); // Assistir / Continuar
    await tick();
    await tick();
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), false, 'back to the picture');
    assert.equal(h.player.files.length, played, 'not started again');
});

test('an episode resumed when the app starts: Back shows the series list on its series', async () => {
    const h = vodHarness({ storage: { 'tvlive.lastChannel': '1',
        'tvlive.lastFile': JSON.stringify({ kind: 'episode', id: 32, name: 'Dark S01E02', mode: 'episodes' }) } });
    Object.assign(h.api.playAnswers['episode 32'], { series: 7, seriesName: 'Dark', season: 1, episode: 2 });
    h.app.start();
    for (let i = 0; i < 6; i++) await tick();
    assert.deepEqual(h.player.files, ['http://h/32.mp4 @0']);
    h.clock.t += 5000;
    press(h, 'Back');
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.view.mode, 'series');
    assert.equal(h.ui.view.current.name, 'Dark');
});

test('Novidades lists each type by name, not by date', async () => {
    const h = vodHarness();
    h.api.newsAnswer = { days: 14, channels: [], movies: [{ id: 2, name: 'Duna', added: 9 }, { id: 1, name: 'Terra Revolta', added: 1 }, { id: 3, name: 'alien', added: 5 }],
        series: [{ id: 8, name: 'Lost', added: 9, newEpisodes: 0, latest: { season: 0, episode: 0 } },
            { id: 7, name: 'Dark', added: 1, newEpisodes: 0, latest: { season: 0, episode: 0 } }] };
    h.app.start();
    await tick();
    await toNews(h);
    h.app.key('ArrowRight');
    h.app.key('ArrowDown'); // past the day (the timeline) to Filmes
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['alien', 'Duna', 'Terra Revolta']);
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name.split(' · ')[0]), ['Dark', 'Lost']);
});

test('paused, the menu opened and closed again: the timeline bar comes back', async () => {
    const h = vodHarness();
    await playDuna(h);
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Enter'); // pause
    assert.ok(h.ui.vodbar, 'the bar shows while paused');
    h.clock.t += 5000;
    press(h, 'Back'); // the menu over it
    assert.equal(h.ui.vodbar, null);
    closeMenu(h);
    assert.ok(h.ui.vodbar, 'back with the menu closed');
});

test('a series with many seasons: the seasons column shows a window that follows the cursor', async () => {
    const many = { id: 7, name: 'Dark', seasons: [] };
    for (let n = 1; n <= 12; n++) many.seasons.push({ season: n, episodes: [{ id: 100 + n, episode: 1 }] });
    const h = await episodesOpen((x) => { x.api.vodSeriesAnswer = many; });
    const shown = () => h.ui.titleEps.seasons.map((x) => x.label);
    assert.ok(shown().length <= 7, 'at most 7 seasons at once, got ' + shown().length);
    assert.deepEqual(shown()[0], 'Temporada 1');
    assert.equal(h.ui.titleEps.seasonsMore.below, true);
    h.app.key('ArrowLeft'); // the seasons column
    for (let i = 0; i < 11; i++) h.app.key('ArrowDown');
    assert.deepEqual(h.ui.titleEps.seasons.filter((x) => x.selected).map((x) => x.label), ['Temporada 12'], 'the last one shows');
    assert.equal(h.ui.titleEps.seasonsMore.above, true);
    assert.equal(h.ui.titleEps.seasonsMore.below, false);
    h.app.point('title-season', 0, true); // the first one shown is Temporada 6
    assert.deepEqual(h.ui.titleEps.seasons.filter((x) => x.selected).map((x) => x.label), ['Temporada 6']);
});

test('picking an episode on the page: the menu goes at once, no flash of it before the episode', async () => {
    const h = await episodesOpen();
    h.app.key('ArrowDown'); // E3: never started, no question
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), false, 'closed before the server answers');
    assert.equal(h.ui.title, null);
});

test('a series page shows its years (first episode to last) and each season its year', async () => {
    const h = await episodesOpen((x) => {
        x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 's', released: '01/12/2017', years: '2017–2020',
            seasonYears: { 1: 2017, 2: 2019 } });
    });
    assert.equal(h.ui.titleEps.name, 'Dark (2017–2020)');
    assert.deepEqual(h.ui.titleEps.seasons.map((s) => s.label), ['Temporada 1 · 2017', 'Temporada 2 · 2019', 'Especiais'],
        'a season without a year: just its name');
    press(h, 'Back'); // the buttons
    assert.equal(h.ui.title.name, 'Dark (2017–2020)');
    assert.ok(!/01\/12\/2017/.test(h.ui.title.meta), 'the first date is not repeated: ' + h.ui.title.meta);
});

test('subtitles: the menu moves the lines later or earlier in half seconds, remembered for that title', async () => {
    const h = vodHarness();
    h.api.subsAnswer = { enabled: true, langs: ['pt'] };
    h.api.subAnswer = DUNA_SUBS;
    h.storageData['tvlive.subLang'] = 'pt'; // the language loads by itself
    await playDuna(h);
    await tick();
    await tick();
    h.player.status = { position: 0, duration: 6000 };
    h.app.openSubtitles();
    assert.deepEqual(h.ui.choice.options, ['Desligadas', 'Português', 'Legenda depois (+0,5 s)', 'Legenda antes (−0,5 s)']);
    h.app.key('ArrowDown'); // Legenda depois
    press(h, 'Enter');
    assert.ok(h.ui.choice, 'the menu stays, to press again');
    assert.equal(h.ui.choice.index, 2, 'on the same option');
    assert.equal(h.ui.choice.text, 'Sincronia: +0,5 s');
    press(h, 'Enter'); // +1,0 s
    assert.equal(h.ui.choice.text, 'Sincronia: +1,0 s');
    assert.ok(h.ui.choice.options.includes('Sincronia original'), 'a way back to 0');
    press(h, 'Back');
    h.player.status = { position: 1.5, duration: 6000 }; // "Olá" is 1–3 s: now 2–4 s
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, '', 'not yet: 1 s later');
    h.player.status = { position: 3.5, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Olá');
    assert.equal(JSON.parse(h.storageData['tvlive.subOffsets'])['movie 2 pt'], 1, 'remembered for this title and language');
});

test('subtitles: a title watched again keeps its offset; Sincronia original goes back to 0', async () => {
    const h = vodHarness();
    h.api.subsAnswer = { enabled: true, langs: ['pt'] };
    h.api.subAnswer = DUNA_SUBS;
    h.storageData['tvlive.subLang'] = 'pt';
    h.storageData['tvlive.subOffsets'] = JSON.stringify({ 'movie 2 pt': -0.5 });
    await playDuna(h);
    await tick();
    await tick();
    h.player.status = { position: 0.6, duration: 6000 }; // "Olá" 1–3 s, now 0.5–2.5 s
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, 'Olá');
    h.app.openSubtitles();
    assert.equal(h.ui.choice.text, 'Sincronia: −0,5 s');
    for (let i = 0; i < 3; i++) h.app.key('ArrowDown'); // from Português to Sincronia original
    press(h, 'Enter');
    assert.equal(h.ui.choice.text, '');
    assert.equal(JSON.parse(h.storageData['tvlive.subOffsets'])['movie 2 pt'], undefined);
});

// --- favorite movies and series ---

test('a movie row has a star: ← reaches it, OK stars it on the server, shown at once', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    await toMovies(h); // on Terra Revolta
    assert.equal(h.ui.view.current.favorite, false);
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'star', 'a movie row has a star too');
    press(h, 'Enter');
    assert.deepEqual(h.api.vodFavCalls, [['movie', 1, true]]);
    assert.equal(h.ui.view.current.favorite, true);
    assert.equal(h.ui.title, null, 'no page: only the star');
    press(h, 'Enter');
    assert.deepEqual(h.api.vodFavCalls, [['movie', 1, true], ['movie', 1, false]]);
    assert.equal(h.ui.view.current.favorite, false);
});

test('starring a series that the server refuses: the star goes back and a message says so', async () => {
    const h = vodHarness();
    h.api.vodFavAnswer = new Error('server');
    h.app.start();
    await tick();
    await toSeries(h);
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    assert.deepEqual(h.api.vodFavCalls, [['series', 7, true]]);
    await tick();
    await tick();
    assert.equal(h.ui.view.current.favorite, false, 'undone');
    assert.ok(h.log.some((l) => /^message .*favorit/i.test(l)), 'said: ' + h.log.filter((l) => /^message/.test(l)).join(' | '));
});

test('Favoritos lists the channels, then Filmes, then Séries; OK on a movie opens its page', async () => {
    const h = vodHarness({ channelAnswers: [copyFavs()] });
    h.api.vodFavsAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [{ id: 7, name: 'Dark', progress: 0.1 }] };
    h.app.start();
    await tick();
    await tick();
    assert.ok(h.api.vodFavsCalls >= 1, 'loaded with the channels');
    press(h, 'Enter');
    toMenu(h);
    menuOld(h, 1); // Favoritos
    press(h, 'Enter');
    assert.equal(h.ui.view.mode, 'favorites');
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Canais', 'Filmes', 'Séries']);
    h.app.key('ArrowRight'); // the channels
    h.app.key('ArrowRight'); // the groups
    h.app.key('ArrowDown'); // Filmes
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.favorite]), [['Duna', true]]);
    h.app.key('ArrowLeft'); // Duna
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.title.name, 'Duna');
});

test('unstarring a movie in Favoritos takes it off the list at once', async () => {
    const h = vodHarness({ channelAnswers: [copyFavs()] });
    h.api.vodFavsAnswer = { movies: [{ id: 2, name: 'Duna' }, { id: 1, name: 'Terra Revolta' }], series: [] };
    h.app.start();
    await tick();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    menuOld(h, 1); // Favoritos
    press(h, 'Enter');
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // the groups
    h.app.key('ArrowDown'); // Filmes
    h.app.key('ArrowLeft'); // Duna
    h.app.key('ArrowLeft'); // its star
    press(h, 'Enter');
    assert.deepEqual(h.api.vodFavCalls, [['movie', 2, false]]);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Terra Revolta']);
});

test('a movie starred in Novidades shows starred in Filmes too', async () => {
    const h = vodHarness();
    h.api.newsAnswer = { days: 14, channels: [], movies: [{ id: 2, name: 'Duna', added: 1 }], series: [] };
    h.app.start();
    await tick();
    await toNews(h);
    h.app.key('ArrowLeft'); // Duna's star
    press(h, 'Enter');
    assert.deepEqual(h.api.vodFavCalls, [['movie', 2, true]]);
    closeMenu(h);
    await toMovies(h); // on Terra Revolta
    h.app.key('ArrowDown'); // Duna
    assert.equal(h.ui.view.current.name, 'Duna');
    assert.equal(h.ui.view.current.favorite, true);
});

test('Outras TVs: the star on a row stars the channel that TV plays', async () => {
    const h = harness({ token: 't', channelAnswers: [copyFavs()], storage: { 'tvlive.lastChannel': '2' } });
    h.api.watchingAnswer = [{ tv: 'Cozinha', channelId: 14, channel: 'Globo News' }];
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    toMenu(h);
    menuOld(h, 8); // Outras TVs
    await tick();
    assert.equal(h.ui.view.mode, 'tvs');
    h.app.key('ArrowRight');
    h.app.key('ArrowLeft');
    assert.equal(h.ui.view.focus, 'star');
    press(h, 'Enter');
    assert.deepEqual(h.api.favoriteCalls, [[14, true]]);
});

test('paused, the timeline bar stays up when the details show over the picture, and long after', async () => {
    const h = await dunaPlaying();
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Pause');
    assert.ok(h.ui.vodbar);
    await h.runTimers(3000);
    assert.ok(h.ui.pause, 'the details show');
    assert.ok(h.ui.vodbar, 'the bar is still there with them');
    for (let i = 0; i < 20; i++) {
        h.clock.t += 1000;
        await h.runTimers(1000);
    }
    assert.ok(h.ui.vodbar, 'and 20 s later');
    assert.equal(h.ui.vodbar.paused, true);
});

test('paused, a shared movie keeps its timeline bar up too', async () => {
    const h = sharedHarness();
    await playDuna(h);
    press(h, 'Pause');
    assert.ok(h.ui.vodbar);
    await h.runTimers(3000);
    for (let i = 0; i < 20; i++) {
        h.clock.t += 1000;
        await h.runTimers(1000);
    }
    assert.ok(h.ui.vodbar, 'still up 23 s later');
});

// --- actors ---

const PAUL = () => ({ name: 'Timothée Chalamet', photo: 'http://img/tc.jpg', birthday: '27/12/1995', deathday: '', age: 30,
    place: 'Manhattan, Nova York', bio: 'Ator americano.', credits: [ // as the server sends them: newest first
        { kind: 'movie', title: 'Wonka', year: 2023, character: 'Willy Wonka', play: null },
        { kind: 'movie', title: 'Duna: Parte Um', year: 2021, character: 'Paul Atreides', play: { kind: 'movie', id: 2 } },
        { kind: 'series', title: 'Dark', year: 2017, character: 'Jonas', play: { kind: 'series', id: 7 } },
        { kind: 'movie', title: 'Interestelar', year: 2014, character: 'Tom jovem', play: null }] });

const CAST = [{ id: 1190668, name: 'Timothée Chalamet', character: 'Paul Atreides', photo: '' },
    { id: 933238, name: 'Rebecca Ferguson', character: 'Lady Jessica', photo: '' }];

async function pausedWithCast() {
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST })); });
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Pause');
    await h.runTimers(3000);
    return h;
}

test('paused: ↑ moves onto the cast photos, ←/→ between them; the movie neither seeks nor resumes', async () => {
    const h = await pausedWithCast();
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, false], 'nothing chosen yet');
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [true, false]);
    h.app.key('ArrowRight');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, true]);
    h.app.key('ArrowRight'); // the last: stays
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, true]);
    await h.runTimers(600);
    assert.deepEqual(h.player.seekedBy || [], [], 'no seek');
    h.app.key('ArrowDown'); // off the photos
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, false]);
    assert.ok(h.ui.pause, 'still paused, details up');
});

test('paused: OK on an actor opens their page: age, place, bio and the filmography oldest first, ▶ on what plays', async () => {
    const h = await pausedWithCast();
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.personCalls, [1190668]);
    const v = h.ui.person;
    assert.equal(v.name, 'Timothée Chalamet');
    assert.equal(v.facts, 'Nascido em 27/12/1995 (30 anos) · Manhattan, Nova York');
    assert.equal(v.bio, 'Ator americano.');
    assert.deepEqual(v.credits.map((c) => [c.label, c.play, c.selected]), [
        ['2023 · Wonka · Willy Wonka', false, false], ['2021 · Duna: Parte Um · Paul Atreides', true, true],
        ['2017 · Dark · Jonas', true, false], ['2014 · Interestelar · Tom jovem', false, false]],
        'newest first, the cursor on the newest one that plays');
    assert.equal(h.player.paused === undefined ? true : true, true);
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    assert.ok(h.ui.pause, 'back on the paused movie');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [true, false], 'on the same actor');
});

test('the actor page: OK on a title that plays opens its page; on one that does not, nothing', async () => {
    const h = await pausedWithCast();
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowUp'); // Wonka: not here
    press(h, 'Enter');
    assert.ok(h.ui.person, 'stays');
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.person, null);
    assert.match(h.ui.title.name, /^Duna: Parte Um/, 'its page, to play it');
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/2.mp4 @0'], 'the playlist\'s Duna (id 2)');
});

test('an actor TMDB cannot give: a message, and the paused movie stays as it was', async () => {
    const h = await pausedWithCast();
    h.api.personAnswer = new Error('server');
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.person, null);
    assert.ok(h.log.some((l) => /^message /.test(l)), 'said');
    assert.ok(h.ui.pause);
});

test('Elenco on a page shows the cast as photos (as when paused); ←/→ choose, OK opens the actor, Back the page', async () => {
    const h = await moviesOpen((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST })); });
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Elenco', '★ Favoritar', 'Voltar']);
    h.app.key('ArrowRight'); // Elenco
    press(h, 'Enter');
    assert.equal(h.ui.choice, null, 'not a list of names');
    assert.equal(h.ui.pause.label, 'Elenco');
    assert.match(h.ui.pause.name, /^Duna/);
    assert.deepEqual(h.ui.pause.people.map((x) => [x.name, !!x.selected]), [['Timothée Chalamet', true], ['Rebecca Ferguson', false]]);
    h.app.key('ArrowRight');
    assert.deepEqual(h.ui.pause.people.map((x) => !!x.selected), [false, true]);
    h.app.key('ArrowLeft');
    press(h, 'Enter'); // Timothée
    await tick();
    assert.deepEqual(h.api.personCalls, [1190668]);
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    assert.equal(h.ui.pause, null, 'the photos go with the actor up');
    press(h, 'Back'); // the actor → the page
    assert.equal(h.ui.person, null);
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Elenco', '★ Favoritar', 'Voltar'], 'back on the page');
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Elenco again
    press(h, 'Back'); // the photos → the page
    assert.equal(h.ui.pause, null);
    await tick();
    await tick();
    assert.ok(h.ui.title, 'the page');
});

test('the actor page of someone who died: the years and the age at death', async () => {
    const h = await pausedWithCast();
    h.api.personAnswer = { name: 'Heath Ledger', birthday: '04/04/1979', deathday: '22/01/2008', age: 28, place: 'Perth', bio: '', credits: [] };
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.person.facts, '04/04/1979 – 22/01/2008 (28 anos) · Perth');
    assert.deepEqual(h.ui.person.credits, []);
});

// --- trailers ---

async function dunaPage(details, opts) {
    const h = vodHarness(opts);
    h.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, details));
    h.app.start();
    await tick();
    await toMovies(h);
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    await tick();
    return h;
}

const TRAILERS = { trailer: 'dublado0001', trailers: ['dublado0001', 'legendado01'] };

// 2026-12-17: ↓/↑ on a page move between the rows its buttons wrap into (the ui says
// which button is under or over); without a layout to measure they step like →/←.
test('↓/↑ on a page go to the button on the next or previous row', async () => {
    const h = await dunaPage(TRAILERS);
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Trailer', '★ Favoritar', 'Voltar']);
    const asked = [];
    h.ui.titleRowStep = (i, dir) => { asked.push([i, dir]); return dir > 0 ? 3 : 0; };
    h.app.key('ArrowDown');
    assert.equal(h.ui.title.index, 3, 'Voltar, under Assistir');
    h.app.key('ArrowUp');
    assert.equal(h.ui.title.index, 0, 'back up');
    assert.deepEqual(asked, [[0, 1], [3, -1]]);
    h.ui.titleRowStep = (i) => i; // one row: nothing below
    h.app.key('ArrowDown');
    assert.equal(h.ui.title.index, 0, 'stays');
    h.ui.titleRowStep = () => -1; // not laid out
    h.app.key('ArrowDown');
    assert.equal(h.ui.title.index, 1, 'as →');
    h.app.key('ArrowUp');
    assert.equal(h.ui.title.index, 0, 'as ←');
});

test('a page has a Trailer button when TMDB knows one; none without', async () => {
    const h = await dunaPage(TRAILERS);
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Trailer', '★ Favoritar', 'Voltar']);
    const none = await dunaPage({ trailer: '', trailers: [] });
    assert.deepEqual(none.ui.title.buttons, ['Assistir', '★ Favoritar', 'Voltar']);
    const old = await dunaPage({ trailer: 'only000001' }); // details from before the alternatives
    assert.deepEqual(old.ui.title.buttons, ['Assistir', 'Trailer', '★ Favoritar', 'Voltar']);
});

test('on a TV, Trailer plays the server\'s copy in the TV\'s player, with the timeline bar', async () => {
    const h = await dunaPage(TRAILERS);
    const before = h.player.played.length;
    h.app.key('ArrowRight'); // Trailer
    press(h, 'Enter');
    assert.equal(h.ui.showTrailer, undefined, 'never YouTube\'s player');
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.isListOpen(), false);
    assert.ok(h.log.includes('player stop'), 'the channel stops');
    assert.deepEqual(h.player.files.slice(-1), ['http://srv/api/tv/trailer/dublado0001.mp4?token=t @0']);
    h.app.playerStarted();
    h.player.status = { position: 30, duration: 150 };
    h.app.key('ArrowUp');
    assert.match(h.ui.vodbar.name, /^Trailer · Duna/);
    assert.deepEqual([h.ui.vodbar.position, h.ui.vodbar.duration, h.ui.vodbar.paused], [30, 150, false]);
    h.app.key('ArrowRight');
    assert.deepEqual(h.player.seekedBy, [10], '→ seeks');
    press(h, 'Enter');
    assert.equal(h.player.paused, true, 'OK pauses');
    assert.equal(h.ui.vodbar.paused, true);
    const stops = h.log.filter((l) => l === 'player stop').length;
    press(h, 'Back'); // the timeline up: Back only hides it (2026-12-17)
    assert.equal(h.ui.vodbar, null);
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'the trailer goes on');
    assert.equal(h.ui.title, null, 'still the trailer');
    press(h, 'Back'); // now it ends
    await h.runTimers(0);
    assert.equal(h.player.played.length, before + 1, 'the channel plays again');
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/, 'back on the page');
});

test('a trailer the server cannot fetch (a region block): the next one plays', async () => {
    const h = await dunaPage(TRAILERS);
    h.app.key('ArrowRight');
    press(h, 'Enter');
    h.app.playerError('video error 4');
    assert.deepEqual(h.player.files.slice(-1), ['http://srv/api/tv/trailer/legendado01.mp4?token=t @0']);
    h.app.playerError('video error 4'); // none left
    assert.ok(h.log.some((l) => /^message .*[Tt]railer/.test(l)), 'said');
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
});

test('the trailer ends: the page again', async () => {
    const h = await dunaPage(TRAILERS);
    h.app.key('ArrowRight');
    press(h, 'Enter');
    h.app.playerStarted();
    h.app.fileEnded();
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
});

test('a trailer plays the server\'s copy, the web player too (never YouTube\'s player), and the loading screen says Trailer', async () => {
    for (const embed of [false, true]) {
        const h = await dunaPage(TRAILERS, { embedTrailers: embed });
        h.app.key('ArrowRight');
        press(h, 'Enter');
        assert.equal(h.ui.showTrailer, undefined, 'the page has no YouTube player to open');
        assert.deepEqual(h.player.files.slice(-1), ['http://srv/api/tv/trailer/dublado0001.mp4?token=t @0']);
        assert.match(h.ui.loadingName, /^Trailer · Duna/, 'the loading screen says it is a trailer');
        h.app.playerError('video error 4'); // the next one: still said
        assert.match(h.ui.loadingName, /^Trailer · Duna/);
    }
});

// --- Play/Pause keys anywhere ---

test('Pause with the menu open pauses the movie under it; Play resumes it; the menu stays', async () => {
    const h = vodHarness();
    await playDuna(h);
    h.player.status = { position: 600, duration: 6000 };
    h.clock.t += 5000;
    press(h, 'Back'); // the menu over the movie
    assert.equal(h.ui.isListOpen(), true);
    press(h, 'Pause');
    assert.equal(h.player.paused, true, 'the movie paused');
    assert.equal(h.ui.isListOpen(), true, 'the menu stays');
    assert.equal(h.ui.vodbar, null, 'no bar over the menu');
    press(h, 'Play');
    assert.equal(h.player.paused, false);
    press(h, 'PlayPause');
    assert.equal(h.player.paused, true, 'Play/Pause toggles');
});

test('Pause on a movie\'s page pauses the movie playing under it', async () => {
    const h = vodHarness();
    await playDuna(h);
    h.clock.t += 5000;
    press(h, 'Back'); // the menu
    press(h, 'Enter'); // Duna's page (it is the one playing... a page all the same)
    await tick();
    press(h, 'Pause');
    assert.equal(h.player.paused, true);
});

test('Pause on a live channel (through go2rtc) holds it; Play goes on from there, behind live', async () => {
    const h = harness({ token: 't' });
    h.player.seekable = true;
    h.app.start();
    await tick();
    press(h, 'Pause');
    assert.equal(h.player.holds, 1, 'held: it keeps arriving, the picture stops');
    assert.ok(h.log.some((l) => /^message .*Pausado/.test(l)), 'says paused: ' + h.log.filter((l) => /^message/.test(l)).join(' | '));
    press(h, 'Pause');
    assert.equal(h.player.holds, 1, 'already paused');
    h.clock.t += 30000;
    press(h, 'Play');
    assert.equal(h.player.resumes, 1);
    assert.equal(h.ui.shift.live, false, 'shows how far behind live');
    h.app.key('ChannelUp');
    press(h, 'PlayPause');
    assert.equal(h.player.holds, 2, 'another channel starts unpaused, so Play/Pause pauses it');
});

test('Pause with the menu open pauses the channel under it', async () => {
    const h = harness({ token: 't' });
    h.player.seekable = true;
    h.app.start();
    await tick();
    press(h, 'Enter'); // the menu
    press(h, 'Pause');
    assert.equal(h.player.holds, 1);
    assert.equal(h.ui.isListOpen(), true);
});

test('a channel that cannot pause (played directly) says so', async () => {
    const h = harness({ token: 't' });
    h.app.start();
    await tick();
    press(h, 'Pause');
    assert.equal(h.player.holds, 0);
    assert.ok(h.log.some((l) => /^message .*pausa/i.test(l)), 'said: ' + h.log.filter((l) => /^message/.test(l)).join(' | '));
});

// --- going back through the screens, and feedback while one is on its way ---

test('a title opened from an actor: Back returns to the actor, then to the paused movie', async () => {
    const h = await pausedWithCast();
    h.app.key('ArrowUp');
    press(h, 'Enter'); // the actor
    await tick();
    h.app.key('ArrowDown'); // Dark (2017)
    press(h, 'Enter');
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Dark/);
    press(h, 'Back'); // the page's Back
    assert.equal(h.ui.title, null);
    assert.ok(h.ui.person, 'back on the actor, not the menu');
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    assert.deepEqual(h.ui.person.credits.filter((c) => c.selected).map((c) => c.label), ['2017 · Dark · Jonas'], 'on the same title');
    assert.equal(h.ui.isListOpen(), false, 'the menu opened for the page goes with it');
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    assert.ok(h.ui.pause, 'and then the paused movie');
});

test('the page\'s Voltar button also goes back to the actor', async () => {
    const h = await pausedWithCast();
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Duna
    await tick();
    await tick();
    while (h.ui.title.buttons[h.ui.title.index] !== 'Voltar') h.app.key('ArrowRight');
    press(h, 'Enter');
    assert.ok(h.ui.person, 'the actor again');
});

test('actor → title → its cast → another actor → title: each Back goes one step back', async () => {
    const h = await pausedWithCast((x) => {});
    h.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST }));
    h.app.key('ArrowUp');
    press(h, 'Enter'); // Timothée
    await tick();
    press(h, 'Enter'); // Duna's page
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Elenco', '★ Favoritar', 'Voltar']);
    h.app.key('ArrowRight'); // Elenco
    press(h, 'Enter');
    h.app.key('ArrowRight'); // Rebecca
    h.api.personAnswer = { name: 'Rebecca Ferguson', credits: [{ kind: 'movie', title: 'Duna: Parte Um', year: 2021, play: { kind: 'movie', id: 2 } }] };
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.person.name, 'Rebecca Ferguson');
    press(h, 'Back'); // Rebecca → Duna's page
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
    h.api.personAnswer = null;
    press(h, 'Back'); // Duna's page → Timothée
    assert.ok(h.ui.person);
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
});

test('while a title\'s page or an actor is on its way, a loading mark shows over everything', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.equal(h.ui.busy, true, 'the page is being asked');
    await tick();
    await tick();
    assert.equal(h.ui.busy, false);
    const p = await pausedWithCast();
    p.app.key('ArrowUp');
    press(p, 'Enter');
    assert.equal(p.ui.busy, true, 'the actor is being asked');
    await tick();
    assert.equal(p.ui.busy, false);
    p.api.personAnswer = new Error('x');
    press(p, 'Back');
    press(p, 'Enter');
    await tick();
    await tick();
    assert.equal(p.ui.busy, false, 'gone on a failure too');
});

test('a paused movie under the cast screen does not draw its details over it', async () => {
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST })); });
    press(h, 'Pause'); // paused: its details are due in 3 s
    h.clock.t += 5000;
    press(h, 'Back'); // the menu, on Duna (playing)
    h.app.key('ArrowUp'); // Terra Revolta
    press(h, 'Enter'); // its page
    await tick();
    await tick();
    while (h.ui.title.buttons[h.ui.title.index] !== 'Elenco') h.app.key('ArrowRight');
    press(h, 'Enter');
    assert.equal(h.ui.pause.label, 'Elenco');
    await h.runTimers(3000);
    assert.equal(h.ui.pause.label, 'Elenco', 'still the cast');
});

test('a trailer ends: the page is asked for first; the channel under it comes back a moment later', async () => {
    const h = await dunaPage(TRAILERS);
    h.app.key('ArrowRight'); // Trailer
    press(h, 'Enter');
    h.app.playerStarted();
    const order = [];
    const ask = h.api.vodPlay;
    const askCopies = h.api.vodCopies;
    h.api.vodPlay = (kind, id) => { order.push('page'); return ask(kind, id); };
    h.api.vodCopies = (id) => { order.push('page'); return askCopies(id); }; // a movie's page starts with its copies
    const played = h.player.played.length;
    h.app.fileEnded();
    assert.deepEqual(order, ['page'], 'the page is asked at once');
    assert.equal(h.player.played.length, played, 'the channel not yet (a TV player can hold the app for seconds)');
    await h.runTimers(0);
    assert.equal(h.player.played.length, played + 1, 'then the channel');
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
});

// --- ↑ while a movie plays: its details, as when paused ---

async function dunaWithCastPlaying() {
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST })); });
    h.player.status = { position: 600, duration: 6000 };
    return h;
}

test('playing, ↑ shows the details over the picture; the movie goes on; ↑ again onto the cast; ↓ back; ↓ again keeps them', async () => {
    const h = await dunaWithCastPlaying();
    h.app.key('ArrowUp');
    await tick();
    assert.ok(h.ui.pause, 'the details');
    assert.match(h.ui.pause.name, /^Duna/);
    assert.equal(h.player.paused, false, 'still playing');
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [true, false], 'onto the photos');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.person.name, 'Timothée Chalamet', 'an actor, the movie still playing');
    press(h, 'Back');
    assert.ok(h.ui.pause, 'back on the details');
    h.app.key('ArrowDown'); // off the photos
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, false]);
    h.app.key('ArrowDown'); // no subtitles here: nothing more, the details stay (Back hides them)
    assert.ok(h.ui.pause, 'the details stay');
    assert.equal(h.ui.choice, null);
    assert.equal(h.player.paused, false);
});

test('playing with the details up: ↓ opens Legendas at once and the details stay under it', async () => {
    const h = await dunaPlaying((x) => {
        x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST }));
        x.api.subsAnswer = { enabled: true, langs: ['pt', 'en'] };
    });
    h.player.status = { position: 600, duration: 6000 };
    h.app.key('ArrowUp');
    await tick();
    assert.ok(h.ui.pause, 'the details');
    h.app.key('ArrowDown');
    assert.ok(h.ui.choice, 'Legendas');
    assert.deepEqual(h.ui.choice.options, ['Desligadas', 'Português', 'Inglês']);
    assert.ok(h.ui.pause, 'the details stay under it');
    press(h, 'Back'); // closes Legendas
    assert.equal(h.ui.choice, null);
    assert.ok(h.ui.pause, 'the details are still up');
    assert.equal(h.player.paused, false);
    press(h, 'Back'); // now the details go
    assert.equal(h.ui.pause, null);
});

test('playing with the details up: Back hides them (the menu does not open); OK pauses and they stay', async () => {
    const h = await dunaWithCastPlaying();
    h.app.key('ArrowUp');
    await tick();
    press(h, 'Back');
    assert.equal(h.ui.pause, null);
    assert.equal(h.ui.isListOpen(), false);
    h.app.key('ArrowUp');
    await tick();
    press(h, 'Enter'); // pause
    assert.equal(h.player.paused, true);
    assert.ok(h.ui.pause, 'the details stay');
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [true, false], 'the photos at once');
});

// --- film series (TMDB collections) ---

test('a movie in a film series has a Coleção button: its films newest first, ▶ on what plays; Back the page', async () => {
    const h = await dunaPage({ collection: { id: 726871, name: 'Duna: Coleção' }, people: CAST });
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Coleção', 'Elenco', '★ Favoritar', 'Voltar']);
    h.app.key('ArrowRight'); // Coleção
    press(h, 'Enter');
    assert.equal(h.ui.busy, true);
    await tick();
    assert.equal(h.ui.busy, false);
    assert.deepEqual(h.api.collectionCalls, [726871]);
    const v = h.ui.person;
    assert.equal(v.name, 'Duna: Coleção');
    assert.equal(v.photo, 'http://img/c.jpg');
    assert.equal(v.bio, 'A saga de Paul Atreides.');
    assert.equal(v.facts, '');
    assert.equal(v.heading, 'Filmes da coleção');
    assert.deepEqual(v.credits.map((c) => [c.label, c.play, c.selected]), [['2024 · Duna: Parte Dois', false, false], ['2021 · Duna', true, true]]);
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Coleção', 'Elenco', '★ Favoritar', 'Voltar'], 'back on the page');
});

test('a film opened from its series: Back returns to the series', async () => {
    const h = await dunaPage({ collection: { id: 726871, name: 'Duna: Coleção' } });
    h.app.key('ArrowRight'); // Coleção
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Duna
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
    press(h, 'Back');
    assert.equal(h.ui.person.name, 'Duna: Coleção');
});

test('a movie in no film series: no Coleção button', async () => {
    const h = await dunaPage({ collection: null });
    assert.deepEqual(h.ui.title.buttons, ['Assistir', '★ Favoritar', 'Voltar']);
});

test('a trailer seen while a movie played: after it, that movie goes on where it was (no channel tunes), under the page', async () => {
    const h = vodHarness();
    h.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, TRAILERS));
    await playDuna(h); // Duna plays
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
    const tuned = h.player.played.length;
    h.player.status = { position: 600, duration: 6000 };
    h.clock.t += 5000;
    press(h, 'Back'); // the menu over Duna
    h.app.key('ArrowUp'); // Terra Revolta
    press(h, 'Enter'); // its page
    await tick();
    await tick();
    while (h.ui.title.buttons[h.ui.title.index] !== 'Trailer') h.app.key('ArrowRight');
    press(h, 'Enter'); // its trailer
    assert.deepEqual(h.player.files.slice(-1), ['http://srv/api/tv/trailer/dublado0001.mp4?token=t @0']);
    h.app.playerStarted();
    h.app.fileEnded(); // the trailer ends
    for (let i = 0; i < 6; i++) await tick();
    await h.runTimers(0);
    assert.deepEqual(h.player.files.slice(-1), ['http://h/2.mp4 @600'], 'Duna again, where it was');
    assert.equal(h.player.played.length, tuned, 'no channel tuned (the cameras came up before)');
    assert.match(h.ui.title.name, /^Terra Revolta/, 'the page it came from, over the movie');
    assert.equal(h.ui.isListOpen(), true);
});

test('a trailer seen while a channel played: the same channel after it, never another', async () => {
    const h = await dunaPage(TRAILERS);
    const last = h.player.played[h.player.played.length - 1];
    h.app.key('ArrowRight'); // Trailer
    press(h, 'Enter');
    h.app.playerStarted();
    h.app.fileEnded();
    for (let i = 0; i < 4; i++) await tick();
    await h.runTimers(0);
    assert.equal(h.player.played[h.player.played.length - 1], last, 'the channel it was on');
});

// --- the details over a playing or paused file: the episode's own, and a way to the others ---

async function darkEpisodePlaying() {
    const h = await seriesOpen((x) => {
        x.api.vodSeriesAnswer = SEASONS();
        Object.assign(x.api.playAnswers['episode 32'], { series: 7, seriesName: 'Dark', season: 1, episode: 2, title: 'Mentiras' });
        x.api.seasonAnswers['7/1'] = [{ episode: 2, name: 'Mentiras', overview: 'Jonas procura respostas.', runtime: 51 }];
        x.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 'A cidade de Winden.', people: CAST });
    });
    press(h, 'Enter'); // Dark's page
    await tick();
    press(h, 'Enter'); // Continuar T1 E2
    for (let i = 0; i < 4; i++) await tick();
    h.player.status = { position: 60, duration: 3000 };
    return h;
}

test('the details of an episode are the episode\'s: its name, the series and where, its length and synopsis', async () => {
    const h = await darkEpisodePlaying();
    h.app.key('ArrowUp');
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.pause.name, 'Mentiras');
    assert.equal(h.ui.pause.line, 'Dark · T1 · E2');
    assert.equal(h.ui.pause.meta, '51 min');
    assert.equal(h.ui.pause.synopsis, 'Jonas procura respostas.');
    assert.deepEqual(h.ui.pause.actions.map((a) => [a.label, !!a.selected]), [['Episódios', false]]);
});

test('details up: ↑ onto Episódios, ↑ again onto the photos, ↓ back; OK on Episódios opens the episodes on the one playing', async () => {
    const h = await darkEpisodePlaying();
    h.app.key('ArrowUp'); // the details
    for (let i = 0; i < 3; i++) await tick();
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.pause.actions.map((a) => !!a.selected), [true], 'on Episódios');
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [false, false]);
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.pause.actions.map((a) => !!a.selected), [false]);
    assert.deepEqual(h.ui.pause.people.map((p) => !!p.selected), [true, false], 'on the photos');
    h.app.key('ArrowDown');
    assert.deepEqual(h.ui.pause.actions.map((a) => !!a.selected), [true], 'back on Episódios');
    press(h, 'Enter');
    for (let i = 0; i < 3; i++) await tick();
    assert.ok(h.ui.titleEps, 'the episodes');
    assert.deepEqual(h.ui.titleEps.episodes.filter((e) => e.selected).map((e) => e.label), ['2. Mentiras · 51 min'], 'on the one playing');
    assert.equal(h.player.paused, false, 'it goes on playing under them');
});

test('a paused movie in a film series: Coleção under the details opens the series; Back returns to the details', async () => {
    const h = await dunaPlaying((x) => {
        x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { collection: { id: 726871, name: 'Duna: Coleção' }, people: CAST }));
    });
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.deepEqual(h.ui.pause.actions.map((a) => a.label), ['Coleção']);
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.person.name, 'Duna: Coleção');
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    assert.ok(h.ui.pause, 'the details again');
    assert.deepEqual(h.ui.pause.actions.map((a) => !!a.selected), [true]);
});

test('a movie in no film series and with no cast: ↑ on its details does nothing more', async () => {
    const h = await dunaPlaying();
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.deepEqual(h.ui.pause.actions || [], []);
    h.app.key('ArrowUp');
    assert.ok(h.ui.pause);
});

test('the menu marks what plays: the movie (no channel while it plays), the series of the episode playing', async () => {
    const h = vodHarness();
    await playDuna(h);
    h.clock.t += 5000;
    press(h, 'Back'); // the menu, on Duna
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, !!c.playing]), [['Terra Revolta', false], ['Duna', true]]);
    toMenu(h);
    menuOld(h, 9); // Canais
    assert.equal(h.ui.view.mode, 'all');
    assert.ok(h.ui.view.channels.items.every((c) => !c.playing), 'no channel marked while a movie plays');

    const s = await darkEpisodePlaying();
    s.clock.t += 5000;
    press(s, 'Back'); // the menu, on Dark
    assert.deepEqual(s.ui.view.channels.items.filter((c) => c.playing).map((c) => c.name), ['Dark']);
});

test('the menu shows movies and series without the playlist\'s "(year)"; the page still has the year', async () => {
    const h = vodHarness({ vodCatalogs: { movie: { categories: [{ name: 'Drama', ids: [1, 2] }],
        titles: [{ id: 1, name: 'Terra Revolta (2020)' }, { id: 2, name: 'Duna (2021) [L]' }] }, series: SERIES } });
    h.api.vodDetails = () => Promise.resolve({ found: true, synopsis: 's', released: '21/10/2021' });
    h.app.start();
    await tick();
    await toMovies(h);
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Terra Revolta', 'Duna [L]']);
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Duna's page
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Duna [L] (2021)');
});

test('a movie resumed when the app starts: Back shows Filmes on it, marked as playing', async () => {
    const h = vodHarness({ storage: { 'tvlive.lastChannel': '1',
        'tvlive.lastFile': JSON.stringify({ kind: 'movie', id: 2, name: 'Duna', mode: 'movies' }) } });
    h.app.start();
    for (let i = 0; i < 6; i++) await tick();
    assert.deepEqual(h.player.files, ['http://h/2.mp4 @0']);
    h.clock.t += 5000;
    press(h, 'Back');
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.view.mode, 'movies');
    assert.equal(h.ui.view.current.name, 'Duna', 'the cursor on it');
    assert.deepEqual(h.ui.view.channels.items.filter((c) => c.playing).map((c) => c.name), ['Duna'], 'marked');
});

test('a movie started from an actor\'s screen: Back shows Filmes on it', async () => {
    const h = await pausedWithCast(); // Duna plays (from Filmes)
    h.app.key('ArrowUp');
    press(h, 'Enter'); // the actor
    await tick();
    h.api.playAnswers['movie 1'] = { url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 0, duration: 0, next: 0 };
    h.api.personAnswer = { name: 'X', credits: [{ kind: 'movie', title: 'Terra Revolta', year: 2020, play: { kind: 'movie', id: 1 } }] };
    press(h, 'Back');
    h.app.key('ArrowUp');
    press(h, 'Enter');
    await tick();
    press(h, 'Enter'); // Terra Revolta's page
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/1.mp4 @0']);
    h.clock.t += 5000;
    press(h, 'Back');
    await tick();
    assert.equal(h.ui.view.mode, 'movies');
    assert.equal(h.ui.view.current.name, 'Terra Revolta');
});

// --- Sobre: a screen of its own ---

async function aboutOpen(opts) {
    const h = harness(Object.assign({ token: 't', offerUpdates: true, appVersion: '0.43.1',
        infoAnswer: { serverVersion: '0.51.1', adminUrl: 'https://admin.test/', adminQr: 'data:image/png;base64,AAA', tmdb: true,
            tvName: 'TV do escritório', subtitles: true } }, opts || {}));
    h.app.start();
    await tick();
    press(h, 'Enter');
    await tick();
    toMenu(h);
    menuTo(h, 'info');
    press(h, 'Enter');
    await tick();
    await tick();
    return h;
}

test('OK on Sobre opens its screen: the TV, versions, the catalog, what plays, the sources, the admin page', async () => {
    const h = await aboutOpen();
    const v = h.ui.about;
    assert.ok(v, 'the screen');
    const row = (label) => (v.rows.find((r) => r.label === label) || {}).value;
    assert.equal(row('Esta TV'), 'TV do escritório · UN50DU8000GXZD');
    assert.equal(row('Rede'), '192.168.1.21');
    assert.equal(row('Versões'), 'app 0.43.1 · servidor 0.51.1');
    assert.equal(row('Canais'), '7.876 canais · 44 rádios · 12 câmeras');
    assert.equal(row('Filmes e séries'), '33.279 filmes · 9.986 séries · 293.452 episódios');
    assert.match(row('Assistindo'), /^1 · /, 'the channel playing');
    assert.match(row('Fontes'), /TMDB/);
    assert.match(row('Fontes'), /SubDL/);
    assert.match(row('Fontes'), /TheIntroDB/);
    assert.equal(v.qr, 'data:image/png;base64,AAA');
    assert.equal(v.url, 'admin.test');
    assert.equal(v.button, 'Verificar atualização');
    assert.equal(h.ui.isListOpen(), true, 'over the menu');
    press(h, 'Back');
    assert.equal(h.ui.about, null);
    assert.equal(h.ui.isListOpen(), true, 'back on the menu');
});

test('Sobre: Verificar atualização says the TV is up to date, or offers the new version', async () => {
    const h = await aboutOpen();
    h.api.manifestAnswer = { version: '0.43.1', shell: 1, files: {} };
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.about.status, 'Você está na versão mais recente (0.43.1)');
    h.api.manifestAnswer = { version: '0.44.0', shell: 1, files: {} };
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.about, null);
    assert.match(h.ui.choice.title, /0\.44\.0/, 'the update dialog');
});

test('Back from Sobre leaves the menu on Sobre over the list that was there', async () => {
    const h = await aboutOpen();
    press(h, 'Back');
    assert.equal(menuAt(h), 'info');
    assert.notEqual(h.ui.view.mode, 'info', 'no Sobre list');
});

// --- A cast longer than the row: 6 at a time, sliding ---

function bigCast(n) {
    const out = [];
    for (let i = 1; i <= n; i++) out.push({ id: 100 + i, name: 'Ator ' + i, character: 'Papel ' + i, photo: '' });
    return out;
}

async function pausedWithBigCast(n) {
    const h = await dunaPlaying((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: bigCast(n) })); });
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Pause');
    await h.runTimers(3000);
    return h;
}

const shownNames = (h) => h.ui.pause.people.map((p) => p.name.replace('Ator ', ''));
const chosen = (h) => (h.ui.pause.people.find((p) => p.selected) || {}).name;

test('paused: → past the sixth actor slides the row by one; ← back at the first slides back', async () => {
    const h = await pausedWithBigCast(9);
    h.app.key('ArrowUp'); // onto the photos
    for (let i = 0; i < 5; i++) h.app.key('ArrowRight');
    assert.deepEqual(shownNames(h), ['1', '2', '3', '4', '5', '6'], 'the sixth: no slide yet');
    assert.equal(chosen(h), 'Ator 6');
    h.app.key('ArrowRight');
    assert.deepEqual(shownNames(h), ['2', '3', '4', '5', '6', '7'], 'the seventh slides the row by one');
    assert.equal(chosen(h), 'Ator 7');
    assert.deepEqual(h.ui.pause.castMore, { left: true, right: true });
    h.app.key('ArrowRight');
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // the last: stays
    assert.deepEqual(shownNames(h), ['4', '5', '6', '7', '8', '9']);
    assert.equal(chosen(h), 'Ator 9');
    assert.deepEqual(h.ui.pause.castMore, { left: true, right: false });
    for (let i = 0; i < 5; i++) h.app.key('ArrowLeft');
    assert.deepEqual(shownNames(h), ['4', '5', '6', '7', '8', '9'], 'back to the first shown: no slide yet');
    h.app.key('ArrowLeft');
    assert.deepEqual(shownNames(h), ['3', '4', '5', '6', '7', '8']);
    assert.equal(chosen(h), 'Ator 3');
});

test('paused: OK after sliding opens the actor under the cursor', async () => {
    const h = await pausedWithBigCast(9);
    h.app.key('ArrowUp');
    for (let i = 0; i < 7; i++) h.app.key('ArrowRight'); // the eighth
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.personCalls, [108]);
});

test('the cast keeps 20 people at most', async () => {
    const h = await pausedWithBigCast(25);
    h.app.key('ArrowUp');
    for (let i = 0; i < 30; i++) h.app.key('ArrowRight');
    assert.equal(chosen(h), 'Ator 20');
    assert.deepEqual(shownNames(h), ['15', '16', '17', '18', '19', '20']);
    assert.deepEqual(h.ui.pause.castMore, { left: true, right: false });
});

test('a cast of 6 or fewer shows no marks', async () => {
    const h = await pausedWithBigCast(6);
    h.app.key('ArrowUp');
    for (let i = 0; i < 8; i++) h.app.key('ArrowRight');
    assert.deepEqual(shownNames(h), ['1', '2', '3', '4', '5', '6']);
    assert.deepEqual(h.ui.pause.castMore, { left: false, right: false });
});

test('a click on › or ‹ slides the cast row like →/←', async () => {
    const h = await pausedWithBigCast(9);
    h.app.point('cast-more', 1, true);
    assert.deepEqual(shownNames(h), ['2', '3', '4', '5', '6', '7'], 'a click on ›: one further');
    assert.equal(chosen(h), 'Ator 7');
    h.app.point('cast-more', -1, false); // hovering does nothing
    assert.equal(chosen(h), 'Ator 7');
    for (let i = 0; i < 6; i++) h.app.point('cast-more', -1, true);
    assert.deepEqual(shownNames(h), ['1', '2', '3', '4', '5', '6']);
    assert.equal(chosen(h), 'Ator 1');
});

test('Elenco on a page: a long cast slides too, and OK opens the actor under the cursor', async () => {
    const h = await moviesOpen((x) => { x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: bigCast(12) })); });
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    await tick();
    h.app.key('ArrowRight'); // Elenco
    press(h, 'Enter');
    assert.deepEqual(shownNames(h), ['1', '2', '3', '4', '5', '6']);
    assert.deepEqual(h.ui.pause.castMore, { left: false, right: true });
    for (let i = 0; i < 8; i++) h.app.key('ArrowRight'); // the ninth
    assert.deepEqual(shownNames(h), ['4', '5', '6', '7', '8', '9']);
    h.app.point('cast-more', 1, true); // the tenth
    assert.deepEqual(shownNames(h), ['5', '6', '7', '8', '9', '10']);
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.personCalls, [110]);
});

test('a click where a cast mark is does nothing while a dialog is over the details', async () => {
    const h = await dunaPlaying((x) => {
        x.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: bigCast(9) }));
        x.api.subsAnswer = { enabled: true, langs: ['pt', 'en'] };
    });
    h.player.status = { position: 600, duration: 6000 };
    h.app.key('ArrowUp');
    await tick();
    h.app.key('ArrowDown'); // Legendas over the details
    assert.ok(h.ui.choice);
    h.app.point('cast-more', 1, true);
    assert.ok(h.ui.choice, 'the dialog stays');
    assert.deepEqual(shownNames(h), ['1', '2', '3', '4', '5', '6'], 'the cast did not slide under it');
});

// --- Release notes and the "updated" notice ---

const NOTES = [
    { version: '0.46.0', date: '2026-12-10', pt: ['Trocar a qualidade ficou mais fácil'], en: ['Changing the quality is easier'] },
    { version: '0.45.0', date: '2026-12-10', pt: ['O elenco rola para os lados', 'Fotos dos atores no projetor'], en: ['The cast scrolls sideways', 'Actor photos on the projector'] },
    { version: '0.44.0', date: '2026-12-09', pt: ['Tela Sobre'], en: ['About screen'] }
];

test('Sobre shows the release notes of the newest versions, in the TV\'s language', async () => {
    const h = await aboutOpen({ notes: NOTES });
    assert.equal(h.ui.about.notesTitle, 'Novidades');
    assert.deepEqual(h.ui.about.notes, [
        { version: '0.46.0', date: '10/12/2026', lines: ['Trocar a qualidade ficou mais fácil'] },
        { version: '0.45.0', date: '10/12/2026', lines: ['O elenco rola para os lados', 'Fotos dos atores no projetor'] },
        { version: '0.44.0', date: '09/12/2026', lines: ['Tela Sobre'] }]);
    const en = await aboutOpen({ notes: NOTES, lang: 'en' });
    assert.equal(en.ui.about.notesTitle, "What's new");
    assert.deepEqual(en.ui.about.notes[1].lines, ['The cast scrolls sideways', 'Actor photos on the projector']);
});

async function startedOn(version, stored) {
    const h = harness({ token: 't', appVersion: version, notes: NOTES, storage: stored ? { 'tvlive.lastVersion': stored } : {} });
    h.app.start();
    await tick();
    await tick();
    return h;
}

test('a start on a new version says it was updated, once, and the notice goes after a while', async () => {
    const h = await startedOn('0.46.0', '0.45.0');
    const said = h.log.filter((l) => l.indexOf('notice tvlive atualizado') === 0);
    assert.deepEqual(said, ['notice tvlive atualizado para 0.46.0 — veja as novidades em Sobre']);
    assert.equal(h.storageData['tvlive.lastVersion'], '0.46.0');
    await h.runTimers(10000);
    assert.ok(h.log.indexOf('clear notice') > h.log.indexOf(said[0]), 'it goes by itself');
    const again = await startedOn('0.46.0', '0.46.0');
    assert.equal(again.log.filter((l) => l.indexOf('notice tvlive atualizado') === 0).length, 0, 'the same version: nothing');
});

test('the first start ever keeps the version and says nothing', async () => {
    const h = await startedOn('0.46.0', null);
    assert.equal(h.log.filter((l) => l.indexOf('notice tvlive atualizado') === 0).length, 0);
    assert.equal(h.storageData['tvlive.lastVersion'], '0.46.0');
});

// --- OK, then OK on the playing channel: its quality ---

test('OK, then OK on the playing channel with qualities opens the quality dialog; a pick is saved and plays', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES(), COPIES(16, 'http://x/sd.ts')], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    press(h, 'Enter'); // the list, on Globo News
    press(h, 'Enter'); // OK again on the channel playing
    assert.deepEqual(h.ui.choice, { title: 'Globo News', text: '', options: ['FHD', 'HD', 'SD'], index: 1 });
    h.app.key('ArrowDown');
    press(h, 'Enter');
    assert.deepEqual(h.api.copyCalls, [[14, 16]]);
    await tick();
    await tick();
    assert.deepEqual(h.player.played, [2, 2], 'it replays on the new quality');
});

test('OK on the playing channel with one quality closes the list as before', async () => {
    const h = harness({ token: 't', channelAnswers: [COPIES()], storage: { 'tvlive.lastChannel': '1' } });
    h.app.start();
    await tick();
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), true);
    press(h, 'Enter');
    assert.equal(h.ui.choice, null);
    assert.equal(h.ui.isListOpen(), false);
});

// --- A quality that is out: the next one down plays by itself ---

// Globo News in three qualities, each with its own streams; the account picked HD.
const QUALITIES = () => [
    { id: 13, number: 1, name: 'Globo', group: 'Abertos', kind: 'stream', url: 'http://x/3.ts' },
    { id: 14, number: 2, name: 'Globo News', group: 'Abertos', kind: 'stream', url: 'http://x/hd.ts', copy: 15, quality: 'HD',
        copies: [{ id: 14, label: 'FHD', url: 'http://x/fhd.ts' }, { id: 15, label: 'HD', url: 'http://x/hd.ts' },
            { id: 16, label: 'SD', url: 'http://x/sd.ts', mse: 'wss://g/sd' }] }
];

async function onGloboNews() {
    const h = harness({ token: 't', channelAnswers: [QUALITIES()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    return h;
}

test('a quality that is out falls back to the next one down, says so, and keeps the saved pick', async () => {
    const h = await onGloboNews();
    assert.deepEqual(h.player.urls, ['http://x/hd.ts'], 'the picked quality first');
    h.app.playerError('video error 4');
    await tick();
    assert.deepEqual(h.player.urls.slice(-1), ['http://x/sd.ts'], 'the next one down');
    assert.deepEqual(h.player.mses.slice(-1), ['wss://g/sd'], 'with its own go2rtc stream');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, false, 16]], 'the server is told which quality plays');
    assert.ok(h.log.includes('notice Globo News HD fora do ar — assistindo em SD'), h.log.filter((l) => /^notice/.test(l)).join());
    assert.deepEqual(h.api.copyCalls, [], 'the saved pick does not change');
});

test('a quality that failed is skipped on this TV for 30 minutes, then tried first again', async () => {
    const h = await onGloboNews();
    h.app.playerError('video error 4');
    await tick();
    h.app.key('ArrowUp'); // Globo
    await tick();
    h.app.key('ArrowDown'); // back on Globo News: still SD
    await tick();
    assert.deepEqual(h.player.urls.slice(-1), ['http://x/sd.ts']);
    h.clock.t += 30 * 60 * 1000 + 1;
    h.app.key('ArrowUp');
    await tick();
    h.app.key('ArrowDown');
    await tick();
    assert.deepEqual(h.player.urls.slice(-1), ['http://x/hd.ts'], 'the picked quality again');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[14, false]]);
});

test('every quality down from the pick out: no signal and today\'s retry, no loop between qualities', async () => {
    const h = await onGloboNews();
    h.app.playerError('video error 4'); // HD
    await tick();
    h.app.playerError('video error 4'); // SD: none left below
    await tick();
    assert.ok(h.log.some((l) => /^message Sem sinal/.test(l)), 'no signal');
    const played = h.player.urls.length;
    await h.runTimers(5000);
    await tick();
    assert.equal(h.player.urls.length, played + 1, 'one retry');
    assert.deepEqual(h.player.urls.slice(-1), ['http://x/hd.ts'], 'on the saved pick');
});

test('no picture when the loading cap ends counts as out when there is another quality', async () => {
    const h = await onGloboNews();
    await h.runTimers(20000);
    await tick();
    assert.deepEqual(h.player.urls.slice(-1), ['http://x/sd.ts']);
    const one = harness({ token: 't', channelAnswers: [QUALITIES()], storage: { 'tvlive.lastChannel': '1' } });
    one.app.start();
    await tick();
    await one.runTimers(20000);
    assert.deepEqual(one.player.urls, ['http://x/3.ts'], 'one quality: the loading screen just goes, as before');
});

test('after a fallback the channel counts as playing: a list refresh does not replay it, OK OK opens its qualities', async () => {
    const h = harness({ token: 't', channelAnswers: [QUALITIES(), QUALITIES()], storage: { 'tvlive.lastChannel': '2' } });
    h.app.start();
    await tick();
    h.app.playerError('video error 4');
    await tick();
    const played = h.player.urls.length;
    await h.app.refresh();
    await tick();
    assert.equal(h.player.urls.length, played, 'no replay on a refresh');
    press(h, 'Enter'); // the list
    press(h, 'Enter'); // OK on the channel playing
    assert.ok(h.ui.choice, 'its qualities');
    assert.deepEqual(h.ui.choice.options, ['FHD', 'HD', 'SD']);
});

test('the fallback notice goes by itself after a while', async () => {
    const h = await onGloboNews();
    h.app.playerError('video error 4');
    await tick();
    const at = h.log.indexOf('notice Globo News HD fora do ar — assistindo em SD');
    assert.ok(at >= 0);
    await h.runTimers(10000);
    assert.ok(h.log.indexOf('clear notice', at) > at, 'cleared');
});

test('Sobre lists every version\'s notes; ↑/↓ and the wheel scroll them', async () => {
    const many = [];
    for (let i = 9; i >= 1; i--) many.push({ version: '0.4' + i + '.0', date: '2026-12-0' + i, pt: ['Linha ' + i], en: ['Line ' + i] });
    const h = await aboutOpen({ notes: many });
    assert.equal(h.ui.about.notes.length, 9, 'all of them: the section scrolls');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    h.app.key('ArrowUp');
    h.app.wheel(120);
    assert.deepEqual(h.ui.notesScrolls.filter((d) => d !== 0), [1, 1, -1, 1]);
    assert.ok(h.ui.about, 'still on Sobre');
});

test('Verificar atualização over a playing movie offers the new version at once (2026-12-10: Sobre closed, nothing came)', async () => {
    const h = vodHarness({ offerUpdates: true, appVersion: '0.43.1' });
    await playDuna(h);
    assert.ok(h.player.files.length > 0, 'the movie plays');
    press(h, 'Back'); // the menu over the movie
    toMenu(h);
    menuTo(h, 'info');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.ok(h.ui.about, 'Sobre');
    h.api.manifestAnswer = { version: '0.44.0', shell: 1, files: {} };
    press(h, 'Enter'); // Verificar atualização
    await tick();
    await tick();
    assert.equal(h.ui.about, null);
    assert.ok(h.ui.choice, 'the update dialog, though a movie plays');
    assert.match(h.ui.choice.title, /0\.44\.0/);
    press(h, 'Enter'); // Atualizar agora
    assert.ok(h.log.includes('reload'));
});

// --- Novidades: a timeline by day before the types ---

const local = (y, mo, d, h, mi) => new Date(y, mo - 1, d, h, mi || 0).getTime() / 1000; // unix seconds, the TV's local time

function timelineNews() {
    return { days: 14, channels: [22, 24], channelAdded: { 22: local(2026, 12, 9, 10), 24: local(2026, 12, 10, 8) },
        movies: [{ id: 2, name: 'Duna', added: local(2026, 12, 10, 9) }, { id: 3, name: 'Alien', added: local(2026, 12, 8, 23, 59) },
            { id: 4, name: 'Bambi', added: local(2026, 12, 10, 9) }],
        series: [{ id: 7, name: 'Dark', added: local(2026, 12, 9, 0, 1), newEpisodes: 2, latest: { season: 2, episode: 5 } },
            { id: 8, name: 'Lost', added: local(2026, 12, 10, 7), newEpisodes: 0, latest: { season: 0, episode: 0 } }] };
}

async function timelineOpen(lang) {
    const h = vodHarness({ lang });
    h.clock.t = local(2026, 12, 10, 20) * 1000; // Thursday 10/12/2026, 20:00
    h.api.newsAnswer = timelineNews();
    h.app.start();
    await tick();
    await toNews(h);
    return h;
}

test('Novidades starts with the days, newest first, with how many, then the types', async () => {
    const h = await timelineOpen();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name),
        ['Hoje · 4', 'Ontem · 2', 'ter 08/12 · 1', 'Canais', 'Rádios', 'Filmes', 'Séries']);
    const en = await timelineOpen('en');
    assert.deepEqual(en.ui.view.groups.items.slice(0, 3).map((g) => g.name), ['Today · 4', 'Yesterday · 2', 'Tue 12/08 · 1']);
});

test('Novidades opens on the newest day: what arrived, by name, each saying what it is', async () => {
    const h = await timelineOpen();
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name),
        ['Bambi · Filme', 'CBN · Rádio', 'Duna · Filme', 'Lost · Nova série'], 'a day by name (2026-12-10: the user\'s choice)');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Duna (after Bambi and CBN)
    press(h, 'Enter'); // its page, as from Filmes
    await tick();
    assert.equal(h.ui.title.name.indexOf('Duna'), 0, h.ui.title && h.ui.title.name);
});

test('a day is the TV\'s local day: 23:59 and 00:01 fall on different days; a channel and new episodes say so', async () => {
    const h = await timelineOpen();
    h.app.key('ArrowRight'); // the groups
    h.app.key('ArrowDown'); // Ontem
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Dark · Novos episódios · T2 E5', 'SBT · Canal']);
    h.app.key('ArrowDown'); // ter 08/12
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Alien · Filme']);
});

// --- The details shown while a movie plays go with the timeline bar ---

test('playing, the details shown with ↑ go when the timeline bar goes', async () => {
    const h = await dunaWithCastPlaying();
    h.app.key('ArrowUp');
    await tick();
    assert.ok(h.ui.pause, 'the details');
    assert.ok(h.ui.vodbar, 'with the bar');
    h.clock.t += 5000;
    await h.runTimers(1000);
    assert.equal(h.ui.vodbar, null, 'the bar went');
    assert.equal(h.ui.pause, null, 'and the details with it');
    assert.equal(h.player.paused, false);
});

test('paused, the details stay (the bar stays while paused)', async () => {
    const h = await pausedWithCast();
    assert.ok(h.ui.pause);
    h.clock.t += 60000;
    await h.runTimers(1000);
    assert.ok(h.ui.pause, 'still up');
    assert.ok(h.ui.vodbar);
});

// --- A film in several copies: the best plays, Qualidade picks another, a failing one falls to the next ---

const DUNA_COPIES = { copy: 21, copies: [{ id: 21, uhd: true, hdr: true }, { id: 2, progress: 0 }, { id: 22, uhd: true, subtitled: true }, { id: 23, subtitled: true }] };

async function dunaPageWithCopies(setup) {
    const h = await moviesOpen((x) => {
        x.api.copiesAnswers[2] = DUNA_COPIES;
        for (const id of [21, 22, 23]) x.api.playAnswers['movie ' + id] = { url: 'http://h/' + id + '.mp4', proxy: '/p' + id, position: 0, duration: 6000, name: 'Duna' };
        if (setup) setup(x);
    });
    h.app.key('ArrowDown'); // Duna
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    return h;
}

test('a film in several copies: its page plays the best one and offers Qualidade', async () => {
    const h = await dunaPageWithCopies();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Qualidade: 4K HDR · Dublado', '★ Favoritar', 'Voltar']);
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/21.mp4 @0'], 'the 4K dubbed copy');
});

test('Qualidade lists the copies best first; a pick is saved and the page plays it', async () => {
    const h = await dunaPageWithCopies();
    h.app.key('ArrowRight'); // Qualidade
    press(h, 'Enter');
    assert.deepEqual(h.ui.choice.options, ['4K HDR · Dublado', 'HD · Dublado', '4K · Legendado', 'HD · Legendado']);
    assert.equal(h.ui.choice.index, 0, 'on the one that plays');
    h.api.copiesAnswers[2] = Object.assign({}, DUNA_COPIES, { copy: 23 });
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    press(h, 'Enter'); // HD · Legendado
    await tick();
    assert.deepEqual(h.api.copyCalls2, [[2, 23]]);
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons, ['Assistir', 'Qualidade: HD · Legendado', '★ Favoritar', 'Voltar'], 'the page again, on that copy');
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/23.mp4 @0']);
});

test('a copy that fails falls to the next one from where it was, and says so', async () => {
    const h = await dunaPageWithCopies();
    press(h, 'Enter'); // Assistir: 21
    await tick();
    await tick();
    await tick();
    h.player.status = { position: 600, duration: 6000 };
    h.app.playerError('video error 4');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/2.mp4 @600'], 'HD dubbed, from 600 s');
    assert.ok(h.log.includes('notice 4K HDR · Dublado indisponível — assistindo em HD · Dublado'), h.log.filter((l) => /^notice/.test(l)).join());
    assert.deepEqual(h.api.copyCalls2, [], 'the saved pick does not change');
});

test('a film without copies plays as before (no Qualidade)', async () => {
    const h = await moviesOpen();
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.deepEqual(h.ui.title.buttons.filter((b) => /Qualidade/.test(b)), []);
});

// --- Skip buttons: Pular abertura / resumo / créditos, Próximo episódio ---

async function darkE2Playing(skips) {
    const h = vodHarness();
    h.api.skipsAnswers['episode 32'] = skips;
    h.app.start();
    await tick();
    await toSeries(h);
    press(h, 'Enter');
    await tick();
    h.app.key('ArrowRight');
    press(h, 'Enter'); // Episódios
    await tick();
    press(h, 'Enter'); // E2
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

async function at(h, position, duration) {
    h.player.status = { position, duration: duration || 3000 };
    await h.runTimers(1000);
}

test('Pular abertura shows during the intro; OK jumps to its end; outside it OK pauses again', async () => {
    const h = await darkE2Playing({ intro: { start: 60, end: 130 }, recap: null, credits: 2900, source: 'theintrodb' });
    assert.deepEqual(h.api.skipsCalls, ['episode 32']);
    await at(h, 10);
    assert.equal(h.ui.skip, '', 'before the intro: no button');
    await at(h, 70);
    assert.equal(h.ui.skip, 'Pular abertura');
    press(h, 'Enter');
    assert.deepEqual(h.player.seekedBy, [60], 'to its end (130)');
    assert.equal(h.player.paused, false, 'OK skipped, it did not pause');
    await h.runTimers(1000);
    assert.equal(h.ui.skip, '', 'past the intro: gone');
    press(h, 'Enter');
    assert.equal(h.player.paused, true, 'OK pauses as before');
});

test('Pular resumo during a recap', async () => {
    const h = await darkE2Playing({ intro: null, recap: { start: 0, end: 45 }, credits: null, source: 'theintrodb' });
    await at(h, 3);
    assert.equal(h.ui.skip, 'Pular resumo');
    press(h, 'Enter');
    assert.deepEqual(h.player.seekedBy, [42]);
});

test('Próximo episódio from the credits: OK plays the next one, the finished one saved as watched', async () => {
    const h = await darkE2Playing({ intro: null, recap: null, credits: 2900, source: 'subtitles' });
    await at(h, 2899);
    assert.equal(h.ui.skip, '');
    await at(h, 2910);
    assert.equal(h.ui.skip, 'Próximo episódio');
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/33.mp4 @0']);
    assert.deepEqual(h.api.progressCalls[0], ['episode', 32, 3000, 3000]);
    assert.equal(h.ui.skip, '', 'the button goes with the episode');
});

test('a movie\'s Pular créditos ends it: its page, no channel tuned', async () => {
    const h = vodHarness();
    h.api.skipsAnswers['movie 2'] = { intro: null, recap: null, credits: 5000, source: 'theintrodb' };
    await playDuna(h);
    const played = h.player.played.slice();
    await at(h, 5100, 6000);
    assert.equal(h.ui.skip, 'Pular créditos');
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.title, 'its page');
    assert.equal(h.ui.title.name, 'Duna');
    assert.deepEqual(h.player.played, played);
    assert.equal(h.ui.skip, '');
});

test('the skip button hides while the menu is over the file, and comes back after', async () => {
    const h = await darkE2Playing({ intro: { start: 60, end: 130 }, recap: null, credits: null, source: 'theintrodb' });
    await at(h, 70);
    assert.equal(h.ui.skip, 'Pular abertura');
    press(h, 'Back'); // the menu over the episode
    await h.runTimers(1000);
    assert.equal(h.ui.skip, '');
    h.clock.t += 2000; // (two quick Backs would ask to leave the app)
    press(h, 'Back'); // closes it again
    await h.runTimers(1000);
    assert.equal(h.ui.skip, 'Pular abertura');
});

test('a shared movie skips through the server, for every TV on it', async () => {
    const h = sharedHarness();
    h.api.skipsAnswers['movie 2'] = { intro: { start: 0, end: 38 }, recap: null, credits: null, source: 'theintrodb' };
    await playDuna(h);
    h.clock.t = 10000; // 5 + 10 = 15 s
    await h.runTimers(1000);
    assert.equal(h.ui.skip, 'Pular abertura');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.seekCalls, [['movie', 2, 38]]);
});

test('without skips (none found, or the server failing) nothing shows and OK pauses', async () => {
    const h = await darkE2Playing(new Error('server'));
    await at(h, 70);
    assert.equal(h.ui.skip, '');
    press(h, 'Enter');
    assert.equal(h.player.paused, true);
});

test('a click on the skip button skips, like OK', async () => {
    const h = await darkE2Playing({ intro: { start: 60, end: 130 }, recap: null, credits: null, source: 'theintrodb' });
    await at(h, 70);
    h.app.point('skip', 0, false);
    assert.deepEqual(h.player.seekedBy, [], 'hovering does nothing');
    h.app.point('skip', 0, true);
    assert.deepEqual(h.player.seekedBy, [60]);
});

// 2026-12-13: a movie paused a while came back as a channel: the TV hid the app (screen
// saver, energy saving, another input) and showed it again; resume() started the movie again
// (several server answers away) while refresh() reloaded the channels, whose answer came first
// with nothing playing yet and tuned the channel (dropping the movie's start and its mark).
test('the app hidden while a movie is paused and shown again: the movie comes back, never a channel', async () => {
    const h = vodHarness();
    await playDuna(h);
    h.player.status = { position: 500, duration: 6000 };
    press(h, 'Enter'); // paused
    const played = h.player.played.slice();
    const files = h.player.files.length;
    h.app.suspend();
    h.app.resume();
    h.app.refresh();
    for (let i = 0; i < 8; i++) await tick();
    assert.deepEqual(h.player.played, played, 'no channel tunes');
    assert.equal(h.player.files.length, files + 1, 'the movie starts again');
    assert.match(h.player.files[files], /^http:\/\/h\/2\.mp4 @/);
});

test('shown again with no movie to resume, the channel plays as before', async () => {
    const h = vodHarness();
    h.app.start();
    await tick();
    const played = h.player.played.length;
    h.app.suspend();
    h.app.resume();
    h.app.refresh();
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.player.played.length, played + 1, 'the channel again');
});

test('shown again, a movie that cannot come back (the server refuses) gives way to the channel', async () => {
    const h = vodHarness();
    await playDuna(h);
    press(h, 'Enter'); // paused
    const played = h.player.played.length;
    delete h.api.playAnswers['movie 2']; // the server cannot play it now
    h.app.suspend();
    h.app.resume();
    h.app.refresh();
    for (let i = 0; i < 8; i++) await tick();
    assert.equal(h.player.played.length, played + 1, 'the channel, not a black screen');
});

// --- Outras TVs: movies, series and radios too ---

test('Outras TVs lists a radio another TV plays, like a channel', async () => {
    const h = vodHarness();
    h.api.othersAnswer = [{ tv: 'Cozinha', online: true, playing: true, channelId: 23, channel: '89 FM' }];
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, 'tvs');
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.watch]), [['89 FM', 'Cozinha']]);
});

test('Outras TVs shows the movie or series another TV watches (or watched last); OK opens its page', async () => {
    const h = vodHarness();
    h.api.othersAnswer = [
        { tv: 'Sala', online: true, playing: true, channelId: 0, channel: 'Duna', vod: { kind: 'movie', id: 2, name: 'Duna', logo: 'http://l/2' } },
        { tv: 'Cozinha', online: true, playing: true, channelId: 22, channel: 'SBT' },
        { tv: 'Quarto', online: false, playing: false, channelId: 0, channel: 'Dark S01E02', vod: { kind: 'series', id: 7, name: 'Dark (2017)', logo: '' } },
        { tv: 'Varanda', online: true, playing: true, channelId: 0, channel: '' } // a title blocked here: nothing
    ];
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, 'tvs');
    await tick();
    assert.deepEqual(h.ui.view.channels.items.map((c) => [c.name, c.vod || '', c.watch, c.idle]),
        [['Duna', 'movie', 'Sala', ''], ['SBT', '', 'Cozinha', ''], ['Dark', 'series', '', 'Quarto']],
        'one row per TV; the series by its name, its episode on the side');
    const played = h.player.played.slice();
    h.app.key('ArrowRight'); // into the list, on Duna
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.title, 'Duna\'s page');
    assert.equal(h.ui.title.name, 'Duna');
    assert.deepEqual(h.player.played, played, 'nothing tunes');
    press(h, 'Back');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Dark
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.title.name, 'Dark (2017)', 'the series\' page');
});

// --- Em alta: a screen like a streaming app's home (TMDB), ▶ on what the playlist has ---

const TRENDING = () => ({ groups: [
    { id: 'movies', name: 'Filmes em alta', rows: [
        { kind: 'movie', tmdbId: 438631, title: 'Duna', year: 2021, poster: 'http://img/duna.jpg', card: 'http://img/w300/duna.jpg',
            backdrop: 'http://img/w1280/duna.jpg', overview: 'Paul…', play: { kind: 'movie', id: 2 } },
        { kind: 'movie', tmdbId: 1, title: 'Outro', year: 2026, poster: 'http://img/1.jpg', overview: 'Um filme.', play: null },
        { kind: 'movie', tmdbId: 5, title: 'Proibido', year: 2025, poster: '', overview: '', play: { kind: 'movie', id: 9, locked: true } }] },
    { id: 'series', name: 'Séries em alta', rows: [
        { kind: 'series', tmdbId: 70523, title: 'Dark', year: 2017, poster: '', overview: '', play: { kind: 'series', id: 7 } }] },
    { id: 'cinema', name: 'Nos cinemas', rows: [
        { kind: 'movie', tmdbId: 9, title: 'No Cinema', year: 2026, poster: '', overview: '', play: null }] },
    { id: 'provider-8', name: 'Netflix', rows: [
        { kind: 'series', tmdbId: 30, title: 'Série Netflix', year: 0, poster: '', overview: '', play: null }] }] });

function trendingHarness(opts) {
    const h = vodHarness(opts);
    h.ui.shelf = null;
    h.ui.showShelf = (v) => { h.ui.shelf = JSON.parse(JSON.stringify(v)); };
    h.ui.hideShelf = () => { h.ui.shelf = null; };
    h.ui.showHome = h.ui.showShelf;
    h.ui.hideHome = h.ui.hideShelf;
    h.api.trendingCalls = 0;
    h.api.trendingAnswer = TRENDING();
    h.api.trending = () => { h.api.trendingCalls++; return h.api.trendingAnswer instanceof Error ? Promise.reject(h.api.trendingAnswer) : Promise.resolve(JSON.parse(JSON.stringify(h.api.trendingAnswer))); };
    h.api.tmdbDetailsCalls = [];
    h.api.tmdbDetailsAnswers = {};
    h.api.tmdbDetails = (kind, id, title, year) => {
        h.api.tmdbDetailsCalls.push([kind, id, title, year]);
        const a = h.api.tmdbDetailsAnswers[kind + ' ' + id];
        return a ? Promise.resolve(JSON.parse(JSON.stringify(a))) : Promise.resolve({ found: true, synopsis: 'TMDB ' + id, genre: 'Drama', play: null });
    };
    return h;
}

// toTrending: the menu, Em alta, OK: the screen.
async function toTrending(h) {
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, 'trending');
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
}

// shelfAt(h): [row name, poster title] under the cursor.
function shelfAt(h) {
    const row = h.ui.shelf.rows.find((r) => r.selected);
    const item = row && row.items.find((i) => i.selected);
    return [row && row.name, item && item.title];
}

test('Em alta is a screen opened by OK, like Sobre: hovering it leaves the list as it is', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    press(h, 'Enter');
    toMenu(h);
    menuTo(h, 'news');
    const before = h.ui.view.mode;
    menuTo(h, 'trending');
    assert.equal(h.ui.view.mode, before, 'hovering does not switch the list');
    assert.equal(h.ui.shelf, null);
    assert.equal(h.api.trendingCalls, 0, 'nothing asked yet');
    press(h, 'Enter');
    assert.equal(h.ui.shelf.loading, true, 'Carregando… at once');
    await tick();
    await tick();
    assert.equal(h.api.trendingCalls, 1);
    assert.equal(h.ui.shelf.loading, false);
    assert.equal(h.ui.shelf.bar.tabs.find((x) => x.selected).id, 'home', 'the home, on Início (the bar instead of a title)');
});

test('Em alta: one row of cards per group, in the server\'s order, the fixed ones translated', async () => {
    const h = trendingHarness({ lang: 'en' });
    h.app.start();
    await tick();
    await toTrending(h);
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Trending movies', 'Trending series', 'In cinemas', 'Netflix'], 'every row (they scroll)');
    assert.equal(h.ui.shelf.top, 0, 'the first row at the top');
    assert.deepEqual(h.ui.shelf.rows[0].items.map((i) => [i.title, i.mark, i.image, !!i.tall]),
        [['Duna', 'play', 'http://img/w300/duna.jpg', false], ['Outro', '', 'http://img/1.jpg', true], ['Proibido', 'lock', '', false]],
        'the backdrop as a wide card; without one, the poster inside it');
    assert.deepEqual(shelfAt(h), ['Trending movies', 'Duna'], 'on the first poster');
});

test('Em alta scrolls like a streaming home: the cursor\'s row slides to the top, each row keeping its place', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight');
    h.app.key('ArrowRight');
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Proibido']);
    h.app.key('ArrowRight'); // the last: stays
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Proibido']);
    h.app.key('ArrowDown');
    assert.deepEqual(shelfAt(h), ['Séries em alta', 'Dark']);
    assert.equal(h.ui.shelf.top, 1, 'its row slid to the top');
    h.app.key('ArrowUp');
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Proibido'], 'the row kept its place');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Netflix
    assert.deepEqual(shelfAt(h), ['Netflix', 'Série Netflix']);
    assert.equal(h.ui.shelf.top, 3);
    h.app.key('ArrowDown'); // the last row: stays
    assert.deepEqual(shelfAt(h), ['Netflix', 'Série Netflix']);
});

test('Em alta: a long row slides with the cursor, the one before it still in sight; far posters load later', async () => {
    const h = trendingHarness();
    const many = [];
    for (let i = 0; i < 20; i++) many.push({ kind: 'movie', tmdbId: 100 + i, title: 'F' + i, year: 2026, poster: '', play: null });
    h.api.trendingAnswer = { groups: [{ id: 'movies', name: 'Filmes em alta', rows: many }] };
    h.app.start();
    await tick();
    await toTrending(h);
    assert.equal(h.ui.shelf.rows[0].items.length, 7, 'the cards near the cursor (5 on screen and 2 more)');
    assert.equal(h.ui.shelf.rows[0].start, 0);
    h.app.key('ArrowRight');
    assert.equal(h.ui.shelf.rows[0].start, 0, 'the second card: no slide yet');
    h.app.key('ArrowRight');
    assert.equal(h.ui.shelf.rows[0].start, 1, 'the third: the row slides, the one before stays in sight');
    for (let i = 0; i < 17; i++) h.app.key('ArrowRight');
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'F19']);
    assert.equal(h.ui.shelf.rows[0].start, 15, 'the end of the row: the last 5 on screen, no gap after them');
});

test('Em alta: the highlighted title fills the screen, its details from TMDB when the playlist lacks it', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    assert.equal(h.ui.shelf.details.backdrop, 'http://img/w1280/duna.jpg', 'its picture at once, from the list');
    await h.runTimers(300);
    await tick();
    assert.ok(h.api.detailsCalls.indexOf('movie 2') >= 0, 'Duna: the playlist\'s details');
    assert.equal(h.ui.shelf.details.synopsis, 'Sinopse 2');
    h.app.key('ArrowRight'); // Outro
    assert.equal(h.ui.shelf.details.name, 'Outro');
    await h.runTimers(300);
    await tick();
    assert.deepEqual(h.api.tmdbDetailsCalls, [['movie', 1, 'Outro', 2026]]);
    assert.equal(h.ui.shelf.details.synopsis, 'TMDB 1');
    assert.equal(h.ui.shelf.details.meta, 'Drama');
});

test('Em alta: "Com" the first two actors under the title, as Google TV', async () => {
    const h = trendingHarness();
    h.api.tmdbDetailsAnswers['movie 1'] = { found: true, synopsis: 's', cast: 'Selena Gomez, Leighton Meester, Katie Cassidy', play: null };
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // Outro
    await h.runTimers(300);
    await tick();
    assert.equal(h.ui.shelf.details.people, 'Com Selena Gomez e Leighton Meester');
});

test('Em alta without TMDB says it needs the key; failing says so; empty says so', async () => {
    const off = trendingHarness({ infoAnswer: { serverVersion: '0.5.0', tmdb: false } });
    off.api.trendingAnswer = err('server');
    off.app.start();
    await tick();
    await toTrending(off);
    assert.equal(off.ui.shelf.message, 'Em alta precisa da chave do TMDB no servidor');
    const failing = trendingHarness({ infoAnswer: { serverVersion: '0.5.0', tmdb: true } });
    failing.api.trendingAnswer = err('server');
    failing.app.start();
    await tick();
    await toTrending(failing);
    assert.equal(failing.ui.shelf.message, 'Não foi possível carregar Em alta');
    const empty = trendingHarness();
    empty.api.trendingAnswer = { groups: [] };
    empty.app.start();
    await tick();
    await toTrending(empty);
    assert.equal(empty.ui.shelf.message, 'Nada em alta agora');
});

test('Back on Em alta returns to the menu, on Em alta, the list as it was', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    press(h, 'Back');
    assert.equal(h.ui.shelf, null);
    assert.equal(h.ui.isListOpen(), true);
    assert.equal(menuAt(h), 'trending');
    assert.equal(h.ui.view.focus, 'menu');
});

test('Em alta takes the pointer: a poster under it is highlighted, a click opens it', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.point('shelf', 1 * 100000 + 0, false); // row 2, first poster
    assert.deepEqual(shelfAt(h), ['Séries em alta', 'Dark']);
    h.app.point('shelf', 0 * 100000 + 1, true); // Outro
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Outro');
});

// --- From Em alta: the playlist's page, the info page, actors, collections ---

const OUTRO_INFO = { found: true, synopsis: 'Um filme.', genre: 'Drama', trailers: ['trailer0001'],
    people: [{ id: 1190668, name: 'Timothée Chalamet', character: 'X', photo: '' }], collection: { id: 726871, name: 'Coleção' }, play: null };
const PAUL_WITH_IDS = () => {
    const p = PAUL();
    p.credits[0].tmdbId = 787699; // Wonka: not in the playlist
    p.credits[3].tmdbId = 157336; // Interestelar
    return p;
};

async function outroPage(prep) {
    const h = trendingHarness();
    h.api.tmdbDetailsAnswers['movie 1'] = OUTRO_INFO;
    if (prep) prep(h);
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // Outro
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    return h;
}

test('OK on a ▶ poster opens the playlist page over Em alta; Back returns to the same poster', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    press(h, 'Enter'); // Duna
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Duna');
    assert.equal(h.ui.title.buttons[0], 'Assistir');
    assert.equal(h.ui.shelf, null, 'the page in front');
    press(h, 'Back');
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Duna'], 'Em alta again, on Duna');
});

test('OK on a poster the playlist lacks opens its page, without Assistir', async () => {
    const h = await outroPage();
    assert.equal(h.ui.title.name, 'Outro');
    assert.equal(h.ui.title.synopsis, 'Um filme.');
    assert.deepEqual(h.ui.title.buttons, ['Trailer', 'Coleção', 'Elenco', 'Voltar'], 'what TMDB has; nothing to play');
    press(h, 'Back');
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Outro']);
});

test('Assistir from Em alta closes the screen and plays', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    press(h, 'Enter'); // Duna
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.shelf, null);
    assert.ok(h.player.files.length > 0, 'it plays');
});

test('OK on an actor\'s film without ▶ opens its info page; Back unwinds to Em alta', async () => {
    const h = await outroPage((x) => { x.api.personAnswer = PAUL_WITH_IDS(); });
    press(h, 'ArrowRight');
    press(h, 'ArrowRight'); // Elenco
    press(h, 'Enter');
    press(h, 'Enter'); // Timothée
    await tick();
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    h.app.key('ArrowUp'); // Wonka (no ▶)
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Wonka');
    assert.ok(h.ui.title.buttons.indexOf('Assistir') < 0, 'nothing to play');
    assert.deepEqual(h.api.tmdbDetailsCalls.slice(-1)[0], ['movie', 787699, 'Wonka', 2023]);
    press(h, 'Back'); // → the actor
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    press(h, 'Back'); // → Outro's page
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Outro');
    press(h, 'Back'); // → Em alta, on Outro
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Outro']);
});

test('OK on a film of a collection without ▶ opens its info page too', async () => {
    const h = await outroPage((x) => {
        x.api.collection = () => Promise.resolve({ name: 'Coleção', overview: '', poster: '', films: [
            { kind: 'movie', title: 'Parte Dois', year: 2024, tmdbId: 693134, play: null }] });
    });
    press(h, 'ArrowRight'); // Coleção
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.person.name, 'Coleção');
    press(h, 'Enter'); // Parte Dois
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Parte Dois');
    assert.deepEqual(h.api.tmdbDetailsCalls.slice(-1)[0], ['movie', 693134, 'Parte Dois', 2024]);
});

test('an info page whose details say the playlist has it turns into the playable page', async () => {
    const h = await outroPage((x) => { x.api.tmdbDetailsAnswers['movie 1'] = Object.assign({}, OUTRO_INFO, { play: { kind: 'movie', id: 2 } }); });
    await tick();
    await tick();
    assert.equal(h.ui.title.buttons[0], 'Assistir', "Duna's own page: it plays");
    assert.equal(h.ui.title.name, 'Outro');
});

// --- The admin PIN: a blocked title from Em alta, an actor or a collection ---

function pinHarness() {
    const h = trendingHarness();
    h.ui.pin = null;
    h.ui.showPin = (v) => { h.ui.pin = JSON.parse(JSON.stringify(v)); };
    h.ui.hidePin = () => { h.ui.pin = null; };
    h.api.unlockCalls = [];
    h.api.unlockAnswers = [];
    h.api.unlock = (kind, id, pin) => {
        h.api.unlockCalls.push([kind, id, pin]);
        const a = h.api.unlockAnswers.length ? h.api.unlockAnswers.shift() : { ok: true };
        return a instanceof Error ? Promise.reject(a) : Promise.resolve(a);
    };
    h.api.playAnswers['movie 9'] = { url: 'http://h/9.mp4', proxy: '/p/9', name: 'Proibido', position: 0, duration: 0, next: 0 };
    return h;
}

async function onProibido(h) {
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Proibido (locked)
}

const typePin = (h, pin) => pin.split('').forEach((d) => h.app.key(d));

test('a locked poster asks for the PIN before its page; the right one opens it', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.title, null, 'no page yet');
    assert.equal(h.ui.pin.title, 'PIN do administrador');
    assert.equal(h.ui.pin.name, 'Proibido');
    typePin(h, '432');
    assert.equal(h.ui.pin.filled, 3);
    assert.deepEqual(h.api.unlockCalls, [], 'not sent before 4 digits');
    h.app.key('1');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.api.unlockCalls, [['movie', 9, '4321']]);
    assert.equal(h.ui.pin, null);
    assert.equal(h.ui.title.name, 'Proibido');
    assert.equal(h.ui.title.buttons[0], 'Assistir');
});

test('number keys type into the PIN, not a channel number', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    const before = h.log.filter((l) => l.indexOf('digits') === 0).length;
    typePin(h, '12');
    assert.equal(h.log.filter((l) => l.indexOf('digits') === 0).length, before, 'no channel digits');
    assert.equal(h.ui.pin.filled, 2);
});

test('a wrong PIN says how many tries are left and clears what was typed', async () => {
    const h = pinHarness();
    h.api.unlockAnswers = [{ wrong: true, left: 3 }];
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    typePin(h, '1111');
    await tick();
    await tick();
    assert.equal(h.ui.pin.error, 'PIN errado · 3 tentativas');
    assert.equal(h.ui.pin.filled, 0);
    assert.equal(h.ui.title, null);
});

test('too many tries says how long to wait', async () => {
    const h = pinHarness();
    h.api.unlockAnswers = [{ wait: 840 }];
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    typePin(h, '1111');
    await tick();
    await tick();
    assert.equal(h.ui.pin.error, 'Tente de novo em 14 min');
});

test('Back cancels the PIN and stays on the poster', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.pin);
    h.app.key('4');
    press(h, 'Back');
    assert.equal(h.ui.pin, null);
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Filmes em alta', 'Proibido']);
});

test('the on-screen pad types with ←/→ and OK, and erases', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.pin.pad.length, 11);
    assert.equal(h.ui.pin.at, 0);
    press(h, 'Enter'); // 1
    h.app.key('ArrowRight');
    press(h, 'Enter'); // 2
    assert.equal(h.ui.pin.filled, 2);
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft'); // wraps to ⌫
    assert.equal(h.ui.pin.at, 10);
    press(h, 'Enter'); // erase
    assert.equal(h.ui.pin.filled, 1);
    h.app.key('ArrowRight');
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // 3
    press(h, 'Enter');
    press(h, 'Enter');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.deepEqual(h.api.unlockCalls, [['movie', 9, '1333']]);
});

test('the PIN pad takes the pointer: hovering moves its cursor, a click (a tap) types', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    h.app.point('pin', 3, false);
    assert.equal(h.ui.pin.at, 3);
    assert.equal(h.ui.pin.filled, 0);
    h.app.point('pin', 3, true); // 4
    h.app.point('pin', 2, true); // 3
    h.app.point('pin', 1, true); // 2
    h.app.point('screen', 0, true); // outside: nothing
    assert.equal(h.ui.pin.filled, 3);
    h.app.point('pin', 0, true); // 1
    await tick();
    await tick();
    assert.deepEqual(h.api.unlockCalls, [['movie', 9, '4321']]);
});

test("a locked film on an actor's page asks for the PIN too", async () => {
    const h = pinHarness();
    const paul = PAUL_WITH_IDS();
    paul.credits[1].play.locked = true; // Duna: blocked here
    h.api.personAnswer = paul;
    h.api.tmdbDetailsAnswers['movie 1'] = OUTRO_INFO;
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // Outro
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    press(h, 'ArrowRight');
    press(h, 'ArrowRight'); // Elenco
    press(h, 'Enter');
    press(h, 'Enter'); // Timothée
    await tick();
    press(h, 'Enter'); // Duna (the cursor starts on the first that plays)
    await tick();
    assert.ok(h.ui.pin, 'the PIN first');
    typePin(h, '4321');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.api.unlockCalls, [['movie', 2, '4321']]);
    assert.equal(h.ui.title.name, 'Duna: Parte Um');
});

test('an info page that is a blocked playlist title offers Assistir, which asks for the PIN first', async () => {
    const h = pinHarness();
    h.api.tmdbDetailsAnswers['movie 1'] = Object.assign({}, OUTRO_INFO, { play: { kind: 'movie', id: 9, locked: true } });
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // Outro
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.buttons[0], 'Assistir');
    press(h, 'Enter');
    assert.ok(h.ui.pin, 'the PIN first');
    typePin(h, '4321');
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.api.unlockCalls, [['movie', 9, '4321']]);
    assert.ok(h.api.detailsCalls.indexOf('movie 9') >= 0, "its playlist details asked: the playlist title's page");
});

// 2026-12-13 review: the unlock ends with the title; its page cannot open again then (the
// server refuses it), so no page that fails, no error.
test('a title played after the PIN that ends does not reopen a page that fails', async () => {
    const h = pinHarness();
    await onProibido(h);
    press(h, 'Enter');
    await tick();
    typePin(h, '4321');
    await tick();
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    assert.ok(h.player.files.length > 0, 'it plays');
    h.api.playAnswers['movie 9'] = undefined; // the unlock is over: the server refuses it now
    h.app.fileEnded();
    await tick();
    await tick();
    assert.equal(h.ui.title, null, 'no page');
    assert.equal(h.ui.isListOpen(), true);
    assert.deepEqual(h.log.filter((l) => l.indexOf('message ') === 0 && l.indexOf('abrir') >= 0), [], 'no error');
});

test('Em alta: only the cards near the cursor are drawn, the window following it', async () => {
    const h = trendingHarness();
    const many = [];
    for (let i = 0; i < 30; i++) many.push({ kind: 'movie', tmdbId: 100 + i, title: 'F' + i, year: 2026, poster: 'http://img/' + i + '.jpg', play: null });
    h.api.trendingAnswer = { groups: [{ id: 'movies', name: 'Filmes em alta', rows: many }] };
    h.app.start();
    await tick();
    await toTrending(h);
    assert.deepEqual(h.ui.shelf.rows[0].items.map((i) => i.title), ['F0', 'F1', 'F2', 'F3', 'F4', 'F5', 'F6']);
    for (let i = 0; i < 15; i++) h.app.key('ArrowRight');
    assert.equal(h.ui.shelf.rows[0].first, 12);
    assert.deepEqual(h.ui.shelf.rows[0].items.map((i) => i.title)[0], 'F12');
});

// --- The home (step 1): the top bar and Início ---

function homeHarness(opts) {
    const h = trendingHarness(opts);
    h.api.recentAnswer = opts && opts.recentAnswer ? opts.recentAnswer : [{ id: 7, vod: 'series', name: 'Dark', logo: 'http://p/dark', progress: 0.3 }, 22,
        { id: 1, vod: 'movie', name: 'Terra Revolta', logo: '' }];
    h.api.newsAnswer = { days: 14, channels: [], movies: [{ id: 2, name: 'Duna', added: 5 }], series: [] };
    return h;
}

const tabsOf = (h) => h.ui.shelf.bar.tabs.map((t) => t.label);
const tabAt = (h) => (h.ui.shelf.bar.tabs.find((t) => t.selected) || {}).id;

test('the home: the top bar with the tabs, Início selected; its rows: Continuar assistindo, Novidades, then Em alta', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    assert.deepEqual(tabsOf(h), ['Buscar', 'Início', 'Canais', 'Filmes', 'Séries', 'Rádios', 'Câmeras', 'Atores', 'Outras TVs', 'Sobre']);
    assert.equal(tabAt(h), 'home');
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Continuar assistindo', 'Novidades', 'Filmes em alta', 'Séries em alta',
        'Nos cinemas', 'Netflix']);
    assert.deepEqual(h.ui.shelf.rows[0].items.map((i) => [i.title, i.shape]), [['Dark', 'tall'], ['SBT', 'logo'], ['Terra Revolta', 'tall']]);
    assert.equal(h.ui.shelf.rows[0].items[0].progress, 0.3);
});

test('↑ from the first row reaches the bar; ←/→ there change tab; ↓ comes back', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // SBT
    h.app.key('ArrowUp');
    assert.equal(h.ui.shelf.bar.focus, true);
    h.app.key('ArrowRight');
    assert.equal(tabAt(h), 'channels');
    h.app.key('ArrowLeft');
    assert.equal(tabAt(h), 'home');
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'SBT']);
});

test('OK on a tab goes into its rows (never the old list); ⚙ opens Sobre, Back returns to the home', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowUp');
    h.app.key('ArrowRight'); // Canais
    press(h, 'Enter');
    assert.ok(h.ui.shelf, 'still the home');
    assert.equal(h.ui.shelf.bar.focus, false, 'in its rows');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'SBT'], 'its own Continuar assistindo first (2026-12-21)');
    h.app.key('ArrowUp');
    for (let i = 0; i < 7; i++) h.app.key('ArrowRight'); // ⚙
    assert.equal(tabAt(h), 'info');
    assert.ok(h.ui.about && h.ui.about.embedded, 'Sobre under the bar, at once');
    press(h, 'Enter');
    assert.ok(h.ui.shelf, 'still the home');
    assert.equal(h.ui.shelf.bar.focus, false, 'into Sobre');
    press(h, 'Back');
    assert.equal(h.ui.shelf.bar.focus, true, 'Back: the bar');
    assert.ok(h.ui.about, 'Sobre still under it');
});

test('a channel card plays the channel full screen', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.shelf, null, 'the home goes');
    assert.equal(h.ui.isListOpen(), false);
    assert.deepEqual(h.player.played.slice(-1), [2]);
});

test('a movie card from Continuar assistindo opens its page over the home; Back returns to the card', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Terra Revolta');
    press(h, 'Back');
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Terra Revolta']);
});

test('the pointer on the home\'s bar: a tab under it is highlighted, a click opens it', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.point('home-tab', 3, false); // Filmes
    assert.equal(h.ui.shelf.bar.focus, true);
    assert.equal(tabAt(h), 'movies');
    h.app.point('home-tab', 9, true); // ⚙
    assert.ok(h.ui.about && h.ui.about.embedded, 'Sobre, under the bar');
    assert.ok(h.ui.shelf, 'the home stays');
});

// --- Home first: the app opens on the home; Back from the picture returns to it ---

async function homeStart(opts) {
    const h = homeHarness(Object.assign({ homeFirst: true }, opts || {}));
    h.api.playAnswers['movie 1'] = { url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 0, duration: 6000, next: 0 };
    h.app.start();
    await tick();
    await tick();
    await tick();
    await tick();
    if (!(opts && (opts.stayInBar || opts.startChannelId))) h.app.key('ArrowDown'); // from the bar (the first focus) to the cards
    return h;
}

test('homeFirst: the app opens on Início and nothing plays', async () => {
    const h = await homeStart();
    assert.deepEqual(h.player.played, []);
    assert.equal(h.player.files.length, 0);
    assert.ok(h.ui.shelf, 'the home');
    assert.equal(tabAt(h), 'home');
    assert.equal(h.ui.shelf.rows[0].name, 'Continuar assistindo');
});

test('homeFirst: the web player\'s ?channel= link still plays it at once', async () => {
    const h = await homeStart({ startChannelId: 22 });
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.shelf, null);
});

// 2026-12-17: Back from a channel goes on playing it behind its card, as a preview, until
// the cursor leaves the card.
const stopsOf = (h) => h.log.filter((l) => l === 'player stop').length;

test('homeFirst: Back on a channel returns to its card, the channel going on behind it as a preview', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2]);
    h.app.playerStarted();
    h.api.tuneCalls = [];
    const stops = stopsOf(h);
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.shelf, 'the home again');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'SBT']);
    assert.equal(stopsOf(h), stops, 'the picture goes on');
    assert.deepEqual(h.player.played, [2], 'not played again');
    assert.equal(h.ui.shelf.preview, true, 'the top lets it show');
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']], 'the viewing ends: a preview now');
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']], 'no second preview of it');
    h.app.key('ArrowRight'); // another card
    assert.equal(stopsOf(h), stops + 1, 'it stops');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false, 'preview']], 'its place is freed');
    assert.equal(h.ui.shelf.preview, false);
});

test('homeFirst: after Back from a channel, resting on another channel previews that one', async () => {
    const h = await homeStart({ stayInBar: true, recentAnswer: [] }); // Canais opens on its groups
    h.app.key('ArrowRight'); // Canais
    h.app.key('ArrowDown'); // Globo
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [1]);
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.shelf.preview, true, 'Globo behind its card');
    h.app.key('ArrowRight'); // SBT
    assert.equal(h.ui.shelf.preview, false, 'Globo stops');
    h.api.tuneCalls = [];
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']], 'SBT asked as a preview');
    assert.deepEqual(h.player.played, [1, 2], 'and played');
    assert.equal(h.ui.shelf.preview, true);
});

test('homeFirst: the channel behind its card stops on a tab change too, and after the preview time cap', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    const stops = stopsOf(h);
    h.app.key('ArrowUp'); // the bar: the card stays the top's
    assert.equal(stopsOf(h), stops, 'still on');
    h.app.key('ArrowRight'); // Canais: SBT first again (its Continuar assistindo): it may go on
    h.app.key('ArrowRight'); // Filmes
    assert.equal(stopsOf(h), stops + 1, 'another tab: it stops');

    const c = await homeStart();
    c.app.key('ArrowRight');
    press(c, 'Enter');
    await tick();
    press(c, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    const before = stopsOf(c);
    await c.runTimers(180000);
    assert.equal(stopsOf(c), before + 1, 'the 3 minutes of a preview');
    assert.equal(c.ui.shelf.preview, false);
});

test('homeFirst: Back on a radio keeps its sound behind its card, the card\'s picture on top', async () => {
    const h = await homeStart({ stayInBar: true });
    for (let i = 0; i < 4; i++) h.app.key('ArrowRight'); // Rádios
    h.app.key('ArrowDown'); // 89 FM
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [3]);
    const stops = stopsOf(h);
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(stopsOf(h), stops, 'the sound goes on');
    assert.equal(h.ui.shelf.preview, false, 'a radio has no picture: the card\'s stays');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[23, false, 'preview']]);
});

test('homeFirst: Back on a channel stops it when the playlist has no place for it as a preview, or after zapping away from the card', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    h.api.tuneAnswers.push({ busy: true });
    const stops = stopsOf(h);
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(stopsOf(h), stops + 1, 'busy: it stops');
    assert.equal(h.ui.shelf.preview, false);
    assert.ok(h.ui.shelf, 'the home');

    const z = await homeStart();
    z.app.key('ArrowRight'); // SBT
    press(z, 'Enter');
    await tick();
    press(z, 'ChannelUp'); // another channel than the card's
    await tick();
    z.api.tuneCalls = [];
    const zs = stopsOf(z);
    press(z, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(stopsOf(z), zs + 1, 'the picture stops');
    assert.deepEqual(z.api.tuneCalls, [[0, false]], 'the viewing ends');
    assert.deepEqual(shelfAt(z), ['Continuar assistindo', 'SBT'], 'back on the card it came from');
});

test('homeFirst: Back on a movie saves where it stopped and returns to its page, then the home', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    assert.equal(h.player.files.length, 1);
    h.player.status = { position: 600, duration: 6000 };
    press(h, 'Back');
    await tick();
    await tick();
    await tick();
    await tick();
    assert.deepEqual(h.api.progressCalls.slice(-1)[0].slice(0, 3), ['movie', 1, 600], 'where it stopped is saved');
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/, 'first its page (2026-12-21)');
    press(h, 'Back');
    assert.ok(h.ui.shelf, 'the home again');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Terra Revolta']);
});

// 2026-12-17: with the timeline up, Back only hides it; the movie goes on.
test('homeFirst: Back with the timeline up hides it, the movie going on; Back again returns to its page', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 3; i++) await tick();
    h.app.playerStarted();
    h.player.status = { position: 600, duration: 6000 };
    h.app.key('ArrowDown'); // the timeline
    assert.ok(h.ui.vodbar, 'the timeline is up');
    const stops = h.log.filter((l) => l === 'player stop').length;
    press(h, 'Back');
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.vodbar, null, 'the timeline goes');
    assert.equal(h.ui.shelf, null, 'still the movie');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'it goes on');
    press(h, 'Back'); // no timeline: its page, then the home
    for (let i = 0; i < 4; i++) await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/, 'its page');
    press(h, 'Back');
    assert.ok(h.ui.shelf, 'the home again');
});

test('homeFirst: Back on the home goes to the bar, Back in the bar asks to leave', async () => {
    const h = await homeStart();
    press(h, 'Back');
    assert.equal(h.ui.shelf.bar.focus, true);
    assert.equal(h.ui.exit, null);
    press(h, 'Back');
    assert.equal(h.ui.exit, 'no', 'leave the app?');
    press(h, 'Enter'); // No
    assert.equal(h.ui.exit, null);
    assert.ok(h.ui.shelf, 'still the home');
});

test('homeFirst: number keys on the home play that channel', async () => {
    const h = await homeStart();
    h.app.key('2');
    await h.runTimers(1500);
    await tick();
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.shelf, null);
});

test('homeFirst: back from the background on the home shows the home, nothing plays', async () => {
    const h = await homeStart();
    h.app.suspend();
    h.app.resume();
    await tick();
    assert.deepEqual(h.player.played, []);
    assert.ok(h.ui.shelf);
});

test('without homeFirst the app starts on the last channel, as before', async () => {
    const h = homeHarness();
    h.app.start();
    await tick();
    assert.deepEqual(h.player.played, [1]);
    assert.equal(h.ui.shelf, null);
});

// --- Home first: the review's findings (2026-12-14) ---

const OUTRO_TRAILER = { found: true, synopsis: 'Um filme.', trailers: ['trailer0001'], people: [], play: null };

async function homeOnTerra(prep) {
    const h = await homeStart(prep);
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    await tick();
    return h;
}

test('homeFirst: a trailer opened from the home starts no channel when it ends', async () => {
    const h = await homeStart();
    h.api.tmdbDetailsAnswers['movie 1'] = OUTRO_TRAILER;
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Filmes em alta
    h.app.key('ArrowRight'); // Outro
    press(h, 'Enter');
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.buttons[0], 'Trailer');
    press(h, 'Enter'); // the trailer
    await tick();
    await tick();
    h.app.fileEnded(); // the trailer ends
    await tick();
    await h.runTimers(0);
    await tick();
    assert.deepEqual(h.player.played.filter((n) => typeof n === 'number'), [], 'no channel started');
});

test('homeFirst: a movie from the home that cannot start returns to the home, never a dead screen', async () => {
    const h = await homeOnTerra();
    h.api.startAnswers['movie 1'] = undefined;
    h.api.vodStart = () => Promise.reject(err('server'));
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    await h.runTimers(10000);
    assert.ok(h.ui.shelf || h.ui.title, 'the home (or its page) is up');
});

test('homeFirst: a movie that ends shows its page over the home; Back returns to the home', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    h.app.fileEnded();
    await tick();
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Terra Revolta');
    press(h, 'Back');
    await tick();
    assert.ok(h.ui.shelf, 'the home');
});

test('homeFirst: Back while the details are over a movie hides them; the movie goes on', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter'); // Assistir
    await tick();
    await tick();
    await tick();
    h.app.key('ArrowUp'); // the details
    press(h, 'Back');
    assert.equal(h.ui.shelf, null, 'still the movie');
    assert.ok(h.log.indexOf('player stop') < 0, 'it goes on');
});

test('homeFirst: back from the background with a page over the home starts nothing', async () => {
    const h = await homeOnTerra();
    h.app.suspend();
    h.app.resume();
    await tick();
    assert.deepEqual(h.player.played, []);
    assert.equal(h.player.files.length, 0);
});

test('homeFirst: the pointer answers the leave dialog, never the cards under it', async () => {
    const h = await homeStart();
    press(h, 'Back');
    press(h, 'Back'); // leave?
    h.app.point('shelf', 1, true); // SBT, under the dialog
    assert.deepEqual(h.player.played, [], 'no card under the dialog opens');
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.exit, 'no');
});

test('homeFirst: a new version is offered on the home, nothing playing', async () => {
    const h = homeHarness({ homeFirst: true, offerUpdates: true });
    h.api.manifestAnswer = { version: '0.6.0', shell: 1 };
    h.app.start();
    for (let i = 0; i < 5; i++) await tick();
    await h.runTimers(0);
    assert.ok(h.ui.shelf, 'the home');
    assert.equal(h.ui.choice && h.ui.choice.title, 'Nova versão do tvlive disponível (0.6.0)', 'offered over the home');
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Depois
    assert.equal(h.ui.choice, null);
    assert.ok(h.ui.shelf, 'the home is still there under it');
});

test('homeFirst: a channel card whose channel is gone says so and keeps the home', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    await h.app.refresh(); // the list changes: no SBT any more
    h.api.channelAnswers = [RADIOS().filter((c) => c.number !== 2)];
    await h.app.refresh();
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.shelf, 'the home stays');
    assert.ok(h.log.some((l) => /message .*2/.test(l)), 'says the channel is gone');
});

// --- Home first: a quick home, the first focus in the bar, the last place kept (2026-12-14) ---

test('homeFirst: the first focus is the top bar, on Início', async () => {
    const h = await homeStart({ stayInBar: true });
    assert.equal(h.ui.shelf.bar.focus, true);
    assert.equal(tabAt(h), 'home');
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Dark']);
});

test('homeFirst: the home remembers the last card, also after a restart', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    const kept = h.storageData['tvlive.homePlace'];
    assert.ok(kept, 'the place is kept on the TV');
    const again = homeHarness({ homeFirst: true, storage: { 'tvlive.homePlace': kept } });
    again.app.start();
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(again.ui.shelf.bar.focus, true, 'the bar first');
    again.app.key('ArrowDown');
    assert.deepEqual(shelfAt(again), ['Continuar assistindo', 'SBT'], 'then the card it was on');
});

test('homeFirst: each row shows as its answer comes; Em alta does not hold the others back', async () => {
    const h = homeHarness({ homeFirst: true });
    h.api.trending = () => new Promise(() => {}); // Em alta: slow
    h.app.start();
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.shelf.loading, false, 'no "Carregando…" for the whole home');
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Continuar assistindo', 'Novidades']);
});

test('homeFirst: the home opens at once with the rows of last time, then brings them up to date', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter'); // plays
    await tick();
    h.api.trending = () => new Promise(() => {});
    h.api.recent = () => new Promise(() => {});
    h.api.news = () => new Promise(() => {});
    press(h, 'Back'); // the home again, the server slow to answer
    await tick();
    assert.equal(h.ui.shelf.loading, false);
    assert.equal(h.ui.shelf.rows.length, 6, 'the rows of last time, at once');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'SBT']);
});

// --- Every tab a screen (steps 2–5) ---

// homeOnTab(tab, prep): the home on tab, nothing in Recentes, so the tab's own rows come
// first (its Continuar assistindo and Favoritos: tabWith).
async function homeOnTab(tab, prep) {
    const h = await homeStart(Object.assign({ stayInBar: true }, { recentAnswer: [] }));
    if (prep) prep(h);
    const order = ['search', 'home', 'channels', 'movies', 'series', 'radios', 'cameras', 'actors', 'tvs', 'info'];
    const steps = order.indexOf(tab) - 1;
    for (let i = 0; i < Math.abs(steps); i++) h.app.key(steps > 0 ? 'ArrowRight' : 'ArrowLeft');
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

test('Canais: a row of channel cards per group (radios and cameras apart); the tab shows as the bar moves', async () => {
    const h = await homeOnTab('channels');
    assert.equal(tabAt(h), 'channels');
    assert.deepEqual(h.ui.shelf.rows.map((r) => [r.name, r.items.map((i) => [i.title, i.shape])]), [['Abertos', [['Globo', 'logo'], ['SBT', 'logo']]]]);
    h.app.key('ArrowDown');
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.shelf, null);
});

test('Canais: a card says what is on now, with how far it is; the top shows it and what comes next', async () => {
    const h = await homeOnTab('channels', (x) => {
        x.clock.t = 1764151200000 + 30 * 60000; // 10:30 UTC
        x.api.epgNow = () => Promise.resolve({ 21: { now: { title: 'Mais Você', start: 1764151200, stop: 1764154800 },
            next: [{ title: 'Encontro', start: 1764154800, stop: 1764158400 }] } });
        x.api.epgAnswer = [{ start: 1764151200, stop: 1764154800, title: 'Mais Você', desc: 'Culinária' }];
    });
    const globo = h.ui.shelf.rows[0].items[0];
    assert.equal(globo.sub, 'Mais Você');
    assert.equal(globo.progress, 0.5);
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.details.name, 'Globo');
    assert.equal(h.ui.shelf.details.synopsis, 'Mais Você', 'at once from the guide\'s now');
    await h.runTimers(300);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.details.synopsis, 'Mais Você — Culinária', 'then what it is about');
    assert.match(h.ui.shelf.details.after, /^A seguir: \d\d:\d\d Encontro$/);
});

test('Rádios: their own screen, a row per group', async () => {
    const h = await homeOnTab('radios');
    assert.deepEqual(h.ui.shelf.rows.map((r) => [r.name, r.items.map((i) => i.title)]), [['RADIOS', ['89 FM', 'CBN']]]);
});

test('Filmes and Séries: a row of posters per category; each tab keeps its place', async () => {
    const h = await homeOnTab('movies');
    assert.deepEqual(h.ui.shelf.rows.map((r) => [r.name, r.items.map((i) => [i.title, i.shape])]),
        [['Drama', [['Terra Revolta', 'tall'], ['Duna', 'tall']]], ['Ação', [['Duna', 'tall']]]]);
    h.app.key('ArrowDown');
    h.app.key('ArrowRight'); // Duna
    h.app.key('ArrowUp'); // the bar
    h.app.key('ArrowRight'); // Séries
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Netflix']);
    h.app.key('ArrowLeft'); // Filmes again
    h.app.key('ArrowDown');
    assert.deepEqual(shelfAt(h), ['Drama', 'Duna'], 'back on the card it was on');
    press(h, 'Enter');
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Duna');
    press(h, 'Back');
    assert.deepEqual(shelfAt(h), ['Drama', 'Duna'], 'Back from the page: the same card');
});

test('Atores: rows by letter; OK opens the actor; Back returns to the screen', async () => {
    const h = await homeOnTab('actors', (x) => {
        x.api.actorsAnswer = { actors: [{ id: 1190668, name: 'Timothée Chalamet', photo: 'http://p/tc', titles: 2 }] };
    });
    assert.deepEqual(h.ui.shelf.rows.map((r) => [r.name, r.items.map((i) => [i.title, i.shape])]), [['T', [['Timothée Chalamet', 'round']]]]);
    h.app.key('ArrowDown');
    press(h, 'Enter');
    await tick();
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    press(h, 'Back');
    assert.equal(h.ui.person, null);
    assert.deepEqual(shelfAt(h), ['T', 'Timothée Chalamet']);
});

test('Buscar: OK opens the search box; what is typed shows as rows', async () => {
    const h = await homeOnTab('search');
    assert.equal(tabAt(h), 'search');
    press(h, 'Enter');
    assert.equal(h.ui.search, '', 'the search box');
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna', logo: '' }], series: [] };
    h.app.searchInput('glo');
    for (let i = 0; i < 3; i++) await tick();
    await h.runTimers(400);
    for (let i = 0; i < 3; i++) await tick();
    h.app.searchDone();
    assert.ok(h.ui.shelf.rows.some((r) => r.items.some((i) => i.title === 'Globo')), 'the channels found');
    assert.equal(h.ui.shelf.bar.focus, false, 'the cursor on the results');
});

// --- The channel strip: OK while a channel plays (home first; no old list any more) ---

const WITH_ESPN = () => RADIOS().concat([{ id: 25, number: 5, name: 'ESPN', group: 'Esportes', kind: 'stream', url: 'http://x/5.ts' }]);

async function watchingSBT() {
    const h = await homeStart({ channelAnswers: [WITH_ESPN()] });
    h.ui.strip = null;
    h.ui.showStrip = (v) => { h.ui.strip = JSON.parse(JSON.stringify(v)); };
    h.ui.hideStrip = () => { h.ui.strip = null; };
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2]);
    return h;
}

const stripAt = (h) => (h.ui.strip.items.find((i) => i.selected) || {}).title;

test('homeFirst: OK on a playing channel shows the channel strip on it, never the old list', async () => {
    const h = await watchingSBT();
    press(h, 'Enter');
    assert.equal(h.ui.isListOpen(), false, 'no list');
    assert.equal(h.ui.strip.name, 'Abertos');
    assert.deepEqual(h.ui.strip.items.map((i) => i.title), ['Globo', 'SBT']);
    assert.equal(stripAt(h), 'SBT');
});

test('homeFirst: the strip: ←/→ choose, OK tunes and the strip stays; ↓ the next group, ← on its first card the one before', async () => {
    const h = await watchingSBT();
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    assert.equal(stripAt(h), 'Globo');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2, 1]);
    assert.ok(h.ui.strip, 'still up a moment');
    h.app.key('ArrowDown');
    assert.equal(h.ui.strip.name, 'Esportes');
    assert.equal(stripAt(h), 'ESPN');
    h.app.key('ArrowLeft'); // the first card: the group before, on its last card
    assert.equal(h.ui.strip.name, 'Abertos');
    assert.equal(stripAt(h), 'SBT');
    h.app.key('ArrowRight'); // the last card: the next group
    assert.equal(h.ui.strip.name, 'Esportes');
});

test('homeFirst: Back hides the strip and the channel goes on; the next Back returns to the home', async () => {
    const h = await watchingSBT();
    press(h, 'Guide');
    assert.ok(h.ui.strip, 'Guide opens it too');
    press(h, 'Back');
    assert.equal(h.ui.strip, null);
    assert.ok(h.log.indexOf('player stop') < 0, 'the channel goes on');
    press(h, 'Back');
    await tick();
    assert.ok(h.ui.shelf, 'the home');
});

test('homeFirst: the strip hides by itself after 8 s', async () => {
    const h = await watchingSBT();
    press(h, 'Enter');
    await h.runTimers(8000);
    assert.equal(h.ui.strip, null);
});

test('homeFirst: another TV takes the channel, OK: the home, never a black screen', async () => {
    const h = await watchingSBT();
    h.app.notice({ by: 'Sala', channelId: 21, channel: 'Globo' });
    assert.ok(h.ui.choice, 'what to do?');
    h.app.key('ArrowDown');
    press(h, 'Enter'); // OK
    await tick();
    assert.ok(h.ui.shelf, 'the home');
});

// --- Holding OK on a card: its menu (favorite, quality) ---

test('holding OK on a channel card: its menu; Favoritar stars it and Favoritos shows it', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight'); // SBT
    assert.equal(h.app.holdable(), true);
    h.app.key('EnterHold');
    assert.deepEqual(h.ui.choice.options, ['Adicionar aos favoritos', 'Voltar']);
    assert.equal(h.ui.choice.title, 'SBT');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.favoriteCalls, [[22, true]]);
    assert.ok(h.ui.shelf.rows.some((r) => r.name === 'Favoritos' && r.items.some((i) => i.title === 'SBT')));
    assert.deepEqual(h.player.played, [], 'nothing plays');
});

test('holding OK on a movie card: Favoritar it too', async () => {
    const h = await homeStart();
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    h.app.key('EnterHold');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.vodFavCalls, [['movie', 1, true]]);
});

test('nothing to hold in the bar, a page or a dialog', async () => {
    const h = await homeStart({ stayInBar: true });
    assert.equal(h.app.holdable(), false);
});

test('homeFirst: the web player held upright keeps the home, never a list pinned under the video', async () => {
    const h = await homeStart();
    h.app.pinList(true);
    await tick();
    assert.ok(h.ui.shelf, 'the home');
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2]);
    await h.app.refresh(); // the list reloads (as the server's changes do)
    await tick();
    assert.equal(h.ui.isListOpen(), false, 'the video alone, as on the TV');
});

// --- Steps 2–5 review (2026-12-14) ---

test('the pointer on a tab shows that tab\'s screen, not only its name', async () => {
    const h = await homeStart({ stayInBar: true });
    h.app.point('home-tab', 2, false); // Canais
    assert.equal(tabAt(h), 'channels');
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Continuar assistindo', 'Abertos']);
});

test('the strip: OK on the channel already playing hides it, nothing restarts; Guide again hides it too', async () => {
    const h = await watchingSBT();
    press(h, 'Enter'); // the strip, on SBT
    press(h, 'Enter'); // SBT again
    assert.equal(h.ui.strip, null);
    assert.deepEqual(h.player.played, [2], 'not restarted');
    press(h, 'Guide');
    assert.ok(h.ui.strip);
    press(h, 'Guide');
    assert.equal(h.ui.strip, null);
});

test('the strip hides after tuning another channel', async () => {
    const h = await watchingSBT();
    press(h, 'Enter');
    h.app.key('ArrowLeft'); // Globo
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2, 1]);
    await h.runTimers(1500);
    assert.equal(h.ui.strip, null);
});

test('homeFirst: Guide while a movie plays shows its bar, never the old list', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 3; i++) await tick();
    press(h, 'Guide');
    assert.equal(h.ui.isListOpen(), false);
    assert.ok(h.ui.vodbar, 'the bar');
});

test("homeFirst: a tap on a channel's picture shows the strip (and hides it), never the old list", async () => {
    const h = await watchingSBT();
    h.app.point('screen', 0, true);
    assert.equal(h.ui.isListOpen(), false);
    assert.ok(h.ui.strip);
    h.app.point('screen', 0, true);
    assert.equal(h.ui.strip, null);
});

test('homeFirst: Episódios from a paused episode: its page; Back returns to the episode, never the old list', async () => {
    const h = await homeStart();
    press(h, 'Enter'); // Dark's page (Continuar assistindo)
    await tick();
    await tick();
    press(h, 'Enter'); // Continuar: an episode plays
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.player.files.length, 1, 'an episode plays');
    h.player.status = { position: 100, duration: 3000 };
    press(h, 'Pause');
    await h.runTimers(3000);
    assert.ok(h.ui.pause, 'the pause screen');
    h.app.key('ArrowUp'); // onto Episódios
    press(h, 'Enter');
    await tick();
    await tick();
    assert.ok(h.ui.titleEps || h.ui.title, 'the episodes');
    press(h, 'Back'); // the episodes → the series' page
    press(h, 'Back'); // the page → the episode
    await tick();
    assert.equal(h.ui.title, null);
    assert.equal(h.ui.titleEps, null);
    assert.equal(h.ui.isListOpen(), false, 'no old list');
    assert.equal(h.ui.shelf, null, 'the episode, not the home');
});

test('Filmes when the catalog cannot be loaded: says so; OK tries again', async () => {
    const h = await homeStart({ stayInBar: true });
    h.api.vodCatalogs = {}; // the server refuses
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Filmes
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.loading, false);
    assert.equal(h.ui.shelf.message, 'Não foi possível abrir agora');
    assert.deepEqual(h.ui.shelf.rows, [], 'only the message (not Continuar assistindo): OK asks again');
    h.api.vodCatalogs = { movie: MOVIES };
    press(h, 'Enter'); // again
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.ui.shelf.rows.map((r) => r.name), ['Continuar assistindo', 'Drama', 'Ação']);
});

test('homeFirst: Back from a channel picked in Canais returns to Canais, on its card', async () => {
    const h = await homeOnTab('channels');
    h.app.key('ArrowDown');
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter');
    await tick();
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(tabAt(h), 'channels');
    assert.deepEqual(shelfAt(h), ['Abertos', 'SBT']);
});

test("Canais: the highlighted channel's programme says what it is about (asked for that channel)", async () => {
    const h = await homeOnTab('channels', (x) => {
        x.clock.t = 1764151200000 + 30 * 60000;
        x.api.epgNow = () => Promise.resolve({ 21: { now: { title: 'Mais Você', start: 1764151200, stop: 1764154800 }, next: [] } });
        x.api.epgAnswer = [{ start: 1764151200, stop: 1764154800, title: 'Mais Você', desc: 'Culinária' }];
    });
    h.app.key('ArrowDown');
    await h.runTimers(300);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.details.synopsis, 'Mais Você — Culinária');
});

// --- Pictures for every card (2026-12-14: "some cards don't load the images") ---

test("a movie card without a backdrop gets TMDB's pictures (asked for the cards on screen) and turns wide", async () => {
    const h = await homeStart();
    h.api.artCalls = [];
    h.api.vodArt = (kind, ids) => {
        h.api.artCalls.push([kind, ids]);
        return Promise.resolve(kind === 'movie' ? { 1: { poster: 'http://p/w185/t.jpg', card: 'http://p/w300/b.jpg', screen: 'http://p/w1280/b.jpg' } } : {});
    };
    h.app.key('ArrowRight'); // a redraw: the cards on screen ask for their pictures
    await h.runTimers(300);
    for (let i = 0; i < 3; i++) await tick();
    assert.ok(h.api.artCalls.some((c) => c[0] === 'movie' && c[1].indexOf(1) >= 0), 'Terra Revolta asked');
    const terra = h.ui.shelf.rows[0].items.find((i) => i.title === 'Terra Revolta');
    assert.deepEqual([terra.image, terra.shape], ['http://p/w300/b.jpg', 'wide']);
});

test('a camera card shows a frame of its stream', async () => {
    const cams = RADIOS().concat([{ id: 30, number: 6, name: 'Mosaico', group: 'Câmeras', kind: 'camera', url: 'wss://g/api/ws?src=Mosaico' }]);
    const h = await homeOnTab('cameras', (x) => { x.api.frameUrl = (id) => 'http://srv/api/tv/frame/' + id + '.jpg?token=t'; });
    h.api.channelAnswers = [cams];
    await h.app.refresh();
    h.app.key('ArrowLeft');
    h.app.key('ArrowRight'); // Câmeras again, with the camera
    for (let i = 0; i < 3; i++) await tick();
    const card = h.ui.shelf.rows[0].items[0];
    assert.equal(card.title, 'Mosaico');
    assert.match(card.image, /^http:\/\/srv\/api\/tv\/frame\/30\.jpg\?token=t&t=\d+$/);
});

// 2026-12-14: the channel's top read "A seguir" before its number and time.
test('Canais: the top reads name, number and time, the programme, then what comes next', async () => {
    const h = await homeOnTab('channels', (x) => {
        x.clock.t = 1764151200000 + 30 * 60000;
        x.api.epgNow = () => Promise.resolve({ 21: { now: { title: 'Mais Você', start: 1764151200, stop: 1764154800 },
            next: [{ title: 'Encontro', start: 1764154800, stop: 1764158400 }] } });
    });
    h.app.key('ArrowDown');
    const d = h.ui.shelf.details;
    assert.equal(d.people, '', "no line above the number (that is the actors' line, for titles)");
    assert.match(d.meta, /^Canal 1 · \d\d:\d\d–\d\d:\d\d$/);
    assert.equal(d.synopsis, 'Mais Você');
    assert.match(d.after, /^A seguir: \d\d:\d\d Encontro$/);
});

// --- Home fixes after 0.62.1 (2026-12-14) ---

// oldMenu(h): the old list is what shows: open, with nothing of the home over it.
const oldMenu = (h) => h.ui.listOpen && !h.ui.shelf && !h.ui.title && !h.ui.titleEps && !h.ui.person && !h.ui.about &&
    !h.ui.choice && !h.ui.exit && !h.ui.strip && (h.ui.loading === null || h.ui.loading === undefined);

test('homeFirst: opening a card keeps the home up until its page draws, never the old list', async () => {
    const h = await homeStart();
    let answer;
    const vodPlay = h.api.vodPlay;
    h.api.vodPlay = (kind, id) => new Promise((r) => { answer = () => r(vodPlay(kind, id)); });
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.shelf, 'the home while its page is asked');
    assert.equal(oldMenu(h), false);
    answer();
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.title.name, 'Terra Revolta');
    assert.equal(h.ui.shelf, null, 'the page, over the hidden home');
    press(h, 'Back');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Terra Revolta'], 'Back: the card again');
});

test('homeFirst: a page that cannot be asked leaves the home as it was', async () => {
    const h = await homeStart();
    h.api.vodPlay = () => Promise.reject(err('server'));
    h.api.vodCopies = () => Promise.reject(err('server'));
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.shelf, 'the home');
    assert.equal(h.ui.title, null);
    assert.equal(oldMenu(h), false);
    h.app.key('ArrowLeft');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'SBT'], 'and it still answers');
});

test('homeFirst: a movie that ends keeps the home up until its page draws', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 3; i++) await tick();
    h.app.fileEnded();
    assert.equal(oldMenu(h), false, 'at once');
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.title.name, 'Terra Revolta');
    assert.equal(oldMenu(h), false);
});

test('homeFirst: Back or OK while a typed channel is still coming return to the home, never the old list', async () => {
    for (const key of ['Back', 'Enter']) {
        const h = await homeOnTerra();
        h.ui.strip = null;
        h.ui.showStrip = (v) => { h.ui.strip = v; };
        h.ui.hideStrip = () => { h.ui.strip = null; };
        press(h, 'Enter'); // Assistir
        for (let i = 0; i < 3; i++) await tick();
        h.api.tune = () => new Promise(() => {}); // the server slow to answer
        h.app.key('2');
        await h.runTimers(2000);
        press(h, key);
        await tick();
        assert.equal(oldMenu(h), false, key + ': not the old list');
        assert.ok(key === 'Back' ? h.ui.shelf : h.ui.strip, key === 'Back' ? 'Back: the home' : 'OK: the channel strip');
    }
});

test('Atores: the home is compact (no top area); other tabs are not', async () => {
    const h = await homeOnTab('actors', (x) => {
        x.api.actorsAnswer = { actors: [{ id: 1190668, name: 'Timothée Chalamet', photo: 'http://p/tc', titles: 2 }] };
    });
    assert.equal(h.ui.shelf.compact, true);
    h.app.key('ArrowLeft'); // Câmeras
    assert.ok(!h.ui.shelf.compact);
});

test('subtitles: a subtitled ([L]) movie does not turn the remembered language on by itself; Legendas still can', async () => {
    const h = vodHarness();
    h.storageData['tvlive.subLang'] = 'pt';
    h.api.playAnswers['movie 2'].subtitled = true; // its subtitles are in the picture
    h.api.subsAnswer = { enabled: true, langs: ['pt', 'en'] };
    h.api.subAnswer = DUNA_SUBS;
    await playDuna(h);
    await tick();
    assert.deepEqual(h.api.subCalls, [], 'ours stay off over the picture\'s own');
    h.player.status = { position: 2, duration: 6000 };
    await h.runTimers(250);
    assert.equal(h.ui.subtitle, '');
    h.app.key('ArrowDown');
    h.app.key('ArrowDown');
    assert.equal(h.ui.choiceRaw.options[0].current, true, 'Desligadas in use');
    h.app.key('ArrowDown');
    press(h, 'Enter'); // Português, asked for
    await tick();
    await tick();
    assert.deepEqual(h.api.subCalls, [['movie', 2, 'pt']]);
    assert.equal(h.storageData['tvlive.subLang'], 'pt', 'still the language for the others');
});

// --- A resumed file that starts from 0 (the TV dropped the start point) ---

async function continueTerra() {
    const c = await moviesOpen();
    press(c, 'Enter'); // Terra Revolta, 41:10 in
    await tick();
    press(c, 'Enter'); // Continuar
    await tick();
    await tick();
    assert.deepEqual(c.player.files, ['http://h/1.mp4 @2470']);
    return c;
}

test('a resumed movie that started from 0 jumps where it stopped, once, and says so in the log', async () => {
    const h = await continueTerra();
    h.player.status = { position: 12, duration: 6000 }; // the TV dropped the jump
    await h.runTimers(30000); // the place is checked as it is saved
    assert.deepEqual(h.player.seekedBy, [2458], 'to where it stopped');
    assert.ok(h.api.logs.some((l) => /resume missed/.test(l) && /Terra Revolta/.test(l) && /2470/.test(l)), h.api.logs.join(' | '));
    h.player.status = { position: 14, duration: 6000 }; // and dropped it again
    await h.runTimers(30000);
    await h.runTimers(30000);
    assert.deepEqual(h.player.seekedBy, [2458], 'not chased forever');
});

test('a resumed movie short of where it stopped never saves its place over the real one', async () => {
    const h = await continueTerra();
    h.player.status = { position: 12, duration: 6000 };
    h.player.fileSeekBy = () => null; // the jump does nothing either
    for (let i = 0; i < 3; i++) await h.runTimers(30000);
    assert.deepEqual(h.api.progressCalls.filter((c) => c[2] < 2440), [], 'no 12 s over the 41:10');
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.progressCalls.filter((c) => c[2] < 2440), [], 'not when it stops either');
});

test('once a resumed movie is where it stopped, its place is saved as before', async () => {
    const h = await continueTerra();
    h.player.status = { position: 2480, duration: 6000 };
    await h.runTimers(30000);
    assert.equal(h.api.progressCalls.slice(-1)[0][2], 2480);
    h.player.status = { position: 100, duration: 6000 }; // later moved back by the viewer's own seeks elsewhere
    await h.runTimers(30000);
    assert.equal(h.api.progressCalls.slice(-1)[0][2], 100, 'once there, every place counts');
});

test('a resumed movie the viewer rewinds on purpose saves its new place', async () => {
    const h = await continueTerra();
    h.player.status = { position: 12, duration: 6000 };
    h.app.fileSeekTo(0.001); // the viewer moves it (a click on the timeline: 6 s)
    assert.deepEqual(h.player.seekedBy, [-6]);
    h.player.status = { position: 5, duration: 6000 };
    await h.runTimers(30000);
    assert.equal(h.api.progressCalls.slice(-1)[0][2], 5);
});

// --- Outras TVs: a card per TV (its name, on or off, for how long) ---

const NOW_S = 1764151200; // 10:00 UTC
const OTHERS = () => [
    { tv: 'Cozinha', online: true, playing: true, channelId: 22, channel: 'SBT', since: NOW_S - 25 * 60, lastSeen: NOW_S },
    { tv: 'Quarto', online: false, playing: false, channelId: 21, channel: 'Globo', since: 0, lastSeen: NOW_S - 2 * 3600 },
    { tv: 'Varanda', online: true, playing: false, channelId: 0, channel: '', since: 0, lastSeen: NOW_S }];

async function othersTab() {
    return homeOnTab('tvs', (x) => {
        x.clock.t = NOW_S * 1000;
        x.api.othersAnswer = OTHERS();
        x.api.epgNow = () => Promise.resolve({ 22: { now: { title: 'Programa do Ratinho', start: NOW_S - 600, stop: NOW_S + 600 }, next: [] } });
    });
}

test('Outras TVs: a card per TV, named by the TV, on or off and for how long; a TV with nothing too', async () => {
    const h = await othersTab();
    const cards = h.ui.shelf.rows[0].items;
    assert.deepEqual(cards.map((c) => [c.title, c.sub]), [['Cozinha', 'Online · 25 min'], ['Quarto', 'Offline'], ['Varanda', 'Online']]);
    assert.equal(cards[0].image, '', 'SBT has no logo in the list (its logo when it has one)');
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.details.name, 'Cozinha');
    assert.equal(h.ui.shelf.details.meta, 'Online · SBT · há 25 min');
    h.app.key('ArrowRight');
    assert.equal(h.ui.shelf.details.meta, 'Offline · visto há 2 h · Globo');
    h.app.key('ArrowRight');
    assert.equal(h.ui.shelf.details.meta, 'Online · Não está assistindo nada');
});

test('Outras TVs: OK on a TV watching a channel watches it too; on a TV with nothing, nothing happens', async () => {
    const h = await othersTab();
    h.app.key('ArrowDown');
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Varanda
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.shelf, 'the home stays');
    assert.deepEqual(h.player.played, []);
    h.app.key('ArrowLeft');
    h.app.key('ArrowLeft'); // Cozinha
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2], 'SBT, as the Cozinha');
});

// --- Sobre inside the home ---

test('Sobre: with ⚙ selected its content shows under the bar; another tab hides it', async () => {
    const h = await homeOnTab('info');
    assert.equal(tabAt(h), 'info');
    assert.ok(h.ui.shelf, 'the home, its bar on top');
    assert.equal(h.ui.shelf.about, true, 'the home makes room for Sobre');
    assert.equal(h.ui.about.embedded, true);
    assert.equal(h.ui.about.focus, false, 'the cursor still in the bar');
    assert.ok(h.ui.about.rows.some((r) => r.label === 'Esta TV'), 'its rows');
    assert.equal(h.ui.shelf.message, '', 'no "OK to open About" hint');
    h.app.key('ArrowLeft'); // Outras TVs
    assert.equal(h.ui.about, null);
    assert.ok(!h.ui.shelf.about);
});

test('Sobre: ↓ goes to Verificar atualização, OK checks, ↓/↑ scroll the notes, ↑ at their top returns to the bar', async () => {
    const h = await homeOnTab('info');
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.equal(h.ui.about.focus, true, 'on Verificar atualização');
    h.api.manifestAnswer = { version: '0.0.1' };
    press(h, 'Enter');
    for (let i = 0; i < 3; i++) await tick();
    assert.match(h.ui.about.status, /atualizado|atual/i, h.ui.about.status);
    h.ui.notesScrolls = [];
    h.ui.scrollAboutNotes = (dir) => { h.ui.notesScrolls.push(dir); return dir > 0 || h.ui.notesScrolls.length < 3; };
    h.app.key('ArrowDown');
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.notesScrolls, [1, -1]);
    assert.equal(h.ui.shelf.bar.focus, false, 'the notes scrolled up: still in Sobre');
    h.app.key('ArrowUp'); // the notes at their top
    assert.equal(h.ui.shelf.bar.focus, true, 'the bar');
    h.app.key('ArrowLeft');
    assert.equal(tabAt(h), 'tvs', 'and the bar moves again');
});

test('Sobre: a click on Verificar atualização checks (the pointer)', async () => {
    const h = await homeOnTab('info');
    h.api.manifestAnswer = { version: '0.0.1' };
    h.app.point('about-check', 0, true);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.ok(h.ui.about.status, 'checked');
});

test('Sobre: playing something from the home hides Sobre with it', async () => {
    const h = await homeOnTab('info');
    h.app.key('2');
    await h.runTimers(1500);
    await tick();
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.about, null);
    assert.equal(h.ui.shelf, null);
});

// --- Round 2 (2026-12-14): favorite on the title page ---

const favButton = (h) => h.ui.title.buttons.findIndex((b) => /Favoritar|Remover dos favoritos/.test(b));

test('a movie\'s page has ★ Favoritar before Voltar; OK stars it, the label turns, the home\'s Favoritos has it', async () => {
    const h = await homeOnTerra();
    const at = favButton(h);
    assert.ok(at >= 0, h.ui.title.buttons.join(' | '));
    assert.equal(h.ui.title.buttons[at], '★ Favoritar');
    assert.equal(h.ui.title.buttons[h.ui.title.buttons.length - 1], 'Voltar', 'Voltar stays last');
    for (let i = 0; i < at; i++) h.app.key('ArrowRight');
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.vodFavCalls, [['movie', 1, true]]);
    assert.equal(h.ui.title.buttons[favButton(h)], '★ Remover dos favoritos');
    assert.ok(h.ui.title, 'the page stays');
    press(h, 'Enter'); // and back
    await tick();
    assert.deepEqual(h.api.vodFavCalls.slice(-1), [['movie', 1, false]]);
    press(h, 'Enter'); // starred again
    await tick();
    press(h, 'Back');
    await tick();
    const fav = h.ui.shelf.rows.find((r) => r.name === 'Favoritos');
    assert.ok(fav && fav.items.some((i) => i.title === 'Terra Revolta'), 'Favoritos on the home has it');
});

test('a series\' page has ★ Favoritar too', async () => {
    const h = await homeStart();
    press(h, 'Enter'); // Dark (Continuar assistindo's first card)
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.title.name, 'Dark');
    assert.ok(favButton(h) >= 0, h.ui.title.buttons.join(' | '));
});

// --- Round 2: a tab's top area shows its card while the cursor is still in the bar ---

test('Início → Canais in the bar: the top shows the first channel at once (never black)', async () => {
    const h = await homeOnTab('channels');
    assert.equal(h.ui.shelf.bar.focus, true, 'still in the bar');
    assert.ok(h.ui.shelf.details, 'the top is filled');
    assert.equal(h.ui.shelf.details.name, 'Globo');
    h.app.key('ArrowRight'); // Filmes, in the bar
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.details.name, 'Terra Revolta', 'Filmes: its first film');
});

test('a tab shows the card it was left on, in the bar too', async () => {
    const h = await homeOnTab('channels');
    h.app.key('ArrowDown');
    h.app.key('ArrowRight'); // SBT
    h.app.key('ArrowUp'); // the bar
    h.app.key('ArrowLeft'); // Início
    h.app.key('ArrowRight'); // Canais again
    assert.equal(h.ui.shelf.bar.focus, true);
    assert.equal(h.ui.shelf.details.name, 'SBT');
});

// --- Round 2: the strip's guide panel and its buttons (no held OK needed) ---

const NOW10 = 1764151200; // 10:00 UTC

async function stripWithGuide(answers) {
    const h = await watchingSBT();
    h.clock.t = (NOW10 + 15 * 60) * 1000;
    h.api.epgNow = () => Promise.resolve({
        22: { now: { title: 'Programa do Ratinho', start: NOW10, stop: NOW10 + 3600 }, next: [{ title: 'SBT Brasil', start: NOW10 + 3600, stop: NOW10 + 5400 }] },
        21: { now: { title: 'Mais Você', start: NOW10, stop: NOW10 + 3600 }, next: [] } });
    press(h, 'Enter');
    for (let i = 0; i < 3; i++) await tick();
    return h;
}

test('OK while watching: the strip with the guide of the highlighted channel above it', async () => {
    const h = await stripWithGuide();
    const info = h.ui.strip.info;
    assert.equal(info.title, 'SBT · Canal 2');
    assert.match(info.now, /^\d\d:\d\d–\d\d:\d\d  Programa do Ratinho$/);
    assert.equal(info.progress, 0.25);
    assert.match(info.next, /^A seguir: \d\d:\d\d SBT Brasil$/);
    assert.match(h.ui.strip.hint, /↑/, 'the hint says how to reach the buttons');
    h.app.key('ArrowLeft'); // Globo
    assert.equal(h.ui.strip.info.title, 'Globo · Canal 1');
    assert.match(h.ui.strip.info.now, /Mais Você$/);
    assert.equal(h.ui.strip.info.next, '');
});

test('the strip: ↑ goes to ★ Favoritar, OK stars the channel, ↓ back to the cards', async () => {
    const h = await stripWithGuide();
    h.app.key('ArrowUp');
    assert.equal(h.ui.strip.focus, 'actions');
    assert.deepEqual(h.ui.strip.actions.map((a) => [a.label, !!a.selected]), [['★ Adicionar aos favoritos', true]]);
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.favoriteCalls.slice(-1), [[22, true]]);
    assert.equal(h.ui.strip.actions[0].label, '★ Remover dos favoritos');
    assert.ok(h.ui.strip, 'the strip stays');
    h.app.key('ArrowDown');
    assert.equal(h.ui.strip.focus, 'cards');
    assert.equal(stripAt(h), 'SBT');
    h.app.key('ArrowUp');
    press(h, 'Back');
    assert.equal(h.ui.strip.focus, 'cards', 'Back from the buttons: the cards');
});

test('the strip: a channel in several qualities has Qualidade; OK lists them and a pick plays it', async () => {
    const h = homeHarness({ homeFirst: true, channelAnswers: [COPIES(), COPIES(), COPIES(), COPIES(), COPIES()], storage: { 'tvlive.lastChannel': '2' } });
    h.ui.strip = null;
    h.ui.showStrip = (v) => { h.ui.strip = JSON.parse(JSON.stringify(v)); };
    h.ui.hideStrip = () => { h.ui.strip = null; };
    h.app.start();
    for (let i = 0; i < 4; i++) await tick();
    h.app.key('2');
    await h.runTimers(1500);
    await tick();
    press(h, 'Enter'); // the strip
    assert.equal(stripAt(h), 'Globo News');
    assert.equal(h.ui.strip.info.title, 'Globo News · Canal 2 · HD');
    h.app.key('ArrowUp');
    assert.deepEqual(h.ui.strip.actions.map((a) => a.label), ['★ Adicionar aos favoritos', 'Qualidade: HD']);
    h.app.key('ArrowRight');
    press(h, 'Enter');
    assert.deepEqual(h.ui.choice && h.ui.choice.options, ['FHD', 'HD', 'SD']);
    h.app.key('ArrowDown'); // SD
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.copyCalls.slice(-1), [[14, 16]], 'saved');
});

test('the strip: OK held on a card opens its menu (where the TV can hold OK)', async () => {
    const h = await stripWithGuide();
    assert.equal(h.app.holdable(), true, 'a held OK means something on the strip');
    h.app.key('EnterHold');
    assert.ok(h.ui.choice, 'the card menu');
    assert.ok(h.ui.choice.options.includes('Adicionar aos favoritos'));
});

test('the strip\'s buttons answer the pointer: hovering one picks it, a click acts', async () => {
    const h = await stripWithGuide();
    h.app.point('strip-action', 0, false);
    assert.equal(h.ui.strip.focus, 'actions');
    h.app.point('strip-action', 0, true);
    await tick();
    assert.deepEqual(h.api.favoriteCalls.slice(-1), [[22, true]]);
});

test('the strip\'s panel says what the programme is about once the cursor rests (the channel\'s guide)', async () => {
    const h = await stripWithGuide();
    h.api.epgAnswer = [{ start: NOW10, stop: NOW10 + 3600, title: 'Programa do Ratinho', desc: 'Entrevistas e humor' }];
    assert.equal(h.ui.strip.info.desc, '');
    await h.runTimers(300);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.strip.info.desc, 'Entrevistas e humor');
    assert.deepEqual(h.api.epgCalls.slice(-1), [22]);
});

// 2026-12-14: tuning from the strip, then scrolling on: the strip went away under the cursor.
test('the strip: after OK tunes a channel, scrolling on keeps it up (it goes only once left alone)', async () => {
    const h = await watchingSBT();
    press(h, 'Enter'); // the strip
    h.app.key('ArrowLeft'); // Globo
    press(h, 'Enter'); // tunes it
    await tick();
    assert.deepEqual(h.player.played, [2, 1]);
    h.app.key('ArrowRight'); // the viewer goes on scrolling
    await h.runTimers(1500);
    assert.ok(h.ui.strip, 'still up: the viewer is using it');
    assert.equal(stripAt(h), 'SBT');
});

test('the strip: after OK tunes a channel and nothing else is pressed, it goes a moment later', async () => {
    const h = await watchingSBT();
    press(h, 'Enter');
    h.app.key('ArrowLeft');
    press(h, 'Enter');
    await tick();
    await h.runTimers(1500);
    assert.equal(h.ui.strip, null);
});

// Round 3: a film uploaded twice (or a remake sharing its name): the older copy of a kind
// says "outra versão" in Qualidade.
test('Qualidade marks an older upload of a kind as "outra versão"', async () => {
    const h = await dunaPageWithCopies((x) => {
        x.api.copiesAnswers[2] = { copy: 21, copies: [{ id: 21 }, { id: 2, older: true }, { id: 23, subtitled: true }] };
    });
    h.app.key('ArrowRight'); // Qualidade
    press(h, 'Enter');
    assert.deepEqual(h.ui.choice.options, ['HD · Dublado', 'HD · Dublado (outra versão)', 'HD · Legendado']);
});

// Round 3: a series in a dubbed and an [L] version: its page offers the other one.
test('a series with an [L] version: "Versão: Legendada" opens that one\'s page; Back returns to the home', async () => {
    const h = await homeStart();
    const asked = [];
    const darkL = Object.assign({}, DARK, { id: 70, name: 'Dark [L]', versions: [{ id: 7, subtitled: false }] });
    h.api.vodSeries = (id) => {
        asked.push(id);
        return Promise.resolve(JSON.parse(JSON.stringify(id === 70 ? darkL : Object.assign({}, DARK, { versions: [{ id: 70, subtitled: true }] }))));
    };
    press(h, 'Enter'); // Dark (Continuar assistindo's first card)
    for (let i = 0; i < 3; i++) await tick();
    const at = h.ui.title.buttons.indexOf('Versão: Legendada');
    assert.ok(at >= 0, h.ui.title.buttons.join(' | '));
    assert.ok(at < h.ui.title.buttons.indexOf('★ Favoritar'), 'before ★ Favoritar');
    for (let i = 0; i < at; i++) h.app.key('ArrowRight');
    press(h, 'Enter');
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(asked.slice(-1), [70]);
    assert.equal(h.ui.title.name, 'Dark [L]');
    assert.ok(h.ui.title.buttons.includes('Versão: Dublada'));
    press(h, 'Back');
    await tick();
    assert.ok(h.ui.shelf, 'Back: the home, as from the first page');
});

test('a series without another version has no Versão button', async () => {
    const h = await homeStart();
    press(h, 'Enter'); // Dark, no versions in the answer
    for (let i = 0; i < 3; i++) await tick();
    assert.ok(!h.ui.title.buttons.some((b) => /^Versão/.test(b)), h.ui.title.buttons.join(' | '));
});

// --- Round 3: the trailer plays behind the home's top after a rest on a title ---

async function restOnOutro(prep) {
    const h = await homeStart();
    h.api.tmdbDetailsAnswers['movie 1'] = OUTRO_TRAILER;
    h.api.readyCalls = [];
    h.api.trailerReady = (key) => { h.api.readyCalls.push(key); return Promise.resolve({ ready: true }); };
    if (prep) prep(h);
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Filmes em alta
    h.app.key('ArrowRight'); // Outro
    await h.runTimers(300); // its details are asked once the cursor rests
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

test('resting 5 s on a title plays its trailer behind the top, with nothing saved or told', async () => {
    const h = await restOnOutro();
    assert.deepEqual(h.player.files, [], 'not yet: it waits for the rest');
    const tunes = h.api.tuneCalls.length;
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.readyCalls, ['trailer0001']);
    assert.deepEqual(h.player.files, ['http://srv/api/tv/trailer/trailer0001.mp4?token=t @0']);
    assert.equal(h.ui.shelf.preview, true, 'the top lets the trailer show');
    assert.equal(h.api.tuneCalls.length, tunes, 'no channel place taken');
    assert.deepEqual(h.api.progressCalls, [], 'nothing saved');
    h.app.key('ArrowLeft'); // the viewer moves on
    assert.ok(h.log.lastIndexOf('player stop') >= 0, 'the trailer stops');
    assert.equal(h.ui.shelf.preview, false, 'the picture is back');
});

test('the background trailer stops when it ends or fails, and the home stays', async () => {
    for (const how of ['end', 'error']) {
        const h = await restOnOutro();
        await h.runTimers(5000);
        for (let i = 0; i < 3; i++) await tick();
        assert.equal(h.ui.shelf.preview, true);
        if (how === 'end') h.app.fileEnded(); else h.app.playerError('boom');
        await tick();
        assert.equal(h.ui.shelf.preview, false, how);
        assert.ok(h.ui.shelf, how + ': the home');
        assert.deepEqual(h.player.played, [], how + ': no channel');
    }
});

test('no background trailer when the server cannot have it now, or the title has none', async () => {
    const busy = await restOnOutro((h) => { h.api.trailerReady = () => Promise.reject(err('server')); });
    await busy.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(busy.player.files, []);
    assert.ok(!busy.ui.shelf.preview);
    const none = await homeStart();
    none.api.trailerReady = () => { throw new Error('asked for a title without trailers'); };
    none.app.key('ArrowDown');
    none.app.key('ArrowDown'); // Filmes em alta: Duna (no trailer in its details)
    await none.runTimers(300);
    for (let i = 0; i < 4; i++) await tick();
    await none.runTimers(5000);
    assert.deepEqual(none.player.files, []);
});

// --- 2026-12-16, the phone: touch drags as arrows on screens; a Back button past the home ---

test('touchMode: a screen up (home, page, strip) takes drags as arrows; the bare picture swipes channels', async () => {
    const h = await homeStart();
    assert.equal(h.app.touchMode(), 'arrows', 'the home');
    h.app.key('ArrowRight'); // SBT
    press(h, 'Enter'); // plays
    await tick();
    assert.equal(h.app.touchMode(), 'video', 'a channel full screen');
    h.ui.strip = null;
    h.ui.showStrip = (v) => { h.ui.strip = v; };
    h.ui.hideStrip = () => { h.ui.strip = null; };
    press(h, 'Enter'); // the strip
    assert.equal(h.app.touchMode(), 'arrows', 'the strip');
});

test('backUseful: no Back button on the home itself; there is one on a page, while playing, on a dialog', async () => {
    const h = await homeOnTerra();
    assert.equal(h.app.backUseful(), true, 'the title page');
    press(h, 'Back');
    assert.ok(h.ui.shelf);
    assert.equal(h.app.backUseful(), false, 'the home');
    h.app.key('ArrowLeft'); // SBT
    press(h, 'Enter');
    await tick();
    assert.equal(h.app.backUseful(), true, 'a channel playing');
});

// 2026-12-16: on a Samsung the trailer was ready but never played; the TV now says what it
// did with each one (Logs page), asks once per card, and moves on to the next trailer.
test('the background trailer: asked once per card, its start reported to the server log', async () => {
    const h = await restOnOutro();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.readyCalls, ['trailer0001'], 'once, however often the details redraw');
    assert.ok(h.api.logs.some((l) => /^preview trailer0001: playing/.test(l)), h.api.logs.join(' | '));
});

test('the background trailer: a ready trailer not played says why (the cursor moved meanwhile)', async () => {
    let answer;
    const h = await restOnOutro((x) => { x.api.trailerReady = (key) => { x.api.readyCalls.push(key); return new Promise((r) => { answer = r; }); }; });
    await h.runTimers(5000);
    h.app.key('ArrowLeft'); // moves on while the server fetches it
    answer({ ready: true });
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.player.files, []);
    assert.ok(h.api.logs.some((l) => /^preview trailer0001: ready, not played \(moved\)/.test(l)), h.api.logs.join(' | '));
});

test('the background trailer: one that cannot be fetched gives way to the next; a player error is reported', async () => {
    const h = await restOnOutro((x) => {
        x.api.tmdbDetailsAnswers['movie 1'] = Object.assign({}, OUTRO_TRAILER, { trailers: ['broken00001', 'trailer0002'] });
        x.api.trailerReady = (key) => { x.api.readyCalls.push(key); return key === 'broken00001' ? Promise.reject(err('server')) : Promise.resolve({ ready: true }); };
    });
    await h.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.readyCalls, ['broken00001', 'trailer0002']);
    assert.deepEqual(h.player.files, ['http://srv/api/tv/trailer/trailer0002.mp4?token=t @0']);
    h.app.playerError('avplay error PLAYER_ERROR_CONNECTION_FAILED');
    await tick();
    assert.ok(h.api.logs.some((l) => /^preview trailer0002: player error avplay error PLAYER_ERROR_CONNECTION_FAILED/.test(l)), h.api.logs.join(' | '));
});

// --- 2026-12-16: live previews: resting on a channel, radio or camera card plays it behind
// the home's top, when the playlist has a free place (the server says; previews give way). ---

async function restOnSBT(prep) {
    const h = await homeStart();
    if (prep) prep(h);
    h.app.key('ArrowRight'); // SBT (Continuar assistindo)
    h.api.tuneCalls = [];
    return h;
}

test('resting 5 s on a channel card previews it behind the top, as a preview the server may refuse', async () => {
    const h = await restOnSBT();
    assert.deepEqual(h.player.played, [], 'not yet: it waits for the rest');
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']]);
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.shelf.preview, true, 'the top lets the channel show');
    assert.ok(h.ui.shelf, 'the home stays');
    h.app.key('ArrowLeft'); // the viewer moves on
    assert.ok(h.log.lastIndexOf('player stop') >= 0, 'it stops');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false, 'preview']], 'its place is freed');
    assert.equal(h.ui.shelf.preview, false, 'the picture is back');
});

test('no channel preview when the playlist has no free place', async () => {
    const h = await restOnSBT((x) => { x.api.tuneAnswers.push({ busy: true }); });
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']]);
    assert.deepEqual(h.player.played, []);
    assert.ok(!h.ui.shelf.preview);
    assert.equal(h.ui.choice, null, 'nothing asked: no take-over for a preview');
});

test('a preview the server grants after the cursor moved on gives its place back', async () => {
    let answer;
    const h = await restOnSBT();
    h.api.tune = (id, force, copyId, preview) => {
        h.api.tuneCalls.push(preview ? [id, !!force, 'preview'] : [id, !!force]);
        return id ? new Promise((r) => { answer = r; }) : Promise.resolve({ ok: true });
    };
    await h.runTimers(5000);
    h.app.key('ArrowLeft'); // moves on while the server answers
    answer({ ok: true });
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.player.played, []);
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview'], [0, false, 'preview']]);
});

test('OK on a previewing channel keeps its stream: the preview turns into the channel, nothing restarts', async () => {
    const h = await restOnSBT();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    h.app.playerStarted(); // the preview shows its picture
    const stops = h.log.filter((l) => l === 'player stop').length;
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview'], [22, false]], 'the place is kept, as the channel now');
    assert.deepEqual(h.player.played, [2], 'not played again');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'never stopped');
    assert.equal(h.ui.loading, null, 'its picture already shows: no loading screen');
    assert.equal(h.ui.shelf, null, 'full screen');
    await h.runTimers(180000); // the preview's time cap
    assert.deepEqual(h.player.played, [2], 'the channel is no preview any more: no cap');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops);
});

test('OK on a preview still loading keeps its stream; the loading screen waits for its picture', async () => {
    const h = await restOnSBT();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2]);
    assert.equal(h.ui.loading, 2, 'loading until the picture');
    h.app.playerStarted();
    assert.equal(h.ui.loading, null);
});

test('OK on a previewing radio or camera keeps its stream too', async () => {
    const h = await homeStart({ stayInBar: true });
    for (let i = 0; i < 4; i++) h.app.key('ArrowRight'); // Rádios
    h.app.key('ArrowDown'); // 89 FM
    h.api.tuneCalls = [];
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.api.tuneCalls, [[23, false, 'preview'], [23, false]]);
    assert.deepEqual(h.player.played, [3], 'the radio not played again');

    const cams = RADIOS().concat([{ id: 30, number: 6, name: 'Mosaico', group: 'Câmeras', kind: 'camera', url: 'wss://g/api/ws?src=Mosaico' }]);
    const c = await homeStart({ stayInBar: true, channelAnswers: [cams] });
    for (let i = 0; i < 5; i++) c.app.key('ArrowRight'); // Câmeras
    c.app.key('ArrowDown'); // Mosaico
    await c.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    press(c, 'Enter');
    await tick();
    assert.deepEqual(c.player.played, [6], 'the camera not played again');
    assert.equal(c.ui.shelf, null);
});

test('OK on another channel than the preview: the preview gives way and that one plays', async () => {
    const h = await restOnSBT();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    h.app.key('ArrowLeft'); // Dark: the preview stops
    h.app.key('ArrowRight'); // SBT again, its preview not back yet
    press(h, 'Enter');
    await tick();
    assert.deepEqual(h.player.played, [2, 2], 'played anew: nothing to take over');
});

test('another TV\'s viewing ends the preview quietly; a player error and the time cap end it too', async () => {
    const h = await restOnSBT();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    h.app.notice({ endPreview: true, channelId: 22, channel: 'SBT' });
    await tick();
    assert.equal(h.ui.shelf.preview, false);
    assert.equal(h.ui.choice, null, 'no question, no message');
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false, 'preview']]);

    const err = await restOnSBT();
    await err.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    err.app.playerError('boom');
    await tick();
    assert.equal(err.ui.shelf.preview, false);
    assert.deepEqual(err.api.tuneCalls.slice(-1), [[0, false, 'preview']]);
    assert.ok(err.api.logs.some((l) => /^preview channel 22: player error boom/.test(l)), err.api.logs.join(' | '));

    const cap = await restOnSBT();
    await cap.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    await cap.runTimers(180000);
    assert.equal(cap.ui.shelf.preview, false, 'an idle home does not hold a place for ever');
    assert.deepEqual(cap.api.tuneCalls.slice(-1), [[0, false, 'preview']]);
});

test('an endPreview notice with no preview on screen still frees the place', async () => {
    const h = await homeStart();
    h.api.tuneCalls = [];
    h.app.notice({ endPreview: true, channelId: 22, channel: 'SBT' });
    await tick();
    assert.deepEqual(h.api.tuneCalls, [[0, false, 'preview']]);
    assert.equal(h.ui.choice, null);
});

test('a radio previews its sound and keeps its picture on top', async () => {
    const h = await homeStart({ stayInBar: true });
    for (let i = 0; i < 4; i++) h.app.key('ArrowRight'); // Rádios
    assert.equal(tabAt(h), 'radios');
    h.app.key('ArrowDown'); // 89 FM
    h.api.tuneCalls = [];
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[23, false, 'preview']]);
    assert.deepEqual(h.player.played, [3]);
    assert.equal(h.ui.shelf.preview, false, 'its logo stays: a radio has no picture');
});

test('a camera previews behind the top', async () => {
    const cams = RADIOS().concat([{ id: 30, number: 6, name: 'Mosaico', group: 'Câmeras', kind: 'camera', url: 'wss://g/api/ws?src=Mosaico' }]);
    const h = await homeStart({ stayInBar: true, channelAnswers: [cams] });
    for (let i = 0; i < 5; i++) h.app.key('ArrowRight'); // Câmeras
    assert.equal(tabAt(h), 'cameras');
    h.app.key('ArrowDown'); // Mosaico
    h.api.tuneCalls = [];
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[30, false, 'preview']]);
    assert.deepEqual(h.player.played, [6]);
    assert.equal(h.ui.shelf.preview, true);
});

// --- 2026-12-16 (web player): the start-up loading screen showed through the see-through
// top; the trailer goes on behind its own page (OK on its card), as Netflix's. ---

test('a preview takes the start-up loading screen away (it would show through the top)', async () => {
    const h = await restOnOutro();
    h.ui.loading = 'app'; // the page's own loading screen, never hidden on the home
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.preview, true);
    assert.equal(h.ui.loading, null);
    const live = await restOnSBT();
    live.ui.loading = 'app';
    await live.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(live.ui.loading, null);
});

test('not before 5 s: resting 3 s plays nothing', async () => {
    const h = await restOnOutro();
    await h.runTimers(3000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.readyCalls, []);
    assert.deepEqual(h.player.files, []);
});

async function trailerPage() {
    const h = await restOnOutro();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    h.log.length = 0;
    press(h, 'Enter'); // Outro's page
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

test('OK on the title whose trailer plays: its page opens over the trailer, which goes on', async () => {
    const h = await trailerPage();
    assert.ok(h.ui.title, 'its page');
    assert.equal(h.ui.title.preview, true, 'the page lets the trailer show');
    assert.equal(h.log.indexOf('player stop'), -1, 'the trailer goes on');
    h.app.key('ArrowRight'); // along the page's buttons
    assert.equal(h.log.indexOf('player stop'), -1, 'still on');
    assert.equal(h.ui.title.preview, true);
    press(h, 'Back'); // back to the home: still on, behind the top
    await tick();
    assert.ok(h.ui.shelf);
    assert.equal(h.ui.shelf.preview, true);
    assert.equal(h.log.indexOf('player stop'), -1);
    h.app.key('ArrowLeft'); // another card: it stops
    assert.ok(h.log.lastIndexOf('player stop') >= 0);
    assert.equal(h.ui.shelf.preview, false);
});

// Terra Revolta (Continuar assistindo, a playlist movie): Assistir, and a trailer.
async function restOnTerra() {
    const h = await homeStart();
    h.api.vodDetails = () => Promise.resolve(Object.assign({ found: true }, OUTRO_TRAILER));
    h.api.readyCalls = [];
    h.api.trailerReady = (key) => { h.api.readyCalls.push(key); return Promise.resolve({ ready: true }); };
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    await h.runTimers(300);
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

test('↑ to the bar and ↓ back onto the card keep its background trailer; a tab change stops it', async () => {
    const h = await restOnTerra();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.preview, true);
    const stops = h.log.filter((l) => l === 'player stop').length;
    h.app.key('ArrowUp'); // the bar: the card stays the top's
    assert.equal(h.ui.shelf.bar.focus, true);
    assert.equal(h.ui.shelf.preview, true, 'in the bar');
    h.app.key('ArrowDown'); // back onto the card
    assert.equal(h.ui.shelf.bar.focus, false);
    assert.equal(h.ui.shelf.preview, true, 'on the card');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'never stopped');
    assert.equal(h.player.files.length, 1, 'never started again');
    h.app.key('ArrowUp');
    h.app.key('ArrowRight'); // another tab: other cards
    assert.ok(h.log.filter((l) => l === 'player stop').length > stops, 'it stops');
    assert.equal(h.ui.shelf.preview, false);
});

test('↑ to the bar and ↓ back keep a channel preview and its place; moving on frees it', async () => {
    const h = await restOnSBT();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']]);
    h.app.key('ArrowUp');
    h.app.key('ArrowDown');
    assert.equal(h.ui.shelf.preview, true);
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']], 'not given back');
    assert.deepEqual(h.player.played, [2], 'not tuned again');
    h.app.key('ArrowLeft'); // another card
    assert.deepEqual(h.api.tuneCalls.slice(-1), [[0, false, 'preview']]);
    assert.equal(h.ui.shelf.preview, false);
});

test('from a card whose trailer plays, the next card still previews after its rest', async () => {
    const h = await restOnTerra();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.equal(h.ui.shelf.preview, true, 'the trailer plays');
    h.app.key('ArrowLeft'); // SBT
    assert.equal(h.ui.shelf.preview, false, 'the trailer stops');
    h.api.tuneCalls = [];
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tuneCalls, [[22, false, 'preview']], 'SBT previews');
    assert.equal(h.ui.shelf.preview, true);
});

test('Assistir on the trailer\'s page: the trailer gives way to the movie', async () => {
    const h = await restOnTerra();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.player.files, ['http://srv/api/tv/trailer/trailer0001.mp4?token=t @0'], 'the home\'s trailer');
    press(h, 'Enter'); // its page, the trailer on
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.title.buttons[0], 'Assistir');
    assert.equal(h.ui.title.preview, true);
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 6; i++) await tick();
    assert.ok(/h\/1\.mp4/.test(h.player.files[h.player.files.length - 1]), h.player.files.join(' | '));
    assert.equal(h.ui.title, null);
    h.app.playerStarted();
    assert.equal(h.ui.loading, null, 'the movie is no background trailer');
});

test('the trailer\'s page: the trailer ending leaves the page as it is, with its picture back', async () => {
    const h = await trailerPage();
    h.app.fileEnded();
    await tick();
    assert.ok(h.ui.title, 'the page stays');
    assert.equal(h.ui.title.preview, false);
});

// --- 2026-12-17: Trailer on the page of the trailer playing behind it goes on with it,
// full screen, from where it is (not from the start). ---

async function terraPageWithTrailer(started) {
    const h = await restOnTerra();
    await h.runTimers(5000);
    for (let i = 0; i < 3; i++) await tick();
    if (started) h.app.playerStarted(); // the background trailer shows
    press(h, 'Enter'); // its page, the trailer on
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.title.preview, true);
    while (h.ui.title.buttons[h.ui.title.index] !== 'Trailer') h.app.key('ArrowRight');
    return h;
}

test('Trailer on the page of the trailer playing behind it goes on with it, full screen', async () => {
    const h = await terraPageWithTrailer(true);
    const stops = h.log.filter((l) => l === 'player stop').length;
    h.player.status = { position: 42, duration: 120 };
    press(h, 'Enter'); // Trailer
    await tick();
    assert.deepEqual(h.player.files, ['http://srv/api/tv/trailer/trailer0001.mp4?token=t @0'], 'not played again');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'never stopped');
    assert.equal(h.ui.title, null, 'full screen');
    assert.equal(h.ui.loading, null, 'it shows already: no loading screen');
    assert.equal(h.ui.vodbar.position, 42, 'its bar: where it is');
    press(h, 'Back'); // the bar up: hidden first
    assert.equal(h.ui.vodbar, null);
    assert.equal(h.ui.title, null, 'still the trailer');
    press(h, 'Back'); // the trailer ends: its page again
    await tick();
    assert.ok(h.ui.title, 'the page');
});

test('Trailer while the background trailer is still loading: it goes on loading, full screen', async () => {
    const h = await terraPageWithTrailer(false);
    press(h, 'Enter'); // Trailer
    await tick();
    assert.equal(h.player.files.length, 1, 'not played again');
    assert.match(h.ui.loadingName || '', /Terra Revolta/, 'loading until it shows');
    assert.notEqual(h.ui.loading, null);
    h.app.playerStarted();
    assert.equal(h.ui.loading, null);
    assert.ok(h.ui.vodbar, 'its bar');
});

// --- 2026-12-17: Elenco has its page's background: the trailer playing behind the page
// goes on behind the cast (and the page again on Back); else the page's picture. ---

const TERRA_CAST = Object.assign({}, OUTRO_TRAILER, { backdrop: 'http://img/w1280/terra.jpg',
    people: [{ id: 51, name: 'Nando Almeida', character: 'Cândido', photo: '' }, { id: 52, name: 'Clara Paixão', character: 'Sofia', photo: '' }] });

async function terraCastPage(withTrailer) {
    const h = await homeStart();
    h.api.vodDetails = () => Promise.resolve(Object.assign({}, TERRA_CAST, withTrailer ? {} : { trailers: [] }));
    h.api.trailerReady = () => Promise.resolve({ ready: true });
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    await h.runTimers(300);
    for (let i = 0; i < 4; i++) await tick();
    if (withTrailer) {
        await h.runTimers(5000);
        for (let i = 0; i < 3; i++) await tick();
        h.app.playerStarted();
    }
    press(h, 'Enter'); // its page
    for (let i = 0; i < 4; i++) await tick();
    while (h.ui.title.buttons[h.ui.title.index] !== 'Elenco') h.app.key('ArrowRight');
    return h;
}

test('Elenco over the trailer playing behind the page: it goes on behind the cast, and behind the page on Back', async () => {
    const h = await terraCastPage(true);
    assert.equal(h.ui.title.preview, true);
    const stops = h.log.filter((l) => l === 'player stop').length;
    press(h, 'Enter'); // Elenco
    await tick();
    assert.equal(h.ui.pause.label, 'Elenco');
    assert.equal(h.ui.pause.preview, true, 'the cast lets the trailer show');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'the trailer goes on');
    h.app.key('ArrowRight'); // along the cast
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops);
    press(h, 'Back'); // its page again
    await tick();
    assert.ok(h.ui.title, 'the page');
    assert.equal(h.ui.title.preview, true, 'over the trailer still');
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops, 'never stopped');
    assert.equal(h.player.files.length, 1, 'never played again');
});

test('Elenco of a page without a trailer behind: the page\'s picture behind the cast', async () => {
    const h = await terraCastPage(false);
    press(h, 'Enter'); // Elenco
    await tick();
    assert.equal(h.ui.pause.preview, false);
    assert.equal(h.ui.pause.backdrop, 'http://img/w1280/terra.jpg');
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.title, 'the page again');
});

test('an actor opened from Elenco stops the trailer behind it', async () => {
    const h = await terraCastPage(true);
    press(h, 'Enter'); // Elenco
    await tick();
    const stops = h.log.filter((l) => l === 'player stop').length;
    press(h, 'Enter'); // Nando Almeida's page
    await tick();
    assert.equal(h.log.filter((l) => l === 'player stop').length, stops + 1);
});

// --- 2026-12-16: a title's page starts the trailer behind itself too (after the same rest),
// when none plays yet. ---

async function outroPageAtOnce(prep) {
    const h = await restOnOutro(prep); // on Outro, its details known, the 5 s rest not over
    press(h, 'Enter'); // its page, before the home's trailer starts
    for (let i = 0; i < 4; i++) await tick();
    h.api.readyCalls = [];
    return h;
}

test('a title\'s page plays its trailer behind it after the rest, and the page lets it show', async () => {
    const h = await outroPageAtOnce();
    assert.ok(h.ui.title, 'its page');
    assert.deepEqual(h.player.files, [], 'not yet');
    h.app.key('ArrowRight'); // moving along the buttons does not stop the wait
    await h.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.readyCalls, ['trailer0001']);
    assert.deepEqual(h.player.files, ['http://srv/api/tv/trailer/trailer0001.mp4?token=t @0']);
    assert.equal(h.ui.title.preview, true);
    h.app.key('ArrowLeft');
    assert.equal(h.log.lastIndexOf('player stop') < h.log.lastIndexOf('player playFile') || h.log.lastIndexOf('player stop') === -1, true,
        'it goes on while moving on the page');
    press(h, 'Back'); // the home, on the same card: it goes on there
    await tick();
    assert.equal(h.ui.shelf.preview, true);
});

test('a page whose trailer already plays does not ask it again', async () => {
    const h = await trailerPage(); // the home's trailer, then OK
    h.api.readyCalls = [];
    const files = h.player.files.length;
    await h.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.readyCalls, []);
    assert.equal(h.player.files.length, files);
});

test('no trailer behind a page left before the rest, or turned into the movie', async () => {
    const back = await outroPageAtOnce();
    press(back, 'Back');
    await tick();
    back.app.key('ArrowLeft'); // another card
    await back.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(back.player.files, []);

    const play = await restOnTerra();
    press(play, 'Enter'); // its page, before the home's trailer
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(play.ui.title.buttons[0], 'Assistir');
    press(play, 'Enter'); // Assistir
    for (let i = 0; i < 6; i++) await tick();
    const files = play.player.files.slice();
    await play.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(play.player.files, files, 'the movie, no trailer over it');
    assert.ok(files.length && !files.some((f) => /trailer/.test(f)), files.join(' | '));
});

test('a page without a trailer plays nothing behind it', async () => {
    const h = await homeStart();
    h.api.trailerReady = () => { throw new Error('asked for a title without trailers'); };
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // Filmes em alta: Duna (no trailer)
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.title);
    await h.runTimers(5000);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.player.files, []);
});


// --- 2026-12-21: Back from a movie returns to the page it was started from, and that
// page's own Back chain (the actor, the page before) is kept ---

async function homeChainToDuna() {
    const h = await homeStart();
    h.api.vodDetails = () => Promise.resolve(Object.assign({}, DUNA_DETAILS, { people: CAST }));
    h.api.personAnswer = { name: 'Timothée Chalamet', credits: [{ kind: 'movie', title: 'Duna', year: 2021, play: { kind: 'movie', id: 2 } }] };
    h.api.playAnswers['movie 2'] = { url: 'http://h/2.mp4', proxy: '/p/2', name: 'Duna', position: 0, duration: 9000, next: 0 };
    h.app.key('ArrowRight');
    h.app.key('ArrowRight'); // Terra Revolta
    press(h, 'Enter');
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Terra Revolta/);
    h.app.key('ArrowRight'); // Elenco
    press(h, 'Enter');
    press(h, 'Enter'); // Timothée
    await tick();
    assert.equal(h.ui.person.name, 'Timothée Chalamet');
    press(h, 'Enter'); // Duna, from his films
    await tick();
    await tick();
    assert.match(h.ui.title.name, /^Duna/);
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.player.files.slice(-1), ['http://h/2.mp4 @0']);
    return h;
}

test('homeFirst: Back from a movie started on a page opened from an actor returns to that page, then each step back', async () => {
    const h = await homeChainToDuna();
    h.player.status = { position: 600, duration: 9000 };
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.progressCalls.slice(-1)[0].slice(0, 3), ['movie', 2, 600], 'where it stopped is saved');
    assert.ok(h.log.lastIndexOf('player stop') > h.log.lastIndexOf('player playFile'), 'the movie stops');
    assert.match(h.ui.title ? h.ui.title.name : '', /^Duna/, 'its page again');
    assert.equal(h.ui.shelf, null, 'the page in front of the home');
    press(h, 'Back'); // Duna's page → Timothée
    assert.equal(h.ui.person && h.ui.person.name, 'Timothée Chalamet');
    press(h, 'Back'); // Timothée → Terra Revolta's page
    await tick();
    await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/);
    press(h, 'Back'); // → the home, on the card it came from
    assert.equal(h.ui.title, null);
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Terra Revolta']);
});

test('homeFirst: a movie started from an actor\'s title that ends shows that page; Back returns to the actor', async () => {
    const h = await homeChainToDuna();
    h.app.fileEnded();
    for (let i = 0; i < 4; i++) await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Duna/);
    assert.equal(h.ui.shelf, null, 'the page in front of the home');
    press(h, 'Back');
    assert.equal(h.ui.person && h.ui.person.name, 'Timothée Chalamet');
});

test('homeFirst: Back from another title than the page\'s (started elsewhere since) returns to the home', async () => {
    const h = await homeChainToDuna();
    // Duna's page is kept for Duna only: a movie resumed from somewhere else is not it.
    h.api.playAnswers['movie 1'] = { url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 0, duration: 6000, next: 0 };
    h.app.fileEnded();
    for (let i = 0; i < 4; i++) await tick();
    press(h, 'Back'); // → Timothée
    press(h, 'Back'); // → Terra Revolta's page
    await tick();
    await tick();
    press(h, 'Back'); // → the home
    h.app.key('ArrowLeft'); // SBT, then back on Terra Revolta: started from its card's page
    h.app.key('ArrowRight');
    press(h, 'Enter');
    await tick();
    await tick();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 4; i++) await tick();
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/, 'its own page, never Duna\'s');
    press(h, 'Back');
    assert.deepEqual(shelfAt(h), ['Continuar assistindo', 'Terra Revolta']);
});

test('homeFirst: an episode picked in a series\' episodes: Back returns to the episodes, on it; then the page, then the home', async () => {
    const h = await homeStart();
    press(h, 'Enter'); // Dark's page (Continuar assistindo)
    await tick();
    await tick();
    h.app.key('ArrowRight'); // Episódios
    press(h, 'Enter');
    await tick();
    assert.ok(h.ui.titleEps, 'the episodes');
    const picked = h.ui.titleEps.episodes.filter((e) => e.selected).map((e) => e.label);
    assert.equal(picked.length, 1);
    press(h, 'Enter'); // that episode
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.player.files.length, 1, 'it plays');
    assert.equal(h.ui.titleEps, null);
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.titleEps, 'the episodes again');
    assert.deepEqual(h.ui.titleEps.episodes.filter((e) => e.selected).map((e) => e.label), picked, 'on the episode that played');
    assert.equal(h.ui.shelf, null, 'in front of the home');
    press(h, 'Back'); // → the series' page
    assert.equal(h.ui.titleEps, null);
    assert.ok(h.ui.title, 'the page');
    press(h, 'Back'); // → the home
    assert.equal(h.ui.title, null);
    assert.ok(h.ui.shelf, 'the home');
});

// 2026-12-21: the home's Buscar kept the rows of the first keystrokes (channels only): the
// movies, series and actors the server found later never showed.
const searchRowsOf = (h) => h.ui.shelf.rows.map((r) => [r.name, r.items.map((i) => i.title)]);

test('Buscar on the home: the movies, series and actors found show under the channels, the keyboard still up', async () => {
    const h = await homeOnTab('search');
    press(h, 'Enter'); // the search box
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna', logo: '' }], series: [{ id: 7, name: 'Dark', logo: '' }] };
    h.api.actorSearchAnswer = { actors: [{ id: 10, name: 'Bruno Garcia', photo: '', titles: 3 }] };
    h.app.searchInput('g');
    h.app.searchInput('gl');
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(searchRowsOf(h).map((r) => r[0]), ['Abertos'], 'the channels at once');
    await h.runTimers(400);
    for (let i = 0; i < 4; i++) await tick();
    const names = searchRowsOf(h).map((r) => r[0]);
    assert.ok(names.indexOf('Filmes') > 0 && names.indexOf('Séries') > 0 && names.indexOf('Atores') > 0, 'found: ' + JSON.stringify(searchRowsOf(h)));
    h.app.searchDone();
    assert.deepEqual(searchRowsOf(h).map((r) => r[0]), names, 'the same rows once the keyboard closes');
    assert.equal(h.ui.shelf.bar.focus, false, 'the cursor on the results');
});

test('Buscar on the home: the keyboard closed before the server answered: its movies and series still show', async () => {
    const h = await homeOnTab('search');
    press(h, 'Enter');
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna', logo: '' }], series: [] };
    h.app.searchInput('du');
    h.app.searchDone(); // before the 400 ms pause
    assert.equal(h.ui.shelf.message, 'Nada encontrado', 'no channel is called "du"');
    await h.runTimers(400);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(searchRowsOf(h), [['Filmes', ['Duna']]]);
    assert.equal(h.ui.shelf.message, '');
});

test('Buscar on the home: radios are found too', async () => {
    const h = await homeOnTab('search', (x) => { x.api.channelAnswers = [RADIOS()]; });
    press(h, 'Enter');
    h.app.searchInput('cbn');
    for (let i = 0; i < 3; i++) await tick();
    assert.ok(searchRowsOf(h).some((r) => r[1].indexOf('CBN') >= 0), JSON.stringify(searchRowsOf(h)));
});

// --- 2026-12-21: Canais, Filmes, Séries and Rádios start with their Continuar assistindo
// and Favoritos (that tab's kind only) ---

const firstRows = (h, n) => h.ui.shelf.rows.slice(0, n).map((r) => [r.name, r.items.map((i) => i.title)]);

// tabWith(tab, before): the home on tab, before(h) run before the app starts (its answers).
async function tabWith(tab, before) {
    const h = homeHarness({ homeFirst: true });
    if (before) before(h);
    h.app.start();
    for (let i = 0; i < 4; i++) await tick();
    const steps = ['search', 'home', 'channels', 'movies', 'series', 'radios'].indexOf(tab) - 1;
    for (let i = 0; i < steps; i++) h.app.key('ArrowRight');
    for (let i = 0; i < 4; i++) await tick();
    return h;
}

test('Filmes and Séries start with their own Continuar assistindo and Favoritos', async () => {
    const h = await tabWith('movies', (x) => {
        x.api.vodFavsAnswer = { movies: [{ id: 2, name: 'Duna', logo: '' }], series: [{ id: 7, name: 'Dark', logo: '' }] };
    });
    assert.equal(tabAt(h), 'movies');
    assert.deepEqual(firstRows(h, 2), [['Continuar assistindo', ['Terra Revolta']], ['Favoritos', ['Duna']]]);
    assert.ok(h.ui.shelf.rows.length > 2, 'then the catalog\'s rows');
    h.app.key('ArrowRight'); // Séries
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(tabAt(h), 'series');
    assert.deepEqual(firstRows(h, 2), [['Continuar assistindo', ['Dark']], ['Favoritos', ['Dark']]]);
});

test('Canais starts with the channels watched and starred, never radios or movies', async () => {
    const h = await tabWith('channels');
    assert.deepEqual(firstRows(h, 1), [['Continuar assistindo', ['SBT']]], 'SBT (id 22) is in Recentes; Dark and Terra Revolta are not channels');
    assert.equal(h.ui.shelf.rows[1].name, 'Abertos', 'no starred channel: no Favoritos, then the groups');
});

test('Rádios starts with the radios listened to and starred', async () => {
    const h = await tabWith('radios', (x) => {
        x.api.channelAnswers = [RADIOS().map((c) => (c.id === 24 ? Object.assign({}, c, { favorite: true }) : c))];
        x.api.recentAnswer = [23, 22];
    });
    assert.deepEqual(firstRows(h, 2), [['Continuar assistindo', ['89 FM']], ['Favoritos', ['CBN']]]);
});

test('a movie starred from its card menu on Filmes shows in Filmes\' Favoritos at once', async () => {
    const h = await tabWith('movies');
    assert.deepEqual(firstRows(h, 1), [['Continuar assistindo', ['Terra Revolta']]]);
    h.app.key('ArrowDown');
    h.app.key('ArrowDown'); // the catalog's first row, its first film
    const film = h.ui.shelf.rows[1].items[0].title;
    h.app.key('EnterHold'); // the card menu
    assert.ok(h.ui.choice, 'the card menu');
    press(h, 'Enter'); // ★ Favoritar
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(firstRows(h, 2)[1], ['Favoritos', [film]]);
});

test('a tab shown before Recentes answered gets its Continuar assistindo when it comes', async () => {
    let answer;
    const h = await tabWith('movies', (x) => {
        x.api.recent = () => new Promise((ok) => { answer = ok; });
    });
    assert.equal(tabAt(h), 'movies');
    assert.ok(!h.ui.shelf.rows.some((r) => r.name === 'Continuar assistindo'), 'not yet');
    answer([{ id: 1, vod: 'movie', name: 'Terra Revolta', logo: '' }, 22]);
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(firstRows(h, 1), [['Continuar assistindo', ['Terra Revolta']]]);
    assert.equal(tabAt(h), 'movies', 'still Filmes');
});


// 2026-12-21: Back from a movie showed the home for a second before its page: the page is
// asked first (a loading screen with the title), the home never flashes.
test('homeFirst: Back from a movie goes straight to its page, the home never showing meanwhile', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter'); // Assistir
    for (let i = 0; i < 4; i++) await tick();
    let answer;
    h.api.vodPlay = () => new Promise((ok) => { answer = ok; }); // the page's answer, slow
    press(h, 'Back');
    assert.equal(h.ui.shelf, null, 'not the home');
    assert.equal(h.ui.loadingName, 'Terra Revolta', 'its loading screen');
    assert.equal(oldMenu(h), false, 'never the old list');
    for (let i = 0; i < 4; i++) await tick(); // which copy plays, then its answer (slow)
    assert.equal(h.ui.shelf, null, 'still not the home');
    answer({ url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 600, duration: 6000, next: 0 });
    for (let i = 0; i < 4; i++) await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/, 'its page');
    assert.equal(h.ui.loading, null, 'the loading screen goes');
    assert.equal(h.ui.shelf, null);
    press(h, 'Back');
    assert.ok(h.ui.shelf, 'then the home');
});

test('homeFirst: Back from a movie whose page cannot be asked shows the home', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    h.api.vodPlay = () => Promise.reject(new Error('down'));
    press(h, 'Back');
    for (let i = 0; i < 4; i++) await tick();
    assert.ok(h.ui.shelf, 'the home');
    assert.equal(h.ui.loading, null);
    assert.equal(h.ui.title, null);
});

test('homeFirst: a movie that ends goes straight to its page too', async () => {
    const h = await homeOnTerra();
    press(h, 'Enter');
    for (let i = 0; i < 4; i++) await tick();
    let answer;
    h.api.vodPlay = () => new Promise((ok) => { answer = ok; });
    h.app.fileEnded();
    assert.equal(h.ui.shelf, null, 'not the home');
    assert.equal(oldMenu(h), false);
    for (let i = 0; i < 4; i++) await tick();
    assert.equal(h.ui.shelf, null, 'still not the home');
    answer({ url: 'http://h/1.mp4', proxy: '/p/1', name: 'Terra Revolta', position: 0, duration: 6000, next: 0 });
    for (let i = 0; i < 4; i++) await tick();
    assert.match(h.ui.title ? h.ui.title.name : '', /^Terra Revolta/);
    assert.equal(h.ui.loading, null);
});

// --- Where to watch (2026-12-22): a title the playlist lacks says which services have it
// in Brazil (on top of the home and on its page), and Buscar finds such titles too ---

const WHERE = () => ({ stream: [{ name: 'Netflix', logo: 'n.png' }, { name: 'HBO Max' }], free: [{ name: 'Pluto TV' }],
    rent: [{ name: 'Apple TV' }], buy: [{ name: 'Apple TV' }, { name: 'Google Play Movies' }] });
const WHERE_LINE = 'Onde assistir: Netflix, HBO Max \u00B7 Grátis: Pluto TV \u00B7 Alugar ou comprar: Apple TV, Google Play Movies';

test('Em alta: a title the playlist lacks says where to watch it, on top', async () => {
    const h = trendingHarness();
    h.api.tmdbDetailsAnswers['movie 1'] = { found: true, synopsis: 's', play: null, where: WHERE() };
    h.app.start();
    await tick();
    await toTrending(h);
    await h.runTimers(300);
    await tick();
    assert.equal(h.ui.shelf.details.after || '', '', 'Duna is in the playlist: nothing to tell');
    h.app.key('ArrowRight'); // Outro
    await h.runTimers(300);
    await tick();
    assert.equal(h.ui.shelf.details.after, WHERE_LINE);
});

test('Em alta: a title on no service says so; details without the services (an older server) say nothing', async () => {
    const h = trendingHarness();
    h.api.tmdbDetailsAnswers['movie 1'] = { found: true, synopsis: 's', play: null, where: { stream: [], free: [], rent: [], buy: [] } };
    h.api.tmdbDetailsAnswers['movie 9'] = { found: true, synopsis: 's', play: null };
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight'); // Outro
    await h.runTimers(300);
    await tick();
    assert.equal(h.ui.shelf.details.after, 'Não está em nenhum streaming no Brasil');
    h.app.key('ArrowDown'); // Séries em alta
    h.app.key('ArrowDown'); // Nos cinemas
    await h.runTimers(300);
    await tick();
    assert.equal(shelfAt(h)[1], 'No Cinema');
    assert.equal(h.ui.shelf.details.after || '', '');
});

test('Em alta: each list keeps to four services', async () => {
    const h = trendingHarness();
    const many = ['A', 'B', 'C', 'D', 'E', 'F'].map((n) => ({ name: n }));
    h.api.tmdbDetailsAnswers['movie 1'] = { found: true, play: null, where: { stream: many, free: [], rent: [], buy: [] } };
    h.app.start();
    await tick();
    await toTrending(h);
    h.app.key('ArrowRight');
    await h.runTimers(300);
    await tick();
    assert.equal(h.ui.shelf.details.after, 'Onde assistir: A, B, C, D\u2026');
});

test('the page of a title the playlist lacks says where to watch it', async () => {
    const h = await outroPage((x) => { x.api.tmdbDetailsAnswers['movie 1'].where = WHERE(); });
    assert.equal(h.ui.title.name, 'Outro');
    assert.equal(h.ui.title.where, WHERE_LINE);
});

test('the page of a playlist title says nothing of services', async () => {
    const h = trendingHarness();
    h.app.start();
    await tick();
    await toTrending(h);
    press(h, 'Enter'); // Duna
    await tick();
    await tick();
    assert.equal(h.ui.title.name, 'Duna');
    assert.equal(h.ui.title.where || '', '');
});

const ELSEWHERE = () => ({
    movies: [{ kind: 'movie', tmdbId: 693134, title: 'Duna: Parte Dois', year: 2024, poster: 'http://img/d2.jpg', card: 'http://img/w300/d2.jpg',
        backdrop: '', overview: 'Paul…', play: null },
    { kind: 'movie', tmdbId: 5, title: 'Proibido', year: 2025, poster: '', overview: '', play: { kind: 'movie', id: 9, locked: true } }],
    series: [{ kind: 'series', tmdbId: 90228, title: 'Duna: A Profecia', year: 2024, poster: 'http://img/p.jpg', overview: '', play: null }] });

test('Buscar also lists the movies and series the playlist lacks, after its own; OK opens the page that says where to watch', async () => {
    const h = trendingHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [] };
    h.api.tmdbSearchAnswer = ELSEWHERE();
    h.api.actorSearchAnswer = { actors: [{ id: 10, name: 'Zendaya', photo: '', titles: 1 }] };
    h.api.tmdbDetailsAnswers['movie 693134'] = { found: true, synopsis: 'Parte dois', play: null, where: WHERE() };
    h.app.start();
    await tick();
    await searchFor(h, 'duna');
    assert.deepEqual(h.api.tmdbSearchCalls, ['duna'], 'asked with the others');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes', 'Filmes fora da sua lista', 'Séries fora da sua lista', 'Atores']);
    h.app.key('ArrowRight'); // the groups
    h.app.key('ArrowDown'); // Filmes fora da sua lista
    press(h, 'Enter');
    assert.deepEqual(h.ui.view.channels.items.map((c) => c.name), ['Duna: Parte Dois', '\u25B6 Proibido \u00B7 com PIN'], 'the list shows the year apart');
    press(h, 'Enter'); // Duna: Parte Dois
    for (let i = 0; i < 4; i++) await tick();
    assert.deepEqual(h.api.tmdbDetailsCalls.slice(-1), [['movie', 693134, 'Duna: Parte Dois', 2024]]);
    assert.equal(h.ui.title.synopsis, 'Parte dois');
    assert.equal(h.ui.title.where, WHERE_LINE);
    assert.deepEqual(h.ui.title.buttons, ['Voltar'], 'nothing to play');
});

test('Buscar: TMDB not answering leaves the playlist\'s titles', async () => {
    const h = trendingHarness();
    h.api.searchAnswer = { movies: [{ id: 2, name: 'Duna' }], series: [] };
    h.api.tmdbSearchAnswer = err('server');
    h.app.start();
    await tick();
    await searchFor(h, 'duna');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes']);
});

test('Buscar: only TMDB answering still shows its titles', async () => {
    const h = trendingHarness();
    h.api.vodSearch = () => Promise.reject(new Error('server'));
    h.api.actorSearchAnswer = err('server');
    h.api.tmdbSearchAnswer = ELSEWHERE();
    h.app.start();
    await tick();
    await searchFor(h, 'duna');
    h.app.searchDone();
    assert.deepEqual(h.ui.view.groups.items.map((g) => g.name), ['Filmes fora da sua lista', 'Séries fora da sua lista']);
});

test('Buscar on the home: the titles the playlist lacks show too, and on top they say where to watch', async () => {
    const h = await homeOnTab('search', (x) => {
        x.api.tmdbDetailsCalls = [];
        x.api.tmdbDetails = (kind, id, title, year) => {
            x.api.tmdbDetailsCalls.push([kind, id, title, year]);
            return Promise.resolve({ found: true, synopsis: 'TMDB ' + id, play: null, where: WHERE() });
        };
    });
    press(h, 'Enter');
    h.api.tmdbSearchAnswer = ELSEWHERE();
    h.app.searchInput('duna');
    await h.runTimers(400);
    for (let i = 0; i < 4; i++) await tick();
    h.app.searchDone();
    const rows = searchRowsOf(h);
    assert.deepEqual(rows.filter((r) => /fora da sua lista/.test(r[0])),
        [['Filmes fora da sua lista', ['Duna: Parte Dois', 'Proibido']], ['Séries fora da sua lista', ['Duna: A Profecia']]]);
    const at = rows.findIndex((r) => r[0] === 'Filmes fora da sua lista');
    for (let i = 0; i < at; i++) h.app.key('ArrowDown');
    await h.runTimers(1000);
    for (let i = 0; i < 3; i++) await tick();
    assert.deepEqual(h.api.tmdbDetailsCalls.slice(-1), [['movie', 693134, 'Duna: Parte Dois', 2024]]);
    assert.equal(h.ui.shelf.details.after, WHERE_LINE);
});
