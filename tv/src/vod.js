/* Movies and series (the playlists' catalog): list rows for the catalog and a series'
 * episodes, where to open an episode list, times, and when to offer to continue. ES5. */
(function (root) {
    'use strict';

    // items(catalog, kind): rows for the list from the server's catalog ({categories:
    // [{name, ids}], titles: [{id, name, logo, progress}]}): one per title per category,
    // numbered in order (numbers only tell rows apart: they are not channel numbers).
    function items(catalog, kind) {
        var out = [];
        if (!catalog || !catalog.categories) {
            return out;
        }
        var byId = {};
        var titles = catalog.titles || [];
        for (var i = 0; i < titles.length; i++) {
            byId[titles[i].id] = titles[i];
        }
        for (var c = 0; c < catalog.categories.length; c++) {
            var cat = catalog.categories[c];
            for (var j = 0; j < cat.ids.length; j++) {
                var title = byId[cat.ids[j]];
                if (!title) {
                    continue;
                }
                out.push({ id: title.id, number: out.length + 1, name: title.name, logo: title.logo || '', group: cat.name,
                    vod: kind, progress: title.progress || 0 });
            }
        }
        return out;
    }

    // runtime("01:05:30") → "1h05", ("00:37:00") → "37 min"; '' when unreadable.
    function runtime(hms) {
        var m = /^(\d{1,2}):(\d{2}):(\d{2})$/.exec(hms || '');
        if (!m) {
            return '';
        }
        var h = parseInt(m[1], 10);
        var min = parseInt(m[2], 10);
        return h ? h + 'h' + (min < 10 ? '0' + min : min) : min + ' min';
    }

    // episodeItems(series, t): rows for a series' episodes, grouped by season ("Temporada
    // 1"…, specials last), named "Episódio 2 · <title> · 37 min" (title and running time
    // when known: playlists rarely name episodes).
    function episodeItems(series, t) {
        var out = [];
        var seasons = (series && series.seasons) || [];
        var ordered = [];
        for (var i = 0; i < seasons.length; i++) {
            if (seasons[i].season !== 0) {
                ordered.push(seasons[i]);
            }
        }
        for (var s = 0; s < seasons.length; s++) {
            if (seasons[s].season === 0) {
                ordered.push(seasons[s]);
            }
        }
        for (var k = 0; k < ordered.length; k++) {
            var season = ordered[k];
            var group = season.season === 0 ? t('vod.specials') : t('vod.season', { n: season.season });
            for (var e = 0; e < season.episodes.length; e++) {
                var ep = season.episodes[e];
                var label = t('vod.episode', { n: ep.episode }) + (ep.name ? ' \u00B7 ' + ep.name : '');
                var time = runtime(ep.duration);
                out.push({ id: ep.id, number: out.length + 1, name: label + (time ? ' \u00B7 ' + time : ''),
                    logo: ep.logo || '', group: group, vod: 'episode', progress: ep.progress || 0, season: season.season,
                    episode: ep.episode });
            }
        }
        return out;
    }

    var DONE = 0.97; // watched this much: finished

    // resumeIndex(rows): where an episode list opens: the last one half watched, else the
    // one after the last finished, else the first (-1 without rows).
    function resumeIndex(rows) {
        var lastHalf = -1;
        var lastDone = -1;
        for (var i = 0; i < rows.length; i++) {
            var p = rows[i].progress || 0;
            if (p > 0 && p < DONE) {
                lastHalf = i;
            } else if (p >= DONE) {
                lastDone = i;
            }
        }
        if (lastHalf >= 0) {
            return lastHalf;
        }
        if (lastDone >= 0 && lastDone + 1 < rows.length) {
            return lastDone + 1;
        }
        return rows.length ? 0 : -1;
    }

    function pad(n) { return n < 10 ? '0' + n : String(n); }

    // clock(seconds): "41:10", "1:02:03".
    function clock(seconds) {
        var s = Math.max(0, Math.floor(seconds || 0));
        var h = Math.floor(s / 3600);
        var m = Math.floor(s / 60) % 60;
        var sec = s % 60;
        return h ? h + ':' + pad(m) + ':' + pad(sec) : m + ':' + pad(sec);
    }

    // resumable(position, duration): worth offering to continue: past the first 30 s and
    // not in the last 2 minutes (an unknown length does not stop it).
    function resumable(position, duration) {
        return position >= 30 && (!(duration > 0) || position < duration - 120);
    }

    root.TvLive = root.TvLive || {};
    // withYear(name, released): "Duna (2024)" from the guide's release date ("02 de Maio de
    // 2024"); the name as is when it already has the year or none is known.
    function withYear(name, released) {
        var m = /\b(19|20)\d{2}\b/.exec(released || '');
        if (!m || /\((19|20)\d{2}\)/.test(name || '')) {
            return name;
        }
        return name + ' (' + m[0] + ')';
    }

    // listName(name): a name for the menu without the "(2018)" the playlist adds (the user's
    // choice: the page shows the year from the details); a name that is only a year stays.
    function listName(name) {
        var s = String(name || '');
        var out = s.replace(/\s*\((19|20)\d{2}\)/g, '').replace(/\s{2,}/g, ' ').replace(/^\s+|\s+$/g, '');
        return out || s;
    }

    root.TvLive.Vod = { items: items, episodeItems: episodeItems, resumeIndex: resumeIndex, clock: clock, resumable: resumable,
        withYear: withYear, listName: listName };
})(typeof window !== 'undefined' ? window : this);
