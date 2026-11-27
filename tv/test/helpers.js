// Loads the app's classic ES5 scripts into a vm context with a fake `window`,
// the same way the TV loads them, and returns that window.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const SRC = path.resolve(__dirname, '..', 'src');

function load(files, extra) {
    const window = Object.assign({}, extra || {});
    const context = vm.createContext(Object.assign({ window, console, Promise, Date, Math, JSON, String, Number, parseInt, isNaN, Error, setTimeout, clearTimeout }, extra || {}));
    for (const f of files) {
        vm.runInContext(fs.readFileSync(path.join(SRC, f), 'utf8'), context, { filename: f });
    }
    return window;
}

// Objects from the vm realm have their own prototypes; compare plain copies.
const plain = (v) => JSON.parse(JSON.stringify(v));

function memoryStorage(initial) {
    const data = Object.assign({}, initial || {});
    return {
        data,
        getItem: (k) => (Object.prototype.hasOwnProperty.call(data, k) ? data[k] : null),
        setItem: (k, v) => { data[k] = String(v); },
        removeItem: (k) => { delete data[k]; }
    };
}

module.exports = { load, plain, memoryStorage };
