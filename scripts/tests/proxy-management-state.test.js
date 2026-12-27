'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const app = fs.readFileSync('server/web/app.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const loader = app.match(/const loadProxies = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(loader, 'proxy list loader must exist');
assert.match(app, /let proxyReloadQueued = false;/,
  'proxy refresh queue state must be initialized');
assert.match(loader[0], /if \(loadingProxies\.value\) \{\s*proxyReloadQueued = true;\s*return;\s*\}/,
  'overlapping proxy list requests must be coalesced');
assert.match(loader[0], /if \(proxyReloadQueued\) \{\s*proxyReloadQueued = false;\s*Promise\.resolve\(\)\.then\(\(\) => loadProxies\(\)\);\s*\}/,
  'a refresh requested during an active load must run once after it completes');
assert.match(loader[0], /if \(!Array\.isArray\(result\.data\)\) throw new Error\('服务器返回的代理列表格式无效'\)/,
  'malformed proxy list responses must be treated as load failures');
assert.match(loader[0], /selectedProxyIds\.value = selectedProxyIds\.value\.filter\(id => availableProxyIds\.has\(Number\(id\)\)\)/,
  'successful refresh must discard selections for deleted proxies');
assert.match(loader[0], /syncDesktopProxySelection\(\)/,
  'successful refresh must synchronize desktop selection state');
assert.doesNotMatch(loader[0], /proxies\.value = Array\.isArray\(result\.data\) \? result\.data : \[\]/,
  'invalid response shapes must not silently appear as an empty proxy list');
assert.match(app, /if \(proxyLoadError\.value\) return showMsg\('代理列表读取失败，请先重新加载并确认当前数据。', 'warning'\)/,
  'bulk operations must be blocked while proxy list state is uncertain');
assert.match(html, /:disabled="!bulkMachineCodes\.length \|\| Boolean\(proxyLoadError\)"/,
  'bulk authorization button must be disabled on list load failure');
assert.match(html, /@click="bulkDeleteProxies" :disabled="Boolean\(proxyLoadError\)"/,
  'bulk deletion button must be disabled on list load failure');

assert.match(html, /@click="openEditProxy\(scope\.row\)" :disabled="Boolean\(proxyLoadError\)"/,
  'desktop edit action must be disabled while proxy data is stale');
assert.match(html, /@click="deleteProxy\(scope\.row\)" :disabled="Boolean\(proxyLoadError\)"/,
  'desktop delete action must be disabled while proxy data is stale');
assert.match(html, /@click="openEditProxy\(item\)" :disabled="Boolean\(proxyLoadError\)"/,
  'mobile edit action must be disabled while proxy data is stale');
assert.match(html, /@click="deleteProxy\(item\)" :disabled="Boolean\(proxyLoadError\)"/,
  'mobile delete action must be disabled while proxy data is stale');

console.log('PASS proxy management state regression tests');

assert.match(app, /const availableMachineCodes = computed\(\(\) => Array\.from\(new Set\([\s\S]*?agentEntries\.value\.filter\(agent => agent\.authorized === true\)/,
  'proxy authorization selector must include only authorized Agent devices');
assert.match(html, /placeholder="选择一个或多个已授权 Agent；留空表示不授权"/,
  'proxy authorization selector must describe the authorization state, not registration state');
assert.doesNotMatch(html, /已注册 Agent/,
  'proxy authorization UI must not expose a separate registration label');
