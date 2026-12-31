'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const moduleSource = fs.readFileSync('server/web/admin-proxies.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const sandbox = { window: {} };
vm.runInNewContext(moduleSource, sandbox, { filename: 'admin-proxies.js' });
assert.equal(typeof sandbox.window.S5MAdminProxies.createProxies, 'function');
const deferred = () => { let resolve, reject; const promise = new Promise((res, rej) => { resolve = res; reject = rej; }); return { promise, resolve, reject }; };
const flushMicrotasks = async () => { for (let i = 0; i < 8; i++) await new Promise(resolve => setImmediate(resolve)); };
const requests = [], messages = [], tableCalls = [], watchers = [];
const ref = value => ({ value });
const computed = getter => Object.defineProperty({}, 'value', { get: getter });
const proxyModule = sandbox.window.S5MAdminProxies.createProxies({
  ref, reactive: value => value, computed,
  watch: (source, callback) => watchers.push(callback),
  nextTick: callback => callback(),
  api: async path => ({ ok: true, status: 200, json: async () => ({ message: path }) }),
  sendBrowserWSControl: () => { const request = deferred(); requests.push(request); return request.promise; },
  showMsg: (...args) => messages.push(args),
  parseErr: async response => 'HTTP ' + response.status,
  ElementPlus: { ElMessageBox: { confirm: async () => true } },
  windowRef: { confirm: () => true, FileReader: class {}, S5MAdminProxyImport: { parseJSON: () => ({ links: [], format: 'generic' }) }, console: { warn() {} } },
  agentEntries: ref([{ code: 'A', authorized: true }, { code: 'B', authorized: false }, { code: 'C', authorized: true }]),
  isCompactViewport: ref(false), consoleRef: { warn() {} }
});
(async () => {
  assert.deepEqual(Array.from(proxyModule.availableMachineCodes.value), ['A', 'C']);
  proxyModule.selectedProxyIds.value = [1, 99];
  proxyModule.activeGroup.value = 'A';
  proxyModule.activeServer.value = '198.51.100.10';
  const first = proxyModule.loadProxies();
  await proxyModule.loadProxies();
  assert.equal(requests.length, 1, 'overlapping proxy refreshes must coalesce');
  requests[0].resolve({ data: [
    { id: 1, name: 'A-1', server: '198.51.100.10', port: 1080, machine_codes: ['A'] },
    { id: 2, name: 'B-1', server: '198.51.100.20', port: 1081, machine_codes: ['B'] }
  ] });
  await first;
  await flushMicrotasks();
  assert.equal(requests.length, 2, 'a queued refresh must run once after the active request');
  assert.deepEqual(Array.from(proxyModule.selectedProxyIds.value), [1]);
  assert.equal(proxyModule.activeGroup.value, 'A');
  assert.equal(proxyModule.activeServer.value, '198.51.100.10');
  assert.deepEqual(Array.from(proxyModule.filteredProxies.value.map(row => row.id)), [1], 'device and server filters must combine');
  assert.equal(proxyModule.proxyServerGroups.value.length, 1);
  assert.equal(proxyModule.proxyServerGroups.value[0].serverLabel, '198.51.100.10');
  assert.deepEqual(Array.from(proxyModule.proxyServerOptions.value), ['198.51.100.10', '198.51.100.20']);
  requests[1].resolve({ data: [{ id: 2, server: '198.51.100.20', port: 1081, machine_codes: ['B'] }] });
  await flushMicrotasks();
  assert.equal(proxyModule.activeGroup.value, 'ALL');
  assert.equal(proxyModule.activeServer.value, 'ALL', 'removed server filters must reset to ALL');
  proxyModule.activeServer.value = '198.51.100.20';
  assert.deepEqual(Array.from(proxyModule.filteredProxies.value.map(row => row.id)), [2]);
  proxyModule.activeServer.value = 'ALL';
  const beforeInvalid = proxyModule.proxies.value;
  const invalid = proxyModule.loadProxies();
  requests[2].resolve({ data: { malformed: true } });
  await invalid;
  assert.match(proxyModule.proxyLoadError.value, /代理列表格式无效/);
  assert.equal(proxyModule.proxies.value, beforeInvalid, 'malformed data must preserve the last usable snapshot');
  assert.equal(proxyModule.loadingProxies.value, false);
  const table = { clearSelection() { tableCalls.push('clear'); }, toggleRowSelection(row, selected) { tableCalls.push([row.id, selected]); } };
  proxyModule.proxyTableRef.value = table;
  proxyModule.selectedProxyIds.value = [2];
  watchers[0](false);
  assert.deepEqual(tableCalls, ['clear', [2, true]]);
  proxyModule.toggleMobileProxySelection(3, true);
  assert.deepEqual(Array.from(proxyModule.selectedProxyIds.value), [2, 3]);
  proxyModule.selectedProxyIds.value = [];
  proxyModule.toggleSelectAllFilteredProxies();
  assert.deepEqual(Array.from(proxyModule.selectedProxyIds.value), [2]);
  console.log('PASS proxy management domain regression tests');
})().catch(error => { console.error(error); process.exitCode = 1; });
assert.match(moduleSource, /if \(loadingProxies\.value\) \{[\s\S]*proxyReloadQueued = true/);
assert.match(moduleSource, /if \(proxyReloadQueued\) \{[\s\S]*proxyReloadQueued = false[\s\S]*loadProxies\(\)/);
assert.match(moduleSource, /if \(!Array\.isArray\(result\.data\)\) throw new Error\('服务器返回的代理列表格式无效'\)/);
assert.match(moduleSource, /if \(proxyLoadError\.value\) return showMsg\('代理列表读取失败，请先重新加载并确认当前数据。', 'warning'\)/);
assert.match(html, /:disabled="!bulkMachineCodes\.length \|\| Boolean\(proxyLoadError\)"/);
assert.match(html, /@click="bulkDeleteProxies" :disabled="Boolean\(proxyLoadError\)"/);
assert.match(html, /@click="openEditProxy\(scope\.row\)" :disabled="Boolean\(proxyLoadError\)"/);
assert.match(html, /@click="deleteProxy\(scope\.row\)" :disabled="Boolean\(proxyLoadError\)"/);
assert.match(html, /@click="openEditProxy\(item\)" :disabled="Boolean\(proxyLoadError\)"/);
assert.match(html, /@click="deleteProxy\(item\)" :disabled="Boolean\(proxyLoadError\)"/);
assert.match(html, /placeholder="选择一个或多个已授权 Agent；留空表示不授权"/);
assert.doesNotMatch(html, /已注册 Agent/);

assert.match(moduleSource, /const proxyServerGroups = computed/);
assert.match(moduleSource, /const proxyDeviceCodes = computed/);
assert.match(html, /id="proxy-device-filter"/);
assert.match(html, /id="proxy-server-filter"/);
assert.match(html, /class="proxy-server-group-details"/);
assert.match(html, /<details open class="proxy-server-group-details">/);
assert.doesNotMatch(html, /<!-- 机器码分组选项卡 -->/);
