'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs');
const path = require('path');
const { load } = require('./helpers');

const W = load(['notes.js']);
const Notes = W.TvLive.Notes;

const newer = (a, b) => {
    const x = a.split('.').map(Number);
    const y = b.split('.').map(Number);
    for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] > y[i];
    return false;
};

test('every release note has a version, a date and the same lines in Portuguese and English', () => {
    assert.ok(Array.isArray(Notes) && Notes.length > 0);
    for (const n of Notes) {
        assert.match(n.version, /^\d+\.\d+\.\d+$/, n.version);
        assert.match(n.date, /^\d{4}-\d{2}-\d{2}$/, n.version);
        assert.ok(n.pt.length > 0, n.version + ': pt lines');
        assert.equal(n.pt.length, n.en.length, n.version + ': as many lines in each language');
        for (const l of n.pt.concat(n.en)) assert.ok(typeof l === 'string' && l.trim().length > 0, n.version);
    }
});

test('release notes are newest first', () => {
    for (let i = 1; i < Notes.length; i++) {
        assert.ok(newer(Notes[i - 1].version, Notes[i].version), Notes[i - 1].version + ' before ' + Notes[i].version);
    }
});

test('the interface version being shipped has its release notes', () => {
    const cfg = fs.readFileSync(path.join(__dirname, '..', 'config.xml'), 'utf8').split('\n')[1];
    const version = / version="([0-9.]+)"/.exec(cfg)[1];
    assert.equal(Notes[0].version, version);
});

test('the page loads the notes before the app', () => {
    const page = fs.readFileSync(path.join(__dirname, '..', 'app.html'), 'utf8');
    assert.ok(page.indexOf('src/notes.js') > 0 && page.indexOf('src/notes.js') < page.indexOf('src/app.js'));
});

test('the TV app and the server carry the same version (one number, bumped together)', () => {
    const cfg = fs.readFileSync(path.join(__dirname, '..', 'config.xml'), 'utf8').split('\n')[1];
    const app = / version="([0-9.]+)"/.exec(cfg)[1];
    const go = fs.readFileSync(path.join(__dirname, '..', '..', 'server', 'internal', 'version', 'version.go'), 'utf8');
    const server = /Version = "([0-9.]+)"/.exec(go)[1];
    assert.equal(app, server, 'tv/config.xml and server/internal/version differ');
});
