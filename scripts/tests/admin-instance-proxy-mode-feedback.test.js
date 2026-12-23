'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const app = fs.readFileSync('server/web/app.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const loader = app.match(/const loadMachineProxyModes = async \(items\) => \{[\s\S]*?\n    \};/);
assert.ok(loader, 'machine proxy mode loader must exist');
assert.match(loader[0], /machineProxyModeLoadErrors\[code\] = message/,
  'failed mode loads must be represented per machine');
assert.match(loader[0], /machineProxyModeLoading\[code\] = false/,
  'per-machine loading state must always be cleared');
assert.match(loader[0], /!data \|\| typeof data !== 'object' \|\| Array\.isArray\(data\)/,
  'invalid response shapes must not silently look like successful defaults');
assert.match(html, /读取代理模式失败：\{\{ machineProxyModeLoadErrors\[item\.code\] \}\}/,
  'the instance card must show the mode load error');
assert.match(html, /@click="loadMachineProxyModes\(\[\{ code: item\.code \}\]\)"/,
  'the instance card must provide a retry action');
assert.match(html, /:disabled="Boolean\(machineProxyModeLoadErrors\[item\.code\]\)"/,
  'saving a guessed default mode must be blocked while loading failed');

console.log('PASS admin instance proxy-mode feedback regression tests');
