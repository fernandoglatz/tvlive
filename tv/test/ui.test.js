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
    const quality = node('SPAN', { className: 'quality' });
    const name = node('SPAN', { className: 'name' });
    const rows = [node('LI', {}, []), node('LI', {}, [star, quality, name])];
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
    const button = node('LI', {});
    const synopsis = node('DIV', { id: 'title-synopsis' });
    const title = node('DIV', { id: 'title' }, [synopsis, node('UL', { id: 'title-buttons' }, [node('LI', {}), button])]);
    const body = node('BODY', {}, [list, choice, yes, info, video, title]);
    node('HTML', {}, [body]);

    const t = (n) => plain(pointerTarget(n));
    assert.deepEqual(t(name), { target: 'channels', index: 1 });
    assert.deepEqual(t(rows[1]), { target: 'channels', index: 1 });
    assert.deepEqual(t(star), { target: 'star', index: 1 });
    assert.deepEqual(t(quality), { target: 'quality', index: 1 });
    assert.deepEqual(t(menuRow), { target: 'menu', index: 1 });
    assert.deepEqual(t(group), { target: 'groups', index: 0 });
    assert.deepEqual(t(option), { target: 'choice', index: 1 });
    assert.deepEqual(t(yes), { target: 'exit-yes', index: 0 });
    assert.deepEqual(t(head), { target: 'panel', index: 0 }, 'on a panel, not a row: nothing');
    assert.deepEqual(t(info), { target: 'panel', index: 0 });
    assert.deepEqual(t(button), { target: 'title', index: 1 }, 'a button on the title page');
    assert.deepEqual(t(synopsis), { target: 'panel', index: 0 }, 'the title page is a panel');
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

test('qualityColumn: the rows on screen keep a column for the quality icon when any has one', () => {
    const { qualityColumn } = W.TvLive.Ui;
    assert.equal(qualityColumn([{ quality: '' }, { quality: 'FHD' }]), true);
    assert.equal(qualityColumn([{ quality: '' }, {}]), false, 'cameras, untagged channels: no empty gap');
    assert.equal(qualityColumn([]), false);
});

// A page that can hold lists: elements with children, made on demand by id.
function listDoc() {
    const make = (tag) => {
        const n = { tagName: tag, style: {}, textContent: '', className: '', attrs: {}, children: [] };
        n.childNodes = n.children;
        Object.defineProperty(n, 'firstChild', { get: () => n.children[0] || null });
        Object.defineProperty(n, 'lastChild', { get: () => n.children[n.children.length - 1] || null });
        n.appendChild = (c) => { n.children.push(c); c.parentNode = n; return c; };
        n.removeChild = (c) => { n.children.splice(n.children.indexOf(c), 1); c.parentNode = null; return c; };
        n.setAttribute = (k, v) => { n.attrs[k] = v; };
        n.getAttribute = (k) => (k in n.attrs ? n.attrs[k] : null);
        n.removeAttribute = (k) => { delete n.attrs[k]; };
        return n;
    };
    const nodes = {};
    return {
        documentElement: { className: '' },
        getElementById: (id) => (nodes[id] = nodes[id] || Object.assign(make('DIV'), { id })),
        createElement: make,
        querySelectorAll: () => [],
        nodes
    };
}

function listView(mode) {
    const menu = ['search', 'favorites', 'recent', 'news', 'cameras', 'radios', 'movies', 'series', 'tvs', 'all', 'info'];
    return { mode, focus: 'channels', group: 'Abertos', menu: { items: menu.map((id) => ({ id, selected: false })) },
        channels: { items: [{ number: 590, name: 'Telecine Pipoca', quality: 'FHD', idle: 'Cozinha', epg: true, selected: true }],
            more: { above: false, below: false } },
        groups: { items: [{ name: 'Abertos', count: 1, selected: true }], more: { above: false, below: false } },
        total: 1, position: 1, details: null, guide: null };
}

test('Outras TVs marks the list with its mode: its rows leave out quality and EPG to fit the TV names', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showList(listView('tvs'));
    assert.deepEqual(doc.nodes.list.className.split(' ').sort(), ['focus-channels', 'mode-tvs']);
    ui.showList(listView('all'));
    assert.deepEqual(doc.nodes.list.className.split(' ').sort(), ['focus-channels', 'mode-all']);
});

test('pointerTarget on the page\'s episodes: a season or an episode with its index', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const season = node('LI', {});
    const episode = node('LI', {});
    const thumb = node('IMG', {});
    episode.children.push(thumb);
    thumb.parentNode = episode;
    const eps = node('DIV', { id: 'title-eps' }, [node('UL', { id: 'title-seasons' }, [node('LI', {}), season]),
        node('UL', { id: 'title-episodes' }, [node('LI', {}), node('LI', {}), episode])]);
    node('BODY', {}, [node('DIV', { id: 'title' }, [eps])]);
    assert.deepEqual(plain(pointerTarget(season)), { target: 'title-season', index: 1 });
    assert.deepEqual(plain(pointerTarget(thumb)), { target: 'title-episode', index: 2 });
});

test('the page\'s episodes: seasons, episodes with watched and progress, and the focused column', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showTitleEpisodes({ name: 'Dark (2017)', focus: 'seasons', more: { above: false, below: true },
        seasons: [{ label: 'Temporada 1', selected: true }, { label: 'Temporada 2', selected: false }],
        episodes: [{ label: 'Episódio 1', image: 'http://i/1', watched: true, progress: 1, selected: false },
            { label: 'Episódio 2 · Mentiras', image: '', watched: false, progress: 0.4, selected: true }] });
    assert.equal(doc.nodes['title-eps'].style.display, '');
    assert.equal(doc.nodes['title-text'].style.display, 'none', 'the details give way to the episodes');
    assert.equal(doc.nodes['title-eps-name'].textContent, 'Dark (2017)');
    assert.equal(doc.nodes['title-eps'].className, 'focus-seasons');
    const seasons = doc.nodes['title-seasons'].children;
    assert.deepEqual(seasons.map((li) => [li.textContent, li.className]), [['Temporada 1', 'selected'], ['Temporada 2', '']]);
    const eps = doc.nodes['title-episodes'].children;
    assert.equal(eps.length, 2);
    assert.equal(eps[1].className, 'selected');
    assert.equal(eps[0].className, 'watched');
    ui.showTitle({ name: 'Dark', buttons: ['Episódios'] }, 0);
    assert.equal(doc.nodes['title-eps'].style.display, 'none', 'the buttons bring the details back');
    assert.equal(doc.nodes['title-text'].style.display, '');
});

test('the page shows the backdrop behind it; episodes show their synopsis; the info panel credits TMDB', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showTitle({ name: 'Duna (2021)', buttons: ['Assistir'], backdrop: 'https://img/b.jpg' }, 0);
    assert.match(doc.nodes.title.style.backgroundImage, /url\("https:\/\/img\/b\.jpg"\)/);
    ui.showTitle({ name: 'Outro', buttons: ['Assistir'] }, 0);
    assert.equal(doc.nodes.title.style.backgroundImage, '', 'no backdrop: none left over');
    ui.showTitleEpisodes({ name: 'Dark', focus: 'episodes', more: {}, seasons: [{ label: 'Temporada 1', selected: true }],
        episodes: [{ label: '1. Segredos · 51 min', overview: 'Em 2019…', image: '', progress: 0, selected: true }] });
    const row = doc.nodes['title-episodes'].children[0];
    assert.deepEqual(row.childNodes.map((n) => n.className), ['thumb', 'text', 'check', 'progress']);
    assert.deepEqual(row.childNodes[1].childNodes.map((n) => [n.className, n.textContent]),
        [['label', '1. Segredos · 51 min'], ['overview', 'Em 2019…']]);
    ui.showInfo({ appVersion: '1', serverVersion: '2', tmdb: true });
    assert.equal(doc.nodes['info-tmdb'].textContent, 'Este produto usa a API do TMDB, mas não é endossado nem certificado pelo TMDB.');
    assert.equal(doc.nodes['info-tmdb'].style.display, '');
    ui.showInfo({ appVersion: '1', serverVersion: '2', tmdb: false });
    assert.equal(doc.nodes['info-tmdb'].style.display, 'none');
});

test('the pause screen draws the cast: photo, name and character; none: no row', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPauseInfo({ label: 'Você está assistindo', name: 'Duna', line: '', meta: '', synopsis: 'Paul…',
        people: [{ name: 'Zendaya', character: 'Chani', photo: 'https://img/z.jpg' }, { name: 'Oscar Isaac', character: 'Duke Leto', photo: '' }] });
    const cards = doc.nodes['pause-cast'].children;
    assert.equal(doc.nodes['pause-cast'].style.display, '');
    assert.equal(cards.length, 2);
    assert.deepEqual(cards[0].childNodes.map((n) => n.className), ['photo', 'who', 'role']);
    assert.equal(cards[0].childNodes[0].getAttribute('src'), 'https://img/z.jpg');
    assert.deepEqual([cards[1].childNodes[1].textContent, cards[1].childNodes[2].textContent], ['Oscar Isaac', 'Duke Leto']);
    assert.equal(cards[1].childNodes[0].getAttribute('src'), null, 'no photo: a plain circle in its place');
    assert.notEqual(cards[1].childNodes[0].style.visibility, 'hidden', 'the circle shows');
    assert.equal(doc.nodes.pauseinfo.className, 'with-cast', 'the synopsis gives up lines for the row');
    ui.showPauseInfo({ label: 'x', name: 'Outro', synopsis: '', people: [] });
    assert.equal(doc.nodes['pause-cast'].style.display, 'none');
    assert.equal(doc.nodes.pauseinfo.className, '');
});

test('the pause details mark the page, so the subtitles step aside under them', () => {
    const doc = listDoc();
    doc.documentElement.className = 'tizen';
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: 's', people: [] });
    assert.equal(doc.documentElement.className, 'tizen paused-info');
    ui.hidePauseInfo();
    assert.equal(doc.documentElement.className, 'tizen');
});

test('the dialogs come after the menu and the title page in the page, so they show on top', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    const at = (id) => page.indexOf('<div id="' + id + '"');
    for (const dialog of ['exit', 'choice']) {
        for (const under of ['list', 'title', 'info', 'stats']) {
            assert.ok(at(dialog) > at(under), dialog + ' must come after ' + under);
        }
    }
});

test('movie and series rows draw their star (filled when starred); actors and episodes do not', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const v = listView('favorites');
    v.channels.items = [{ number: 4000001, name: 'Duna', vod: 'movie', favorite: true, selected: true },
        { number: 5000000, name: 'Bruno Garcia', actor: true }, { number: 3, name: 'Episódio 1', vod: 'episode' }];
    ui.showList(v);
    const rows = doc.nodes['list-items'].children;
    assert.ok(!/nostar/.test(rows[0].className), rows[0].className);
    assert.equal(rows[0].childNodes[0].textContent, '★');
    assert.ok(/\bnostar\b/.test(rows[1].className), 'an actor: ' + rows[1].className);
    assert.ok(/\bnostar\b/.test(rows[2].className), 'an episode: ' + rows[2].className);
});

test('the timeline bar comes after the pause details in the page, so it shows over them (no z-index on either)', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    assert.ok(page.indexOf('<div id="vodbar"') > page.indexOf('<div id="pauseinfo"'));
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    assert.ok(!/#(vodbar|pauseinfo)\s*\{[^}]*z-index/.test(css), 'a z-index would lift them over the menu and dialogs too');
});

test('the actor page: photo, name, facts, bio and the filmography window; ▶ on what plays, the cursor marked', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPerson({ name: 'Timothée Chalamet', photo: 'http://img/tc.jpg', facts: 'Nascido em 27/12/1995 (30 anos) · Manhattan',
        bio: 'Ator.', heading: 'Filmes e séries', more: { above: false, below: true },
        credits: [{ label: '2014 · Interestelar', play: false, selected: false }, { label: '2021 · Duna', play: true, selected: true }] });
    assert.equal(doc.nodes.person.style.display, '');
    assert.equal(doc.nodes['person-name'].textContent, 'Timothée Chalamet');
    assert.equal(doc.nodes['person-facts'].textContent, 'Nascido em 27/12/1995 (30 anos) · Manhattan');
    assert.equal(doc.nodes['person-bio'].textContent, 'Ator.');
    assert.equal(doc.nodes['person-photo'].attrs.src, 'http://img/tc.jpg');
    const rows = doc.nodes['person-credits'].children;
    assert.deepEqual(rows.map((r) => [r.textContent, r.className]), [['2014 · Interestelar', ''], ['▶ 2021 · Duna', 'play selected']]);
    assert.equal(doc.nodes['person-down'].style.visibility, 'visible');
    ui.hidePerson();
    assert.equal(doc.nodes.person.style.display, 'none');
});

test('pointerTarget on the actor page: a film row with its index', () => {
    const ul = { id: 'person-credits', tagName: 'UL', className: '' };
    const li = { tagName: 'LI', className: 'play', parentNode: ul };
    ul.children = [{}, li];
    ul.childNodes = ul.children;
    ul.parentNode = { tagName: 'BODY' };
    assert.deepEqual(plain(W.TvLive.Ui.pointerTarget(li)), { target: 'person-credit', index: 1 });
});

test('the paused cast: the photo under the cursor is marked', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPauseInfo({ label: '', name: 'Duna', people: [{ name: 'A', photo: '' }, { name: 'B', photo: '', selected: true }] });
    assert.deepEqual(doc.nodes['pause-cast'].children.map((li) => li.className), ['', 'selected']);
});

test('the chosen actor\'s photo gets a round ring (box-shadow follows the circle; outline is square on older TVs)', () => {
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    const rule = /#pause-cast li\.selected \.photo\s*\{([^}]*)\}/.exec(css);
    assert.ok(rule, 'a rule for the chosen photo');
    assert.match(rule[1], /box-shadow:\s*0 0 0 \d+px/);
    assert.ok(!/outline/.test(rule[1]), rule[1]);
});

test('the loading mark: shown over everything while a screen is on its way, then gone', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showBusy();
    assert.equal(doc.nodes.busy.style.display, '');
    assert.equal(doc.nodes['busy-text'].textContent, 'Carregando…');
    ui.hideBusy();
    assert.equal(doc.nodes.busy.style.display, 'none');
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    assert.ok(page.indexOf('<div id="busy"') > page.indexOf('<div id="choice"'), 'last, so on top');
});

test('the page\'s top-level blocks are balanced: each dialog closes before the next begins', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    const body = page.slice(page.indexOf('<body'), page.indexOf('<script src="src/config.js"'));
    let depth = 0;
    const tops = [];
    for (const m of body.matchAll(/<(\/?)div\b([^>]*)>/g)) {
        if (m[1]) { depth--; continue; }
        if (depth === 0) tops.push((/id="([^"]+)"/.exec(m[2]) || [])[1]);
        depth++;
    }
    assert.equal(depth, 0);
    for (const id of ['list', 'title', 'person', 'about', 'exit', 'choice', 'busy']) assert.ok(tops.includes(id), id + ' at the top level');
});

test('the details\' buttons (Episódios / Coleção) under the photos, the chosen one marked; none: hidden', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPauseInfo({ label: '', name: 'Mentiras', people: [], actions: [{ id: 'episodes', label: 'Episódios', selected: true }] });
    const row = doc.nodes['pause-actions'];
    assert.equal(row.style.display, '');
    assert.deepEqual(row.children.map((li) => [li.textContent, li.className]), [['Episódios', 'selected']]);
    ui.showPauseInfo({ label: '', name: 'Duna', people: [], actions: [] });
    assert.equal(row.style.display, 'none');
});

test('Sobre: its rows, the admin QR with the address, the TMDB credit, the update button and its answer', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showAbout({ title: 'tvlive', rows: [{ label: 'Esta TV', value: 'Sala · UN50' }, { label: 'Versões', value: 'app 1 · servidor 2' }],
        qr: 'data:image/png;base64,AAA', hint: 'Aponte a câmera', url: 'admin.test', credit: 'TMDB', button: 'Verificar atualização',
        status: 'Você está na versão mais recente (1)' });
    assert.equal(doc.nodes.about.style.display, '');
    assert.deepEqual(doc.nodes['about-rows'].children.map((li) => li.children.map((c) => c.textContent)),
        [['Esta TV', 'Sala · UN50'], ['Versões', 'app 1 · servidor 2']]);
    assert.equal(doc.nodes['about-qr'].attrs.src, 'data:image/png;base64,AAA');
    assert.equal(doc.nodes['about-url'].textContent, 'admin.test');
    assert.equal(doc.nodes['about-credit'].textContent, 'TMDB');
    assert.equal(doc.nodes['about-check'].textContent, 'Verificar atualização');
    assert.equal(doc.nodes['about-status'].textContent, 'Você está na versão mais recente (1)');
    ui.hideAbout();
    assert.equal(doc.nodes.about.style.display, 'none');
});

test('the menu\'s side panel leaves out the QR code and versions (they are on Sobre)', () => {
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    assert.match(css, /#info \.setup\s*\{\s*display:\s*none/);
});

test('the pause screen shows ‹ › beside the cast when there are more people that way', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const people = [{ name: 'Zendaya', character: 'Chani', photo: '' }];
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: '', people, castMore: { left: false, right: true } });
    assert.equal(doc.nodes['cast-left'].style.visibility, 'hidden');
    assert.equal(doc.nodes['cast-right'].style.visibility, 'visible');
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: '', people, castMore: { left: true, right: false } });
    assert.equal(doc.nodes['cast-left'].style.visibility, 'visible');
    assert.equal(doc.nodes['cast-right'].style.visibility, 'hidden');
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: '', people }); // no castMore: none
    assert.equal(doc.nodes['cast-left'].style.visibility, 'hidden');
    assert.equal(doc.nodes['cast-right'].style.visibility, 'hidden');
});

test('pointerTarget on the cast marks: cast-more, -1 for ‹ and 1 for ›', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const left = node('SPAN', { id: 'cast-left' });
    const right = node('SPAN', { id: 'cast-right' });
    node('BODY', {}, [node('DIV', { id: 'pauseinfo' }, [left, node('UL', { id: 'pause-cast' }), right])]);
    assert.deepEqual(plain(pointerTarget(left)), { target: 'cast-more', index: -1 });
    assert.deepEqual(plain(pointerTarget(right)), { target: 'cast-more', index: 1 });
});

test('the page has the cast marks around the cast row', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    assert.match(page, /id="cast-left"[^]*id="pause-cast"[^]*id="cast-right"/);
});

test('Sobre draws the release notes: version and date, then one bullet per line', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showAbout({ title: 'tvlive', rows: [], notesTitle: 'Novidades',
        notes: [{ version: '0.46.0', date: '10/12/2026', lines: ['Um', 'Dois'] }, { version: '0.45.0', date: '10/12/2026', lines: ['Três'] }] });
    assert.equal(doc.nodes['about-notes-title'].textContent, 'Novidades');
    const items = doc.nodes['about-notes'].children;
    assert.equal(items.length, 2);
    assert.equal(items[0].childNodes[0].textContent, '0.46.0 · 10/12/2026');
    const bullets = items[0].childNodes[1];
    assert.equal(bullets.tagName.toUpperCase(), 'UL', 'the lines as a bulleted list');
    assert.deepEqual(bullets.children.filter((li) => li.style.display !== 'none').map((li) => li.textContent), ['Um', 'Dois']);
    assert.deepEqual(items[1].childNodes[1].children.filter((li) => li.style.display !== 'none').map((li) => li.textContent), ['Três']);
    ui.showAbout({ title: 'tvlive', rows: [], notes: [] });
    assert.equal(doc.nodes['about-notes-box'].style.display, 'none', 'no notes: no section');
});

test('Sobre\'s notes scroll: ↑/↓ move them, ▲ ▼ show there is more that way', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showAbout({ title: 'tvlive', rows: [], notesTitle: 'Novidades', notes: [{ version: '0.46.0', date: 'd', lines: ['Um'] }] });
    const box = doc.nodes['about-notes-box'];
    box.scrollTop = 0;
    box.scrollHeight = 500;
    box.clientHeight = 300;
    ui.scrollAboutNotes(0); // just the marks
    assert.equal(doc.nodes['about-notes-up'].style.visibility, 'hidden');
    assert.equal(doc.nodes['about-notes-down'].style.visibility, 'visible');
    ui.scrollAboutNotes(1);
    assert.equal(box.scrollTop, 120);
    ui.scrollAboutNotes(1);
    assert.equal(box.scrollTop, 200, 'not past the end');
    assert.equal(doc.nodes['about-notes-up'].style.visibility, 'visible');
    assert.equal(doc.nodes['about-notes-down'].style.visibility, 'hidden');
    ui.scrollAboutNotes(-1);
    ui.scrollAboutNotes(-1);
    assert.equal(box.scrollTop, 0, 'not before the start');
});

test('webOS draws the ellipsis (…) from a font that sits it on the baseline; Samsung keeps its font', () => {
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    const face = /@font-face\s*\{[^}]*font-family:\s*"tvlive-ellipsis"[^}]*\}/.exec(css);
    assert.ok(face, 'the ellipsis font');
    assert.match(face[0], /unicode-range:\s*U\+2026\s*;/, 'only the … character');
    assert.match(face[0], /src:\s*url\("data:font\/woff;base64,[A-Za-z0-9+/=]+"\)/, 'embedded: no file to fetch');
    assert.match(css, /html\.webos body\s*\{\s*font-family:\s*"tvlive-ellipsis",\s*"SamsungOneUI"/, 'first on webOS, the usual fonts after it');
    assert.doesNotMatch(css, /html:not\(\.webos\)[^{]*\{[^}]*tvlive-ellipsis/);
});

test('the pause screen shows the series\' synopsis under the episode\'s, and gives the episode\'s a line less', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPauseInfo({ label: 'x', name: 'Mentiras', synopsis: 'Jonas mente…', seriesSynopsis: 'A série: Em Winden…', people: [] });
    assert.equal(doc.nodes['pause-series'].textContent, 'A série: Em Winden…');
    assert.equal(doc.nodes['pause-series'].style.display, '');
    assert.match(doc.nodes.pauseinfo.className, /with-series/);
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: 'Paul…', people: [] }); // a movie
    assert.equal(doc.nodes['pause-series'].style.display, 'none');
    assert.doesNotMatch(doc.nodes.pauseinfo.className, /with-series/);
});

test('Atores: its head, its entry in the menu, actor rows without number or star, and the reason it is empty', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const v = listView('actors');
    v.menu.items.push({ id: 'actors', selected: true });
    v.channels.items = [{ number: 5000000, name: 'Bruno Garcia', actor: true, titles: 2, selected: true }];
    ui.showList(v);
    assert.equal(doc.nodes['list-group'].textContent, 'Atores');
    const menuRows = doc.nodes['list-menu'].children;
    assert.equal(menuRows[menuRows.length - 1].textContent, 'Atores');
    const row = doc.nodes['list-items'].children[0];
    assert.deepEqual(row.className.split(' ').filter(Boolean).sort(), ['nostar', 'selected', 'vod']);
    v.channels.items = [];
    v.empty = 'list.actorsNeedTmdb';
    ui.showList(v);
    assert.equal(doc.nodes['list-empty'].textContent, 'Atores precisa do TMDB ligado no servidor');
    delete v.empty;
    ui.showList(v);
    assert.equal(doc.nodes['list-empty'].textContent, 'Nenhum ator ainda: os atores aparecem aqui ao abrir filmes e séries');
});

test('the skip button: shown with its label, hidden with none; the pointer on it is the skip target', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showSkip('Pular abertura');
    assert.equal(doc.nodes['skip-label'].textContent, 'Pular abertura', 'the label beside the icon');
    assert.equal(doc.nodes.skip.style.display, '');
    ui.showSkip('');
    assert.equal(doc.nodes.skip.style.display, 'none');
    const skip = node('DIV', { id: 'skip' });
    node('BODY', {}, [skip]);
    assert.deepEqual(plain(W.TvLive.Ui.pointerTarget(skip)), { target: 'skip', index: 0 });
});

test('the skip button carries a skip icon before its label', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    const m = /<div id="skip"[^>]*>(.*?)<\/div>/.exec(page);
    assert.ok(m, 'the button');
    assert.match(m[1], /^<svg [^>]*class="icon"[^>]*>.*<\/svg><span id="skip-label"><\/span>$/, 'icon, then the label');
});

test('the menu row of a phone (wider than the screen) scrolls so the entry with the cursor shows', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const v = listView('all');
    v.menu.items = ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites'].map((id) => ({ id, selected: id === 'radios' }));
    ui.showList(v); // the rows exist now; lay them out as a phone would: 150 px each in a 400 px row
    const menu = doc.nodes['list-menu'];
    menu.children.forEach((li, i) => { li.offsetLeft = i * 150; li.offsetWidth = 150; });
    menu.clientWidth = 400;
    menu.scrollWidth = 1200;
    menu.scrollLeft = 0;
    ui.showList(v);
    assert.equal(menu.scrollLeft, 6 * 150 - (400 - 150) / 2, 'Radios centred in the row');
    menu.scrollWidth = 400; // a menu that fits (the TV's column): left alone
    menu.scrollLeft = 0;
    ui.showList(v);
    assert.equal(menu.scrollLeft, 0);
});

test('the phone menu row is the reference of its entries\' positions (position: relative), so centring is exact', () => {
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    assert.match(css, /html\.portrait #list-menu \{[^}]*position: relative/);
});
