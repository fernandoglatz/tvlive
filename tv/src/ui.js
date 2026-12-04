/* On-screen elements (DOM glue for app.js): pairing code, channel banner, typed digits,
 * messages and the channel list overlay. ES5. Checked on the TV, not in Node. */
(function (root) {
    'use strict';

    var BANNER_MS = 3500;
    var GUIDE_ROWS = 3;
    var ROW_PX = 64; // a list row's height (ui.css: #list li)

    function two(n) { return (n < 10 ? '0' : '') + n; }

    function clock(sec) {
        var d = new Date(sec * 1000);
        return two(d.getHours()) + ':' + two(d.getMinutes());
    }

    // epgRows(programmes, nowSec): the guide's rows with local times, which one is on
    // now and how far into it (0..1).
    function epgRows(programmes, nowSec) {
        var out = [];
        for (var i = 0; i < programmes.length; i++) {
            var p = programmes[i];
            var on = p.start <= nowSec && nowSec < p.stop;
            out.push({ time: clock(p.start) + '–' + clock(p.stop), title: p.title, now: on,
                progress: on ? Math.round((nowSec - p.start) / (p.stop - p.start) * 100) / 100 : 0 });
        }
        return out;
    }

    var SHIFT_LIVE_MS = 2000;
    var DAY_KEYS = ['day.0', 'day.1', 'day.2', 'day.3', 'day.4', 'day.5', 'day.6'];
    var MONTH_KEYS = ['month.0', 'month.1', 'month.2', 'month.3', 'month.4', 'month.5', 'month.6', 'month.7', 'month.8',
        'month.9', 'month.10', 'month.11'];

    // formatBehind(seconds): "−0:40", "−4:05".
    function formatBehind(sec) {
        sec = Math.max(0, Math.round(sec));
        return '\u2212' + Math.floor(sec / 60) + ':' + two(sec % 60);
    }

    // formatStats(stats, t): the stream panel's lines, translated with t.
    function formatStats(st, t) {
        if (!st) {
            return [t('stats.nothing')];
        }
        var size = st.width && st.height ? st.width + '×' + st.height : '';
        return [
            (st.video || t('stats.noVideo')) + (size ? ' · ' + size : ''),
            st.audio ? t('stats.audio', { codec: st.audio }) : t('stats.noAudio'),
            // AVPlay streams have no frame rate: their line is the bitrate alone.
            (st.fps != null ? st.fps + ' fps · ' : '') + (st.mbps != null ? st.mbps.toFixed(2) + ' Mbps' : '— Mbps')
        ];
    }

    // create(doc, setTimeout, clearTimeout, t): t translates (TvLive.I18n); the page's
    // fixed texts (data-i18n) are translated at once.
    function create(doc, setTimeoutFn, clearTimeoutFn, translate) {
        var t = translate || root.TvLive.I18n.create('en');
        function el(id) { return doc.getElementById(id); }
        function show(node, on) { node.style.display = on ? '' : 'none'; }
        function text(node, value) { node.textContent = value; }
        // markPage(name, on): a class on <html> for the styles (e.g. "loading": webOS
        // hides the video under the loading screen, see ui.css).
        function markPage(name, on) {
            var html = doc.documentElement;
            if (!html) {
                return;
            }
            var names = (html.className || '').split(/\s+/).filter(function (n) { return n && n !== name; });
            if (on) {
                names.push(name);
            }
            html.className = names.join(' ');
        }

        var bannerTimer = null;
        var shiftTimer = null;

        var fixed = doc.querySelectorAll ? doc.querySelectorAll('[data-i18n]') : [];
        for (var f = 0; f < fixed.length; f++) {
            fixed[f].textContent = t(fixed[f].getAttribute('data-i18n'));
        }

        // fill(ul, rows, draw): reuses the <li> nodes already in ul (the list overlay
        // draws a fixed window of rows, so after the first open nothing is created).
        function fill(ul, rows, draw) {
            while (ul.children.length < rows.length) {
                ul.appendChild(doc.createElement('li'));
            }
            for (var i = 0; i < ul.children.length; i++) {
                var li = ul.children[i];
                if (i < rows.length) {
                    li.style.display = '';
                    draw(li, rows[i]);
                } else {
                    li.style.display = 'none';
                }
            }
        }

        var MENU_LABELS = { search: 'menu.search', favorites: 'menu.favorites', recent: 'menu.recent', cameras: 'menu.cameras', tvs: 'menu.tvs',
            guide: 'menu.guide', all: 'menu.all' };

        function groupLabel(name) { return name || t('list.otherGroup'); }

        // A channel row: its star (filled when a favorite; OK on it toggles), number,
        // name, the other TVs playing it and, at the right, an EPG badge when the guide
        // has its programmes.
        function drawChannel(li, row) {
            li.className = (row.selected ? 'selected' : '') + (row.playing ? ' playing' : '') + (row.favorite ? ' fav' : '');
            if (!li.firstChild) {
                var parts = ['star', 'num', 'name', 'watch', 'idle', 'epg'];
                for (var i = 0; i < parts.length; i++) {
                    var span = doc.createElement('span');
                    span.className = parts[i];
                    li.appendChild(span);
                }
                li.lastChild.textContent = 'EPG';
            }
            li.childNodes[0].textContent = row.favorite ? '\u2605' : '\u2606';
            li.childNodes[1].textContent = String(row.number);
            li.childNodes[2].textContent = row.name;
            // Playing on another TV: joining it shares the playlist's connection.
            li.childNodes[3].textContent = row.watch ? '\u25B6 ' + row.watch : '';
            li.childNodes[3].style.display = row.watch ? '' : 'none';
            // Outras TVs: TVs that are off (or on, playing nothing) and played this last.
            li.childNodes[4].textContent = row.idle ? '\u25CB ' + row.idle : '';
            li.childNodes[4].style.display = row.idle ? '' : 'none';
            li.childNodes[5].style.visibility = row.epg ? 'visible' : 'hidden';
        }

        // A guide row: start time over the title; the show on now gets a progress bar.
        function drawGuideRow(li, row) {
            li.className = row.now ? 'now' : '';
            li.innerHTML = '';
            var time = doc.createElement('span');
            time.className = 'time';
            time.textContent = row.time.split('–')[0];
            li.appendChild(time);
            var title = doc.createElement('span');
            title.className = 'title';
            title.textContent = row.title;
            li.appendChild(title);
            if (row.now) {
                var bar = doc.createElement('span');
                bar.className = 'bar';
                bar.style.width = Math.round(row.progress * 100) + '%';
                li.appendChild(bar);
            }
        }

        // A group row: the name shortens with "…" so the count always fits.
        function drawGroup(li, row) {
            li.className = row.selected ? 'selected' : '';
            if (!li.firstChild) {
                var name = doc.createElement('span');
                name.className = 'name';
                li.appendChild(name);
                var count = doc.createElement('span');
                count.className = 'count';
                li.appendChild(count);
            }
            li.firstChild.textContent = groupLabel(row.name);
            li.lastChild.textContent = String(row.count);
        }

        return {
            // showPairing(code, qr): the code to type in the admin and, when the server
            // sends one, a QR code that opens the admin with the code filled in.
            showPairing: function (code, qr) {
                text(el('pair-code'), code.slice(0, 3) + ' ' + code.slice(3));
                var img = el('pair-qr');
                if (qr) {
                    img.setAttribute('src', qr);
                } else {
                    img.removeAttribute('src');
                }
                show(el('pair-scan'), !!qr);
                show(el('pairing'), true);
            },
            hidePairing: function () { show(el('pairing'), false); },

            banner: function (ch) {
                show(el('digits'), false);
                text(el('banner-number'), String(ch.number));
                text(el('banner-name'), ch.name);
                text(el('banner-group'), ch.group || '');
                show(el('banner'), true);
                if (bannerTimer !== null) {
                    clearTimeoutFn(bannerTimer);
                }
                bannerTimer = setTimeoutFn(function () { show(el('banner'), false); }, BANNER_MS);
            },

            // showShift({live, behind, max}): how far behind live the picture is. Behind
            // live it stays up; back at live it says so and goes away.
            showShift: function (st) {
                var box = el('shift');
                if (shiftTimer !== null) {
                    clearTimeoutFn(shiftTimer);
                    shiftTimer = null;
                }
                box.className = st.live ? 'live' : (st.behind >= st.max ? 'behind oldest' : 'behind');
                text(el('shift-text'), st.live ? t('shift.live') : formatBehind(st.behind));
                show(box, true);
                if (st.live) {
                    shiftTimer = setTimeoutFn(function () { show(box, false); shiftTimer = null; }, SHIFT_LIVE_MS);
                }
            },
            hideShift: function () {
                if (shiftTimer !== null) {
                    clearTimeoutFn(shiftTimer);
                    shiftTimer = null;
                }
                show(el('shift'), false);
            },

            digits: function (d) {
                text(el('digits'), d);
                show(el('digits'), !!d);
            },

            // showLoading(ch): covers the screen until the channel's first frame plays.
            showLoading: function (ch) {
                text(el('loading-channel'), ch ? ch.number + '  ' + ch.name : '');
                show(el('loading'), true);
                markPage('loading', true);
            },
            hideLoading: function () {
                show(el('loading'), false);
                markPage('loading', false);
            },

            message: function (m) {
                el('message').className = '';
                text(el('message'), m);
                show(el('message'), true);
            },
            // notice(m): the message box for news that is not an error (blue, not red).
            notice: function (m) {
                el('message').className = 'info';
                text(el('message'), m);
                show(el('message'), true);
            },
            clearMessage: function () { show(el('message'), false); },
            // clearNotice(): hides the box only while it still shows a notice (an error
            // shown since stays).
            clearNotice: function () {
                if (el('message').className === 'info') {
                    show(el('message'), false);
                }
            },

            // showList(view): opens or redraws the two-column list from a ListNav view.
            showList: function (view) {
                var list = el('list');
                list.className = 'focus-' + view.focus;
                var head = groupLabel(view.group);
                if (view.mode === 'favorites') {
                    head = t('list.favorites');
                } else if (view.mode === 'recent') {
                    head = t('list.recent');
                } else if (view.mode === 'cameras') {
                    head = t('list.cameras');
                } else if (view.mode === 'tvs') {
                    head = t('list.tvs');
                } else if (view.mode === 'search') {
                    head = t('list.search', { q: view.query });
                }
                text(el('list-group'), head);
                var empty = el('list-empty');
                text(empty, view.channels.items.length ? '' :
                    t(view.mode === 'favorites' ? 'list.noFavorites' : view.mode === 'recent' ? 'list.noRecent' :
                        view.mode === 'cameras' ? 'list.noCameras' :
                        view.mode === 'tvs' ? 'list.noTvs' : 'list.noResults'));
                show(empty, !view.channels.items.length);
                // The guide of the highlighted channel, in the top-right panel.
                var g = view.guide;
                text(el('guide-head'), g ? g.number + '  ' + g.name : '');
                var guideRows = g ? epgRows(g.programmes, new Date().getTime() / 1000).slice(0, GUIDE_ROWS) : [];
                fill(el('info-guide'), guideRows, drawGuideRow);
                var note = !g ? '' : g.loading ? t('epg.loading') : g.failed ? t('epg.failed') : guideRows.length ? '' : t('epg.none');
                text(el('guide-note'), note);
                show(el('guide-note'), !!note);
                fill(el('list-menu'), view.menu.items, function (li, row) {
                    li.className = (row.selected ? 'selected' : '') + (row.id === view.mode ? ' active' : '');
                    li.textContent = t(MENU_LABELS[row.id]);
                });
                text(el('list-pos'), view.total ? view.position + '/' + view.total : '');
                fill(el('list-items'), view.channels.items, drawChannel);
                fill(el('list-groups'), view.groups.items, drawGroup);
                el('ch-up').style.visibility = view.channels.more.above ? 'visible' : 'hidden';
                el('ch-down').style.visibility = view.channels.more.below ? 'visible' : 'hidden';
                el('gr-up').style.visibility = view.groups.more.above ? 'visible' : 'hidden';
                el('gr-down').style.visibility = view.groups.more.below ? 'visible' : 'hidden';
                show(list, true);
            },
            // showInfo({appVersion, serverVersion, adminUrl, adminQr}): the panel with the
            // admin QR code and the versions, shown with the list.
            showInfo: function (info) {
                var qr = el('info-qr');
                if (info.adminQr) {
                    if (qr.getAttribute('src') !== info.adminQr) {
                        qr.setAttribute('src', info.adminQr);
                    }
                    show(qr, true);
                } else {
                    show(qr, false);
                }
                text(el('info-url'), info.adminUrl ? info.adminUrl.replace(/^https?:\/\//, '').replace(/\/$/, '') : '');
                text(el('info-versions'), t('info.versions', { app: info.appVersion || '—', server: info.serverVersion || '—' }));
                show(el('info'), true);
            },
            // showClock(date): the time (and date) on top of the right panel.
            showClock: function (d) {
                text(el('clock-time'), two(d.getHours()) + ':' + two(d.getMinutes()));
                text(el('clock-date'), t('clock.date', { day: t(DAY_KEYS[d.getDay()]), date: d.getDate(), month: t(MONTH_KEYS[d.getMonth()]) }));
            },
            showStats: function (st) {
                var lines = formatStats(st, t);
                var ul = el('stats-lines');
                fill(ul, lines, function (li, line) { li.textContent = line; });
                show(el('stats'), true);
            },
            // showChoice({title, text, options: [{id, label}]}, index): a dialog with one
            // option highlighted.
            showChoice: function (dialog, index) {
                text(el('choice-title'), dialog.title);
                text(el('choice-text'), dialog.text || '');
                fill(el('choice-options'), dialog.options, function (li, opt) {
                    li.textContent = opt.label;
                });
                var items = el('choice-options').children;
                for (var i = 0; i < items.length; i++) {
                    items[i].className = i === index ? 'selected' : '';
                }
                show(el('choice'), true);
            },
            hideChoice: function () { show(el('choice'), false); },
            // showExit(choice): the exit dialog with 'yes' or 'no' highlighted.
            showExit: function (choice) {
                el('exit-yes').className = choice === 'yes' ? 'selected' : '';
                el('exit-no').className = choice === 'no' ? 'selected' : '';
                show(el('exit'), true);
            },
            hideExit: function () { show(el('exit'), false); },

            // showSearch(text): the search box with the TV's on-screen keyboard.
            showSearch: function (q) {
                var input = el('search-input');
                input.value = q || '';
                input.setAttribute('placeholder', t('search.hint'));
                show(input, true);
                try { input.focus(); } catch (e) { /* no keyboard */ }
            },
            hideSearch: function () {
                var input = el('search-input');
                try { input.blur(); } catch (e) { /* already */ }
                show(input, false);
            },

            hideList: function () {
                show(el('list'), false);
                show(el('info'), false);
                show(el('stats'), false);
            },
            isListOpen: function () { return el('list').style.display !== 'none'; },
            // fitRows(): the web player's canvas changes size: the rows that fit the channel
            // column as laid out now (its list grows to fill the column); null on the TVs
            // (fixed rows) and while the list is hidden.
            fitRows: function () {
                var html = doc.documentElement;
                if (!html || !/(^|\s)browser(\s|$)/.test(html.className || '')) {
                    return null;
                }
                var h = el('list-items').clientHeight;
                return h > 0 ? Math.max(1, Math.floor(h / ROW_PX)) : null;
            }
        };
    }

    root.TvLive = root.TvLive || {};
    // pointerTarget(node): what the pointer (LG Magic Remote, a mouse) is on, for
    // App.point: a list row ('menu', 'channels', 'star', 'groups') or dialog option
    // ('choice') with its index on screen; 'exit-yes' / 'exit-no'; 'panel' (a panel, not a
    // row: nothing to do); else 'screen'.
    var ROW_LISTS = { 'list-menu': 'menu', 'list-items': 'channels', 'list-groups': 'groups', 'choice-options': 'choice' };
    var PANELS = { list: 1, choice: 1, exit: 1, info: 1, stats: 1, 'search-input': 1 };

    function pointerTarget(node) {
        var star = false;
        while (node && node.tagName !== 'BODY' && node.tagName !== 'HTML') {
            if (node.id === 'exit-yes' || node.id === 'exit-no') {
                return { target: node.id, index: 0 };
            }
            if (/(^|\s)star(\s|$)/.test(node.className || '')) {
                star = true;
            }
            var parent = node.parentNode;
            var list = node.tagName === 'LI' && parent && ROW_LISTS[parent.id];
            if (list) {
                var index = Array.prototype.indexOf.call(parent.children, node);
                return { target: list === 'channels' && star ? 'star' : list, index: index };
            }
            if (PANELS[node.id]) {
                return { target: 'panel', index: 0 };
            }
            node = parent;
        }
        return { target: 'screen', index: 0 };
    }

    root.TvLive.Ui = { create: create, formatStats: formatStats, epgRows: epgRows, formatBehind: formatBehind, pointerTarget: pointerTarget };
})(typeof window !== 'undefined' ? window : this);
