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


const storageValues = new Map();
const storageCore = sandbox.window.S5MAdminCore.createCore({
  windowRef: { localStorage: {
    getItem: key => storageValues.has(key) ? storageValues.get(key) : null,
    setItem: (key, value) => storageValues.set(key, value),
    removeItem: key => storageValues.delete(key)
  } }
});
assert.equal(storageCore.safeStorage.get('missing'), '');
assert.equal(storageCore.safeStorage.set('persisted', 42), true);
assert.equal(storageCore.safeStorage.get('persisted'), '42');
storageCore.safeStorage.remove('persisted');
assert.equal(storageCore.safeStorage.get('persisted'), '');

const blockedWindow = {};
Object.defineProperty(blockedWindow, 'localStorage', { get() { throw new Error('storage blocked'); } });
const blockedCore = sandbox.window.S5MAdminCore.createCore({ windowRef: blockedWindow });
assert.equal(blockedCore.safeStorage.get('token'), '');
assert.equal(blockedCore.safeStorage.set('token', 'secret'), false);
assert.doesNotThrow(() => blockedCore.safeStorage.remove('token'));

(async () => {
  const requests = [];
  let unauthorizedCalls = 0;
  const apiClient = core.createApiClient({
    getToken: () => 'test-token',
    onUnauthorized: () => { unauthorizedCalls++; },
    fetchImpl: async (path, options) => {
      requests.push({ path, options });
      return { status: 200, ok: true };
    }
  });
  const requestOptions = { headers: { 'Content-Type': 'application/json' } };
  const response = await apiClient.api('/api/v1/protected', requestOptions);
  assert.equal(response.status, 200, 'successful API responses must be returned unchanged');
  assert.equal(requests[0].options.headers.Authorization, 'Bearer test-token');
  assert.equal(requests[0].options.headers['Content-Type'], 'application/json');
  assert.equal(requestOptions.headers.Authorization, 'Bearer test-token',
    'the existing API helper mutates opts.headers in place');
  assert.equal(apiClient.authHeaders({ Authorization: 'Custom' }).Authorization, 'Custom',
    'explicit caller authorization must retain the existing override order');

  const unauthorizedClient = core.createApiClient({
    getToken: () => 'expired-token',
    onUnauthorized: () => { unauthorizedCalls++; },
    fetchImpl: async () => ({ status: 401 })
  });
  await assert.rejects(unauthorizedClient.api('/api/v1/protected'), /登录已失效/);
  assert.equal(unauthorizedCalls, 1, 'HTTP 401 must invoke the root logout callback');

  const failingClient = core.createApiClient({
    getToken: () => 'test-token',
    onUnauthorized() {},
    fetchImpl: async () => { throw new Error('network failure'); }
  });
  await assert.rejects(failingClient.api('/api/v1/protected'), /network failure/,
    'fetch rejection must propagate to the original caller');
  console.log('PASS admin core pure helper, storage and API client tests');
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});

