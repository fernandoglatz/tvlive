'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['i18n.js', 'home.js']);
const Home = W.TvLive.Home;
const t = W.TvLive.I18n.create('pt');

const CHANNELS = { 11: { id: 11, number: 1, name: 'Globo', logo: 'http://l/globo' }, 12: { id: 12, number: 2, name: 'SBT', logo: '' } };
const byId = (id) => CHANNELS[id] || null;

const TRENDING = [{ name: 'Filmes em alta', items: [{ id: 2, vod: 'movie', title: 'Duna', logo: 'http://p/duna', card: 'http://c/duna',
    backdrop: 'http://b/duna', tmdb: 438631, play: { kind: 'movie', id: 2 }, number: 4000000 }] }];

function data(over) {
    return Object.assign({
        recent: [{ id: 7, vod: 'series', name: 'Dark', logo: 'http://p/dark', progress: 0.3 }, 11, { id: 99 }, { id: 1, vod: 'movie', name: 'Terra', logo: '' }],
        channel: byId,
        favorites: { channels: [CHANNELS[12]], movies: [{ id: 2, name: 'Duna', logo: 'http://p/duna', progress: 0.5 }], series: [{ id: 7, name: 'Dark', logo: '' }] },
        news: { channels: [], movies: [{ id: 3, name: 'Velho', added: 10 }, { id: 4, name: 'Novo', logo: 'http://p/novo', added: 20 }],
            series: [{ id: 8, name: 'Lost', added: 15, newEpisodes: 2, latest: { season: 2, episode: 5 } }] },
        trending: TRENDING
    }, over || {});
}

test('Início: Continuar assistindo, Favoritos, Novidades, then the trending rows; empty rows left out', () => {
    const rows = plain(Home.homeRows(data(), t));
    assert.deepEqual(rows.map((r) => [r.id, r.name]), [['continue', 'Continuar assistindo'], ['favorites', 'Favoritos'], ['news', 'Novidades'],
        ['trending-0', 'Filmes em alta']]);
    const none = plain(Home.homeRows(data({ recent: [], favorites: { channels: [], movies: [], series: [] }, news: null }), t));
    assert.deepEqual(none.map((r) => r.id), ['trending-0']);
});

test('Continuar assistindo: channels by their logo, movies and series by their poster with progress; unknown channels left out', () => {
    const items = plain(Home.homeRows(data(), t))[0].items;
    assert.deepEqual(items.map((c) => [c.title, c.shape, c.vod || 'channel', c.logo, c.progress || 0]), [
        ['Dark', 'tall', 'series', 'http://p/dark', 0.3], ['Globo', 'logo', 'channel', 'http://l/globo', 0], ['Terra', 'tall', 'movie', '', 0]]);
    assert.equal(items[1].number, 1, 'a channel card knows its number (to play it)');
    assert.equal(items[1].channel, true);
});

test('Favoritos: channels first, then movies, then series', () => {
    const items = plain(Home.homeRows(data(), t))[1].items;
    assert.deepEqual(items.map((c) => [c.title, c.vod || 'channel']), [['SBT', 'channel'], ['Duna', 'movie'], ['Dark', 'series']]);
});

test('Novidades: newest first; a series says what is new', () => {
    const items = plain(Home.homeRows(data(), t))[2].items;
    assert.deepEqual(items.map((c) => [c.title, c.sub || '']), [['Novo', ''], ['Lost', 'Novos episódios · T2 E5'], ['Velho', '']]);
});

test('the trending rows keep every field of their cards, as wide cards', () => {
    const card = plain(Home.homeRows(data(), t))[3].items[0];
    assert.equal(card.shape, 'wide');
    assert.equal(card.tmdb, 438631);
    assert.deepEqual(card.play, { kind: 'movie', id: 2 });
    assert.equal(card.backdrop, 'http://b/duna');
});

function state(rows) {
    return { rows, r: 0, cols: rows.map(() => 0), starts: rows.map(() => 0), top: 0, bar: false, tab: 'home' };
}

const ROWS = [{ id: 'a', items: [1, 2, 3].map((i) => ({ title: 'a' + i })) }, { id: 'b', items: [1, 2].map((i) => ({ title: 'b' + i })) }];

test('↑ on the first row goes to the bar; ←/→ there change tab; ↓ returns to the row it left', () => {
    const s = state(ROWS);
    assert.equal(Home.move(s, 'ArrowRight'), 'moved');
    assert.equal(Home.move(s, 'ArrowUp'), 'bar');
    assert.equal(s.bar, true);
    assert.equal(Home.move(s, 'ArrowRight'), 'tab');
    assert.equal(s.tab, 'channels');
    assert.equal(Home.move(s, 'ArrowLeft'), 'tab');
    assert.equal(Home.move(s, 'ArrowLeft'), 'tab');
    assert.equal(s.tab, 'search');
    assert.equal(Home.move(s, 'ArrowLeft'), 'none', 'the first tab: stays');
    assert.equal(Home.move(s, 'ArrowDown'), 'moved');
    assert.equal(s.bar, false);
    assert.deepEqual([s.r, s.cols[0]], [0, 1], 'back on the card it left');
});

test('each row keeps its place; the cursor\'s row is the top; the last row stays', () => {
    const s = state(ROWS);
    Home.move(s, 'ArrowRight');
    Home.move(s, 'ArrowRight');
    Home.move(s, 'ArrowRight');
    assert.equal(s.cols[0], 2, 'the row\'s end: stays');
    Home.move(s, 'ArrowDown');
    assert.deepEqual([s.r, s.cols[1]], [1, 0]);
    assert.equal(Home.move(s, 'ArrowDown'), 'none');
    Home.move(s, 'ArrowUp');
    assert.deepEqual([s.r, s.cols[0]], [0, 2]);
});

test('the view: every row named, but only the cards near what shows are drawn (Filmes has ~20k)', () => {
    const many = [];
    for (let i = 0; i < 20000; i++) many.push({ title: 'f' + i, logo: 'http://p/' + i, shape: 'tall' });
    const far = [];
    for (let i = 0; i < 50; i++) far.push({ id: 'r' + i, name: 'R' + i, items: [{ title: 'x', shape: 'tall' }] });
    const s = state([{ id: 'x', name: 'X', items: many }, { id: 'y', name: 'Y', items: [{ title: 'y', card: 'http://c/y', shape: 'wide' }] }].concat(far));
    let v = plain(Home.view(s, 5));
    assert.equal(v.rows.length, 52, 'every row');
    assert.equal(v.top, 0);
    assert.deepEqual([v.rows[0].start, v.rows[0].first, v.rows[0].items.length], [0, 0, 7], '5 on screen and 2 more');
    assert.deepEqual([v.rows[0].items[0].image, v.rows[0].items[0].shape, v.rows[0].items[0].selected], ['http://p/0', 'tall', true]);
    assert.equal(v.rows[1].items[0].image, 'http://c/y', 'a wide card: its backdrop');
    assert.equal(v.rows[10].items.length, 0, 'a row far below: no cards drawn');
    for (let i = 0; i < 100; i++) Home.move(s, 'ArrowRight');
    v = plain(Home.view(s, 5));
    assert.deepEqual([v.rows[0].start, v.rows[0].first, v.rows[0].items.length], [99, 97, 9], 'the window follows the cursor');
    assert.equal(v.rows[0].items.find((i) => i.selected).title, 'f100');
    for (let i = 0; i < 20000; i++) Home.move(s, 'ArrowRight');
    v = plain(Home.view(s, 5));
    assert.equal(v.rows[0].start, 19995, 'the row\'s end: no gap after it');
    Home.move(s, 'ArrowDown');
    v = plain(Home.view(s, 5));
    assert.equal(v.top, 1);
    assert.equal(v.rows[0].items.length > 0, true, 'the row above still drawn (it slides away)');
});

test('the view decorates only the cards it draws', () => {
    const many = [];
    for (let i = 0; i < 1000; i++) many.push({ title: 'c' + i, channel: true, shape: 'logo' });
    const s = state([{ id: 'x', name: 'X', items: many }]);
    let n = 0;
    Home.view(s, 5, (card) => { n++; card.sub = 'now'; });
    assert.equal(n, 7);
});

test('every tab is a screen now', () => {
    for (const tab of Home.TABS) assert.equal(!!Home.BUILT[tab], true, tab);
});

test('listRows: the list\'s rows grouped by their group, in order, as cards keeping every field', () => {
    const rows = plain(Home.listRows([
        { id: 21, number: 1, name: 'Globo', group: 'Abertos', logo: 'http://l/g', favorite: true },
        { id: 22, number: 2, name: 'SBT', group: 'Abertos' },
        { id: 30, number: 3, name: 'ESPN', group: 'Esportes' },
        { id: 23, number: 4, name: 'Band', group: 'Abertos' }], 'logo'));
    assert.deepEqual(rows.map((r) => [r.id, r.name, r.items.map((c) => c.title)]),
        [['g:Abertos', 'Abertos', ['Globo', 'SBT']], ['g:Esportes', 'Esportes', ['ESPN']], ['g:Abertos~2', 'Abertos', ['Band']]]);
    const globo = rows[0].items[0];
    assert.deepEqual([globo.shape, globo.channel, globo.number, globo.favorite, globo.logo], ['logo', true, 1, true, 'http://l/g']);
});

test('listRows: titles are tall cards with their own kind; actors round; a group-less list one row', () => {
    const titles = plain(Home.listRows([{ id: 1, name: 'Duna', vod: 'movie', group: 'Ação', progress: 0.2 }], 'tall'));
    assert.deepEqual([titles[0].items[0].shape, titles[0].items[0].vod, titles[0].items[0].channel], ['tall', 'movie', undefined]);
    const actors = plain(Home.listRows([{ id: 7, name: 'Zendaya', actor: true, group: 'Z', logo: 'http://p/z' }], 'round'));
    assert.equal(actors[0].items[0].shape, 'round');
    const flat = plain(Home.listRows([{ id: 1, name: 'A' }, { id: 2, name: 'B' }], 'logo', 'Outras TVs'));
    assert.deepEqual(flat.map((r) => [r.name, r.items.length]), [['Outras TVs', 2]]);
});

function detector(holdable) {
    const fired = [];
    const timers = [];
    const clock = { t: 0 };
    const d = Home.holdKeys(() => holdable, (k) => fired.push(k), () => clock.t, (fn, ms) => timers.push({ fn, at: clock.t + ms }));
    const run = (t) => { clock.t = t; timers.filter((x) => x.at <= t && !x.done).forEach((x) => { x.done = true; x.fn(); }); };
    return { d, fired, clock, run };
}

test('holdKeys: a short OK acts when it is let go', () => {
    const x = detector(true);
    assert.equal(x.d.down('Enter'), true, 'kept until let go');
    assert.deepEqual(x.fired, []);
    x.clock.t = 120;
    assert.equal(x.d.up('Enter'), true);
    assert.deepEqual(x.fired, ['Enter']);
});

test('holdKeys: OK held 0.6 s is a hold, once; letting go does not also press it', () => {
    const x = detector(true);
    x.d.down('Enter');
    x.clock.t = 450;
    x.d.down('Enter'); // the TV repeats the key while it is held
    assert.deepEqual(x.fired, []);
    x.clock.t = 650;
    x.d.down('Enter');
    x.clock.t = 700;
    x.d.down('Enter');
    x.d.up('Enter');
    assert.deepEqual(x.fired, ['EnterHold']);
});

test('holdKeys: a TV that never says the key was let go still gets its OK', () => {
    const x = detector(true);
    x.d.down('Enter');
    x.run(900);
    assert.deepEqual(x.fired, ['Enter']);
    x.d.up('Enter');
    assert.deepEqual(x.fired, ['Enter'], 'once');
});

test('holdKeys: where a hold means nothing, OK goes through at once', () => {
    const x = detector(false);
    assert.equal(x.d.down('Enter'), false);
    assert.equal(x.d.up('Enter'), false);
    assert.equal(x.d.down('ArrowUp'), false);
    assert.deepEqual(x.fired, []);
});

// 2026-12-14 review: after a lost key-up the next OKs must still work (they were all eaten).
test('holdKeys: after a lost key-up, the next OK is a press again', () => {
    const x = detector(true);
    x.d.down('Enter');
    x.run(900); // no repeat, no key-up: the OK goes through
    x.clock.t = 2000;
    assert.equal(x.d.down('Enter'), true);
    x.clock.t = 2100;
    x.d.up('Enter');
    assert.deepEqual(x.fired, ['Enter', 'Enter']);
    const y = detector(false);
    assert.equal(y.d.down('Enter'), false, 'not holdable: OK goes straight through');
});

// 2026-12-14: "Canais | ESPN" on the TV: the playlist's prefix said nothing.
test('listRows: a group named "Canais | ESPN" is the row "ESPN" (the playlist\'s prefix left out)', () => {
    const rows = plain(Home.listRows([{ id: 1, name: 'ESPN', group: 'Canais | ESPN' }, { id: 2, name: 'N', group: 'Canais | Jogos & Eventos' },
        { id: 3, name: 'X', group: 'Abertos' }], 'logo'));
    assert.deepEqual(rows.map((r) => r.name), ['ESPN', 'Jogos & Eventos', 'Abertos']);
    assert.deepEqual(rows.map((r) => r.id), ['g:Canais | ESPN', 'g:Canais | Jogos & Eventos', 'g:Abertos'], 'kept whole as the row\'s id');
});

// 2026-12-14: the Samsungs do not repeat OK while it is held: a release after 0.6 s (before
// the lost-key-up net at 0.9 s) is a hold too.
test('holdKeys: OK let go after 0.6 s without repeats is a hold (no key repeat on some TVs)', () => {
    const x = detector(true);
    x.d.down('Enter');
    x.clock.t = 700;
    assert.equal(x.d.up('Enter'), true);
    assert.deepEqual(x.fired, ['EnterHold']);
    const y = detector(true);
    y.d.down('Enter');
    y.clock.t = 500;
    y.d.up('Enter');
    assert.deepEqual(y.fired, ['Enter'], 'shorter: a press');
});

// 2026-12-21: Canais, Filmes, Séries and Rádios open on their own Continuar assistindo and
// Favoritos (the user's request), each with that tab's kind only.
test('a tab\'s Continuar assistindo and Favoritos: only its kind; empty rows left out', () => {
    const radio = { id: 13, number: 3, name: '89 FM', logo: '', radio: true };
    const all = Object.assign({}, CHANNELS, { 13: radio });
    const d = data({ recent: [{ id: 7, vod: 'series', name: 'Dark' }, 11, 13, { id: 1, vod: 'movie', name: 'Terra' }, 99],
        channel: (id) => all[id] || null,
        favorites: { channels: [CHANNELS[12], radio], movies: [{ id: 2, name: 'Duna' }], series: [] } });
    const rows = (kind) => plain(Home.kindRows(d, kind, t)).map((r) => [r.id, r.name, r.items.map((i) => i.title)]);
    const tv = (c) => !c.radio;
    assert.deepEqual(rows({ keep: tv }), [['continue', 'Continuar assistindo', ['Globo']], ['favorites', 'Favoritos', ['SBT']]]);
    assert.deepEqual(rows({ keep: (c) => !!c.radio }), [['continue', 'Continuar assistindo', ['89 FM']], ['favorites', 'Favoritos', ['89 FM']]]);
    assert.deepEqual(rows({ vod: 'movie' }), [['continue', 'Continuar assistindo', ['Terra']], ['favorites', 'Favoritos', ['Duna']]]);
    assert.deepEqual(rows({ vod: 'series' }), [['continue', 'Continuar assistindo', ['Dark']]], 'no starred series: no Favoritos');
    const shapes = plain(Home.kindRows(d, { vod: 'movie' }, t))[0].items.map((i) => [i.vod, i.shape]);
    assert.deepEqual(shapes, [['movie', 'tall']]);
    assert.deepEqual(plain(Home.kindRows(data({ recent: [], favorites: {} }), { vod: 'movie' }, t)), [], 'nothing: no rows');
});
