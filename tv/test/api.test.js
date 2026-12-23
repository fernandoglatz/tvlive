'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain, memoryStorage } = require('./helpers');

const W = load(['api.js']);
const Api = W.TvLive.Api;

// Fake XMLHttpRequest: answers are queued per "METHOD path".
function fakeXhr(routes, seen) {
    return function () {
        const xhr = {
            headers: {},
            open(method, url) { this.method = method; this.url = url; },
            setRequestHeader(k, v) { this.headers[k] = v; },
            send(body) {
                seen.push({ method: this.method, url: this.url, headers: this.headers, body });
                const key = this.method + ' ' + this.url.replace('https://srv.test', '');
                const answer = routes[key];
                setTimeout(() => {
                    if (!answer || answer === 'network') { this.status = 0; this.onerror && this.onerror(); return; }
                    if (answer === 'timeout') { this.ontimeout && this.ontimeout(); return; }
                    this.status = answer[0];
                    this.responseText = JSON.stringify(answer[1]);
                    this.onload();
                }, 0);
            }
        };
        return xhr;
    };
}

test('pair posts the label and returns the code and the approve QR', async () => {
    const seen = [];
    const api = Api.create('https://srv.test/', fakeXhr({ 'POST /api/tv/pair': [200, { code: '123456', approveQr: 'data:image/png;base64,QR' }] }, seen), memoryStorage());
    assert.deepEqual(plain(await api.pair('Samsung')), { code: '123456', qr: 'data:image/png;base64,QR' });
    const bare = Api.create('https://srv.test/', fakeXhr({ 'POST /api/tv/pair': [200, { code: '123456' }] }, []), memoryStorage());
    assert.deepEqual(plain(await bare.pair('Samsung')), { code: '123456', qr: null }, 'no admin address: no QR');
    assert.deepEqual(JSON.parse(seen[0].body), { label: 'Samsung' });
    assert.equal(seen[0].headers['Content-Type'], 'application/json');
});

test('pollPair: pending → null, approved → token stored', async () => {
    const storage = memoryStorage();
    const routes = { 'GET /api/tv/pair/123456': [202, { status: 'pending' }] };
    const api = Api.create('https://srv.test', fakeXhr(routes, []), storage);
    assert.equal(await api.pollPair('123456'), null);
    routes['GET /api/tv/pair/123456'] = [200, { token: 'tok-1' }];
    assert.equal(await api.pollPair('123456'), 'tok-1');
    assert.equal(storage.getItem('tvlive.token'), 'tok-1');
    assert.equal(api.hasToken(), true);
});

test('pollPair on an expired code rejects with expired', async () => {
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/pair/1': [404, {}] }, []), memoryStorage());
    await assert.rejects(api.pollPair('1'), (e) => e.code === 'expired');
});

test('channels sends the bearer token and returns the list', async () => {
    const seen = [];
    const list = [{ number: 1, name: 'Câmera 01' }];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/channels': [200, list] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.channels()), list);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('401 on channels clears the token and rejects with unpaired', async () => {
    const storage = memoryStorage({ 'tvlive.token': 'old' });
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/channels': [401, {}] }, []), storage);
    await assert.rejects(api.channels(), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null);
    assert.equal(api.hasToken(), false);
});

test('network errors and timeouts reject with network', async () => {
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/channels': 'network', 'POST /api/tv/pair': 'timeout' }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.channels(), (e) => e.code === 'network');
    await assert.rejects(api.pair('x'), (e) => e.code === 'network');
});

test('invalid JSON rejects with server', async () => {
    const xhrFactory = function () {
        return {
            open() {}, setRequestHeader() {},
            send() { setTimeout(() => { this.status = 200; this.responseText = '<html>'; this.onload(); }, 0); }
        };
    };
    const api = Api.create('https://srv.test', xhrFactory, memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.channels(), (e) => e.code === 'server');
});

test('changes long-polls with the bearer token and a long timeout', async () => {
    const seen = [];
    const xhrs = [];
    const routes = { 'GET /api/tv/changes?since=42': [200, { version: '43' }] };
    const factory = fakeXhr(routes, seen);
    const api = Api.create('https://srv.test', function () { const x = factory(); xhrs.push(x); return x; }, memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.changes('42')), { version: '43', notice: null });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    assert.ok(xhrs[0].timeout >= 30000, 'timeout ' + xhrs[0].timeout);
});

test('changes with a revoked token clears it and rejects unpaired', async () => {
    const storage = memoryStorage({ 'tvlive.token': 'old' });
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/changes?since=1': [401, {}] }, []), storage);
    await assert.rejects(api.changes('1'), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null);
});

test('info sends the bearer token and returns versions and the admin QR', async () => {
    const seen = [];
    const body = { serverVersion: '0.5.0', adminUrl: 'https://admin.test/', adminQr: 'data:image/png;base64,AAA' };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/info': [200, body] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.info()), body);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('info rejects with unpaired on 401 and server on a bad answer', async () => {
    const storage = memoryStorage({ 'tvlive.token': 'tok' });
    let api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/info': [401, {}] }, []), storage);
    await assert.rejects(api.info(), (e) => e.code === 'unpaired');
    api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/info': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.info(), (e) => e.code === 'server');
});

test('log posts plain text with the bearer token', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/log': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    await api.log('probe tiles=4');
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    assert.equal(seen[0].body, 'probe tiles=4');
});

test('favorite posts the channel id and the new state', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/favorite': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    await api.favorite(12, true);
    assert.deepEqual(JSON.parse(seen[0].body), { id: 12, favorite: true });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('favorite rejects when the server refuses', async () => {
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/favorite': [404, { error: 'not found' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.favorite(99, true), (e) => e.code === 'server');
});

test('epg asks for a channel and returns its programmes', async () => {
    const seen = [];
    const progs = [{ start: 1, stop: 2, title: 'Jornal' }];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/epg?id=13': [200, { programmes: progs }] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.epg(13)), progs);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('epg rejects on a bad answer', async () => {
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/epg?id=13': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.epg(13), (e) => e.code === 'server');
});

test('changes carries a take-over notice', async () => {
    const notice = { by: 'Sala', channelId: 11, channel: 'SBT' };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/changes?since=1': [200, { version: '1', notice }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.changes('1')), { version: '1', notice });
});

test('tune posts the channel and reports a conflict', async () => {
    const seen = [];
    const conflict = [{ tv: 'Sala', channelId: 10, channel: 'Globo' }];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [409, { conflict }] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.tune(11, true)), { conflict });
    assert.deepEqual(JSON.parse(seen[0].body), { channelId: 11, force: true });
    const ok = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [204, null] }, []), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await ok.tune(0)), { ok: true });
    const gone = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [401, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(gone.tune(1), (e) => e.code === 'unpaired');
    const broken = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(broken.tune(1), (e) => e.code === 'server');
});

test('watching lists the other TVs', async () => {
    const list = [{ tv: 'Sala', channelId: 10, channel: 'Globo' }];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/watching': [200, list] }, []), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.watching()), list);
    const broken = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/watching': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(broken.watching(), (e) => e.code === 'server');
});

test('device posts what the TV reports about itself', async () => {
    const seen = [];
    const d = { app: '0.16.0', model: 'UN50DU8000GXZD', ip: '192.168.1.21' };
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/device': [204, null] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    await api.device(d);
    assert.deepEqual(JSON.parse(seen[0].body), d);
    assert.equal(seen[0].headers.Authorization, 'Bearer t');
    const gone = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/device': [401, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(gone.device(d), (e) => e.code === 'unpaired');
    const broken = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/device': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(broken.device(d), (e) => e.code === 'server');
});

test('log sends the level; others lists every other TV', async () => {
    const seen = [];
    const list = [{ tv: 'Sala', online: false, playing: false, channelId: 13, channel: 'Globo' }];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/log?level=error': [204, null], 'POST /api/tv/log': [204, null],
        'GET /api/tv/others': [200, list] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    await api.log('player error', 'error');
    await api.log('probe');
    assert.equal(seen[0].url, 'https://srv.test/api/tv/log?level=error');
    assert.equal(seen[1].url, 'https://srv.test/api/tv/log');
    assert.deepEqual(plain(await api.others()), list);
    const broken = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/others': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(broken.others(), (e) => e.code === 'server');
});

test('recent lists the channels this TV played last, with the bearer token', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent?full=1': [200, [14, 13]] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.recent()), [14, 13]);
    assert.equal(seen[0].headers.Authorization, 'Bearer t');
    const storage = memoryStorage({ 'tvlive.token': 't' });
    const gone = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent?full=1': [401, {}] }, []), storage);
    await assert.rejects(gone.recent(), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null, 'a revoked token is forgotten');
    const old = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent?full=1': [404, { error: 'no' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(old.recent(), (e) => e.code === 'server', 'an older server without Recentes');
});

test('changes carries a channel change made in the admin', async () => {
    const notice = { by: 'ana@example.com', channelId: 14, channel: 'Globo News', remote: true, force: true };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/changes?since=1': [200, { version: '2', notice }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    const r = await api.changes('1');
    assert.deepEqual(plain(r.notice), notice);
});

test('link stores the token of a new browser TV', async () => {
    const seen = [];
    const storage = memoryStorage();
    const api = Api.create('', fakeXhr({ 'POST /watch/link': [200, { token: 'abc' }] }, seen), storage);
    assert.equal(api.hasToken(), false);
    await api.link('Chrome · Linux');
    assert.equal(api.hasToken(), true);
    assert.equal(storage.getItem('tvlive.token'), 'abc');
    assert.equal(seen[0].url, '/watch/link', 'same origin: the web player page');
    assert.deepEqual(JSON.parse(seen[0].body), { label: 'Chrome · Linux' });
    assert.equal(seen[0].headers.Authorization, undefined, 'the session cookie signs it in, not a token');
});

test('link rejects when the server refuses or cannot be reached', async () => {
    const storage = memoryStorage();
    const refused = Api.create('', fakeXhr({ 'POST /watch/link': [403, {}] }, []), storage);
    await assert.rejects(refused.link('x'), (e) => e.code === 'server');
    const empty = Api.create('', fakeXhr({ 'POST /watch/link': [200, {}] }, []), storage);
    await assert.rejects(empty.link('x'), (e) => e.code === 'server');
    const down = Api.create('', fakeXhr({ 'POST /watch/link': 'network' }, []), storage);
    await assert.rejects(down.link('x'), (e) => e.code === 'network');
    assert.equal(storage.getItem('tvlive.token'), null);
});

test('copy posts the channel and the copy it should play', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/copy': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    await api.copy(12, 15);
    assert.deepEqual(JSON.parse(seen[0].body), { channelId: 12, copyId: 15 });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('copy rejects when the server refuses, and forgets a revoked token', async () => {
    let api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/copy': [404, { error: 'no' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.copy(12, 99), (e) => e.code === 'server');
    const storage = memoryStorage({ 'tvlive.token': 't' });
    api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/copy': [401, {}] }, []), storage);
    await assert.rejects(api.copy(12, 15), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null);
});

test('movies and series: catalog, series, details, play, progress and tune ask the right places', async () => {
    const seen = [];
    const cat = { categories: [{ name: 'Drama', ids: [1] }], titles: [{ id: 1, name: 'Duna' }] };
    const api = Api.create('https://srv.test', fakeXhr({
        'GET /api/tv/vod/catalog?kind=movie': [200, cat],
        'GET /api/tv/vod/series/7': [200, { id: 7, name: 'Dark', seasons: [] }],
        'GET /api/tv/vod/details?kind=series&id=7': [200, { found: true, synopsis: 'x' }],
        'GET /api/tv/vod/play?kind=episode&id=31': [200, { url: 'http://h/31.mp4', proxy: '/p', position: 300, duration: 3000, next: 32 }],
        'POST /api/tv/vod/progress': [204, null],
        'POST /api/tv/tune': [409, { conflict: [{ tv: 'Sala', channelId: 3, channel: 'Globo' }] }]
    }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.vodCatalog('movie')), cat);
    assert.equal((await api.vodSeries(7)).name, 'Dark');
    assert.equal((await api.vodDetails('series', 7)).synopsis, 'x');
    assert.equal((await api.vodPlay('episode', 31)).next, 32);
    await api.vodProgress('episode', 31, 310.6, 3000);
    assert.deepEqual(JSON.parse(seen[4].body), { kind: 'episode', id: 31, position: 310.6, duration: 3000 });
    const r = await api.tuneVod('movie', 1, true);
    assert.deepEqual(JSON.parse(seen[5].body), { vod: { kind: 'movie', id: 1 }, force: true });
    assert.equal(r.conflict[0].tv, 'Sala');
    assert.ok(seen.every((s) => s.headers.Authorization === 'Bearer tok'));
});

test('movies and series: refusals reject, a revoked token is forgotten', async () => {
    let api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/play?kind=movie&id=9': [404, { error: 'no' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(api.vodPlay('movie', 9), (e) => e.code === 'server');
    const storage = memoryStorage({ 'tvlive.token': 't' });
    api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/catalog?kind=series': [401, {}] }, []), storage);
    await assert.rejects(api.vodCatalog('series'), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null);
});

test('vodSearch asks for movies and series with the typed text', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/search?q=a%C3%A7%C3%A3o%20mortal': [200, { movies: [{ id: 1 }], series: [] }] }, seen),
        memoryStorage({ 'tvlive.token': 'tok' }));
    const r = await api.vodSearch('ação mortal');
    assert.equal(r.movies[0].id, 1);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('news asks what is new, with the bearer token; a refusal rejects', async () => {
    const seen = [];
    const answer = { days: 14, channels: [3], movies: [], series: [] };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/news': [200, answer] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.news()), answer);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const down = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/news': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(down.news());
});

test('vodFavorite posts the kind, the title and the new state; rejects when refused', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/vod/favorite': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    await api.vodFavorite('series', 7, true);
    assert.deepEqual(JSON.parse(seen[0].body), { kind: 'series', id: 7, favorite: true });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const refused = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/vod/favorite': [404, { error: 'not found' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(refused.vodFavorite('movie', 99, true), (e) => e.code === 'server');
});

test('vodFavorites returns the starred movies and series', async () => {
    const favs = { movies: [{ id: 2, name: 'Duna' }], series: [{ id: 7, name: 'Dark' }] };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/favorites': [200, favs] }, []), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.vodFavorites()), favs);
});

test('person asks for an actor by TMDB id', async () => {
    const seen = [];
    const actor = { name: 'Timothée Chalamet', credits: [{ kind: 'movie', title: 'Duna', year: 2021, play: { kind: 'movie', id: 2 } }] };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/person?id=1190668': [200, actor] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.person(1190668)), actor);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
});

test('trailerUrl: the server\'s MP4 of a trailer, with the token in the address', () => {
    const api = Api.create('https://srv.test/', fakeXhr({}, []), memoryStorage({ 'tvlive.token': 't k' }));
    assert.equal(api.trailerUrl('dQw4w9WgXcQ'), 'https://srv.test/api/tv/trailer/dQw4w9WgXcQ.mp4?token=t%20k');
});

test('collection asks for a film series by TMDB id', async () => {
    const col = { name: 'Duna: Coleção', films: [{ kind: 'movie', title: 'Duna', year: 2021, play: { kind: 'movie', id: 2 } }] };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/collection?id=726871': [200, col] }, []), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.collection(726871)), col);
});

test('imageUrl sends TMDB pictures through the server and leaves other links alone', () => {
    const api = Api.create('https://srv.test/', fakeXhr({}, []), memoryStorage({ 'tvlive.token': 'tok 1' }));
    assert.equal(api.imageUrl('https://image.tmdb.org/t/p/w185/abc.jpg'), 'https://srv.test/api/tv/img/w185/abc.jpg?token=tok%201');
    assert.equal(api.imageUrl('http://image.tmdb.org/t/p/w1280/b_c-d.png'), 'https://srv.test/api/tv/img/w1280/b_c-d.png?token=tok%201');
    for (const other of ['http://iptv.test/logo.png', 'data:image/png;base64,QR', '', 'https://image.tmdb.org/t/p/w185/a/b.jpg',
        'https://evil.test/https://image.tmdb.org/t/p/w185/abc.jpg']) {
        assert.equal(api.imageUrl(other), other, other);
    }
    assert.equal(api.imageUrl(null), null);
});

test('answers carry TMDB pictures through the server, nested ones included', async () => {
    const T = 'https://image.tmdb.org/t/p/';
    const details = { found: true, poster: T + 'w500/p.jpg', backdrop: T + 'w1280/b.jpg', logo: 'http://iptv.test/l.png',
        people: [{ id: 1, name: 'Ana', photo: T + 'w185/a.jpg' }, { id: 2, name: 'Bia', photo: '' }],
        seasons: [{ episodes: [{ still: T + 'w300/s.jpg' }] }] };
    const actor = { name: 'Ana', photo: T + 'w300/ana.jpg', credits: [{ title: 'Duna', poster: T + 'w185/d.jpg' }] };
    const api = Api.create('https://srv.test', fakeXhr({
        'GET /api/tv/vod/details?kind=movie&id=2': [200, details],
        'GET /api/tv/person?id=1': [200, actor]
    }, []), memoryStorage({ 'tvlive.token': 'tok' }));
    const S = 'https://srv.test/api/tv/img/';
    const d = await api.vodDetails('movie', 2);
    assert.equal(d.poster, S + 'w500/p.jpg?token=tok');
    assert.equal(d.backdrop, S + 'w1280/b.jpg?token=tok');
    assert.equal(d.logo, 'http://iptv.test/l.png', 'a provider link is left alone');
    assert.equal(d.people[0].photo, S + 'w185/a.jpg?token=tok');
    assert.equal(d.people[1].photo, '');
    assert.equal(d.seasons[0].episodes[0].still, S + 'w300/s.jpg?token=tok');
    const a = await api.person(1);
    assert.equal(a.photo, S + 'w300/ana.jpg?token=tok');
    assert.equal(a.credits[0].poster, S + 'w185/d.jpg?token=tok');
});

test('tune sends copyId when the TV plays another quality than the pick', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [200, { ok: true }] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    await api.tune(14, false, 16);
    await api.tune(14, true);
    assert.deepEqual(JSON.parse(seen[0].body), { channelId: 14, force: false, copyId: 16 });
    assert.deepEqual(JSON.parse(seen[1].body), { channelId: 14, force: true });
});

test('tune with preview asks for a channel behind the home and reports a full playlist as busy', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [409, { busy: true }] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.tune(14, false, 0, true)), { busy: true });
    assert.deepEqual(JSON.parse(seen[0].body), { channelId: 14, force: false, preview: true });
    const ok = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/tune': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await ok.tune(0, false, 0, true)), { ok: true });
    assert.deepEqual(JSON.parse(seen[1].body), { channelId: 0, force: false, preview: true });
});

test('vodCopies asks a film\'s copies; vodCopy saves the pick', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/copies?id=2': [200, { copy: 21, copies: [{ id: 21 }] }],
        'POST /api/tv/vod/copy': [204, null] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.equal((await api.vodCopies(2)).copy, 21);
    await api.vodCopy(2, 23);
    assert.deepEqual(JSON.parse(seen[1].body), { id: 2, copyId: 23 });
    assert.equal(seen[1].headers.Authorization, 'Bearer tok');
});

test('actors asks for Atores; actorSearch for the typed name; photos go through tvlive; a refusal rejects', async () => {
    const seen = [];
    const T = 'https://image.tmdb.org/t/p/';
    const kept = { actors: [{ id: 10, name: 'Bruno Garcia', photo: T + 'w185/b.jpg', titles: 2 }] };
    const found = { actors: [{ id: 30, name: 'Zé Ninguém', photo: '', titles: 0 }] };
    const api = Api.create('https://srv.test', fakeXhr({
        'GET /api/tv/actors': [200, kept],
        'GET /api/tv/actors/search?q=z%C3%A9%20n': [200, found]
    }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    const a = await api.actors();
    assert.equal(a.actors[0].photo, 'https://srv.test/api/tv/img/w185/b.jpg?token=tok');
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    assert.deepEqual(plain(await api.actorSearch('zé n')), found);
    const off = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/actors': [404, { error: 'no TMDB' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(off.actors(), (e) => e.code === 'server');
});

test('vodSkips asks where a movie\'s or episode\'s intro, recap and credits are', async () => {
    const seen = [];
    const answer = { intro: { start: 60, end: 130 }, recap: null, credits: 2900, source: 'theintrodb' };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/skips?kind=episode&id=32': [200, answer] }, seen),
        memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.vodSkips('episode', 32)), answer);
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const down = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/vod/skips?kind=movie&id=2': [500, {}] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(down.vodSkips('movie', 2));
});

test('trending asks Em alta with the token', async () => {
    const seen = [];
    const groups = [{ id: 'movies', name: 'Filmes em alta', rows: [] }];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/trending': [200, { groups }] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.trending()), { groups });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const off = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/trending': [404, { error: 'no TMDB' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(off.trending(), (e) => e.code === 'server');
});

test('tmdbDetails asks a title by its TMDB id with the name and year it was listed with', async () => {
    const seen = [];
    const path = '/api/tv/tmdb/details?kind=movie&id=438631&title=Duna%3A%20Parte%20Dois&year=2024';
    const api = Api.create('https://srv.test', fakeXhr({ ['GET ' + path]: [200, { found: true, synopsis: 'x', play: null }] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.tmdbDetails('movie', 438631, 'Duna: Parte Dois', 2024)), { found: true, synopsis: 'x', play: null });
});

test('tmdbSearch asks the titles the playlist lacks for the typed name; posters go through tvlive; a failure rejects', async () => {
    const seen = [];
    const T = 'https://image.tmdb.org/t/p/';
    const answer = { movies: [{ kind: 'movie', tmdbId: 693134, title: 'Duna: Parte Dois', year: 2024, poster: T + 'w185/d2.jpg', play: null }], series: [] };
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/tmdb/search?q=duna%20p': [200, answer] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    const got = await api.tmdbSearch('duna p');
    assert.equal(got.movies[0].poster, 'https://srv.test/api/tv/img/w185/d2.jpg?token=tok');
    assert.equal(got.movies[0].title, 'Duna: Parte Dois');
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const down = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/tmdb/search?q=x': [502, { error: 'TMDB did not answer' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(down.tmdbSearch('x'), (e) => e.code === 'server');
});

test('unlock posts the PIN and says how it went', async () => {
    const seen = [];
    const ok = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/unlock': [200, { ok: true }] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await ok.unlock('movie', 9, '4321')), { ok: true });
    assert.deepEqual(JSON.parse(seen[0].body), { kind: 'movie', id: 9, pin: '4321' });
    const wrong = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/unlock': [403, { error: 'wrong pin', left: 3 }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await wrong.unlock('movie', 9, '1111')), { wrong: true, left: 3 });
    const wait = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/unlock': [429, { error: 'too many tries', wait: 840 }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await wait.unlock('movie', 9, '1111')), { wait: 840 });
    const gone = Api.create('https://srv.test', fakeXhr({ 'POST /api/tv/unlock': [404, { error: 'no PIN' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(gone.unlock('movie', 9, '1111'), (e) => e.code === 'server');
});

test('trailerReady asks whether a trailer can play on the home (fetched first when needed)', async () => {
    const seen = [];
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/trailer-ready/dQw4w9WgXcQ': [200, { ready: true }] }, seen), memoryStorage({ 'tvlive.token': 'tok' }));
    assert.deepEqual(plain(await api.trailerReady('dQw4w9WgXcQ')), { ready: true });
    assert.equal(seen[0].headers.Authorization, 'Bearer tok');
    const busy = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/trailer-ready/x': [429, { error: 'busy' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
    await assert.rejects(busy.trailerReady('x'), (e) => e.code === 'server');
});
