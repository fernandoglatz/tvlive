'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { load, plain } = require('./helpers');

const W = load(['channels.js']);
const ListNav = W.TvLive.ListNav;

// n channels per group, numbered 1.. in list order.
function list(groups) {
    const out = [];
    Object.keys(groups).forEach((g) => {
        for (let i = 0; i < groups[g]; i++) {
            out.push({ number: out.length + 1, name: g + ' ' + (i + 1), group: g });
        }
    });
    return out;
}

const names = (items) => items.map((x) => x.name);

test('opens on the current channel, inside its group, with the channels column focused', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 3); // News 1
    const v = plain(nav.view(10));
    assert.equal(v.focus, 'channels');
    assert.equal(v.group, 'News');
    assert.deepEqual(names(v.channels.items), ['News 1', 'News 2']);
    assert.equal(v.channels.items[0].selected, true);
    assert.deepEqual(v.groups.items.map((g) => g.name), ['Cams', 'News']);
    assert.equal(v.groups.items[1].selected, true);
    assert.equal(v.position, 1);
    assert.equal(v.total, 2);
});

test('up and down move inside the group and wrap', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 0);
    nav.down(); nav.down();
    assert.equal(plain(nav.view(10)).position, 3);
    nav.down();
    assert.equal(plain(nav.view(10)).position, 1, 'wraps to the top');
    nav.up();
    assert.equal(plain(nav.view(10)).position, 3, 'wraps to the bottom');
    assert.equal(plain(nav.view(10)).group, 'Cams', 'never leaves the group');
});

test('right focuses the groups; up/down there switch group and show its channels', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2, Kids: 1 }), 1);
    nav.right();
    let v = plain(nav.view(10));
    assert.equal(v.focus, 'groups');
    nav.down();
    v = plain(nav.view(10));
    assert.equal(v.group, 'News');
    assert.deepEqual(names(v.channels.items), ['News 1', 'News 2']);
    assert.equal(v.position, 1, 'a new group starts at its first channel');
    nav.up(); nav.up();
    assert.equal(plain(nav.view(10)).group, 'Kids', 'groups wrap');
});

test('enter on a group goes back to its channels; enter on a channel returns its list index', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 0);
    nav.right();
    nav.down();
    assert.deepEqual(plain(nav.enter()), { type: 'group' }, 'enter on a group does not tune');
    assert.equal(plain(nav.view(10)).focus, 'channels');
    nav.down();
    assert.equal(nav.enter().item.number, 5, 'News 2 is the fifth channel of the list');
});

test('left walks groups → channels → star → menu, right goes back to the channels', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 0);
    nav.right();
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'channels');
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'star');
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'menu');
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'menu', 'the menu is the leftmost column');
    nav.right();
    assert.equal(plain(nav.view(10)).focus, 'channels', 'from the menu straight to the channels');
    nav.left();
    nav.right();
    assert.equal(plain(nav.view(10)).focus, 'channels', 'from the star back to its channel');
});

test('the star column moves with the channels and enter returns a star pick', () => {
    const nav = ListNav.create(list({ Cams: 3 }), 0);
    nav.left();
    nav.down();
    const v = plain(nav.view(10));
    assert.equal(v.focus, 'star');
    assert.equal(v.current.number, 2);
    const picked = nav.enter();
    assert.equal(picked.type, 'star');
    assert.equal(picked.item.number, 2);
    assert.equal(plain(nav.view(10)).focus, 'star', 'enter on a star keeps the focus');
});

test('an empty list has no stars: left goes straight to the menu', () => {
    const nav = ListNav.create([], -1);
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'menu');
    assert.equal(nav.enter().type, 'menu');
});

test('focusMenu puts the cursor in the menu from any column', () => {
    const nav = ListNav.create(list({ Cams: 3 }), 0);
    nav.right();
    nav.focusMenu();
    assert.equal(plain(nav.view(10)).focus, 'menu');
});

test('reload without the highlighted channel keeps the same row of its group', () => {
    const items = list({ Fav: 3 });
    const nav = ListNav.create(items, 1, { flat: 'Favoritos' });
    nav.reload([items[0], items[2]]);
    assert.equal(plain(nav.view(10)).current.number, 3, 'the next one moves up into the row');
    nav.reload([items[0]]);
    assert.equal(plain(nav.view(10)).current.number, 1, 'clamped to the last row');
});

test('a star focus on a list that empties falls back to the channels column', () => {
    const nav = ListNav.create(list({ Fav: 1 }), 0, { flat: 'Favoritos' });
    nav.left();
    nav.reload([]);
    const v = plain(nav.view(10));
    assert.equal(v.focus, 'channels');
    assert.equal(v.current, null);
    assert.equal(nav.enter(), null);
});

test('view renders only a window of rows around the selection', () => {
    const nav = ListNav.create(list({ Big: 40, Small: 2 }), 0);
    let v = plain(nav.view(10));
    assert.equal(v.channels.items.length, 10);
    assert.equal(v.channels.start, 0);
    assert.equal(v.channels.more.below, true);
    assert.equal(v.channels.more.above, false);
    for (let i = 0; i < 25; i++) nav.down();
    v = plain(nav.view(10));
    assert.equal(v.channels.start, 20, 'selection kept in the middle');
    assert.equal(v.channels.items.length, 10);
    assert.equal(v.channels.items.filter((x) => x.selected).map((x) => x.name)[0], 'Big 26');
    for (let i = 0; i < 14; i++) nav.down(); // Big 40
    v = plain(nav.view(10));
    assert.equal(v.channels.start, 30, 'clamped at the end');
    assert.equal(v.channels.more.below, false);
});

test('the groups column is windowed too', () => {
    const groups = {};
    for (let i = 1; i <= 30; i++) groups['G' + i] = 1;
    const nav = ListNav.create(list(groups), 29); // G30
    const v = plain(nav.view(8));
    assert.equal(v.groups.items.length, 8);
    assert.equal(v.groups.items[7].name, 'G30');
    assert.equal(v.groups.items[7].selected, true);
    assert.equal(v.groups.more.above, true);
});

test('reload keeps the highlighted channel by number, else the group, else the first group', () => {
    const before = list({ Cams: 3, News: 2 });
    const nav = ListNav.create(before, 4); // News 2 (number 5)
    nav.reload([{ number: 9, name: 'New', group: 'Cams' }].concat(before)); // shifted indexes
    let v = plain(nav.view(10));
    assert.equal(v.group, 'News');
    assert.equal(v.position, 2);
    assert.equal(nav.enter().item.number, 5, 'the highlight follows the reload');

    nav.reload(before.filter((c) => c.number !== 5));
    v = plain(nav.view(10));
    assert.equal(v.group, 'News', 'channel gone: stays in its group');
    assert.equal(v.position, 1);

    nav.reload(before.filter((c) => c.group !== 'News'));
    v = plain(nav.view(10));
    assert.equal(v.group, 'Cams', 'group gone: first group');
});

test('an empty list renders nothing and enter returns null', () => {
    const nav = ListNav.create([], -1);
    const v = plain(nav.view(10));
    assert.equal(v.channels.items.length, 0);
    assert.equal(v.groups.items.length, 0);
    nav.down(); nav.right(); nav.down();
    assert.equal(nav.enter(), null);
});

test('channels without a group share the empty group', () => {
    const nav = ListNav.create([{ number: 1, name: 'A' }, { number: 2, name: 'B', group: '' }], 0);
    const v = plain(nav.view(10));
    assert.deepEqual(v.groups.items.map((g) => g.name), ['']);
    assert.equal(v.total, 2);
});

test('view marks the playing channel', () => {
    const nav = ListNav.create(list({ Cams: 3 }), 0);
    const v = plain(nav.view(10, 2));
    assert.deepEqual(v.channels.items.map((c) => !!c.playing), [false, true, false]);
});

test('the menu column: up/down pick an item, enter returns it (the user\'s order)', () => {
    const nav = ListNav.create(list({ Cams: 3 }), 0);
    nav.focusMenu();
    const order = ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'trending', 'recent', 'tvs', 'info'];
    let v = plain(nav.view(10));
    assert.deepEqual(v.menu.items.map((m) => m.id), order);
    assert.equal(v.menu.items[0].selected, true);
    for (let k = 1; k < order.length; k++) {
        nav.down();
        assert.deepEqual(plain(nav.enter()), { type: 'menu', id: order[k] });
    }
    nav.down(); // wraps to Buscar
    assert.deepEqual(plain(nav.enter()), { type: 'menu', id: 'search' });
    for (let i = 0; i < order.length; i++) nav.up();
    assert.deepEqual(plain(nav.enter()), { type: 'menu', id: 'search' }, 'wraps');
    assert.equal(plain(nav.view(10)).channels.items[0].selected, true, 'the channel highlight stays put');
});

test('view tells which channel is highlighted and whether it is a favorite', () => {
    const items = list({ Cams: 3 });
    items[1].favorite = true;
    const nav = ListNav.create(items, 1);
    assert.equal(plain(nav.view(10)).current.number, 2);
    assert.equal(plain(nav.view(10)).current.favorite, true);
    assert.equal(plain(ListNav.create([], -1).view(10)).current, null);
});

test('first jumps to the first group and its first channel without tuning', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 4);
    nav.left();
    nav.first();
    const v = plain(nav.view(10));
    assert.equal(v.group, 'Cams');
    assert.equal(v.position, 1);
    assert.equal(v.focus, 'channels');
});

test('the menu cursor can be carried over to a rebuilt list', () => {
    const a = ListNav.create(list({ Cams: 3 }), 0);
    a.focusMenu();
    for (let i = 0; i < 2; i++) a.down();
    const b = ListNav.create(list({ Cams: 1 }), 0);
    b.setMenu(a.menuIndex());
    b.focusMenu();
    assert.deepEqual(plain(b.enter()), { type: 'menu', id: 'all' });
    b.setMenu(-1);
    assert.equal(b.menuIndex(), 12, 'wraps');
});

test('channel rows say whether they are favorites', () => {
    const items = list({ Cams: 2 });
    items[0].favorite = true;
    const v = plain(ListNav.create(items, 0).view(10));
    assert.deepEqual(v.channels.items.map((c) => c.favorite), [true, false]);
});

test('flat: every channel in one group, in list order', () => {
    const nav = ListNav.create(list({ Cams: 2, News: 2 }), 2, { flat: 'Favoritos' });
    const v = plain(nav.view(10));
    assert.deepEqual(v.groups.items.map((g) => [g.name, g.count]), [['Favoritos', 4]]);
    assert.deepEqual(v.channels.items.map((c) => c.number), [1, 2, 3, 4]);
    assert.equal(v.position, 3);
    nav.reload(list({ Cams: 1, News: 1 }));
    assert.equal(plain(nav.view(10)).groups.items[0].name, 'Favoritos', 'stays flat after a reload');
});

test('channel rows say whether the guide has their programmes', () => {
    const items = list({ Cams: 3 });
    items[1].epg = true;
    const v = plain(ListNav.create(items, 0).view(10));
    assert.deepEqual(v.channels.items.map((c) => c.epg), [false, true, false]);
});

test('rows carry the watch / idle tags their items have', () => {
    const items = list({ Cams: 2 });
    items[0].watch = 'Cozinha';
    items[1].idle = 'Sala';
    const rows = plain(ListNav.create(items, 0).view(10)).channels.items;
    assert.deepEqual(rows.map((r) => [r.watch, r.idle]), [['Cozinha', ''], ['', 'Sala']]);
});

test('focusAt puts the cursor on a column and row (the pointer); false when that row is not there', () => {
    const nav = ListNav.create(list({ Cams: 3, News: 2 }), 0);
    assert.equal(nav.focusAt('channels', 2), true);
    let v = plain(nav.view(10));
    assert.deepEqual([v.focus, v.current.number], ['channels', 3]);
    nav.focusAt('star', 1);
    v = plain(nav.view(10));
    assert.deepEqual([v.focus, v.current.number], ['star', 2]);
    nav.focusAt('groups', 1);
    v = plain(nav.view(10));
    assert.deepEqual([v.focus, v.group, v.current.number], ['groups', 'News', 4]);
    nav.focusAt('menu', 1);
    v = plain(nav.view(10));
    assert.deepEqual([v.focus, v.menu.items[1].selected], ['menu', true]);
    assert.equal(nav.focusAt('channels', 99), false, 'a row past the end: nothing');
    assert.equal(nav.focusAt('nowhere', 0), false);
    assert.equal(ListNav.create([], 0).focusAt('channels', 0), false, 'an empty list');
});

test('pointer: a hovered row keeps the window where it is (no scrolling on hover)', () => {
    const nav = ListNav.create(list({ Cams: 30 }), 0);
    assert.equal(plain(nav.view(5)).channels.start, 0);
    nav.focusAt('channels', 4, 0); // the bottom row on screen
    let v = plain(nav.view(5));
    assert.deepEqual([v.channels.start, v.current.number], [0, 5], 'not re-centred on it');
    nav.focusAt('channels', 3, 0);
    assert.equal(plain(nav.view(5)).channels.start, 0);
    nav.down(); // a key: back to keeping the cursor centred
    v = plain(nav.view(5));
    assert.deepEqual([v.channels.start, v.current.number], [2, 5]);
});

test('pointer: the wheel scrolls the rows under a still pointer', () => {
    const nav = ListNav.create(list({ Cams: 8 }), 0);
    nav.view(5);
    nav.focusAt('channels', 1, 0); // second row on screen
    nav.view(1); // a 1-row look at the current item changes nothing
    nav.scroll(1, 5);
    let v = plain(nav.view(5));
    assert.deepEqual([v.channels.start, v.current.number], [1, 3], 'the list moved, the pointer row is the next channel');
    nav.scroll(1, 5);
    nav.scroll(1, 5);
    nav.scroll(1, 5); // the window cannot pass the end: the cursor moves instead
    v = plain(nav.view(5));
    assert.deepEqual([v.channels.start, v.current.number], [3, 6]);
    nav.scroll(-1, 5);
    v = plain(nav.view(5));
    assert.deepEqual([v.channels.start, v.current.number], [2, 5]);
});

test('pointer: the wheel on the groups scrolls them; without the pointer it moves the cursor', () => {
    const nav = ListNav.create(list({ A: 1, B: 1, C: 1, D: 1, E: 1, F: 1, G: 1 }), 0);
    nav.view(3);
    nav.focusAt('groups', 0, 0);
    nav.scroll(1, 3);
    let v = plain(nav.view(3));
    assert.deepEqual([v.groups.start, v.group], [1, 'B']);
    const keys = ListNav.create(list({ Cams: 8 }), 0);
    keys.scroll(1, 5); // no pointer: like ↓
    assert.equal(plain(keys.view(5)).current.number, 2);
});

// News 2 has copies (FHD playing HD); News 3 has one stream, in 4K; News 1 no tag.
function withCopies() {
    const items = list({ News: 3 });
    items[1].id = 20;
    items[1].copies = [{ id: 20, label: 'FHD' }, { id: 21, label: 'HD' }];
    items[1].copy = 21;
    items[1].quality = 'HD';
    items[2].quality = '4K';
    return items;
}

test('a row with copies shows the playing copy, and left stops on it before the star', () => {
    const nav = ListNav.create(withCopies(), 1);
    let v = plain(nav.view(10));
    assert.deepEqual(v.channels.items.map((r) => r.quality), ['', 'HD', '4K'], 'every tagged channel shows its quality');
    assert.deepEqual(v.channels.items.map((r) => r.pickable), [false, true, false], 'only copies open the popup');
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'quality');
    const picked = nav.enter();
    assert.equal(picked.type, 'quality');
    assert.equal(picked.item.number, 2);
    assert.equal(plain(nav.view(10)).focus, 'quality', 'enter keeps the focus');
    nav.left();
    assert.equal(plain(nav.view(10)).focus, 'star');
    nav.right();
    assert.equal(plain(nav.view(10)).focus, 'channels', 'from the star back to the channel');
    nav.left();
    nav.right();
    assert.equal(plain(nav.view(10)).focus, 'channels', 'from the quality back to the channel');
});

test('a row without copies goes from the channel straight to the star', () => {
    for (const at of [0, 2]) { // no tag; a quality but one stream
        const nav = ListNav.create(withCopies(), at);
        nav.left();
        assert.equal(plain(nav.view(10)).focus, 'star');
    }
});

test('moving off a row with copies leaves the quality column for the star', () => {
    const nav = ListNav.create(withCopies(), 1);
    nav.left();
    nav.down();
    const v = plain(nav.view(10));
    assert.deepEqual([v.focus, v.current.number], ['star', 3]);
    nav.up();
    assert.equal(plain(nav.view(10)).focus, 'star', 'the star column stays put');
});

test('focusAt quality only lands on a row with copies', () => {
    const nav = ListNav.create(withCopies(), 0);
    assert.equal(nav.focusAt('quality', 0), false);
    assert.equal(nav.focusAt('quality', 1), true);
    assert.deepEqual([plain(nav.view(10)).focus, plain(nav.view(10)).current.number], ['quality', 2]);
});
