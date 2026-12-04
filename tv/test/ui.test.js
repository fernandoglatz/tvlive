'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['i18n.js', 'ui.js']);
const { formatStats } = W.TvLive.Ui;
const pt = W.TvLive.I18n.create('pt');
const en = W.TvLive.I18n.create('en');

test('stream stats read as codec and size, audio, then fps and Mbps', () => {
    assert.deepEqual(plain(formatStats({ video: 'HEVC', audio: 'AAC', width: 3840, height: 2160, fps: 10, mbps: 0.8 }, pt)),
        ['HEVC · 3840×2160', 'Áudio AAC', '10 fps · 0.80 Mbps']);
});

test('unknown values show as dashes and nothing playing says so', () => {
    assert.deepEqual(plain(formatStats({ video: null, audio: null, width: null, height: null, fps: null, mbps: null }, pt)),
        ['Vídeo —', 'Sem áudio', '— Mbps']);
    assert.deepEqual(plain(formatStats(null, pt)), ['Nada tocando']);
});

test('stream stats in English', () => {
    assert.deepEqual(plain(formatStats({ video: 'H.264', audio: null, width: 1920, height: 1080, fps: 30, mbps: 4.5 }, en)),
        ['H.264 · 1920×1080', 'No audio', '30 fps · 4.50 Mbps']);
    assert.deepEqual(plain(formatStats(null, en)), ['Nothing playing']);
});

test('epg rows: local times, the programme on now and how far into it we are', () => {
    process.env.TZ = 'UTC';
    const { epgRows } = W.TvLive.Ui;
    const at = Date.UTC(2026, 10, 26, 10, 30) / 1000;
    const rows = plain(epgRows([
        { start: Date.UTC(2026, 10, 26, 10, 0) / 1000, stop: Date.UTC(2026, 10, 26, 11, 0) / 1000, title: 'Mais Você' },
        { start: Date.UTC(2026, 10, 26, 11, 0) / 1000, stop: Date.UTC(2026, 10, 26, 12, 5) / 1000, title: 'Encontro' }
    ], at));
    assert.deepEqual(rows, [
        { time: '10:00–11:00', title: 'Mais Você', now: true, progress: 0.5 },
        { time: '11:00–12:05', title: 'Encontro', now: false, progress: 0 }
    ]);
});

test('streams whose player reports no frame rate show only the bitrate', () => {
    assert.deepEqual(plain(formatStats({ video: 'H.264', audio: 'MPEG', width: 1920, height: 1080, fps: null, mbps: 19.67 }, pt)),
        ['H.264 · 1920×1080', 'Áudio MPEG', '19.67 Mbps']);
});

test('formatBehind shows minutes and seconds behind live', () => {
    const { Ui } = load(['i18n.js', 'ui.js']).TvLive;
    assert.equal(Ui.formatBehind(40), '−0:40');
    assert.equal(Ui.formatBehind(245), '−4:05');
    assert.equal(Ui.formatBehind(-3), '−0:00');
});

// A page with just enough for Ui: any element by id, and the <html> element.
function fakeDoc(htmlClass) {
    const nodes = {};
    return {
        documentElement: { className: htmlClass || '' },
        getElementById: (id) => (nodes[id] = nodes[id] || { id, style: {}, textContent: '' }),
        querySelectorAll: () => [],
        nodes
    };
}

test('the loading screen marks the page, so webOS can hide the video under it', () => {
    const doc = fakeDoc('webos');
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showLoading({ number: 1, name: 'Poste jardim' });
    assert.equal(doc.documentElement.className, 'webos loading');
    assert.equal(doc.nodes.loading.style.display, '');
    ui.showLoading({ number: 2, name: 'Garagem' }); // again: marked once
    assert.equal(doc.documentElement.className, 'webos loading');
    ui.hideLoading();
    assert.equal(doc.documentElement.className, 'webos');
    assert.equal(doc.nodes.loading.style.display, 'none');
});

// A fake page tree for pointerTarget: node(tag, {id, className}, children).
function node(tagName, attrs, children) {
    const n = Object.assign({ tagName, id: '', className: '', children: children || [], parentNode: null }, attrs);
    n.children.forEach((c) => { c.parentNode = n; });
    return n;
}

test('pointerTarget: which row, star, dialog button or empty spot the pointer is on', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const star = node('SPAN', { className: 'star' });
    const name = node('SPAN', { className: 'name' });
    const rows = [node('LI', {}, []), node('LI', {}, [star, name])];
    const items = node('UL', { id: 'list-items' }, rows);
    const menuRow = node('LI', {});
    const menu = node('UL', { id: 'list-menu' }, [node('LI', {}), menuRow]);
    const group = node('LI', {});
    const groups = node('UL', { id: 'list-groups' }, [group]);
    const head = node('DIV', { className: 'head' });
    const list = node('DIV', { id: 'list' }, [node('DIV', { className: 'col' }, [head, menu, items, groups])]);
    const option = node('LI', {});
    const choice = node('DIV', { id: 'choice' }, [node('UL', { id: 'choice-options' }, [node('LI', {}), option])]);
    const yes = node('DIV', { id: 'exit-yes' });
    const info = node('DIV', { id: 'info' });
    const video = node('VIDEO', { id: 'cam' });
    const body = node('BODY', {}, [list, choice, yes, info, video]);
    node('HTML', {}, [body]);

    const t = (n) => plain(pointerTarget(n));
    assert.deepEqual(t(name), { target: 'channels', index: 1 });
    assert.deepEqual(t(rows[1]), { target: 'channels', index: 1 });
    assert.deepEqual(t(star), { target: 'star', index: 1 });
    assert.deepEqual(t(menuRow), { target: 'menu', index: 1 });
    assert.deepEqual(t(group), { target: 'groups', index: 0 });
    assert.deepEqual(t(option), { target: 'choice', index: 1 });
    assert.deepEqual(t(yes), { target: 'exit-yes', index: 0 });
    assert.deepEqual(t(head), { target: 'panel', index: 0 }, 'on a panel, not a row: nothing');
    assert.deepEqual(t(info), { target: 'panel', index: 0 });
    assert.deepEqual(t(video), { target: 'screen', index: 0 });
    assert.deepEqual(t(body), { target: 'screen', index: 0 });
    assert.deepEqual(t(null), { target: 'screen', index: 0 });
});

test('fitRows: in the browser, the rows of 64 px that fit the channel column as laid out', () => {
    const doc = fakeDoc('browser portrait');
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    doc.getElementById('list-items').clientHeight = 1000;
    assert.equal(ui.fitRows(), 15);
    doc.getElementById('list-items').clientHeight = 40;
    assert.equal(ui.fitRows(), 1, 'at least one row');
});

test('fitRows: nothing to measure while the list is hidden, and the TVs keep their fixed rows', () => {
    const hidden = fakeDoc('browser');
    hidden.getElementById('list-items').clientHeight = 0;
    assert.equal(W.TvLive.Ui.create(hidden, setTimeout, clearTimeout, pt).fitRows(), null);
    const tv = fakeDoc('tizen');
    tv.getElementById('list-items').clientHeight = 1000;
    assert.equal(W.TvLive.Ui.create(tv, setTimeout, clearTimeout, pt).fitRows(), null);
});
