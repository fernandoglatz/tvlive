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

// 2026-12-17 (Samsung, a live preview on Canais): the old list hides under the home
// (html.home-first #list {visibility: hidden}); an inline "visible" on its EPG tags and
// arrows beat that, and they showed through the see-through top. Shown, they inherit.
test('the list never forces its EPG tags or arrows visible: hidden with the list, they stay hidden', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const v = listView('all');
    v.channels.more = { above: true, below: true };
    v.groups.more = { above: true, below: true };
    ui.showList(v);
    const li = doc.nodes['list-items'].children[0];
    assert.equal(li.childNodes[6].className, 'epg');
    assert.notEqual(li.childNodes[6].style.visibility, 'visible', 'the EPG tag inherits the list\'s visibility');
    assert.notEqual(li.childNodes[6].style.visibility, 'hidden', 'a channel with a guide shows its tag');
    for (const id of ['ch-up', 'ch-down', 'gr-up', 'gr-down']) {
        assert.notEqual(doc.nodes[id].style.visibility, 'visible', id + ' inherits');
        assert.notEqual(doc.nodes[id].style.visibility, 'hidden', id + ' shows: more that way');
    }
    v.channels.items[0].epg = false;
    v.channels.more = { above: false, below: false };
    ui.showList(v);
    assert.equal(doc.nodes['list-items'].children[0].childNodes[6].style.visibility, 'hidden', 'no guide: no tag');
    assert.equal(doc.nodes['ch-up'].style.visibility, 'hidden');
});

// 2026-12-17 (Samsung): the page's buttons wrap into rows; ↓ from Continuar T3 E2 had to
// pass every button to the right to reach Trailer under it.
test('titleRowStep: the button on the next or previous row nearest across; none: stays; no layout: -1', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const box = doc.getElementById('title-buttons');
    const place = (left, top, width) => {
        const li = doc.createElement('LI');
        Object.assign(li, { offsetLeft: left, offsetTop: top, offsetWidth: width, offsetHeight: 80 });
        box.appendChild(li);
    };
    place(0, 0, 340); place(370, 0, 250); place(640, 0, 400); // Continuar T3 E2 · Episódios · Versão
    place(0, 100, 200); place(220, 100, 200); place(450, 100, 280); place(750, 100, 190); // Trailer · Elenco · ★ · Voltar
    assert.equal(ui.titleRowStep(0, 1), 3, 'Continuar ↓ Trailer');
    assert.equal(ui.titleRowStep(1, 1), 5, 'Episódios ↓ ★ (nearer across than Elenco)');
    assert.equal(ui.titleRowStep(2, 1), 6, 'Versão ↓ Voltar');
    assert.equal(ui.titleRowStep(5, -1), 1, '★ ↑ Episódios');
    assert.equal(ui.titleRowStep(3, -1), 0, 'Trailer ↑ Continuar');
    assert.equal(ui.titleRowStep(4, 1), 4, 'the last row: ↓ stays');
    assert.equal(ui.titleRowStep(0, -1), 0, 'the first row: ↑ stays');
    const flat = listDoc();
    const ui2 = W.TvLive.Ui.create(flat, setTimeout, clearTimeout, pt);
    flat.getElementById('title-buttons').appendChild(flat.createElement('LI')); // not laid out
    assert.equal(ui2.titleRowStep(0, 1), -1);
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

// 2026-12-17: Elenco has its page's background: the picture (shaded), or with the trailer
// playing behind only the shade; the paused movie's screen keeps its own (ui.css).
test('the pause screen behind Elenco: the page\'s picture, or the trailer showing through; else its own', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const box = doc.nodes.pauseinfo || doc.getElementById('pauseinfo');
    ui.showPauseInfo({ label: 'Elenco', name: 'Guerra Civil', people: [], backdrop: 'http://img/w1280/g.jpg' });
    assert.match(box.style.backgroundImage, /url\("http:\/\/img\/w1280\/g\.jpg"\)/);
    assert.equal(box.style.backgroundColor, '#0b0f14');
    ui.showPauseInfo({ label: 'Elenco', name: 'Guerra Civil', people: [], backdrop: 'http://img/w1280/g.jpg', preview: true });
    assert.doesNotMatch(box.style.backgroundImage, /url\(/, 'the trailer shows: only the shade');
    assert.match(box.style.backgroundImage, /rgba\(11,15,20,0\)/, 'see-through on the right');
    assert.equal(box.style.backgroundColor, 'transparent');
    ui.showPauseInfo({ label: 'Você está assistindo', name: 'Duna', people: [] }); // a paused movie
    assert.equal(box.style.backgroundImage, '', 'its own shade from ui.css');
    assert.equal(box.style.backgroundColor, '');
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
    // 2026-12-17 (Samsung): an <img> without an address, or a broken one, drew a frame and
    // the broken-picture icon over the circle: a blank picture instead, the circle shows.
    assert.match(cards[1].childNodes[0].getAttribute('src'), /^data:image\/gif;base64,/, 'no photo: a blank picture');
    assert.notEqual(cards[1].childNodes[0].style.visibility, 'hidden', 'the circle shows');
    const zendaya = cards[0].childNodes[0];
    zendaya.onerror.call(zendaya); // the photo fails to load
    assert.match(zendaya.getAttribute('src'), /^data:image\/gif;base64,/, 'a broken photo: the blank circle too');
    zendaya.onerror.call(zendaya); // the blank picture itself never loops
    ui.showPauseInfo({ label: 'x', name: 'Duna', synopsis: '', people: [{ name: 'Zendaya', character: 'Chani', photo: 'https://img/z2.jpg' }] });
    assert.equal(doc.nodes['pause-cast'].children[0].childNodes[0].getAttribute('src'), 'https://img/z2.jpg', 'a new photo still loads');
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
    for (const dialog of ['exit', 'choice', 'pin']) {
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

test('the PIN dialog: a dot per digit typed, the pad with the cursor, the error', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showPin({ title: 'PIN do administrador', name: 'Proibido', filled: 2, pad: ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '\u232B'], at: 3,
        error: 'PIN errado' });
    assert.equal(doc.nodes.pin.style.display, '');
    assert.equal(doc.nodes['pin-title'].textContent, 'PIN do administrador');
    assert.equal(doc.nodes['pin-name'].textContent, 'Proibido');
    assert.equal(doc.nodes['pin-dots'].textContent, '\u25CF \u25CF \u25CB \u25CB');
    const keys = doc.nodes['pin-pad'].children;
    assert.equal(keys.length, 11);
    assert.equal(keys[3].textContent, '4');
    assert.equal(keys[3].className, 'selected');
    assert.equal(keys[0].className, '');
    assert.equal(doc.nodes['pin-error'].textContent, 'PIN errado');
    ui.hidePin();
    assert.equal(doc.nodes.pin.style.display, 'none');
});

test('pointerTarget on the PIN pad: the key under the pointer; the dialog around it is a panel', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const key = node('LI', {});
    const dots = node('DIV', { id: 'pin-dots' });
    const pin = node('DIV', { id: 'pin' }, [node('DIV', { className: 'box' }, [dots, node('UL', { id: 'pin-pad' }, [node('LI', {}), node('LI', {}), key])])]);
    node('HTML', {}, [node('BODY', {}, [pin])]);
    assert.deepEqual(plain(pointerTarget(key)), { target: 'pin', index: 2 });
    assert.deepEqual(plain(pointerTarget(dots)), { target: 'panel', index: 0 });
});

// 2026-12-13: "Temporada 10 · 2026" (bold when picked) broke into two lines in a 340 px column.
test('a season row on the series page stays on one line, wide enough for "Temporada 10 · 2026"', () => {
    const css = require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
    const rule = (sel) => { const m = new RegExp(sel.replace(/[#.]/g, '\\$&') + '\\s*\\{([^}]*)\\}').exec(css); return m ? m[1] : ''; };
    assert.match(rule('#title-seasons li'), /white-space:\s*nowrap/);
    const width = Number((/width:\s*(\d+)px/.exec(rule('#title-seasons')) || [])[1]);
    assert.ok(width >= 420, 'column ' + width + ' px: 19 bold 34 px characters and the padding need about 420');
});

test('Em alta\'s screen: the highlighted title on top, rows of posters with ▶ / PIN marks, slid to the cursor', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showShelf({ title: 'Em alta', loading: false, message: '', top: 1,
        details: { name: 'Duna (2021)', meta: 'Ficção · 2h 35min', synopsis: 'Paul…', backdrop: 'http://img/b.jpg', image: 'http://img/p.jpg',
            people: 'Com Timothée Chalamet e Zendaya' },
        rows: [{ name: 'Nos cinemas', selected: false, start: 0, items: [{ title: 'X', image: 'http://img/x.jpg', mark: '', lazy: true }] },
        { name: 'Filmes em alta', selected: true, start: 2,
            items: [{ title: 'Duna', image: 'http://img/p.jpg', mark: 'play', selected: true }, { title: 'Outro', image: '', mark: '' },
                { title: 'Proibido', image: 'http://img/pp.jpg', tall: true, mark: 'lock' }] }] });
    assert.equal(doc.nodes.shelf.style.display, '');
    assert.equal(doc.nodes['shelf-title'].textContent, 'Em alta');
    assert.equal(doc.nodes['shelf-name'].textContent, 'Duna (2021)');
    assert.equal(doc.nodes['shelf-meta'].textContent, 'Ficção · 2h 35min');
    assert.equal(doc.nodes['shelf-synopsis'].textContent, 'Paul…');
    assert.equal(doc.nodes['shelf-people'].textContent, 'Com Timothée Chalamet e Zendaya');
    assert.equal(doc.nodes['shelf-backdrop'].getAttribute('src'), 'http://img/b.jpg');
    const rows = doc.nodes['shelf-rows'].children;
    assert.equal(rows.length, 2);
    assert.equal(doc.nodes['shelf-rows'].style.transform, 'translateY(-260px)', 'one row up: the cursor\'s at the top');
    assert.equal(doc.nodes['shelf-rows'].style.webkitTransform, 'translateY(-260px)', 'older TVs');
    assert.equal(rows[1].className, 'selected');
    assert.equal(rows[1].childNodes[0].textContent, 'Filmes em alta');
    const strip = rows[1].childNodes[1];
    assert.equal(strip.className, 'shelf-posters');
    assert.equal(strip.style.transform, 'translateX(-688px)', 'two cards to the left');
    const posters = strip.children;
    assert.equal(posters[0].className, 'selected');
    assert.equal(posters[0].childNodes[0].getAttribute('src'), 'http://img/p.jpg');
    assert.deepEqual(posters.map((p) => p.childNodes[1].textContent), ['\u25B6', '', 'PIN']);
    assert.deepEqual(posters.map((p) => p.childNodes[2].textContent), ['Duna', 'Outro', 'Proibido']);
    assert.equal(posters[1].childNodes[0].getAttribute('src'), null, 'no picture: the plain card');
    assert.equal(posters[2].className, 'tall', 'a poster inside the wide card');
    assert.equal(rows[0].childNodes[1].children[0].childNodes[0].getAttribute('src'), null, 'far away: not loaded yet');
    ui.showShelf({ title: 'Em alta', top: 0, rows: [{ name: 'Nos cinemas', start: 0, items: [{ title: 'X', image: 'http://img/x.jpg', mark: '' }] }] });
    assert.equal(rows[0].childNodes[1].children[0].childNodes[0].getAttribute('src'), 'http://img/x.jpg', 'close now: loaded');
    ui.showShelf({ title: 'Em alta', top: 1, rows: [{ name: 'Nos cinemas', start: 0, items: [{ title: 'X', image: 'http://img/x.jpg', mark: '', lazy: true }] }] });
    assert.equal(rows[0].childNodes[1].children[0].childNodes[0].getAttribute('src'), 'http://img/x.jpg', 'loaded once: kept');
    ui.showShelf({ title: 'Em alta', loading: true, message: '', details: null, rows: [], top: 0 });
    assert.equal(doc.nodes['shelf-message'].textContent, 'Carregando…');
    ui.hideShelf();
    assert.equal(doc.nodes.shelf.style.display, 'none');
});

test('pointerTarget on Em alta: the poster under the pointer, as its row × 100000 + its place', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const poster = node('LI', {});
    const row2 = node('LI', {}, [node('DIV', { className: 'name' }), node('UL', { className: 'shelf-posters' }, [node('LI', {}), poster])]);
    const rows = node('UL', { id: 'shelf-rows' }, [node('LI', {}, [node('DIV'), node('UL', { className: 'shelf-posters' }, [])]), row2]);
    const top = node('DIV', { id: 'shelf-name' });
    node('HTML', {}, [node('BODY', {}, [node('DIV', { id: 'shelf' }, [top, node('DIV', { id: 'shelf-view' }, [rows])])])]);
    assert.deepEqual(plain(pointerTarget(poster)), { target: 'shelf', index: 100001 });
    assert.deepEqual(plain(pointerTarget(top)), { target: 'panel', index: 0 });
});


test('the home draws its bar: the tabs in order, the selected one, the bar focused, the clock', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, rows: [], bar: { focus: true, clock: '01:47',
        tabs: [{ id: 'search', label: 'Buscar' }, { id: 'home', label: 'Início', selected: true }, { id: 'info', label: 'Sobre', icon: true }] } });
    const tabs = doc.nodes['home-tabs'].children;
    assert.deepEqual(tabs.map((li) => li.textContent), ['Buscar', 'Início', 'Sobre']);
    assert.deepEqual(tabs.map((li) => li.className), ['', 'selected focus', 'icon']);
    assert.equal(doc.nodes['home-clock'].textContent, '01:47');
    ui.showHome({ title: '', top: 0, rows: [], bar: { focus: false, clock: '', tabs: [{ id: 'home', label: 'Início', selected: true }] } });
    assert.equal(doc.nodes['home-tabs'].children[0].className, 'selected', 'the bar not focused: selected only');
});

test('home cards: a channel\'s logo whole, a poster, a backdrop; a second line and the progress bar', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, rows: [{ name: 'Continuar assistindo', selected: true, start: 0, items: [
        { title: 'Globo', image: 'http://l/globo', shape: 'logo', selected: true },
        { title: 'Dark', image: 'http://p/dark', shape: 'tall', progress: 0.3, sub: 'Novos episódios · T2 E5' },
        { title: 'Duna', image: 'http://c/duna', shape: 'wide' }, { title: 'Zendaya', image: 'http://p/z', shape: 'round' }] }] });
    const cards = doc.nodes['shelf-rows'].children[0].childNodes[1].children;
    assert.deepEqual(cards.map((c) => c.className), ['selected logo', 'poster-card', 'wide', 'round']);
    assert.equal(cards[1].childNodes[3].textContent, 'Novos episódios · T2 E5');
    assert.equal(cards[1].childNodes[4].style.display, '');
    assert.equal(cards[1].childNodes[4].firstChild.style.width, '30%');
    assert.equal(cards[0].childNodes[4].style.display, 'none', 'no progress: no bar');
});

test('pointerTarget on a tab of the home', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const tab = node('LI', {});
    node('HTML', {}, [node('BODY', {}, [node('DIV', { id: 'shelf' }, [node('UL', { id: 'home-tabs' }, [node('LI', {}), tab])])])]);
    assert.deepEqual(plain(pointerTarget(tab)), { target: 'home-tab', index: 1 });
});

test('the channel strip: the group\'s name over a row of channel cards, slid to the cursor', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showStrip({ name: 'Abertos', start: 1, items: [{ title: 'Globo', image: 'http://l/g', shape: 'logo', sub: 'Mais Você', progress: 0.5 },
        { title: 'SBT', image: '', shape: 'logo', selected: true }] });
    assert.equal(doc.nodes.strip.style.display, '');
    assert.equal(doc.nodes['strip-name'].textContent, 'Abertos');
    const cards = doc.nodes['strip-cards'].children;
    assert.deepEqual(cards.map((c) => c.className), ['logo', 'selected logo']);
    assert.equal(cards[0].childNodes[3].textContent, 'Mais Você');
    assert.equal(doc.nodes['strip-cards'].style.transform, 'translateX(-344px)');
    ui.hideStrip();
    assert.equal(doc.nodes.strip.style.display, 'none');
});

test('the home\'s top: a channel\'s logo large when it has no picture; a card whose picture fails is a plain card', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: { name: 'OFF', meta: 'Canal 422', logo: 'http://l/off.png', backdrop: '' },
        rows: [{ name: 'Favoritos', start: 0, items: [{ title: 'OFF', image: 'http://l/off.png', shape: 'logo' }] }] });
    assert.equal(doc.nodes['shelf-logo'].getAttribute('src'), 'http://l/off.png');
    assert.equal(doc.nodes['shelf-logo'].style.display, '');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: { name: 'Duna', backdrop: 'http://b/d.jpg', logo: '' }, rows: [] });
    assert.equal(doc.nodes['shelf-logo'].style.display, 'none', 'a picture: no logo');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: null,
        rows: [{ name: 'X', start: 0, items: [{ title: 'Broken', image: 'http://x/404.jpg', shape: 'tall' }] }] });
    const img = doc.nodes['shelf-rows'].children[0].childNodes[1].children[0].childNodes[0];
    img.onerror();
    assert.equal(img.style.visibility, 'hidden', 'a picture that fails to load: hidden');
});

// 2026-12-16, a Samsung: the trailer played (sound) under the title's picture: the picture's
// own visibility (set on every draw) beat the stylesheet's #shelf.preview rule.
test('the home\'s top: while a trailer or channel previews, its picture and logo are hidden', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, preview: true, details: { name: 'Duna', backdrop: 'http://b/d.jpg', logo: '' }, rows: [] });
    assert.equal(doc.nodes.shelf.className, 'preview');
    assert.equal(doc.nodes['shelf-backdrop'].style.visibility, 'hidden', 'the trailer shows through');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, preview: true, details: { name: 'OFF', backdrop: '', logo: 'http://l/off.png' }, rows: [] });
    assert.equal(doc.nodes['shelf-logo'].style.visibility, 'hidden', 'a channel: its logo too');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: { name: 'Duna', backdrop: 'http://b/d.jpg', logo: '' }, rows: [] });
    assert.equal(doc.nodes['shelf-backdrop'].style.visibility, 'visible', 'the preview over: the picture is back');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: { name: 'OFF', backdrop: '', logo: 'http://l/off.png' }, rows: [] });
    assert.equal(doc.nodes['shelf-logo'].style.visibility, 'visible');
});

test('the title page over a background trailer: see-through, no poster; its picture back after', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showTitle({ name: 'Duna', image: 'http://p/d.jpg', backdrop: 'http://b/d.jpg', buttons: ['Assistir'], preview: true }, 0);
    assert.equal(doc.nodes.title.className, 'preview');
    assert.ok(!/url\(/.test(doc.nodes.title.style.backgroundImage), 'no picture over the trailer');
    assert.equal(doc.nodes['title-poster'].style.display, 'none');
    ui.showTitle({ name: 'Duna', image: 'http://p/d.jpg', backdrop: 'http://b/d.jpg', buttons: ['Assistir'] }, 0);
    assert.equal(doc.nodes.title.className, '');
    assert.ok(/url\("http:\/\/b\/d.jpg"\)/.test(doc.nodes.title.style.backgroundImage));
    assert.equal(doc.nodes['title-poster'].style.display, '');
});

test('the home\'s top: "A seguir" goes last, under the programme', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, rows: [], details: { name: 'ESPN 1', meta: 'Canal 192 · 01:30–04:00', synopsis: 'Jogo',
        after: 'A seguir: 04:00 Programação' } });
    assert.equal(doc.nodes['shelf-after'].textContent, 'A seguir: 04:00 Programação');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, rows: [], details: { name: 'Duna' } });
    assert.equal(doc.nodes['shelf-after'].textContent, '');
});

// --- Home fixes (2026-12-14) ---

const uiCss = () => require('fs').readFileSync(require('path').join(__dirname, '..', 'src', 'ui.css'), 'utf8');
// cssRule(css, selector): the body of the rule that starts a line with selector.
const cssRule = (css, selector) => {
    const at = css.indexOf('\n' + selector + ' {');
    return at < 0 ? '' : css.slice(at, css.indexOf('}', at));
};

test('the home bar sits above the top area, so the pointer reaches every tab', () => {
    const css = uiCss();
    assert.match(cssRule(css, '#home-bar'), /z-index:\s*[2-9]/, 'the bar is stacked over the hero');
    assert.doesNotMatch(cssRule(css, '#shelf .head'), /z-index/, 'the hero stays under it');
});

test('home first: the old list\'s panels are never visible; the search box still can be', () => {
    const css = uiCss();
    assert.match(css, /html\.home-first #list,\s*html\.home-first #info,\s*html\.home-first #stats\s*\{[^}]*visibility:\s*hidden/);
    assert.match(css, /html\.home-first #search-input\s*\{[^}]*visibility:\s*visible/);
});

// 2026-12-21: the home (#shelf: full screen, opaque, after #list in the page) covered the
// search box: what was typed never showed.
test('home first: the search box is stacked over the home, under its bar', () => {
    const rule = cssRule(uiCss(), 'html.home-first #search-input');
    assert.match(rule, /position:\s*fixed/, 'out of the hidden list\'s column');
    assert.match(rule, /z-index:\s*([3-9]|\d\d)/, 'over the home and its bar (z-index 2)');
    const top = /top:\s*(\d+)px/.exec(rule);
    assert.ok(top && Number(top[1]) >= 116, 'under the bar (40 + 76 px)');
});

test('home first on a phone: the search box fits the 1080 px wide screen', () => {
    const rule = cssRule(uiCss(), 'html.portrait.home-first #search-input');
    assert.match(rule, /left:\s*24px/);
    assert.match(rule, /right:\s*24px/);
    assert.match(rule, /width:\s*auto/, 'not the TV\'s 1100 px');
});

test('Atores: a compact home (no top area, the rows start under the bar)', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, compact: true, details: null, rows: [] });
    assert.match(doc.nodes.shelf.className, /(^|\s)compact(\s|$)/);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: null, rows: [] });
    assert.doesNotMatch(doc.nodes.shelf.className, /compact/);
    const css = uiCss();
    assert.match(css, /#shelf\.compact \.head[^{]*\{[^}]*display:\s*none/);
    assert.match(cssRule(css, '#shelf.compact #shelf-view'), /top:\s*1\d\dpx/);
});

test('Sobre in the home: the home makes room (its bar only), Sobre sits under it; its button shows the cursor', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, about: true, details: null, rows: [] });
    assert.match(doc.nodes.shelf.className, /(^|\s)about(\s|$)/);
    ui.showAbout({ title: 'tvlive', rows: [], notes: [], embedded: true, focus: false, button: 'Verificar atualização' });
    assert.match(doc.nodes.about.className, /(^|\s)embedded(\s|$)/);
    assert.doesNotMatch(doc.nodes['about-check'].className, /focus/);
    ui.showAbout({ title: 'tvlive', rows: [], notes: [], embedded: true, focus: true, button: 'Verificar atualização' });
    assert.match(doc.nodes['about-check'].className, /(^|\s)focus(\s|$)/);
    ui.showAbout({ title: 'tvlive', rows: [], notes: [], focus: true });
    assert.doesNotMatch(doc.nodes.about.className, /embedded/, 'its own screen');
    const css = uiCss();
    assert.match(css, /#shelf\.about \{[^}]*background:\s*transparent[^}]*pointer-events:\s*none/);
    assert.match(css, /#shelf\.about #home-bar \{[^}]*pointer-events:\s*auto/);
    assert.match(css, /#about\.embedded \.text \{[^}]*top:\s*1\d\dpx/);
});

test('pointerTarget on Sobre\'s Verificar atualização', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const check = node('SPAN', { id: 'about-check' });
    node('HTML', {}, [node('BODY', {}, [node('DIV', { id: 'about' }, [node('DIV', {}, [check])])])]);
    assert.deepEqual(plain(pointerTarget(check)), { target: 'about-check', index: 0 });
});

test('Sobre\'s notes say whether they moved (↑ at their top goes back to the bar)', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const box = doc.getElementById('about-notes-box');
    Object.assign(box, { scrollHeight: 1000, clientHeight: 400, scrollTop: 0 });
    assert.equal(ui.scrollAboutNotes(-1), false, 'at the top');
    assert.equal(ui.scrollAboutNotes(1), true);
    assert.equal(ui.scrollAboutNotes(-1), true);
});

test('the channel strip: the guide panel over it, and its buttons with the cursor', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showStrip({ name: 'Abertos', start: 0, focus: 'actions', hint: '↑ Favoritos e qualidade',
        info: { title: 'SBT · Canal 2 · FHD', now: '10:00–11:00  Programa do Ratinho', progress: 0.25, desc: 'Entrevistas', next: 'A seguir: 11:00 SBT Brasil' },
        actions: [{ label: '★ Adicionar aos favoritos', selected: false }, { label: 'Qualidade: FHD', selected: true }],
        items: [{ title: 'SBT', image: '', shape: 'logo' }] });
    assert.equal(doc.nodes['strip-title'].textContent, 'SBT · Canal 2 · FHD');
    assert.equal(doc.nodes['strip-now'].textContent, '10:00–11:00  Programa do Ratinho');
    assert.equal(doc.nodes['strip-progress'].firstChild.style.width, '25%');
    assert.equal(doc.nodes['strip-desc'].textContent, 'Entrevistas');
    assert.equal(doc.nodes['strip-next'].textContent, 'A seguir: 11:00 SBT Brasil');
    assert.deepEqual(doc.nodes['strip-actions'].children.map((li) => [li.textContent, li.className]),
        [['★ Adicionar aos favoritos', ''], ['Qualidade: FHD', 'selected']]);
    assert.equal(doc.nodes['strip-hint'].style.display, 'none', 'in the buttons: no hint');
    ui.showStrip({ name: 'Abertos', start: 0, focus: 'cards', hint: '↑ Favoritos e qualidade', info: { title: 'Globo · Canal 1', now: '', progress: 0, desc: '', next: '' },
        actions: [{ label: '★ Adicionar aos favoritos', selected: false }], items: [] });
    assert.equal(doc.nodes['strip-hint'].textContent, '↑ Favoritos e qualidade');
    assert.equal(doc.nodes['strip-hint'].style.display, '');
    assert.equal(doc.nodes['strip-progress'].style.display, 'none', 'no programme: no bar');
});

test('pointerTarget on a button over the channel strip', () => {
    const { pointerTarget } = W.TvLive.Ui;
    const b = node('LI', {});
    node('HTML', {}, [node('BODY', {}, [node('DIV', { id: 'strip' }, [node('UL', { id: 'strip-actions' }, [node('LI', {}), b])])])]);
    assert.deepEqual(plain(pointerTarget(b)), { target: 'strip-action', index: 1 });
});

test('the home\'s background trailer: the top lets the picture through; the classes combine', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, preview: true, details: null, rows: [] });
    assert.equal(doc.nodes.shelf.className, 'preview');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, compact: true, preview: true, details: null, rows: [] });
    assert.equal(doc.nodes.shelf.className, 'compact preview');
    ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: null, rows: [] });
    assert.equal(doc.nodes.shelf.className, '');
    const css = uiCss();
    assert.match(css, /#shelf\.preview \{[^}]*background:\s*transparent/);
    assert.match(css, /#shelf\.preview #shelf-backdrop[^{]*\{[^}]*visibility:\s*hidden/);
});

test('the web player\'s Back button: in the page, hidden at first, top left over everything', () => {
    const page = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    assert.match(page, /<button id="back" type="button" style="display:none">/);
    const rule = cssRule(uiCss(), '#back');
    assert.match(rule, /left:\s*24px/);
    assert.match(rule, /top:\s*24px/);
    assert.match(rule, /z-index:\s*9/);
});

test('the page of a title the playlist lacks says where to watch it under its details; none leaves no gap', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    ui.showTitle({ name: 'Outro', meta: 'Drama', where: 'Onde assistir: Netflix', buttons: ['Voltar'] }, 0);
    assert.equal(doc.nodes['title-where'].textContent, 'Onde assistir: Netflix');
    ui.showTitle({ name: 'Duna', buttons: ['Assistir'] }, 0);
    assert.equal(doc.nodes['title-where'].textContent, '', 'none left over from the page before');
    assert.match(uiCss(), /#title-where:empty\s*\{\s*display:\s*none/);
    const html = require('fs').readFileSync(require('path').join(__dirname, '..', 'app.html'), 'utf8');
    assert.ok(html.indexOf('id="title-meta"') < html.indexOf('id="title-where"') &&
        html.indexOf('id="title-where"') < html.indexOf('id="title-synopsis"'), 'under the genre line, above the synopsis');
});

// 2026-12-23: Câmeras showed 89 Rock's and Antena 1's logos on Mosaico and Poste jardim:
// the cards drawn there for Rádios kept their picture until the camera's frame loaded (a
// browser shows an <img>'s old picture while its new one loads).
test('a card showing another item hides the old picture until its own loads; the same item keeps it', () => {
    const doc = listDoc();
    const ui = W.TvLive.Ui.create(doc, setTimeout, clearTimeout, pt);
    const home = (item) => ui.showHome({ title: '', top: 0, bar: { tabs: [] }, details: null, rows: [{ name: 'R', start: 0, items: [item] }] });
    home({ title: '89 Rock', image: 'http://l/89.png', shape: 'logo' });
    const img = doc.nodes['shelf-rows'].children[0].childNodes[1].children[0].childNodes[0];
    img.onload.call(img);
    assert.equal(img.style.visibility, 'visible');
    home({ title: 'Mosaico', image: 'http://s/frame/1.jpg?t=1', shape: 'logo' });
    assert.equal(img.getAttribute('src'), 'http://s/frame/1.jpg?t=1');
    assert.equal(img.style.visibility, 'hidden', 'the radio\'s logo must not show under the camera');
    home({ title: 'Mosaico', image: 'http://s/frame/1.jpg?t=1', shape: 'logo' });
    assert.equal(img.style.visibility, 'hidden', 'a redraw before it loads: still hidden');
    img.onload.call(img);
    assert.equal(img.style.visibility, 'visible', 'its own picture: shown');
    home({ title: 'Mosaico', image: 'http://s/frame/1.jpg?t=2', shape: 'logo' });
    assert.equal(img.style.visibility, 'visible', 'the same camera\'s next frame: no blink');
});

// 2026-12-23: the blue/red messages go at the bottom right, like a desktop notification, over
// every other element (the home, the list and the title pages covered the old top box).
test('the message box is a bottom-right notification over everything else', () => {
    const css = require('node:fs').readFileSync(require('node:path').join(__dirname, '..', 'src', 'ui.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
    const rule = (sel) => {
        const m = new RegExp('(^|\\n)' + sel.replace(/[#.]/g, '\\$&') + '\\s*\\{([^}]*)\\}').exec(css);
        return m ? m[2] : '';
    };
    const box = rule('#message');
    assert.match(box, /position:\s*fixed/);
    assert.match(box, /right:\s*\d+px/);
    assert.match(box, /bottom:\s*\d+px/);
    assert.doesNotMatch(box, /top:/, 'not at the top any more');
    const own = Number(/z-index:\s*(\d+)/.exec(box)[1]);
    const others = [...css.matchAll(/([^{}]+)\{([^}]*z-index:\s*(\d+)[^}]*)\}/g)].filter((m) => !/#message/.test(m[1])).map((m) => Number(m[3]));
    assert.ok(others.length > 0);
    assert.ok(own > Math.max(...others), 'z-index ' + own + ' over every other (' + Math.max(...others) + ')');
});
