'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const SCRIPT = path.resolve(__dirname, '..', 'scripts', 'package-wgt.sh');

test('packaging writes the server address into the app', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'tvlive-wgt-'));
    const out = path.join(dir, 'app.wgt');
    execFileSync(SCRIPT, [out], { env: Object.assign({}, process.env, { TVLIVE_SERVER: 'http://192.168.1.10:8080/' }) });
    const config = execFileSync('unzip', ['-p', out, 'src/config.js']).toString();
    assert.match(config, /server: 'http:\/\/192\.168\.1\.10:8080'/);
    const list = execFileSync('unzip', ['-l', out]).toString();
    assert.match(list, /config\.xml/);
    assert.match(list, /src\/main\.js/);
    const repoConfig = fs.readFileSync(path.resolve(__dirname, '..', 'src', 'config.js'), 'utf8');
    assert.match(repoConfig, /server: ''/, 'the repository copy is left alone');
});

test('packaging refuses a missing or odd server address', () => {
    for (const server of ['', 'tvlive.local', "http://x'; alert(1); '"]) {
        const r = spawnSync(SCRIPT, [path.join(os.tmpdir(), 'never.wgt')], { env: Object.assign({}, process.env, { TVLIVE_SERVER: server }) });
        assert.equal(r.status, 1, 'refused: ' + server);
    }
});

const WEBOS = path.resolve(__dirname, '..', 'scripts', 'package-webos.sh');
const widgetVersion = () => /<widget[^>]* version="([^"]+)"/.exec(fs.readFileSync(path.resolve(__dirname, '..', 'config.xml'), 'utf8'))[1];

test('webOS packaging stages the app with appinfo.json, the server and the version', () => {
    const stage = fs.mkdtempSync(path.join(os.tmpdir(), 'tvlive-webos-'));
    execFileSync(WEBOS, [path.join(stage, 'unused.ipk')], { env: Object.assign({}, process.env, { TVLIVE_SERVER: 'https://tv.example:8443', TVLIVE_WEBOS_STAGE: stage }) });
    const info = JSON.parse(fs.readFileSync(path.join(stage, 'appinfo.json'), 'utf8'));
    assert.equal(info.id, 'com.fernandoglatz.tvlive');
    assert.equal(info.version, widgetVersion(), 'the same version as the Samsung build');
    assert.equal(info.main, 'index.html');
    assert.equal(info.disableBackHistoryAPI, true, 'Back reaches the app');
    const index = fs.readFileSync(path.join(stage, 'index.html'), 'utf8');
    assert.ok(!index.includes('$WEBAPIS'), "Samsung's script is left out");
    assert.ok(index.includes('src/loader.js'), 'the page is the loader');
    const app = fs.readFileSync(path.join(stage, 'app.html'), 'utf8');
    assert.ok(!app.includes('$WEBAPIS'), "Samsung's script is left out of the packaged interface too");
    assert.ok(app.includes('src/platform.js'), 'the packaged interface');
    const config = fs.readFileSync(path.join(stage, 'src', 'config.js'), 'utf8');
    assert.match(config, /server: 'https:\/\/tv\.example:8443'/);
    assert.match(config, new RegExp("version: '" + widgetVersion().replace(/\./g, '\\.') + "'"));
    assert.ok(fs.existsSync(path.join(stage, 'icon.png')));
});

test('webOS packaging refuses a missing or odd server address', () => {
    for (const server of ['', 'tvlive.local', "http://x'; alert(1); '"]) {
        const r = spawnSync(WEBOS, [path.join(os.tmpdir(), 'never.ipk')], { env: Object.assign({}, process.env, { TVLIVE_SERVER: server }) });
        assert.equal(r.status, 1, 'refused: ' + server);
    }
});

test('webOS packaging builds an .ipk when the webOS CLI is installed', (t) => {
    if (spawnSync('ares-package', ['--version']).status !== 0) {
        t.skip('ares-package is not installed');
        return;
    }
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'tvlive-ipk-'));
    const out = path.join(dir, 'tvlive.ipk');
    execFileSync(WEBOS, [out], { env: Object.assign({}, process.env, { TVLIVE_SERVER: 'https://tv.example:8443' }) });
    const members = execFileSync('ar', ['t', out]).toString().split('\n').filter(Boolean);
    assert.deepEqual(members, ['debian-binary', 'control.tar.gz', 'data.tar.gz']);
});
