'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['i18n.js', 'vod.js']);
const Vod = W.TvLive.Vod;
const t = W.TvLive.I18n.create('pt');

test('catalog rows: one per title per category, numbered in order, with progress', () => {
    const items = plain(Vod.items({
        categories: [{ name: 'Drama', ids: [2, 1] }, { name: 'Nacionais', ids: [1, 9] }],
        titles: [{ id: 1, name: 'Terra Revolta', logo: 'http://l/1', progress: 0.25 }, { id: 2, name: 'Duna' }]
    }, 'movie'));
    assert.deepEqual(items.map((i) => [i.number, i.id, i.name, i.group]), [
        [1, 2, 'Duna', 'Drama'], [2, 1, 'Terra Revolta', 'Drama'], [3, 1, 'Terra Revolta', 'Nacionais']
    ], 'a title in two categories is in both; an id with no title is skipped');
    assert.deepEqual([items[1].vod, items[1].progress, items[1].logo], ['movie', 0.25, 'http://l/1']);
    assert.deepEqual(plain(Vod.items(null, 'movie')), []);
});

test('episode rows: grouped by season (specials last), named, with progress', () => {
    const items = plain(Vod.episodeItems({
        id: 7, name: 'Dark',
        seasons: [
            { season: 0, episodes: [{ id: 30, episode: 1 }] },
            { season: 1, episodes: [{ id: 31, episode: 1, name: 'Segredos', progress: 1, duration: '00:37:00' }, { id: 32, episode: 2, progress: 0.4, duration: '01:05:30' }] },
            { season: 2, episodes: [{ id: 33, episode: 1 }] }
        ]
    }, t));
    assert.deepEqual(items.map((i) => [i.number, i.id, i.name, i.group, i.vod]), [
        [1, 31, 'Episódio 1 · Segredos · 37 min', 'Temporada 1', 'episode'],
        [2, 32, 'Episódio 2 · 1h05', 'Temporada 1', 'episode'],
        [3, 33, 'Episódio 1', 'Temporada 2', 'episode'],
        [4, 30, 'Episódio 1', 'Especiais', 'episode']
    ]);
    assert.equal(items[1].progress, 0.4);
    assert.deepEqual(items.map((i) => [i.season, i.episode]), [[1, 1], [1, 2], [2, 1], [0, 1]], 'each row knows its season and number');
});

test('where an episode list opens: on the one being watched, else the next unwatched', () => {
    const at = (progress) => Vod.resumeIndex(progress.map((p) => ({ progress: p })));
    assert.equal(at([1, 0.4, 0]), 1, 'the one half watched');
    assert.equal(at([1, 1, 0, 0]), 2, 'after the last finished');
    assert.equal(at([0, 0]), 0, 'nothing watched: the first');
    assert.equal(at([1, 1]), 0, 'all watched: the first');
    assert.equal(at([]), -1);
});

test('clock: m:ss under an hour, h:mm:ss above', () => {
    assert.equal(Vod.clock(0), '0:00');
    assert.equal(Vod.clock(2470), '41:10');
    assert.equal(Vod.clock(3723.9), '1:02:03');
    assert.equal(Vod.clock(-5), '0:00');
});

test('resumable: started (30 s in) and not in its last 2 minutes', () => {
    assert.equal(Vod.resumable(10, 6000), false, 'barely started');
    assert.equal(Vod.resumable(2470, 6000), true);
    assert.equal(Vod.resumable(5900, 6000), false, 'practically finished');
    assert.equal(Vod.resumable(600, 0), true, 'length unknown: still where it stopped');
});

test('withYear: the year from the guide (or the name), shown once', () => {
    assert.equal(Vod.withYear('Duna', '02 de Maio de 2024'), 'Duna (2024)');
    assert.equal(Vod.withYear('101 Dálmatas (1961)', '25 de Janeiro de 1961'), '101 Dálmatas (1961)', 'already in the name');
    assert.equal(Vod.withYear('Duna', ''), 'Duna', 'unknown');
    assert.equal(Vod.withYear('Duna', 'sem data'), 'Duna');
});

test('listName: the menu leaves out the year in brackets the playlist adds to a name', () => {
    assert.equal(Vod.listName('O Órfão (2018)'), 'O Órfão');
    assert.equal(Vod.listName('O Substituto (2019) [L]'), 'O Substituto [L]');
    assert.equal(Vod.listName('1995 No Tempo dos Bad Boys (2025)'), '1995 No Tempo dos Bad Boys', 'a year in the title itself stays');
    assert.equal(Vod.listName('Formula 1 (2025) Round 04 Bahrain TL3'), 'Formula 1 Round 04 Bahrain TL3');
    assert.equal(Vod.listName('Duna'), 'Duna');
    assert.equal(Vod.listName('(2019)'), '(2019)', 'nothing but the year: kept');
    assert.equal(Vod.listName(''), '');
});
