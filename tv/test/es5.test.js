'use strict';
// Global constraint: TV sources stay ES5 (+ Promise) for Tizen 2.3+ engines.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const SRC = path.resolve(__dirname, '..', 'src');
const FORBIDDEN = [
    [/=>/, 'arrow function'],
    [/\b(let|const)\s/, 'let/const'],
    [/\bclass\s+\w/, 'class'],
    [/`/, 'template literal'],
    [/\basync\s+function|\bawait\s/, 'async/await'],
    [/\?\.|\?\?/, 'optional chaining / nullish']
];

test('src/*.js contains no ES2015+ syntax', () => {
    for (const f of fs.readdirSync(SRC).filter((n) => n.endsWith('.js'))) {
        const code = fs.readFileSync(path.join(SRC, f), 'utf8').replace(/\/\*[\s\S]*?\*\/|\/\/.*$/gm, '');
        for (const [re, what] of FORBIDDEN) {
            assert.ok(!re.test(code), `${f} uses ${what}`);
        }
    }
});
