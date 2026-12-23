/* The home, like Google TV's: a bar of tabs on top and, below, rows of cards. Pure functions
   (no DOM): the tabs, Início's rows from the app's data, the cursor (in the bar or on a card;
   each row keeps its place) and what shows (the rows slid to the cursor, far cards waiting to
   load their picture). app.js owns the data and the actions; ui.js draws the view. ES5. */
(function (root) {
    'use strict';

    // The tabs, in order (Sobre as ⚙ at the end); BUILT: those the home shows itself (the
    // others still open the old list).
    var TABS = ['search', 'home', 'channels', 'movies', 'series', 'radios', 'cameras', 'actors', 'tvs', 'info'];
    var BUILT = { search: true, home: true, channels: true, movies: true, series: true, radios: true, cameras: true, actors: true,
        tvs: true, info: true };

    function channelCard(ch) {
        return { channel: true, id: ch.id, number: ch.number, title: ch.name, logo: ch.logo || '', shape: 'logo', kind: ch.kind || '' };
    }

    function titleCard(kind, x, sub) {
        return { vod: kind, id: x.id, title: x.name, logo: x.logo || '', progress: x.progress || 0, shape: 'tall', sub: sub || '' };
    }

    // homeRows(data, t): Início's rows, [{id, name, items: [card]}], empty ones left out:
    // Continuar assistindo (data.recent: the server's Recentes, a channel id or {id, vod,
    // name, logo, progress}; data.channel(id) finds a channel this TV has), Favoritos
    // (data.favorites: {channels, movies, series}), Novidades (data.news: /api/tv/news; movies
    // and series, newest first), then Em alta's rows (data.trending: [{name, items}], their
    // cards as wide cards with every field kept).
    function homeRows(data, t) {
        var rows = [];
        var add = function (id, name, items) {
            if (items.length) {
                rows.push({ id: id, name: name, items: items });
            }
        };
        var cont = [];
        var recent = data.recent || [];
        for (var i = 0; i < recent.length; i++) {
            var e = typeof recent[i] === 'object' ? recent[i] : { id: recent[i] };
            if (e.vod === 'movie' || e.vod === 'series') {
                cont.push(titleCard(e.vod, e));
                continue;
            }
            var ch = data.channel ? data.channel(e.id) : null;
            if (ch) {
                cont.push(channelCard(ch));
            }
        }
        add('continue', t('home.continue'), cont);
        var fav = data.favorites || {};
        var favs = (fav.channels || []).map(channelCard)
            .concat((fav.movies || []).map(function (m) { return titleCard('movie', m); }))
            .concat((fav.series || []).map(function (s) { return titleCard('series', s); }));
        add('favorites', t('home.favorites'), favs);
        var news = data.news || {};
        var fresh = (news.movies || []).map(function (m) { return { at: m.added || 0, card: titleCard('movie', m) }; })
            .concat((news.series || []).map(function (s) {
                var sub = s.newEpisodes > 0 && s.latest ? t('news.newEpisodes', { s: s.latest.season, e: s.latest.episode }) : '';
                return { at: s.added || 0, card: titleCard('series', s, sub) };
            }));
        fresh.sort(function (a, b) { return b.at - a.at; });
        add('news', t('home.news'), fresh.map(function (x) { return x.card; }));
        var trending = data.trending || [];
        for (var g = 0; g < trending.length; g++) {
            add('trending-' + g, trending[g].name, (trending[g].items || []).map(function (it) {
                var card = {};
                for (var k in it) {
                    if (Object.prototype.hasOwnProperty.call(it, k)) {
                        card[k] = it[k];
                    }
                }
                card.shape = 'wide';
                return card;
            }));
        }
        return rows;
    }

    // kindRows(data, kind, t): a tab's own Continuar assistindo and Favoritos (2026-12-21),
    // from Início's data (recent, channel, favorites) but of the tab's kind only: kind.vod
    // ('movie' | 'series') for Filmes and Séries, else kind.keep(channel) for Canais and
    // Rádios. Empty rows left out.
    function kindRows(data, kind, t) {
        var rows = [];
        var add = function (id, name, items) {
            if (items.length) {
                rows.push({ id: id, name: name, items: items });
            }
        };
        var cont = [];
        var recent = data.recent || [];
        for (var i = 0; i < recent.length; i++) {
            var e = typeof recent[i] === 'object' ? recent[i] : { id: recent[i] };
            if (e.vod === 'movie' || e.vod === 'series') {
                if (kind.vod === e.vod) {
                    cont.push(titleCard(e.vod, e));
                }
                continue;
            }
            var ch = !kind.vod && data.channel ? data.channel(e.id) : null;
            if (ch && kind.keep && kind.keep(ch)) {
                cont.push(channelCard(ch));
            }
        }
        add('continue', t('home.continue'), cont);
        var fav = data.favorites || {};
        var favs = kind.vod ? ((kind.vod === 'movie' ? fav.movies : fav.series) || []).map(function (x) { return titleCard(kind.vod, x); }) :
            (fav.channels || []).filter(function (c) { return !!(kind.keep && kind.keep(c)); }).map(channelCard);
        add('favorites', t('home.favorites'), favs);
        return rows;
    }

    // listRows(rows, shape, name): a tab's rows from the list's own rows (channels, titles,
    // actors, other TVs: [{id, name, group, …}]), grouped by their group in the list's order
    // (a group coming back later is a row of its own); name: one row for a list without groups.
    // Cards keep every field of the row (so OK does what it does in the list), plus shape
    // ('logo' | 'tall' | 'round'; a title row in a logo list is tall) and title.
    function listRows(rows, shape, name) {
        var out = [];
        var seen = {};
        for (var i = 0; i < rows.length; i++) {
            var row = rows[i];
            var group = name || row.group || '';
            if (!out.length || out[out.length - 1].group !== group) {
                var id = 'g:' + group;
                seen[id] = (seen[id] || 0) + 1;
                // "Canais | ESPN" → "ESPN": the playlist's prefix says nothing on the row.
                var parts = String(group).split(' | ');
                out.push({ id: seen[id] > 1 ? id + '~' + seen[id] : id, name: parts[parts.length - 1], group: group, items: [] });
            }
            var card = {};
            for (var k in row) {
                if (Object.prototype.hasOwnProperty.call(row, k)) {
                    card[k] = row[k];
                }
            }
            card.title = row.title || row.name;
            card.shape = (row.vod === 'movie' || row.vod === 'series') && shape === 'logo' ? 'tall' : shape;
            if (!row.vod && !row.actor) {
                card.channel = true;
            }
            out[out.length - 1].items.push(card);
        }
        return out;
    }

    // move(s, key): the cursor on the home's state s ({rows, r, cols, bar, tab}): ←/→ along
    // the row (or, in the bar, the tab), ↑/↓ between rows; ↑ on the first row goes to the bar
    // and ↓ comes back to the card it left. 'moved', 'tab' (another tab), 'bar' (into the bar)
    // or 'none'.
    function move(s, key) {
        if (s.bar) {
            if (key === 'ArrowLeft' || key === 'ArrowRight') {
                var at = TABS.indexOf(s.tab) + (key === 'ArrowLeft' ? -1 : 1);
                if (at < 0 || at >= TABS.length) {
                    return 'none';
                }
                s.tab = TABS[at];
                return 'tab';
            }
            if (key === 'ArrowDown' && s.rows.length) {
                s.bar = false;
                return 'moved';
            }
            return 'none';
        }
        var row = s.rows[s.r];
        if (key === 'ArrowLeft' || key === 'ArrowRight') {
            var c = s.cols[s.r] + (key === 'ArrowLeft' ? -1 : 1);
            if (!row || c < 0 || c >= row.items.length) {
                return 'none';
            }
            s.cols[s.r] = c;
            return 'moved';
        }
        if (key === 'ArrowUp') {
            if (s.r === 0) {
                s.bar = true;
                return 'bar';
            }
            s.r--;
            return 'moved';
        }
        if (key === 'ArrowDown') {
            if (s.r >= s.rows.length - 1) {
                return 'none';
            }
            s.r++;
            return 'moved';
        }
        return 'none';
    }

    // current(s): the card under the cursor (null in the bar or with no rows).
    function current(s) {
        var row = s.rows[s.r];
        return !s.bar && row ? row.items[s.cols[s.r]] || null : null;
    }

    // view(s, cols, decorate): what shows: every row named (the cursor's at the top), each
    // slid so the card before the cursor's stays in sight until the row's end (cols cards fit
    // across); only the cards near what shows are drawn (first: the first one drawn; rows far
    // from the cursor draw none), so a row of 20,000 films costs what a row of ten does.
    // decorate(card) is called for each card drawn (what is on now, a camera's frame).
    function view(s, cols, decorate) {
        s.top = s.r;
        var rows = [];
        for (var r = 0; r < s.rows.length; r++) {
            var row = s.rows[r];
            var c = s.cols[r];
            if (r === s.r) {
                s.starts[r] = Math.max(0, Math.min(c - 1, row.items.length - cols));
            }
            var start = s.starts[r];
            var near = r >= s.top - 1 && r <= s.top + 3;
            var first = near ? Math.max(0, start - 2) : 0;
            var last = near ? Math.min(row.items.length, start + cols + 2) : 0;
            var items = [];
            for (var j = first; j < last; j++) {
                var it = row.items[j];
                if (decorate) {
                    decorate(it);
                }
                var wide = it.shape === 'wide';
                items.push({ title: it.title, image: wide ? it.card || it.logo || '' : it.logo || '', shape: it.shape || 'tall',
                    tall: wide && !it.card && !!it.logo, sub: it.sub || '', progress: it.progress || 0,
                    mark: it.locked ? 'lock' : it.play ? 'play' : '', selected: !s.bar && r === s.r && j === c });
            }
            rows.push({ name: row.name, items: items, selected: !s.bar && r === s.r, start: start, first: first });
        }
        return { rows: rows, top: s.top };
    }

    // holdKeys(holdable, fire, now, setTimeout): OK held on a card (Google TV's options):
    // where holdable() says a hold means something, OK acts when it is let go ('Enter'), or,
    // held HOLD_MS (the TV repeating the key), as 'EnterHold' once; a TV that never reports
    // the key let go still gets its 'Enter' after LOST_MS. down/up answer whether they took
    // the key (else it goes on as usual).
    var HOLD_MS = 600;
    var LOST_MS = 900;
    function holdKeys(holdable, fire, now, setTimeoutFn) {
        var downAt = null;
        var lastDown = 0;
        var done = false;
        var repeated = false;
        return {
            down: function (name) {
                if (name !== 'Enter') {
                    return false;
                }
                if (downAt === null) {
                    if (!holdable()) {
                        return false;
                    }
                    downAt = now();
                    lastDown = downAt;
                    done = false;
                    repeated = false;
                    var at = downAt;
                    setTimeoutFn(function () {
                        if (downAt === at && !done && !repeated) { // no repeat and no key-up: a lost key-up
                            downAt = null; // the next OK is a press of its own (2026-12-14: they were all eaten)
                            fire('Enter');
                        }
                    }, LOST_MS);
                    return true;
                }
                if (now() - lastDown > LOST_MS) { // long after the last one: a new press (its key-up was lost)
                    downAt = null;
                    return this.down(name);
                }
                lastDown = now();
                repeated = true;
                if (!done && now() - downAt >= HOLD_MS) {
                    done = true;
                    fire('EnterHold');
                }
                return true;
            },
            up: function (name) {
                if (name !== 'Enter' || downAt === null) {
                    return false;
                }
                var was = done;
                var held = now() - downAt >= HOLD_MS; // no repeats (some TVs): held this long is a hold too
                downAt = null;
                done = false;
                if (!was) {
                    fire(held ? 'EnterHold' : 'Enter');
                }
                return true;
            }
        };
    }

    root.TvLive.Home = { holdKeys: holdKeys, TABS: TABS, BUILT: BUILT, homeRows: homeRows, kindRows: kindRows, listRows: listRows, move: move, current: current, view: view };
})(typeof window !== 'undefined' ? window : this);
