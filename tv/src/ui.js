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

        var MENU_LABELS = { search: 'menu.search', favorites: 'menu.favorites', recent: 'menu.recent', news: 'menu.news', trending: 'menu.trending', cameras: 'menu.cameras', radios: 'menu.radios', movies: 'menu.movies', series: 'menu.series', actors: 'menu.actors', info: 'menu.info', tvs: 'menu.tvs',
            guide: 'menu.guide', all: 'menu.all' };

        function groupLabel(name) { return name || t('list.otherGroup'); }

        // A channel row: its star (filled when a favorite; OK on it toggles), the quality
        // that plays when the channel has copies (OK on it picks another), number, name,
        // the other TVs playing it and, at the right, an EPG badge when the guide has its
        // programmes.
        function drawChannel(li, row) {
            li.className = (row.selected ? 'selected' : '') + (row.playing ? ' playing' : '') + (row.favorite ? ' fav' : '') +
                (row.vod || row.actor ? ' vod' : '') + // movies, series and actors: no number
                (row.actor || row.vod === 'episode' ? ' nostar' : ''); // actors and episodes: no star
            if (!li.firstChild) {
                var parts = ['star', 'quality', 'num', 'name', 'watch', 'idle', 'epg', 'progress'];
                for (var i = 0; i < parts.length; i++) {
                    var span = doc.createElement('span');
                    span.className = parts[i];
                    li.appendChild(span);
                }
                li.childNodes[6].textContent = 'EPG';
                li.childNodes[7].appendChild(doc.createElement('span')); // the watched part
            }
            li.childNodes[0].textContent = row.favorite ? '\u2605' : '\u2606';
            // The quality icon; ▾ when the channel has copies (OK on it opens the popup).
            // A row without one keeps the column empty (list-items.with-quality), so numbers align.
            li.childNodes[1].textContent = row.quality ? row.quality + (row.pickable ? ' \u25BE' : '') : '';
            li.childNodes[1].className = 'quality' + (row.pickable ? ' pick' : '') + (row.quality ? '' : ' none');
            li.childNodes[2].textContent = String(row.number);
            li.childNodes[3].textContent = row.name;
            // Playing on another TV: joining it shares the playlist's connection.
            li.childNodes[4].textContent = row.watch ? '\u25B6 ' + row.watch : '';
            li.childNodes[4].style.display = row.watch ? '' : 'none';
            // Outras TVs: TVs that are off (or on, playing nothing) and played this last.
            li.childNodes[5].textContent = row.idle ? '\u25CB ' + row.idle : '';
            li.childNodes[5].style.display = row.idle ? '' : 'none';
            li.childNodes[6].style.visibility = row.epg ? '' : 'hidden'; // '': hidden with the list (home first)
            // Movies and episodes: how much was watched, like a streaming app.
            li.childNodes[7].style.display = row.progress > 0 ? '' : 'none';
            li.childNodes[7].firstChild.style.width = Math.round(Math.min(1, row.progress || 0) * 100) + '%';
        }

        // Em alta's sizes on screen (ui.css): a row with its name, and a poster with its gap.
        var SHELF_ROW_PX = 260;
        var SHELF_POSTER_PX = 344;

        // slide(node, transform): moves node (the older TVs' WebKit needs its prefix).
        function slide(node, transform) {
            node.style.webkitTransform = transform;
            node.style.transform = transform;
        }

        // drawBar(bar): the home's tabs (the selected one white; focus: the cursor is in the
        // bar), Sobre as ⚙, the clock at the right.
        function drawBar(bar) {
            show(el('home-bar'), !!(bar.tabs && bar.tabs.length));
            fill(el('home-tabs'), bar.tabs || [], function (li, tab) {
                li.textContent = tab.label; // Sobre in words: some TVs' fonts have no ⚙ (it showed as □)
                li.className = [tab.selected ? 'selected' : '', tab.selected && bar.focus ? 'focus' : '', tab.icon ? 'icon' : '']
                    .filter(function (x) { return !!x; }).join(' ');
            });
            text(el('home-clock'), bar.clock || '');
        }

        // A row of Em alta: its name over its posters, slid to the first one on screen.
        function drawShelfRow(li, row) {
            li.className = row.selected ? 'selected' : '';
            if (!li.firstChild) {
                var name = doc.createElement('div');
                name.className = 'name';
                li.appendChild(name);
                var posters = doc.createElement('ul');
                posters.className = 'shelf-posters';
                li.appendChild(posters);
            }
            li.childNodes[0].textContent = row.name;
            fill(li.childNodes[1], row.items || [], drawPoster);
            // Only the cards near the cursor are drawn: the first one sits where it belongs.
            li.childNodes[1].style.paddingLeft = (row.first || 0) * SHELF_POSTER_PX + 'px';
            slide(li.childNodes[1], 'translateX(-' + (row.start || 0) * SHELF_POSTER_PX + 'px)');
        }

        // A card of Em alta: the title's backdrop (tall: its poster inside the card; a plain card
        // without either), ▶ (the playlist has it) or PIN (blocked here), the title over its foot.
        function drawPoster(li, item) {
            var shape = { logo: 'logo', tall: 'poster-card', wide: 'wide', round: 'round' }[item.shape] || '';
            li.className = [item.selected ? 'selected' : '', shape, item.tall ? 'tall' : ''].filter(function (x) { return !!x; }).join(' ');
            if (!li.firstChild) {
                var img = doc.createElement('img');
                img.className = 'poster';
                img.onerror = function () { this.waiting = false; this.style.visibility = 'hidden'; }; // a broken picture: the plain card and its title
                img.onload = function () {
                    if (this.waiting) {
                        this.waiting = false;
                        this.style.visibility = 'visible';
                    }
                };
                li.appendChild(img);
                var parts = ['mark', 'title', 'sub', 'progress'];
                for (var i = 0; i < parts.length; i++) {
                    var span = doc.createElement('span');
                    span.className = parts[i];
                    li.appendChild(span);
                }
                li.childNodes[4].appendChild(doc.createElement('span')); // the watched part
            }
            li.childNodes[3].textContent = item.sub || '';
            li.childNodes[4].style.display = item.progress > 0 ? '' : 'none';
            li.childNodes[4].firstChild.style.width = Math.round(Math.min(1, item.progress || 0) * 100) + '%';
            var img2 = li.childNodes[0];
            // The card shows another item than when drawn last (a row redrawn for another tab):
            // a browser keeps an <img>'s old picture while the new one loads, so it stays
            // hidden until then (2026-12-23: radios' logos on cameras waiting for a frame).
            var same = li.getAttribute('data-item') === item.title;
            li.setAttribute('data-item', item.title);
            if (!item.image) {
                img2.waiting = false;
                img2.removeAttribute('src');
                img2.style.visibility = 'hidden';
            } else if (item.lazy && img2.getAttribute('src') !== item.image) {
                img2.style.visibility = 'hidden'; // far away: loaded once it comes close
            } else {
                if (img2.getAttribute('src') !== item.image) {
                    img2.waiting = img2.waiting || !same;
                    img2.setAttribute('src', item.image);
                }
                img2.style.visibility = img2.waiting ? 'hidden' : 'visible';
            }
            li.childNodes[1].textContent = item.mark === 'play' ? '\u25B6' : item.mark === 'lock' ? 'PIN' : '';
            li.childNodes[2].textContent = item.title;
        }

        // An actor on the pause screen: round photo (its place kept when none), name, role.
        // scrollNotes(dir): Sobre's notes NOTES_STEP further down (1) or up (-1), within
        // them; 0 only redraws the ▲ ▼ marks (more that way).
        var NOTES_STEP = 120;
        function scrollNotes(dir) {
            var box = el('about-notes-box');
            var end = Math.max(0, (box.scrollHeight || 0) - (box.clientHeight || 0));
            var before = box.scrollTop || 0;
            box.scrollTop = Math.max(0, Math.min(end, before + dir * NOTES_STEP));
            el('about-notes-up').style.visibility = box.scrollTop > 0 ? 'visible' : 'hidden';
            el('about-notes-down').style.visibility = box.scrollTop < end ? 'visible' : 'hidden';
            return box.scrollTop !== before;
        }

        // A transparent 1×1 GIF: an <img> with nothing to show (an <img> without one draws a
        // frame and an icon on some TVs).
        var BLANK_IMG = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7';

        function drawPerson(li, p) {
            if (!li.firstChild) {
                var img = doc.createElement('img');
                img.className = 'photo';
                // A broken photo: the blank circle (2026-12-17: Samsung drew a frame and the
                // broken-picture icon over it).
                img.onerror = function () {
                    if (this.getAttribute('src') !== BLANK_IMG) {
                        this.setAttribute('src', BLANK_IMG);
                    }
                };
                li.appendChild(img);
                var parts = ['who', 'role'];
                for (var i = 0; i < parts.length; i++) {
                    var span = doc.createElement('span');
                    span.className = parts[i];
                    li.appendChild(span);
                }
            }
            var photo = li.childNodes[0]; // no photo: the plain circle (ui.css), under a blank picture
            if (!p.photo) {
                if (photo.getAttribute('src') !== BLANK_IMG) {
                    photo.setAttribute('src', BLANK_IMG); // no address at all: Samsung's broken-picture icon
                }
            } else if (photo.getAttribute('src') !== p.photo) {
                photo.setAttribute('src', p.photo);
            }
            li.childNodes[1].textContent = p.name;
            li.childNodes[2].textContent = p.character || '';
            li.className = p.selected ? 'selected' : ''; // ↑ while paused: the actor OK opens
        }

        // An episode row on the page: picture, label over its synopsis, ✓ when watched, how
        // much was watched.
        function drawEpisode(li, row) {
            li.className = row.selected ? 'selected' : row.watched ? 'watched' : '';
            if (!li.firstChild) {
                var img = doc.createElement('img');
                img.className = 'thumb';
                li.appendChild(img);
                var parts = ['text', 'check', 'progress'];
                for (var i = 0; i < parts.length; i++) {
                    var span = doc.createElement('span');
                    span.className = parts[i];
                    li.appendChild(span);
                }
                var label = doc.createElement('span');
                label.className = 'label';
                li.childNodes[1].appendChild(label);
                var overview = doc.createElement('span');
                overview.className = 'overview';
                li.childNodes[1].appendChild(overview);
                li.childNodes[3].appendChild(doc.createElement('span'));
            }
            var img2 = li.childNodes[0];
            img2.style.visibility = row.image ? 'visible' : 'hidden';
            if (row.image && img2.getAttribute('src') !== row.image) {
                img2.setAttribute('src', row.image);
            }
            li.childNodes[1].childNodes[0].textContent = row.label;
            li.childNodes[1].childNodes[1].textContent = row.overview || '';
            li.childNodes[1].childNodes[1].style.display = row.overview ? '' : 'none';
            li.childNodes[2].textContent = row.watched ? '\u2713' : '';
            li.childNodes[3].style.display = row.progress > 0 && !row.watched ? '' : 'none';
            li.childNodes[3].firstChild.style.width = Math.round(Math.min(1, row.progress || 0) * 100) + '%';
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
                text(el('banner-name'), ch.quality ? ch.name + ' \u00B7 ' + ch.quality : ch.name);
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
                text(el('loading-channel'), ch ? (ch.number ? ch.number + '  ' : '') + ch.name : '');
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
                // focus-…: the column with the cursor; mode-…: the list shown (its rows' layout).
                list.className = 'focus-' + view.focus + ' mode-' + view.mode;
                var head = groupLabel(view.group);
                if (view.mode === 'favorites') {
                    head = t('list.favorites');
                } else if (view.mode === 'recent') {
                    head = t('list.recent');
                } else if (view.mode === 'news') {
                    head = t('list.news') + ' \u00B7 ' + groupLabel(view.group);
                } else if (view.mode === 'cameras') {
                    head = t('list.cameras');
                } else if (view.mode === 'radios') {
                    head = t('list.radios');
                } else if (view.mode === 'movies') {
                    head = t('list.movies');
                } else if (view.mode === 'series') {
                    head = t('list.series');
                } else if (view.mode === 'episodes') {
                    head = view.episodesOf;
                } else if (view.mode === 'actors') {
                    head = t('list.actors');
                } else if (view.mode === 'tvs') {
                    head = t('list.tvs');
                } else if (view.mode === 'search') {
                    head = t('list.search', { q: view.query });
                }
                text(el('list-group'), head);
                var empty = el('list-empty');
                text(empty, view.channels.items.length ? '' :
                    t(view.loading ? 'list.loading' : view.empty ? view.empty : view.mode === 'actors' ? 'list.noActors' : view.mode === 'movies' ? 'list.noMovies' : view.mode === 'series' ? 'list.noSeries' :
                        view.mode === 'episodes' ? 'list.noEpisodes' :
                        view.mode === 'favorites' ? 'list.noFavorites' : view.mode === 'recent' ? 'list.noRecent' :
                        view.mode === 'news' ? 'list.noNews' :
                        view.mode === 'cameras' ? 'list.noCameras' : view.mode === 'radios' ? 'list.noRadios' :
                        view.mode === 'tvs' ? 'list.noTvs' : 'list.noResults', { days: view.newsDays || 14 }));
                show(empty, !view.channels.items.length);
                // The guide of the highlighted channel, in the top-right panel; in movies and
                // series, the highlighted title's details instead.
                var d = view.details;
                show(el('vod-details'), !!d);
                show(el('info-guide'), !d);
                text(el('guide-label'), t(d ? 'vod.details' : 'epg.title'));
                if (d) {
                    var poster = el('vod-poster');
                    poster.style.display = d.image ? '' : 'none';
                    if (d.image && poster.getAttribute('src') !== d.image) {
                        poster.src = d.image;
                    }
                    text(el('vod-meta'), d.meta || '');
                    text(el('vod-synopsis'), d.loading ? t('epg.loading') : d.synopsis || '');
                    text(el('vod-cast'), d.cast || '');
                }
                var g = view.guide;
                text(el('guide-head'), d ? d.name : g ? g.number + '  ' + g.name : '');
                var guideRows = g ? epgRows(g.programmes, new Date().getTime() / 1000).slice(0, GUIDE_ROWS) : [];
                fill(el('info-guide'), guideRows, drawGuideRow);
                var note = d || !g ? '' : g.loading ? t('epg.loading') : g.failed ? t('epg.failed') : guideRows.length ? '' : t('epg.none');
                text(el('guide-note'), note);
                show(el('guide-note'), !!note);
                var menu = el('list-menu');
                var picked = null;
                fill(menu, view.menu.items, function (li, row) {
                    li.className = (row.selected ? 'selected' : '') + (row.id === view.mode ? ' active' : '');
                    li.textContent = t(MENU_LABELS[row.id]);
                    if (row.selected) {
                        picked = li;
                    }
                });
                // A phone's menu is a row wider than the screen: it scrolls so the entry with the
                // cursor shows, centred (the TV's column fits: left alone).
                if (picked && menu.scrollWidth > menu.clientWidth) {
                    menu.scrollLeft = Math.max(0, picked.offsetLeft - (menu.clientWidth - picked.offsetWidth) / 2);
                }
                text(el('list-pos'), view.total ? view.position + '/' + view.total : '');
                el('list-items').className = qualityColumn(view.channels.items) ? 'with-quality' : '';
                fill(el('list-items'), view.channels.items, drawChannel);
                fill(el('list-groups'), view.groups.items, drawGroup);
                // '' (not 'visible'): the arrows hide with the list under the home (home first).
                el('ch-up').style.visibility = view.channels.more.above ? '' : 'hidden';
                el('ch-down').style.visibility = view.channels.more.below ? '' : 'hidden';
                el('gr-up').style.visibility = view.groups.more.above ? '' : 'hidden';
                el('gr-down').style.visibility = view.groups.more.below ? '' : 'hidden';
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
                // TMDB's terms: the credit wherever its data shows.
                text(el('info-tmdb'), info.tmdb ? t('info.tmdb') : '');
                show(el('info-tmdb'), !!info.tmdb);
                show(el('info'), true);
            },
            // showClock(date): the time (and date) on top of the right panel.
            showClock: function (d) {
                text(el('clock-time'), two(d.getHours()) + ':' + two(d.getMinutes()));
                text(el('clock-date'), t('clock.date', { day: t(DAY_KEYS[d.getDay()]), date: d.getDate(), month: t(MONTH_KEYS[d.getMonth()]) }));
            },
            hideStats: function () { show(el('stats'), false); },
            showStats: function (st) {
                var lines = formatStats(st, t);
                var ul = el('stats-lines');
                fill(ul, lines, function (li, line) { li.textContent = line; });
                show(el('stats'), true);
            },
            // showChoice({title, text, options: [{id, label}], kind}, index): a dialog with
            // one option highlighted. kind 'quality': the quality popup, each option with a
            // check on the copy that plays (current) and a note on the best one.
            showChoice: function (dialog, index) {
                var quality = dialog.kind === 'quality';
                el('choice').className = quality ? 'quality' : '';
                text(el('choice-title'), dialog.title);
                text(el('choice-text'), dialog.text || '');
                show(el('choice-text'), !!dialog.text);
                fill(el('choice-options'), dialog.options, function (li, opt) {
                    if (!quality) {
                        li.textContent = opt.label;
                        return;
                    }
                    li.textContent = '';
                    var parts = [['check', opt.current ? '\u2713' : ''], ['label', opt.label], ['note', opt.best ? t('copy.best') : '']];
                    for (var p = 0; p < parts.length; p++) {
                        var span = doc.createElement('span');
                        span.className = parts[p][0];
                        span.textContent = parts[p][1];
                        li.appendChild(span);
                    }
                });
                var items = el('choice-options').children;
                for (var i = 0; i < items.length; i++) {
                    items[i].className = i === index ? 'selected' : '';
                }
                show(el('choice'), true);
            },
            hideChoice: function () { show(el('choice'), false); },
            // showPin({title, name, filled, pad: [label], at, error}): the admin PIN dialog: a
            // dot per digit (● typed, ○ to go), the on-screen pad with its cursor, the error.
            showPin: function (v) {
                text(el('pin-title'), v.title);
                text(el('pin-name'), v.name || '');
                var dots = [];
                for (var i = 0; i < 4; i++) {
                    dots.push(i < v.filled ? '\u25CF' : '\u25CB');
                }
                text(el('pin-dots'), dots.join(' '));
                var keys = [];
                for (var k = 0; k < v.pad.length; k++) {
                    keys.push({ label: v.pad[k], selected: k === v.at });
                }
                fill(el('pin-pad'), keys, function (li, key) {
                    li.textContent = key.label;
                    li.className = key.selected ? 'selected' : '';
                });
                text(el('pin-error'), v.error || '');
                show(el('pin'), true);
            },
            hidePin: function () { show(el('pin'), false); },
            // showShelf({title, loading, message, details: {name, meta, synopsis, backdrop},
            // rows: [{name, selected, start, items: [{title, poster, mark: 'play'|'lock'|'',
            // selected, lazy}]}], top}): Em alta's screen, every row slid up to row top and
            // each row left to its poster start (ui.css animates the slides).
            showShelf: function (v) {
                var d = v.details || {};
                text(el('shelf-title'), v.title || '');
                el('shelf-title').style.visibility = v.title ? 'visible' : 'hidden'; // the home: its bar instead
                text(el('shelf-name'), d.name || '');
                text(el('shelf-meta'), d.meta || '');
                text(el('shelf-synopsis'), d.loading ? t('epg.loading') : d.synopsis || '');
                text(el('shelf-people'), d.people || '');
                text(el('shelf-after'), d.after || ''); // a channel: what comes next, under its programme
                var back = el('shelf-backdrop');
                if (!d.backdrop) {
                    back.removeAttribute('src');
                    back.style.visibility = 'hidden';
                } else {
                    if (back.getAttribute('src') !== d.backdrop) {
                        back.setAttribute('src', d.backdrop);
                    }
                    // A trailer or channel playing behind the top (preview): the picture
                    // steps aside here (its own style beats the stylesheet's).
                    back.style.visibility = v.preview ? 'hidden' : 'visible';
                }
                // A channel has no picture: its logo, large, on the right.
                var logo = el('shelf-logo');
                if (!d.backdrop && d.logo) {
                    if (logo.getAttribute('src') !== d.logo) {
                        logo.setAttribute('src', d.logo);
                    }
                    show(logo, true);
                    logo.style.visibility = v.preview ? 'hidden' : 'visible';
                } else {
                    show(logo, false);
                }
                var message = v.loading ? t('list.loading') : v.message || '';
                text(el('shelf-message'), message);
                show(el('shelf-message'), !!message);
                var rows = el('shelf-rows');
                fill(rows, v.rows || [], drawShelfRow);
                slide(rows, 'translateY(-' + (v.top || 0) * SHELF_ROW_PX + 'px)');
                show(el('shelf'), true);
            },
            hideShelf: function () { show(el('shelf'), false); },
            // showHome(view): the home: the bar ({tabs: [{id, label, selected, icon}], focus,
            // clock}) over Em alta's screen (showShelf's view).
            showHome: function (v) {
                drawBar(v.bar || { tabs: [] });
                // Atores: no top area; ⚙: Sobre under the bar (the home keeps only its bar).
                el('shelf').className = [v.compact ? 'compact' : v.about ? 'about' : '', v.preview ? 'preview' : '']
                    .filter(function (x) { return !!x; }).join(' '); // preview: a trailer plays behind the top
                this.showShelf(v);
            },
            hideHome: function () { show(el('shelf'), false); },
            // showStrip({name, start, items: [card]}): the channel strip over the picture: the
            // group's name over its channel cards (as the home's), slid to start.
            showStrip: function (v) {
                // The guide panel of the highlighted channel, and its buttons (★, quality).
                var info = v.info || {};
                text(el('strip-title'), info.title || '');
                text(el('strip-now'), info.now || '');
                show(el('strip-progress'), !!info.now);
                var bar = el('strip-progress');
                if (!bar.firstChild) {
                    bar.appendChild(doc.createElement('span'));
                }
                bar.firstChild.style.width = Math.round(Math.min(1, info.progress || 0) * 100) + '%';
                text(el('strip-desc'), info.desc || '');
                text(el('strip-next'), info.next || '');
                fill(el('strip-actions'), v.actions || [], function (li, a) {
                    li.textContent = a.label;
                    li.className = a.selected ? 'selected' : '';
                });
                text(el('strip-hint'), v.hint || '');
                show(el('strip-hint'), v.focus !== 'actions' && !!(v.actions && v.actions.length));
                text(el('strip-name'), v.name || '');
                var cards = el('strip-cards');
                fill(cards, v.items || [], drawPoster);
                slide(cards, 'translateX(-' + (v.start || 0) * SHELF_POSTER_PX + 'px)');
                show(el('strip'), true);
            },
            hideStrip: function () { show(el('strip'), false); },
            // showTitle({name, meta, where, synopsis, cast, image, loading, buttons: [label]}, index):
            // the title page, with one button highlighted.
            showTitle: function (v, index) {
                show(el('title-eps'), false);
                show(el('title-text'), true);
                // TMDB's wide picture behind the page, dimmed on the text's side; with a
                // trailer playing behind the page (preview), only the shade: the video shows.
                el('title').className = v.preview ? 'preview' : '';
                el('title').style.backgroundImage = v.preview ?
                    'linear-gradient(90deg, rgba(11,15,20,.92) 0%, rgba(11,15,20,.6) 45%, rgba(11,15,20,0) 75%)' : v.backdrop ?
                    'linear-gradient(90deg, rgba(11,15,20,.97) 30%, rgba(11,15,20,.55) 100%), url("' + v.backdrop + '")' : '';
                var poster = el('title-poster');
                poster.style.display = v.image && !v.preview ? '' : 'none'; // the trailer has the room
                if (v.image && poster.getAttribute('src') !== v.image) {
                    poster.src = v.image;
                }
                text(el('title-name'), v.name);
                text(el('title-meta'), v.meta || '');
                text(el('title-where'), v.where || ''); // a title the playlist lacks: where to watch it
                text(el('title-synopsis'), v.loading ? t('epg.loading') : v.synopsis || '');
                text(el('title-cast'), v.cast ? t('title.cast', { cast: v.cast }) : '');
                fill(el('title-buttons'), v.buttons, function (li, label) { li.textContent = label; });
                var items = el('title-buttons').children;
                for (var i = 0; i < items.length; i++) {
                    items[i].className = i === index ? 'selected' : '';
                }
                show(el('title'), true);
            },
            hideTitle: function () { show(el('title'), false); },
            // titleRowStep(index, dir): the page's buttons wrap into rows: the one on the row
            // below (dir 1) or above (-1) nearest across to button index; index when there is
            // no row that way; -1 when the buttons are not laid out (nothing to measure).
            titleRowStep: function (index, dir) {
                var items = el('title-buttons').children;
                var at = items[index];
                if (!at || !at.offsetWidth) {
                    return -1;
                }
                var mid = at.offsetLeft + at.offsetWidth / 2;
                var rowTop = null;
                var best = index;
                var bestGap = 0;
                for (var i = 0; i < items.length; i++) {
                    var b = items[i];
                    var down = b.offsetTop - at.offsetTop;
                    if (!b.offsetWidth || (dir > 0 ? down < at.offsetHeight / 2 : -down < at.offsetHeight / 2)) {
                        continue; // its own row, or the other way
                    }
                    var gap = Math.abs(b.offsetLeft + b.offsetWidth / 2 - mid);
                    var nearer = rowTop === null || Math.abs(down) < Math.abs(rowTop - at.offsetTop);
                    var sameRow = rowTop !== null && b.offsetTop === rowTop;
                    if (nearer && !sameRow) {
                        rowTop = b.offsetTop; // the nearest row that way
                        best = i;
                        bestGap = gap;
                    } else if (sameRow && gap < bestGap) {
                        best = i;
                        bestGap = gap;
                    }
                }
                return best;
            },
            // showTitleEpisodes({name, seasons: [{label, selected}], episodes: [{label, image,
            // watched, progress, selected}], focus: 'seasons' | 'episodes', more: {above, below}}):
            // the page shows a series' seasons and a window of the chosen season's episodes.
            showTitleEpisodes: function (v) {
                show(el('title-poster'), false);
                show(el('title-text'), false);
                var box = el('title-eps');
                box.className = 'focus-' + v.focus;
                text(el('title-eps-name'), v.name);
                fill(el('title-seasons'), v.seasons, function (li, row) {
                    li.className = row.selected ? 'selected' : '';
                    li.textContent = row.label;
                });
                // More seasons above / below the ones shown: a fading edge on that side.
                var sm = v.seasonsMore || {};
                el('title-seasons').className = (sm.above ? 'more-above' : '') + (sm.below ? ' more-below' : '');
                fill(el('title-episodes'), v.episodes, drawEpisode);
                el('eps-up').style.visibility = v.more && v.more.above ? 'visible' : 'hidden';
                el('eps-down').style.visibility = v.more && v.more.below ? 'visible' : 'hidden';
                show(box, true);
                show(el('title'), true);
            },
            // showPauseInfo({label, name, line, meta, synopsis}): what the paused file is,
            // over the dimmed picture.
            showPauseInfo: function (v) {
                // Elenco has its page's background (2026-12-17): the picture, shaded; with the
                // trailer playing behind, only the shade (it shows on the right). A paused movie
                // keeps the shade of ui.css over its picture.
                var box = el('pauseinfo');
                box.style.backgroundImage = v.preview ?
                    'linear-gradient(90deg, rgba(11,15,20,.92) 0%, rgba(11,15,20,.6) 45%, rgba(11,15,20,0) 75%)' : v.backdrop ?
                    'linear-gradient(90deg, rgba(11,15,20,.97) 30%, rgba(11,15,20,.55) 100%), url("' + v.backdrop + '")' : '';
                box.style.backgroundColor = v.preview ? 'transparent' : v.backdrop ? '#0b0f14' : '';
                box.style.backgroundSize = v.backdrop && !v.preview ? 'cover' : '';
                box.style.backgroundPosition = v.backdrop && !v.preview ? 'center' : '';
                text(el('pause-label'), v.label);
                text(el('pause-name'), v.name);
                text(el('pause-line'), v.line || '');
                text(el('pause-meta'), v.meta || '');
                text(el('pause-synopsis'), v.synopsis || '');
                // The cast ("X-ray"): photo, name, character; the synopsis gives up lines for it.
                var people = v.people || [];
                el('pauseinfo').className = (people.length ? 'with-cast' : '') + ((v.actions || []).length ? ' with-actions' : '') +
                    (v.seriesSynopsis ? ' with-series' : '');
                // An episode: its series' synopsis under the episode's.
                text(el('pause-series'), v.seriesSynopsis || '');
                show(el('pause-series'), !!v.seriesSynopsis);
                fill(el('pause-cast'), people, drawPerson);
                show(el('pause-cast'), people.length > 0);
                // ‹ / ›: more of the cast that way (the row shows 6 at a time and slides).
                var more = v.castMore || {};
                el('cast-left').style.visibility = more.left ? 'visible' : 'hidden';
                el('cast-right').style.visibility = more.right ? 'visible' : 'hidden';
                // Under the photos: Episódios (an episode) or Coleção (a movie in a film series).
                var actions = v.actions || [];
                fill(el('pause-actions'), actions, function (li, a) {
                    li.className = a.selected ? 'selected' : '';
                    li.textContent = a.label;
                });
                show(el('pause-actions'), actions.length > 0);
                markPage('paused-info', true); // the subtitles step aside (ui.css)
                show(el('pauseinfo'), true);
            },
            // showPerson({name, photo, facts, bio, heading, credits: [{label, play, selected}],
            // more: {above, below}}): an actor's page over everything, with a window of their
            // films and series (▶ on the ones that play).
            showPerson: function (v) {
                text(el('person-name'), v.name);
                text(el('person-facts'), v.facts || '');
                text(el('person-bio'), v.bio || '');
                text(el('person-heading'), v.heading || '');
                var photo = el('person-photo');
                if (v.photo) {
                    photo.setAttribute('src', v.photo);
                } else {
                    photo.removeAttribute('src');
                }
                show(photo, !!v.photo);
                fill(el('person-credits'), v.credits, function (li, row) {
                    li.className = (row.play ? 'play' : '') + (row.selected ? (row.play ? ' ' : '') + 'selected' : '');
                    li.textContent = (row.play ? '\u25B6 ' : '') + row.label;
                });
                el('person-up').style.visibility = v.more && v.more.above ? 'visible' : 'hidden';
                el('person-down').style.visibility = v.more && v.more.below ? 'visible' : 'hidden';
                show(el('person'), true);
            },
            hidePerson: function () {
                show(el('person'), false);
            },
            // showAbout({title, rows: [{label, value}], qr, hint, url, credit, button, status}):
            // the Sobre screen over the menu.
            showAbout: function (v) {
                el('about').className = v.embedded ? 'embedded' : ''; // in the home, under its bar
                text(el('about-title'), v.title || '');
                fill(el('about-rows'), v.rows || [], function (li, r) {
                    if (!li.firstChild) {
                        var a = doc.createElement('span');
                        a.className = 'label';
                        li.appendChild(a);
                        var b = doc.createElement('span');
                        b.className = 'value';
                        li.appendChild(b);
                    }
                    li.childNodes[0].textContent = r.label;
                    li.childNodes[1].textContent = r.value;
                });
                var qr = el('about-qr');
                if (v.qr) {
                    if (qr.getAttribute('src') !== v.qr) {
                        qr.setAttribute('src', v.qr);
                    }
                }
                show(qr, !!v.qr);
                text(el('about-hint'), v.hint || '');
                text(el('about-url'), v.url || '');
                text(el('about-credit'), v.credit || '');
                text(el('about-check'), v.button || '');
                el('about-check').className = v.focus ? 'focus' : '';
                text(el('about-status'), v.status || '');
                // What changed in the newest versions: "0.46.0 · 10/12/2026", then its lines.
                var notes = v.notes || [];
                text(el('about-notes-title'), v.notesTitle || '');
                fill(el('about-notes'), notes, function (li, n) {
                    if (!li.firstChild) {
                        var when = doc.createElement('span');
                        when.className = 'when';
                        li.appendChild(when);
                        var lines = doc.createElement('ul'); // one bullet per line
                        lines.className = 'what';
                        li.appendChild(lines);
                    }
                    li.childNodes[0].textContent = n.version + ' \u00B7 ' + n.date;
                    fill(li.childNodes[1], n.lines, function (bullet, line) {
                        bullet.textContent = line;
                    });
                });
                show(el('about-notes-title'), notes.length > 0);
                show(el('about-notes-box'), notes.length > 0);
                el('about-notes-box').scrollTop = 0;
                scrollNotes(0);
                show(el('about'), true);
            },
            hideAbout: function () {
                show(el('about'), false);
            },
            // showBusy() / hideBusy(): a small loading mark over everything while a screen (a
            // title's page, an actor) is on its way.
            showBusy: function () {
                text(el('busy-text'), t('loading'));
                show(el('busy'), true);
            },
            hideBusy: function () {
                show(el('busy'), false);
            },
            // scrollAboutNotes(dir): Sobre's notes down (1) or up (-1).
            // True when they moved (false: already at that end).
            scrollAboutNotes: function (dir) { return scrollNotes(dir); },
            hidePauseInfo: function () {
                show(el('pauseinfo'), false);
                markPage('paused-info', false);
            },
            // showRadio(ch): a radio has no picture: its logo (when it has one) and name.
            showRadio: function (ch) {
                var logo = el('radio-logo');
                logo.style.display = ch.logo ? '' : 'none';
                if (ch.logo) {
                    logo.src = ch.logo;
                }
                text(el('radio-name'), ch.name);
                show(el('radio'), true);
            },
            hideRadio: function () { show(el('radio'), false); },
            // showVodBar({name, position, duration, paused}): where the movie or episode is.
            showVodBar: function (st) {
                text(el('vodbar-name'), (st.paused ? '\u275A\u275A  ' : '') + st.name);
                var clock = root.TvLive.Vod ? root.TvLive.Vod.clock : String;
                text(el('vodbar-time'), clock(st.position) + (st.duration > 0 ? ' / ' + clock(st.duration) : ''));
                el('vodbar-fill').style.width = (st.duration > 0 ? Math.round(Math.min(1, st.position / st.duration) * 1000) / 10 : 0) + '%';
                text(el('vodbar-cc'), t('subs.hint'));
                show(el('vodbar-cc'), !!st.subs);
                show(el('vodbar'), true);
                el('subtitle').className = 'raised'; // the line goes above the bar
            },
            hideVodBar: function () {
                show(el('vodbar'), false);
                el('subtitle').className = '';
            },
            // showSubtitle(text): a subtitle line over the picture ('' hides it).
            // showSkip(label): the skip button over the picture (Pular abertura…; '' hides it).
            showSkip: function (label) {
                text(el('skip-label'), label || ''); // the skip icon stays before it
                show(el('skip'), !!label);
            },
            showSubtitle: function (s) {
                text(el('subtitle'), s || '');
                show(el('subtitle'), !!s);
            },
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

    // qualityColumn(rows): the channel rows on screen keep a column for the quality icon
    // when any of them has one (cameras and untagged lists get no empty gap).
    function qualityColumn(rows) {
        for (var i = 0; i < rows.length; i++) {
            if (rows[i].quality) {
                return true;
            }
        }
        return false;
    }

    root.TvLive = root.TvLive || {};
    // pointerTarget(node): what the pointer (LG Magic Remote, a mouse) is on, for
    // App.point: a list row ('menu', 'channels', 'star', 'quality', 'groups'), dialog option
    // ('choice') or title page button ('title') with its index on screen; 'exit-yes' / 'exit-no';
    // 'cast-more' (the cast's ‹ -1 or › 1); 'panel' (a panel, not a
    // row: nothing to do); else 'screen'.
    var ROW_LISTS = { 'list-menu': 'menu', 'list-items': 'channels', 'list-groups': 'groups', 'choice-options': 'choice',
        'title-buttons': 'title', 'title-seasons': 'title-season', 'title-episodes': 'title-episode', 'person-credits': 'person-credit',
        'pin-pad': 'pin', 'home-tabs': 'home-tab', 'strip-actions': 'strip-action' };
    var PANELS = { list: 1, choice: 1, pin: 1, shelf: 1, exit: 1, info: 1, stats: 1, 'search-input': 1, vodbar: 1, title: 1, person: 1, about: 1 };

    function pointerTarget(node) {
        var part = null; // 'star' or 'quality': the part of a channel row it is on
        while (node && node.tagName !== 'BODY' && node.tagName !== 'HTML') {
            if (node.id === 'exit-yes' || node.id === 'exit-no') {
                return { target: node.id, index: 0 };
            }
            if (node.id === 'skip') {
                return { target: 'skip', index: 0 };
            }
            if (node.id === 'about-check') {
                return { target: 'about-check', index: 0 };
            }
            if (node.id === 'cast-left' || node.id === 'cast-right') {
                return { target: 'cast-more', index: node.id === 'cast-left' ? -1 : 1 };
            }
            var m = /(^|\s)(star|quality)(\s|$)/.exec(node.className || '');
            if (m && !part) {
                part = m[2];
            }
            var parent = node.parentNode;
            // Em alta: a poster, as its row × 100000 + its place in the row.
            if (node.tagName === 'LI' && parent && /(^|\s)shelf-posters(\s|$)/.test(parent.className || '') && parent.parentNode &&
                parent.parentNode.parentNode) {
                var rowLi = parent.parentNode;
                return { target: 'shelf', index: Array.prototype.indexOf.call(rowLi.parentNode.children, rowLi) * 100000 +
                    Array.prototype.indexOf.call(parent.children, node) };
            }
            var list = node.tagName === 'LI' && parent && ROW_LISTS[parent.id];
            if (list) {
                var index = Array.prototype.indexOf.call(parent.children, node);
                return { target: list === 'channels' && part ? part : list, index: index };
            }
            if (PANELS[node.id]) {
                return { target: 'panel', index: 0 };
            }
            node = parent;
        }
        return { target: 'screen', index: 0 };
    }

    root.TvLive.Ui = { create: create, formatStats: formatStats, epgRows: epgRows, formatBehind: formatBehind, pointerTarget: pointerTarget,
        qualityColumn: qualityColumn };
})(typeof window !== 'undefined' ? window : this);
