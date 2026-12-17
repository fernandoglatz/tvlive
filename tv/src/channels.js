/* Channel list navigation and remote number entry. ES5 (Tizen 2.3+ engines). */
(function (root) {
    'use strict';

    var LAST_KEY = 'tvlive.lastChannel';
    var LAST_ID_KEY = 'tvlive.lastChannelId'; // the same channel when the numbers move (sorted by name)

    function indexOfNumber(list, number) {
        for (var i = 0; i < list.length; i++) {
            if (list[i].number === number) {
                return i;
            }
        }
        return -1;
    }

    // create(list, storage): navigation over the server's list (items carry `number`).
    function create(list, storage) {
        var items = [];
        var index = -1;

        function remember() {
            if (index >= 0) {
                storage.setItem(LAST_KEY, String(items[index].number));
                if (items[index].id != null) {
                    storage.setItem(LAST_ID_KEY, String(items[index].id));
                }
            }
        }

        function indexOfId(id) {
            for (var i = 0; i < items.length; i++) {
                if (items[i].id === id) {
                    return i;
                }
            }
            return -1;
        }

        // load(newList, preferId, preferNumber): on the channel with that id (numbers move
        // when channels are added: the list is sorted by name), else that number, else
        // the first.
        function load(newList, preferId, preferNumber) {
            items = (newList || []).slice();
            if (!items.length) {
                index = -1;
                return;
            }
            var i = preferId == null ? -1 : indexOfId(preferId);
            if (i < 0 && preferNumber != null) {
                i = indexOfNumber(items, preferNumber);
            }
            index = i >= 0 ? i : 0;
        }

        function groupOf(i) { return items[i].group || ''; }

        // Group names in order of first appearance.
        function groups() {
            var seen = {};
            var out = [];
            for (var i = 0; i < items.length; i++) {
                var g = groupOf(i);
                if (!seen.hasOwnProperty(g)) {
                    seen[g] = true;
                    out.push(g);
                }
            }
            return out;
        }

        // Index of the first channel of the group after (dir 1) or before (dir -1) the
        // group of items[from], in group order, wrapping around.
        function groupStart(from, dir) {
            if (from < 0 || from >= items.length) {
                return -1;
            }
            var names = groups();
            var at = names.indexOf(groupOf(from));
            var target = names[(at + dir + names.length) % names.length];
            for (var i = 0; i < items.length; i++) {
                if (groupOf(i) === target) {
                    return i;
                }
            }
            return -1;
        }

        // jumpGroup(dir, keep): the first channel of the next group (dir 1) or the previous
        // one (-1) whose first channel keep(channel) accepts (any group without keep);
        // null, and nothing changes, when none does.
        function jumpGroup(dir, keep) {
            var from = index;
            for (var n = groups().length; n > 0; n--) {
                var i = groupStart(from, dir);
                if (i < 0 || i === index) {
                    return null;
                }
                if (!keep || keep(items[i])) {
                    index = i;
                    remember();
                    return items[index];
                }
                from = i;
            }
            return null;
        }

        // step(delta, keep): the channel after (1) or before (-1), wrapping, among the ones
        // keep(channel) accepts (all without keep); null, and nothing changes, when none does.
        function step(delta, keep) {
            for (var n = 1; n <= items.length; n++) {
                var i = ((index + delta * n) % items.length + items.length) % items.length;
                if (!keep || keep(items[i])) {
                    index = i;
                    remember();
                    return items[index];
                }
            }
            return null;
        }

        var saved = parseInt(storage.getItem(LAST_KEY), 10);
        var savedId = parseInt(storage.getItem(LAST_ID_KEY), 10);
        load(list, isNaN(savedId) ? null : savedId, isNaN(saved) ? null : saved);

        return {
            current: function () { return index >= 0 ? items[index] : null; },
            // next(keep) / prev(keep): keep(channel) picks the channels to step through.
            next: function (keep) { return step(1, keep); },
            prev: function (keep) { return step(-1, keep); },
            byNumber: function (number) {
                var i = indexOfNumber(items, number);
                if (i < 0) {
                    return null;
                }
                index = i;
                remember();
                return items[index];
            },
            select: function (i) {
                if (i < 0 || i >= items.length) {
                    return null;
                }
                index = i;
                remember();
                return items[index];
            },
            index: function () { return index; },
            groups: groups,
            groupStart: groupStart,
            nextGroup: function (keep) { return jumpGroup(1, keep); },
            prevGroup: function (keep) { return jumpGroup(-1, keep); },
            list: function () { return items; },
            load: function (newList) {
                var cur = index >= 0 ? items[index] : null;
                load(newList, cur ? cur.id : null, cur ? cur.number : null);
            }
        };
    }

    // NumberEntry: digits typed on the remote become a channel number after
    // 3 digits or 1.5 s without a new digit.
    function createNumberEntry(onCommit, setTimeoutFn, clearTimeoutFn) {
        var buffer = '';
        var timer = null;

        function commit() {
            if (timer !== null) {
                clearTimeoutFn(timer);
                timer = null;
            }
            var value = parseInt(buffer, 10);
            buffer = '';
            if (!isNaN(value)) {
                onCommit(value);
            }
        }

        return {
            press: function (digit) {
                buffer += String(digit);
                if (timer !== null) {
                    clearTimeoutFn(timer);
                }
                if (buffer.length >= 3) {
                    commit();
                    return;
                }
                timer = setTimeoutFn(commit, 1500);
            },
            pending: function () { return buffer; }
        };
    }

    // windowOf(selected, length, rows): first row of a `rows`-tall window that keeps
    // `selected` near the middle, clamped to the list.
    function windowOf(selected, length, rows) {
        var start = selected - Math.floor(rows / 2);
        return Math.max(0, Math.min(start, length - rows));
    }

    var MENU = ['search', 'cameras', 'all', 'movies', 'series', 'actors', 'radios', 'favorites', 'news', 'trending', 'recent', 'tvs', 'info']; // the user's order

    // hasCopies: the channel is listed in several qualities (the TV may pick one).
    function hasCopies(item) {
        return !!(item && item.copies && item.copies.length > 1);
    }

    // copyLabel: the quality of the copy that plays, as the server labels it ("FHD",
    // "FHD H265"); '' when the channel's name has no quality tag.
    function copyLabel(item) {
        return (item && item.quality) || '';
    }

    // ListNav: the list overlay's columns. Left: a menu (search, favorites, recent, other TVs, all channels);
    // middle: the channels of one group, each with a star in front ('star' focus: OK
    // stars or unstars that row) and, on a channel with copies, the quality that plays
    // ('quality' focus: OK picks another); right: the groups. Only a window of rows is rendered
    // (view), so big lists stay cheap on the TV.
    // create(items, currentIndex, opts): items in list order; opens on items[currentIndex].
    // opts.flat: one group of that name for every item (a plain list, e.g. favorites);
    // opts.noStar: rows without a star (Sobre's counts, episodes): left goes to the menu.
    function createListNav(items, currentIndex, opts) {
        var flat = opts && opts.flat;
        var noStar = !!(opts && opts.noStar);
        var all = [];
        var names = [];   // group names in order of first appearance
        var members = []; // per group: indexes into all
        var g = 0;        // highlighted group
        var pos = 0;      // highlighted channel inside the group
        var focus = 'channels';
        var menuPos = 0;
        // The pointer pins a column's window where it is (hovering never scrolls; only the
        // wheel does); any key movement unpins it (the cursor is kept centred again).
        var chanPin = null;
        var groupPin = null;

        function unpin() {
            chanPin = null;
            groupPin = null;
        }

        // pinnedStart: the pinned window start when the cursor is inside it, else null.
        function pinnedStart(pin, at, length, rows) {
            if (pin === null || at < pin || at >= pin + rows) {
                return null;
            }
            return Math.max(0, Math.min(pin, length - rows));
        }

        function build(list) {
            all = (list || []).slice();
            names = [];
            members = [];
            var at = {};
            for (var i = 0; i < all.length; i++) {
                var name = flat || all[i].group || '';
                if (!at.hasOwnProperty(name)) {
                    at[name] = names.length;
                    names.push(name);
                    members.push([]);
                }
                members[at[name]].push(i);
            }
        }

        function placeAt(index) {
            for (var i = 0; i < members.length; i++) {
                var p = members[i].indexOf(index);
                if (p >= 0) {
                    g = i;
                    pos = p;
                    return true;
                }
            }
            return false;
        }

        function wrap(v, n) { return n ? (v + n) % n : 0; }

        function currentItem() {
            return names.length ? all[members[g][pos]] : null;
        }

        // The quality column exists only on rows with copies: elsewhere it is the star's.
        function fixQuality() {
            if (focus === 'quality' && !hasCopies(currentItem())) {
                focus = names.length ? 'star' : 'channels';
            }
        }

        function move(delta) {
            unpin();
            if (!names.length && focus !== 'menu') {
                return;
            }
            if (focus === 'menu') {
                menuPos = wrap(menuPos + delta, MENU.length);
            } else if (focus === 'groups') {
                g = wrap(g + delta, names.length);
                pos = 0;
            } else {
                pos = wrap(pos + delta, members[g].length);
                fixQuality();
            }
        }

        build(items);
        if (!placeAt(currentIndex)) {
            g = 0;
            pos = 0;
        }

        return {
            up: function () { move(-1); },
            down: function () { move(1); },
            // right: menu/star/quality → channels → groups; left: groups → channels →
            // quality (rows with copies) → star → menu (an empty list has no stars:
            // channels → menu).
            right: function () {
                unpin();
                focus = focus === 'menu' || focus === 'star' || focus === 'quality' ? 'channels' : 'groups';
            },
            left: function () {
                unpin();
                if (focus === 'groups') {
                    focus = 'channels';
                } else if (focus === 'channels' && names.length && !noStar && !(currentItem() && (currentItem().info || currentItem().vod === 'episode'))) {
                    focus = hasCopies(currentItem()) ? 'quality' : 'star';
                } else if (focus === 'quality') {
                    focus = 'star';
                } else {
                    focus = 'menu';
                }
            },
            // focusAt(column, index, start): the cursor on a row the pointer is on: 'menu',
            // 'channels', 'star' or 'quality' (rows of the shown group; 'quality' only on a
            // row with copies), 'groups'; start is that column's
            // window start on screen, kept (pinned). False when that row is not there.
            focusAt: function (column, index, start) {
                var pin = typeof start === 'number' ? start : null;
                if (column === 'menu') {
                    if (index < 0 || index >= MENU.length) {
                        return false;
                    }
                    focus = 'menu';
                    menuPos = index;
                    return true;
                }
                if (!names.length) {
                    return false;
                }
                if (column === 'groups') {
                    if (index < 0 || index >= names.length) {
                        return false;
                    }
                    if (g !== index) {
                        g = index;
                        pos = 0;
                        chanPin = null;
                    }
                    focus = 'groups';
                    groupPin = pin;
                    return true;
                }
                if (column === 'channels' || column === 'star' || column === 'quality') {
                    if (index < 0 || index >= members[g].length) {
                        return false;
                    }
                    if (column === 'quality' && !hasCopies(all[members[g][index]])) {
                        return false;
                    }
                    pos = index;
                    focus = column;
                    chanPin = pin;
                    return true;
                }
                return false;
            },
            // scroll(delta, rows): the wheel, with the column's height on screen. With the
            // pointer on a column, its rows move under the still pointer (the cursor follows
            // the row there); otherwise like up/down.
            scroll: function (delta, rows) {
                var step = delta > 0 ? 1 : -1;
                rows = Math.max(1, rows || 1);
                if ((focus === 'channels' || focus === 'star' || focus === 'quality') && chanPin !== null && names.length) {
                    var len = members[g].length;
                    var next = Math.max(0, Math.min(chanPin + step, Math.max(0, len - rows)));
                    pos = Math.max(0, Math.min(pos + (next - chanPin || step), len - 1));
                    chanPin = next;
                    pos = Math.max(chanPin, Math.min(pos, chanPin + rows - 1));
                    fixQuality();
                    return;
                }
                if (focus === 'groups' && groupPin !== null && names.length) {
                    var gNext = Math.max(0, Math.min(groupPin + step, Math.max(0, names.length - rows)));
                    var gTo = Math.max(0, Math.min(g + (gNext - groupPin || step), names.length - 1));
                    groupPin = gNext;
                    gTo = Math.max(groupPin, Math.min(gTo, groupPin + rows - 1));
                    if (gTo !== g) {
                        g = gTo;
                        pos = 0;
                        chanPin = null;
                    }
                    return;
                }
                move(step);
            },
            // focusMenu: the cursor into the menu column (e.g. after a hovered list switch).
            focusMenu: function () { focus = 'menu'; },
            // menuIndex/setMenu: keep the menu cursor when the list is rebuilt.
            menuIndex: function () { return menuPos; },
            setMenu: function (i) { menuPos = wrap(i, MENU.length); },
            // first: the cursor on the first group's first channel (nothing tunes).
            first: function () {
                unpin();
                g = 0;
                pos = 0;
                focus = 'channels';
            },
            // enter: {type:'menu', id} | {type:'group'} (back to its channels) |
            // {type:'star', item} | {type:'quality', item} | {type:'channel', item}; null when
            // there is nothing to pick.
            enter: function () {
                if (focus === 'menu') {
                    return { type: 'menu', id: MENU[menuPos] };
                }
                if (focus === 'groups') {
                    focus = 'channels';
                    return names.length ? { type: 'group' } : null;
                }
                if (!names.length) {
                    return null;
                }
                return { type: focus === 'star' || focus === 'quality' ? focus : 'channel', item: all[members[g][pos]] };
            },
            // reload(items): new list, same highlight by channel number; when that channel
            // is gone, the same row of the same group (e.g. the next favorite), else group 0.
            reload: function (list) {
                unpin();
                var number = names.length ? all[members[g][pos]].number : null;
                var group = names.length ? names[g] : null;
                build(list);
                for (var i = 0; i < all.length; i++) {
                    if (all[i].number === number) {
                        placeAt(i);
                        fixQuality();
                        return;
                    }
                }
                var keep = names.indexOf(group);
                if (keep >= 0) {
                    g = keep;
                    pos = Math.min(pos, members[g].length - 1);
                } else {
                    g = 0;
                    pos = 0;
                }
                if (!names.length && (focus === 'star' || focus === 'quality')) {
                    focus = 'channels';
                }
                fixQuality();
            },
            // view(rows, playingNumber): the windowed columns; the playing channel is marked.
            view: function (rows, playingNumber) {
                var chans = names.length ? members[g] : [];
                // (Reading only: callers also ask for a 1-row view to see the current item.)
                var cs = pinnedStart(chanPin, pos, chans.length, rows);
                if (cs === null) {
                    cs = windowOf(pos, chans.length, rows);
                }
                var gs = pinnedStart(groupPin, g, names.length, rows);
                if (gs === null) {
                    gs = windowOf(g, names.length, rows);
                }
                var channelRows = [];
                for (var i = cs; i < Math.min(cs + rows, chans.length); i++) {
                    var ch = all[chans[i]];
                    channelRows.push({ id: ch.id, number: ch.number, name: ch.name, selected: i === pos,
                        playing: ch.number === playingNumber || !!ch.playingNow, favorite: !!ch.favorite, epg: !!ch.epg,
                        watch: ch.watch || '', idle: ch.idle || '', quality: copyLabel(ch), pickable: hasCopies(ch),
                        vod: ch.vod || '', progress: ch.progress || 0, actor: !!ch.actor, titles: ch.titles || 0 });
                }
                var groupRows = [];
                for (var j = gs; j < Math.min(gs + rows, names.length); j++) {
                    groupRows.push({ name: names[j], count: members[j].length, selected: j === g });
                }
                var menuRows = [];
                for (var m = 0; m < MENU.length; m++) {
                    menuRows.push({ id: MENU[m], selected: m === menuPos });
                }
                var cur = names.length ? all[members[g][pos]] : null;
                return {
                    focus: focus,
                    menu: { items: menuRows },
                    current: cur ? { number: cur.number, id: cur.id, name: cur.name, favorite: !!cur.favorite, logo: cur.logo || '',
                        vod: cur.vod || '', actor: !!cur.actor, titles: cur.titles || 0,
                        // Em alta: the TMDB title behind the row (its details and info page)
                        tmdb: cur.tmdb || 0, title: cur.title || '', year: cur.year || 0, locked: !!cur.locked, play: cur.play || null } : null,
                    group: names.length ? names[g] : '',
                    position: chans.length ? pos + 1 : 0,
                    total: chans.length,
                    channels: { start: cs, items: channelRows,
                        more: { above: cs > 0, below: cs + rows < chans.length } },
                    groups: { start: gs, items: groupRows,
                        more: { above: gs > 0, below: gs + rows < names.length } }
                };
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Channels = { create: create, copyLabel: copyLabel };
    root.TvLive.ListNav = { create: createListNav };
    root.TvLive.NumberEntry = { create: createNumberEntry };
})(typeof window !== 'undefined' ? window : this);
