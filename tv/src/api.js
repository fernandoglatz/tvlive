/* tvlive server client: pairing and the channel list. ES5 + Promise. */
(function (root) {
    'use strict';

    var TOKEN_KEY = 'tvlive.token';
    var TIMEOUT_MS = 15000;
    var CHANGES_TIMEOUT_MS = 40000; // above the server's 25 s long-poll hold

    // TMDB's pictures: the TVs load them from tvlive (/api/tv/img), which keeps them; some
    // (LG webOS 4.7) cannot fetch image.tmdb.org themselves.
    var TMDB_IMAGE = /^https?:\/\/image\.tmdb\.org\/t\/p\/(w[0-9]+)\/([A-Za-z0-9_-]+\.(?:jpg|png))$/;

    function failure(code, detail) {
        var e = new Error(code + (detail ? ': ' + detail : ''));
        e.code = code;
        return e;
    }

    // create(baseURL, xhrFactory, storage)
    function create(baseURL, xhrFactory, storage) {
        var base = String(baseURL).replace(/\/+$/, '');

        // imageUrl(url): a TMDB picture's address on tvlive (the token in it: an <img>
        // cannot send a header); any other link as it is.
        function imageUrl(url) {
            var m = typeof url === 'string' ? TMDB_IMAGE.exec(url) : null;
            if (!m) {
                return url;
            }
            return base + '/api/tv/img/' + m[1] + '/' + m[2] + '?token=' + encodeURIComponent(storage.getItem(TOKEN_KEY) || '');
        }

        // localImages(v): v with every TMDB picture in it (at any depth) sent through tvlive.
        function localImages(v) {
            if (typeof v === 'string') {
                return imageUrl(v);
            }
            if (v && typeof v === 'object') {
                for (var k in v) {
                    if (Object.prototype.hasOwnProperty.call(v, k)) {
                        v[k] = localImages(v[k]);
                    }
                }
            }
            return v;
        }

        function request(method, path, body, auth, timeoutMs) {
            return new Promise(function (resolve, reject) {
                var xhr = xhrFactory();
                xhr.open(method, base + path);
                xhr.timeout = timeoutMs || TIMEOUT_MS;
                if (body !== undefined) {
                    xhr.setRequestHeader('Content-Type', 'application/json');
                }
                if (auth) {
                    xhr.setRequestHeader('Authorization', 'Bearer ' + storage.getItem(TOKEN_KEY));
                }
                xhr.onload = function () {
                    var data = null;
                    if (xhr.responseText) {
                        try {
                            data = JSON.parse(xhr.responseText);
                        } catch (e) {
                            reject(failure('server', 'invalid JSON (HTTP ' + xhr.status + ')'));
                            return;
                        }
                    }
                    resolve({ status: xhr.status, data: localImages(data) });
                };
                xhr.onerror = function () { reject(failure('network')); };
                xhr.ontimeout = function () { reject(failure('network', 'timeout')); };
                xhr.send(body === undefined ? null : JSON.stringify(body));
            });
        }

        // checked(r, what): r when the server answered 2xx; a revoked token is forgotten.
        function checked(r, what) {
            if (r.status === 401) {
                storage.removeItem(TOKEN_KEY);
                throw failure('unpaired');
            }
            if (r.status < 200 || r.status > 299) {
                throw failure('server', what + ' HTTP ' + r.status);
            }
            return r;
        }

        function getJSON(path, what, timeoutMs) {
            return request('GET', path, undefined, true, timeoutMs).then(function (r) { return checked(r, what).data; });
        }

        return {
            imageUrl: imageUrl,
            hasToken: function () { return !!storage.getItem(TOKEN_KEY); },

            // The web player: links this browser as a TV of the signed-in account (the
            // page's session, no code) and keeps its token.
            link: function (label) {
                return request('POST', '/watch/link', { label: label }).then(function (r) {
                    if (r.status !== 200 || !r.data || !r.data.token) {
                        throw failure('server', 'link HTTP ' + r.status);
                    }
                    storage.setItem(TOKEN_KEY, r.data.token);
                });
            },

            // Resolves {code, qr}: qr is a QR image (data URL) of the admin page that
            // approves this code, null when the server has no admin address.
            pair: function (label) {
                return request('POST', '/api/tv/pair', { label: label }).then(function (r) {
                    if (r.status !== 200 || !r.data || !r.data.code) {
                        throw failure('server', 'pair HTTP ' + r.status);
                    }
                    return { code: String(r.data.code), qr: r.data.approveQr || null };
                });
            },

            // Resolves null while pending, the token once approved.
            pollPair: function (code) {
                return request('GET', '/api/tv/pair/' + encodeURIComponent(code)).then(function (r) {
                    if (r.status === 202) {
                        return null;
                    }
                    if (r.status === 404) {
                        throw failure('expired');
                    }
                    if (r.status !== 200 || !r.data || !r.data.token) {
                        throw failure('server', 'poll HTTP ' + r.status);
                    }
                    storage.setItem(TOKEN_KEY, r.data.token);
                    return r.data.token;
                });
            },

            // Long-polls the server's channel list version; resolves with {version (a
            // string), notice} when it differs from `since`, the server's hold times out,
            // or another TV took this one's channel place (notice: {by, channelId, channel}).
            changes: function (since) {
                return request('GET', '/api/tv/changes?since=' + encodeURIComponent(since), undefined, true,
                    CHANGES_TIMEOUT_MS).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 || !r.data || !r.data.version) {
                        throw failure('server', 'changes HTTP ' + r.status);
                    }
                    return { version: String(r.data.version), notice: r.data.notice || null };
                });
            },

            // Tells the server what this TV is about to play (0: nothing). Resolves {ok}
            // or, when the playlist's limit of channels at once is used by other TVs,
            // {conflict: [{tv, channelId, channel}]}; force takes the place from them.
            // tune(channelId, force, copyId, preview): copyId, the quality playing when it is
            // not the account's pick (the TV fell back to it); preview, the channel plays
            // behind the home only while a place is free: {busy: true} when none is
            // (channelId 0 with preview: the preview ended).
            tune: function (channelId, force, copyId, preview) {
                var body = { channelId: channelId || 0, force: !!force };
                if (copyId) {
                    body.copyId = copyId;
                }
                if (preview) {
                    body.preview = true;
                }
                return request('POST', '/api/tv/tune', body, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status === 409 && r.data && r.data.conflict) {
                        return { conflict: r.data.conflict };
                    }
                    if (r.status === 409 && r.data && r.data.busy) {
                        return { busy: true };
                    }
                    if (r.status !== 200 && r.status !== 204) {
                        throw failure('server', 'tune HTTP ' + r.status);
                    }
                    return { ok: true };
                });
            },

            // What this TV reports about itself (app version, model, network) for the TVs page.
            device: function (d) {
                return request('POST', '/api/tv/device', d, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 && r.status !== 204) {
                        throw failure('server', 'device HTTP ' + r.status);
                    }
                });
            },

            // What the other TVs play: [{tv, channelId, channel}].
            watching: function () {
                return request('GET', '/api/tv/watching', undefined, true).then(function (r) {
                    if (r.status !== 200 || !r.data || typeof r.data.length !== 'number') {
                        throw failure('server', 'watching HTTP ' + r.status);
                    }
                    return r.data;
                });
            },

            // Every other TV, on or off: [{tv, online, playing, channelId, channel}] (what it
            // plays now, else what it played last; channelId 0 when nothing yet).
            others: function () {
                return request('GET', '/api/tv/others', undefined, true).then(function (r) {
                    if (r.status !== 200 || !r.data || typeof r.data.length !== 'number') {
                        throw failure('server', 'others HTTP ' + r.status);
                    }
                    return r.data;
                });
            },

            // The channels this TV played last, newest first: [id, ...].
            // recent(): what this TV played last, newest first: [{id}] for channels and
            // [{id, vod: 'movie' | 'series', name, logo, progress}] for the catalog.
            // vodSeason(seriesId, season): TMDB's episodes of a season ([{episode, name, overview,
            // still, runtime}]; [] when unknown).
            vodSeason: function (seriesId, season) {
                return getJSON('/api/tv/vod/season?id=' + encodeURIComponent(seriesId) + '&season=' + encodeURIComponent(season), 'season');
            },
            // appManifest(): the interface the server serves ({version, shell, files}).
            appManifest: function () {
                return getJSON('/api/tv/app/manifest', 'app');
            },
            // news(): what reached the playlists lately ({days, channels: [id], movies, series}).
            news: function () {
                return getJSON('/api/tv/news', 'news');
            },
            recent: function () {
                return request('GET', '/api/tv/recent?full=1', undefined, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 || !r.data || typeof r.data.length !== 'number') {
                        throw failure('server', 'recent HTTP ' + r.status);
                    }
                    return r.data;
                });
            },

            // What is on a channel now and next: [{start, stop (unix s), title, desc}].
            epg: function (id) {
                return request('GET', '/api/tv/epg?id=' + encodeURIComponent(id), undefined, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 || !r.data || !r.data.programmes) {
                        throw failure('server', 'epg HTTP ' + r.status);
                    }
                    return r.data.programmes;
                });
            },

            // Movies and series: the catalog of a kind ('movie' | 'series'), a series'
            // episodes, a title's details, how to play a file, where it stopped.
            vodCatalog: function (kind) {
                return getJSON('/api/tv/vod/catalog?kind=' + encodeURIComponent(kind), 'catalog', 60000);
            },
            // infoCounts(): what this TV has: {channels, radios, cameras, movies, series, episodes}.
            infoCounts: function () { return getJSON('/api/tv/info/counts', 'counts', 30000); },
            vodSeries: function (id) { return getJSON('/api/tv/vod/series/' + encodeURIComponent(id), 'series'); },
            // vodSearch(q): {movies, series} whose name has every word of q.
            vodSearch: function (q) { return getJSON('/api/tv/vod/search?q=' + encodeURIComponent(q), 'search', 20000); },
            vodDetails: function (kind, id) {
                return getJSON('/api/tv/vod/details?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id), 'details', 20000);
            },
            // vodSubtitles: the languages a movie or episode has subtitles in ({enabled,
            // langs}); vodSubtitle: one of them ({lang, release, cues: [{s, e, t}]}).
            vodSubtitles: function (kind, id) {
                return getJSON('/api/tv/vod/subtitles?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id), 'subtitles', 20000);
            },
            vodSubtitle: function (kind, id, lang) {
                return getJSON('/api/tv/vod/subtitle?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id) +
                    '&lang=' + encodeURIComponent(lang), 'subtitle', 60000);
            },
            vodPlay: function (kind, id) {
                return getJSON('/api/tv/vod/play?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id), 'play');
            },
            vodProgress: function (kind, id, position, duration) {
                return request('POST', '/api/tv/vod/progress', { kind: kind, id: id, position: position, duration: duration }, true)
                    .then(function (r) { checked(r, 'progress'); });
            },
            // vodStart(kind, id, position): how to play it, once this TV holds the place:
            // {mode: 'shared', mse, start, position, duration, joined} or {mode: 'direct',
            // url, proxy, position, duration}. vodSeek: move a shared one for every TV on it.
            vodStart: function (kind, id, position) {
                return request('POST', '/api/tv/vod/start', { kind: kind, id: id, position: Math.max(0, position || 0) }, true, 30000)
                    .then(function (r) { return checked(r, 'start').data; });
            },
            vodSeek: function (kind, id, position) {
                return request('POST', '/api/tv/vod/seek', { kind: kind, id: id, position: Math.max(0, position || 0) }, true, 30000)
                    .then(function (r) { return checked(r, 'seek').data; });
            },
            // tuneVod(kind, id, force): like tune, for a movie or an episode.
            tuneVod: function (kind, id, force) {
                return request('POST', '/api/tv/tune', { vod: { kind: kind, id: id }, force: !!force }, true).then(function (r) {
                    if (r.status === 409 && r.data && r.data.conflict) {
                        return { conflict: r.data.conflict };
                    }
                    checked(r, 'tune');
                    return { ok: true };
                });
            },

            // Picks which copy (quality) of a channel this TV's account plays; the
            // channel's own id goes back to its best copy.
            // vodCopies(id): a film's copies, best first ({copies: [{id, uhd, hdr, subtitled,
            // progress}], copy: the one that plays}); vodCopy(id, copyId): the account's pick.
            vodCopies: function (id) { return getJSON('/api/tv/vod/copies?id=' + encodeURIComponent(id), 'copies'); },
            vodCopy: function (id, copyId) {
                return request('POST', '/api/tv/vod/copy', { id: id, copyId: copyId }, true).then(function (r) {
                    checked(r, 'film copy');
                });
            },
            copy: function (channelId, copyId) {
                return request('POST', '/api/tv/copy', { channelId: channelId, copyId: copyId }, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 204 && r.status !== 200) {
                        throw failure('server', 'copy HTTP ' + r.status);
                    }
                });
            },

            // Stars (on) or unstars a channel for this TV's account.
            // vodFavorite(kind, id, on): stars or unstars a movie or series ('movie' | 'series');
            // vodFavorites(): the account's starred ones ({movies, series}, by name).
            vodFavorite: function (kind, id, on) {
                return request('POST', '/api/tv/vod/favorite', { kind: kind, id: id, favorite: !!on }, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 204 && r.status !== 200) {
                        throw failure('server', 'favorite HTTP ' + r.status);
                    }
                });
            },
            // trailerUrl(key): the server's MP4 of a YouTube trailer, for the TV's own player
            // (the token in the address: a player cannot send a header).
            trailerUrl: function (key) {
                return base + '/api/tv/trailer/' + encodeURIComponent(key) + '.mp4?token=' +
                    encodeURIComponent(storage.getItem(TOKEN_KEY) || '');
            },
            // trailerReady(key): resolves once the server has the trailer for the home's
            // background (fetched first when needed, one at a time: busy is an error).
            trailerReady: function (key) {
                return getJSON('/api/tv/trailer-ready/' + encodeURIComponent(key), 'trailer', 200000);
            },
            // vodArt(kind, ids): playlist titles' pictures for the home's cards ({"<id>": {poster,
            // card, screen}}; titles not looked up yet come on a later call).
            vodArt: function (kind, ids) {
                return getJSON('/api/tv/vod/art?kind=' + encodeURIComponent(kind) + '&ids=' + encodeURIComponent(ids.join(',')), 'art', 20000);
            },
            // frameUrl(id): a camera's frame for its card (the token in it: an <img> cannot send
            // a header).
            frameUrl: function (id) {
                return base + '/api/tv/frame/' + encodeURIComponent(id) + '.jpg?token=' + encodeURIComponent(storage.getItem(TOKEN_KEY) || '');
            },
            // epgNow(): what is on now on each channel the guide covers, and the next two
            // ({"<id>": {now: {title, start, stop, desc}, next: [{title, start, stop}]}}).
            epgNow: function () {
                return getJSON('/api/tv/epg/now', 'epg', 20000);
            },
            // trending(): Em alta ({groups: [{id, name, rows: [{kind, tmdbId, title, year,
            // poster, overview, play: {kind, id, locked} | null}]}]}).
            trending: function () {
                return getJSON('/api/tv/trending', 'trending', 20000);
            },
            // tmdbDetails(kind, id, title, year): a title by its TMDB id, as vodDetails
            // answers, plus play (the playlist's title, when it has it).
            tmdbDetails: function (kind, id, title, year) {
                return getJSON('/api/tv/tmdb/details?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id) +
                    '&title=' + encodeURIComponent(title || '') + '&year=' + encodeURIComponent(year || 0), 'details', 20000);
            },
            // tmdbSearch(q): the movies and series TMDB finds by name that the playlist does
            // not play here ({movies, series: [rows as trending's]}).
            tmdbSearch: function (q) {
                return getJSON('/api/tv/tmdb/search?q=' + encodeURIComponent(q), 'search', 20000);
            },
            // unlock(kind, id, pin): the admin PIN for a blocked title: {ok: true}, {wrong:
            // true, left} or {wait} (seconds before another try).
            unlock: function (kind, id, pin) {
                return request('POST', '/api/tv/unlock', { kind: kind, id: id, pin: pin }, true).then(function (r) {
                    if (r.status === 403) {
                        return { wrong: true, left: (r.data && r.data.left) || 0 };
                    }
                    if (r.status === 429) {
                        return { wait: (r.data && r.data.wait) || 0 };
                    }
                    checked(r, 'unlock');
                    return { ok: true };
                });
            },
            // collection(id): a film series by TMDB id ({name, overview, poster, films:
            // [{kind, title, year, poster, play}]}).
            collection: function (id) {
                return getJSON('/api/tv/collection?id=' + encodeURIComponent(id), 'collection', 20000);
            },
            // vodSkips(kind, id): where a movie's or episode's intro, recap and credits are
            // ({intro: {start, end} | null, recap, credits: start | null, source}; seconds).
            vodSkips: function (kind, id) {
                return getJSON('/api/tv/vod/skips?kind=' + encodeURIComponent(kind) + '&id=' + encodeURIComponent(id), 'skips', 30000);
            },
            // actors(): Atores, the actors of the casts kept so far ({actors: [{id, name,
            // photo, titles}]}; refused when TMDB is off).
            actors: function () {
                return getJSON('/api/tv/actors', 'actors', 20000);
            },
            // actorSearch(q): the actors TMDB finds by name, those in the playlist first
            // ({actors: [{id, name, photo, titles}]}).
            actorSearch: function (q) {
                return getJSON('/api/tv/actors/search?q=' + encodeURIComponent(q), 'actors', 20000);
            },
            // person(id): an actor's page by TMDB id ({name, photo, birthday, deathday, age,
            // place, bio, credits: [{kind, title, year, character, poster, play}]}).
            person: function (id) {
                return getJSON('/api/tv/person?id=' + encodeURIComponent(id), 'person', 20000);
            },
            vodFavorites: function () {
                return getJSON('/api/tv/vod/favorites', 'favorites');
            },
            favorite: function (id, on) {
                return request('POST', '/api/tv/favorite', { id: id, favorite: !!on }, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 204 && r.status !== 200) {
                        throw failure('server', 'favorite HTTP ' + r.status);
                    }
                });
            },

            // Sends a short plain-text report to the server log (the decoder probe).
            // log(text, level): a line for the server's Logs page (level: info, warn, error).
            log: function (text, level) {
                return new Promise(function (resolve, reject) {
                    var xhr = xhrFactory();
                    xhr.open('POST', base + '/api/tv/log' + (level ? '?level=' + encodeURIComponent(level) : ''));
                    xhr.timeout = TIMEOUT_MS;
                    xhr.setRequestHeader('Content-Type', 'text/plain');
                    xhr.setRequestHeader('Authorization', 'Bearer ' + storage.getItem(TOKEN_KEY));
                    xhr.onload = function () { resolve(xhr.status); };
                    xhr.onerror = function () { reject(failure('network')); };
                    xhr.ontimeout = function () { reject(failure('network', 'timeout')); };
                    xhr.send(String(text));
                });
            },

            // Server version and the admin pages' address with its QR code (a data: URL).
            info: function () {
                return request('GET', '/api/tv/info', undefined, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 || !r.data) {
                        throw failure('server', 'info HTTP ' + r.status);
                    }
                    return r.data;
                });
            },

            channels: function () {
                return request('GET', '/api/tv/channels', undefined, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status !== 200 || !r.data || typeof r.data.length !== 'number') {
                        throw failure('server', 'channels HTTP ' + r.status);
                    }
                    return r.data;
                });
            }
        };
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Api = { create: create };
})(typeof window !== 'undefined' ? window : this);
