'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['loader.js']);
const Loader = W.TvLive.Loader;

const tick = () => new Promise((r) => setImmediate(r));

const MANIFEST = { version: '0.38.0', shell: 1, files: { css: ['src/ui.css'], js: ['src/i18n.js', 'src/app.js', 'src/main.js'] } };

// A loader run against a fake server (answers by path), page and clock.
function harness(opts) {
    opts = opts || {};
    const asked = [];
    const answers = Object.assign({
        '/api/tv/app/manifest': { status: 200, text: JSON.stringify(MANIFEST) },
        '/api/tv/app/0.38.0/body.html': { status: 200, text: '<div id="list"></div>' }
    }, opts.answers || {});
    const timers = [];
    const added = []; // [tag, url] of what was put in the page, in order
    const scripts = [];
    const root = { TvLive: { Config: { version: '0.37.1' } } };
    const doc = {
        body: { innerHTML: '', appendChild: (el) => { added.push([el.tagName, el.src]); scripts.push(el); } },
        head: { appendChild: (el) => { added.push([el.tagName, el.href]); } },
        createElement: (tag) => ({ tagName: tag })
    };
    const went = [];
    const deps = {
        root, doc, server: 'https://srv.test', token: 'token' in opts ? opts.token : 'tok',
        xhr: (method, url, headers, timeoutMs) => {
            asked.push([method, url, headers && headers.Authorization, timeoutMs]);
            const a = answers[url.replace('https://srv.test', '')];
            if (a instanceof Error) return Promise.reject(a);
            return Promise.resolve(a || { status: 404, text: '' });
        },
        setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
        clearTimeout: (id) => { if (timers[id - 1]) timers[id - 1].fn = null; },
        go: (url) => went.push(url)
    };
    // The page loads each script added (or fails it).
    const loadScripts = (fail) => {
        for (let i = 0; i < 20 && scripts.length; i++) {
            const s = scripts.shift();
            if (fail && s.src.indexOf(fail) >= 0) s.onerror(); else s.onload();
        }
    };
    const runTimers = (ms) => timers.filter((t) => t.ms === ms && t.fn).forEach((t) => t.fn());
    return { deps, asked, added, went, root, doc, loadScripts, runTimers };
}

test('a TV not paired yet runs the packaged interface without asking the server', async () => {
    const h = harness({ token: null });
    Loader.run(h.deps);
    await tick();
    assert.deepEqual(h.went, ['app.html']);
    assert.equal(h.asked.length, 0);
});

test('the server\'s interface: its markup, then its styles, then its scripts one after another, with the token', async () => {
    const h = harness();
    Loader.run(h.deps);
    await tick();
    await tick();
    assert.deepEqual(h.asked.map((a) => [a[1], a[2], a[3]]), [
        ['https://srv.test/api/tv/app/manifest', 'Bearer tok', 5000],
        ['https://srv.test/api/tv/app/0.38.0/body.html', 'Bearer tok', 5000]]);
    assert.equal(h.doc.body.innerHTML, '<div id="list"></div>');
    assert.deepEqual(plain(h.added), [
        ['link', 'https://srv.test/api/tv/app/0.38.0/src/ui.css?token=tok'],
        ['script', 'https://srv.test/api/tv/app/0.38.0/src/i18n.js?token=tok']], 'the next script waits for this one');
    h.loadScripts();
    assert.deepEqual(plain(h.added.map((a) => a[1].split('/').pop())), ['ui.css?token=tok', 'i18n.js?token=tok', 'app.js?token=tok', 'main.js?token=tok']);
    assert.deepEqual(plain(h.root.TvLive.Running), { version: '0.38.0', remote: true });
    h.root.TvLiveStarted();
    h.runTimers(20000);
    assert.deepEqual(h.went, [], 'started: it stays');
});

test('anything wrong falls back to the packaged interface, once', async () => {
    const cases = {
        'manifest refused': { answers: { '/api/tv/app/manifest': { status: 401, text: '' } } },
        'server down': { answers: { '/api/tv/app/manifest': new Error('timeout') } },
        'not JSON': { answers: { '/api/tv/app/manifest': { status: 200, text: '<html>' } } },
        'a newer loader needed': { answers: { '/api/tv/app/manifest': { status: 200, text: JSON.stringify(Object.assign({}, MANIFEST, { shell: 2 })) } } },
        'markup of another version': { answers: { '/api/tv/app/0.38.0/body.html': { status: 404, text: '' } } }
    };
    for (const [why, opts] of Object.entries(cases)) {
        const h = harness(opts);
        Loader.run(h.deps);
        await tick();
        await tick();
        assert.deepEqual(h.went, ['app.html'], why);
        assert.equal(h.added.length, 0, why + ': nothing of the server\'s interface put in the page');
    }
    const failing = harness();
    Loader.run(failing.deps);
    await tick();
    await tick();
    failing.loadScripts('app.js');
    assert.deepEqual(failing.went, ['app.html'], 'a script that does not load');
    failing.runTimers(20000);
    assert.deepEqual(failing.went, ['app.html'], 'once');
    const silent = harness();
    Loader.run(silent.deps);
    await tick();
    await tick();
    silent.loadScripts();
    silent.runTimers(20000);
    assert.deepEqual(silent.went, ['app.html'], 'loaded but never started within 20 s');
});
