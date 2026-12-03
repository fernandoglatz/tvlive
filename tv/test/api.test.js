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
    const api = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent': [200, [14, 13]] }, seen), memoryStorage({ 'tvlive.token': 't' }));
    assert.deepEqual(plain(await api.recent()), [14, 13]);
    assert.equal(seen[0].headers.Authorization, 'Bearer t');
    const storage = memoryStorage({ 'tvlive.token': 't' });
    const gone = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent': [401, {}] }, []), storage);
    await assert.rejects(gone.recent(), (e) => e.code === 'unpaired');
    assert.equal(storage.getItem('tvlive.token'), null, 'a revoked token is forgotten');
    const old = Api.create('https://srv.test', fakeXhr({ 'GET /api/tv/recent': [404, { error: 'no' }] }, []), memoryStorage({ 'tvlive.token': 't' }));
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
