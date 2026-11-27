/* Build settings, written by scripts/package-wgt.sh from TVLIVE_SERVER. ES5.
 * server: the tvlive server the TV talks to, e.g. "http://192.168.1.10:8080". */
(function (root) {
    'use strict';
    root.TvLive = root.TvLive || {};
    root.TvLive.Config = { server: '' };
})(typeof window !== 'undefined' ? window : this);
