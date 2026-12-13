'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { load } = require('./helpers');

const I18n = load(['i18n.js']).TvLive.I18n;

test('both languages have the same keys', () => {
    const en = Object.keys(I18n.catalogs.en).sort();
    const pt = Object.keys(I18n.catalogs.pt).sort();
    assert.deepEqual(pt, en);
});

test('pick maps the TV language to a supported one, English otherwise', () => {
    assert.equal(I18n.pick('pt-BR'), 'pt');
    assert.equal(I18n.pick('pt'), 'pt');
    assert.equal(I18n.pick('PT_br'), 'pt');
    assert.equal(I18n.pick('en-US'), 'en');
    assert.equal(I18n.pick('es-ES'), 'en');
    assert.equal(I18n.pick(''), 'en');
    assert.equal(I18n.pick(undefined), 'en');
});

test('t fills {placeholders} and marks unknown keys', () => {
    const pt = I18n.create('pt');
    assert.equal(pt('msg.noChannel', { n: 9 }), 'Canal 9 não existe');
    assert.equal(I18n.create('en')('msg.noChannel', { n: 9 }), 'Channel 9 does not exist');
    assert.equal(pt('nope'), '[[nope]]');
    assert.equal(I18n.create('xx')('list.groups'), 'Groups', 'unknown language falls back to English');
});

test('every key the app uses exists', () => {
    const dir = path.join(__dirname, '..');
    const used = new Set();
    for (const f of fs.readdirSync(path.join(dir, 'src')).filter((f) => f.endsWith('.js'))) {
        const code = fs.readFileSync(path.join(dir, 'src', f), 'utf8');
        for (const m of code.matchAll(/\bt\('([a-zA-Z.]+)'/g)) used.add(m[1]);
    }
    for (const m of fs.readFileSync(path.join(dir, 'index.html'), 'utf8').matchAll(/data-i18n="([a-zA-Z.]+)"/g)) used.add(m[1]);
    assert.ok(used.size > 10, 'found the keys in use: ' + used.size);
    for (const k of used) assert.ok(k in I18n.catalogs.en, 'missing key ' + k);
});

test('the menu entry for every channel is plainly "Canais" / "Channels"', () => {
    assert.equal(I18n.catalogs.pt['menu.all'], 'Canais');
    assert.equal(I18n.catalogs.en['menu.all'], 'Channels');
});
