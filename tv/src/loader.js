/* The installed app's loader (the "shell"): runs the TV interface the server serves (its
 * markup, styles and scripts, in this very page, so Samsung's player and keys keep working),
 * else the copy packaged inside the app (app.html): not paired yet, no answer, an interface
 * needing a newer loader, a file failing or no start within 20 s. Kept small: a change here
 * needs a new install on every TV. ES5. */
(function (root) {
    'use strict';

    var SHELL = 1;            // the loader version an interface may require (server: appShell)
    var MANIFEST_MS = 5000;   // the manifest and the markup must answer within this
    var START_MS = 20000;     // the server's interface must start (TvLiveStarted) within this
    var TOKEN_KEY = 'tvlive.token';

    // run(deps): deps = {root, doc, server, token, xhr(method, url, headers, ms) → Promise
    // <{status, text}>, setTimeout, clearTimeout, go(url)}.
    function run(deps) {
        var gone = false;
        function packaged() {
            if (!gone) {
                gone = true;
                deps.go('app.html');
            }
        }
        if (!deps.token) {
            packaged(); // pairing does not change: the packaged interface pairs
            return;
        }
        var auth = { Authorization: 'Bearer ' + deps.token };
        var base = deps.server + '/api/tv/app/';
        var manifest = null;
        deps.xhr('GET', base + 'manifest', auth, MANIFEST_MS).then(function (r) {
            manifest = r && r.status === 200 ? JSON.parse(r.text) : null;
            if (!manifest || !manifest.version || !manifest.files || !(manifest.shell <= SHELL)) {
                throw new Error('no interface for this loader');
            }
            base += encodeURIComponent(manifest.version) + '/';
            return deps.xhr('GET', base + 'body.html', auth, MANIFEST_MS);
        }).then(function (r) {
            if (!r || r.status !== 200) {
                throw new Error('no markup');
            }
            start(r.text);
        }).then(null, packaged);

        function start(markup) {
            var q = '?token=' + encodeURIComponent(deps.token);
            var tv = deps.root.TvLive = deps.root.TvLive || {};
            tv.Running = { version: manifest.version, remote: true };
            var timer = deps.setTimeout(packaged, START_MS);
            deps.root.TvLiveStarted = function () { deps.clearTimeout(timer); };
            deps.doc.body.innerHTML = markup; // the server's own page markup (trusted, versioned)
            var css = manifest.files.css || [];
            for (var i = 0; i < css.length; i++) {
                var link = deps.doc.createElement('link');
                link.rel = 'stylesheet';
                link.href = base + css[i] + q;
                deps.doc.head.appendChild(link);
            }
            var js = manifest.files.js || [];
            (function next(n) {
                if (n >= js.length || gone) {
                    return;
                }
                var s = deps.doc.createElement('script');
                s.src = base + js[n] + q;
                s.onload = function () { next(n + 1); };
                s.onerror = packaged;
                deps.doc.body.appendChild(s);
            })(0);
        }
    }

    // xhr: a request with headers and a timeout, as a promise of {status, text}.
    function xhr(method, url, headers, ms) {
        return new Promise(function (resolve, reject) {
            var x = new root.XMLHttpRequest();
            x.open(method, url, true);
            for (var k in headers) {
                if (headers.hasOwnProperty(k)) {
                    x.setRequestHeader(k, headers[k]);
                }
            }
            x.timeout = ms;
            x.onload = function () { resolve({ status: x.status, text: x.responseText }); };
            x.onerror = x.ontimeout = function () { reject(new Error('no answer')); };
            x.send();
        });
    }

    root.TvLive = root.TvLive || {};
    root.TvLive.Loader = { run: run, SHELL: SHELL };

    // On the TV (the loader page): run at once. Tests load this file without a page.
    if (root.document && root.document.body && root.location) {
        var token = null;
        try { token = root.localStorage.getItem(TOKEN_KEY); } catch (e) { token = null; }
        var cfg = root.TvLive.Config || {};
        root.TvLive.Running = { version: cfg.version || '', remote: false };
        run({
            root: root, doc: root.document, server: (cfg.server || '').replace(/\/+$/, ''), token: token, xhr: xhr,
            setTimeout: function (fn, ms) { return root.setTimeout(fn, ms); },
            clearTimeout: function (id) { root.clearTimeout(id); },
            go: function (url) { root.location.replace(url); }
        });
    }
})(typeof window !== 'undefined' ? window : this);
