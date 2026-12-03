/* tvlive server client: pairing and the channel list. ES5 + Promise. */
(function (root) {
    'use strict';

    var TOKEN_KEY = 'tvlive.token';
    var TIMEOUT_MS = 15000;
    var CHANGES_TIMEOUT_MS = 40000; // above the server's 25 s long-poll hold

    function failure(code, detail) {
        var e = new Error(code + (detail ? ': ' + detail : ''));
        e.code = code;
        return e;
    }

    // create(baseURL, xhrFactory, storage)
    function create(baseURL, xhrFactory, storage) {
        var base = String(baseURL).replace(/\/+$/, '');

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
                    resolve({ status: xhr.status, data: data });
                };
                xhr.onerror = function () { reject(failure('network')); };
                xhr.ontimeout = function () { reject(failure('network', 'timeout')); };
                xhr.send(body === undefined ? null : JSON.stringify(body));
            });
        }

        return {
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
            tune: function (channelId, force) {
                return request('POST', '/api/tv/tune', { channelId: channelId || 0, force: !!force }, true).then(function (r) {
                    if (r.status === 401) {
                        storage.removeItem(TOKEN_KEY);
                        throw failure('unpaired');
                    }
                    if (r.status === 409 && r.data && r.data.conflict) {
                        return { conflict: r.data.conflict };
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
            recent: function () {
                return request('GET', '/api/tv/recent', undefined, true).then(function (r) {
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

            // Stars (on) or unstars a channel for this TV's account.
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
