'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('server/web/admin-core.js', 'utf8');
const sandbox = { window: {} };
vm.runInNewContext(source, sandbox, { filename: 'admin-core.js' });

assert.equal(typeof sandbox.window.S5MAdminCore.createCore, 'function',
  'admin core must expose an explicit factory');
const core = sandbox.window.S5MAdminCore.createCore();

assert.equal(core.normalizeMihomoVersion('  VvV1.19.3  '), '1.19.3');
assert.equal(core.normalizeMihomoVersion('1.19.3'), '1.19.3');
assert.equal(core.normalizeMihomoVersion(null), '');

assert.equal(core.fmtBytes(0), '0 B');
assert.equal(core.fmtBytes(1023), '1023 B');
assert.equal(core.fmtBytes(1024), '1.00 KB');
assert.equal(core.fmtBytes(1024 * 1024), '1.00 MB');
assert.equal(core.fmtBytes(1024 ** 3), '1.00 GB');
assert.equal(core.fmtBytes(1024 ** 4), '1.00 TB');
assert.equal(core.fmtBytes(-5), '-5 B');
assert.equal(core.fmtBytes(Number.NaN), '0 B');

assert.equal(core.fmtSpeed(0), '0 B/s');
assert.equal(core.fmtSpeed(-5), '0 B/s');
assert.equal(core.fmtSpeed(1023), '1023 B/s');
assert.equal(core.fmtSpeed(1024), '1.00 KB/s');
assert.equal(core.fmtSpeed(1024 ** 2), '1.00 MB/s');
assert.equal(core.fmtSpeed(1024 ** 3), '1.00 GB/s');
assert.equal(core.fmtSpeed(Number.NaN), '0 B/s');

const counts = core.buildMachineProxyCounts([
  { machine_codes: ['A', 'A', ' B ', '', null, '__proto__', 'constructor'] },
  { machine_codes: ['A', 'B', 'C'] },
  { machine_codes: 'not-an-array' },
  null
]);
assert.equal(counts.A, 2, 'one device is counted once per proxy, then across proxies');
assert.equal(counts.B, 2, 'machine codes are trimmed before counting');
assert.equal(counts.C, 1);
assert.equal(counts.__proto__, 1, 'special object property names remain safe keys');
assert.equal(counts.constructor, 1, 'constructor remains a normal count key');
assert.equal(Object.getPrototypeOf(counts), null, 'the count map must remain prototype-free');

console.log('PASS admin core pure helper tests');
