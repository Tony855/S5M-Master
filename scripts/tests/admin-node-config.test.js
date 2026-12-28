'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const yamlSandbox = { window: {} };
vm.runInNewContext(fs.readFileSync('server/web/admin-config.js', 'utf8'), yamlSandbox, { filename: 'admin-config.js' });
const yamlHelpers = yamlSandbox.window.S5MAdminConfig.createConfig();
const sandbox = { window: {} };
vm.runInNewContext(fs.readFileSync('server/web/admin-node-config.js', 'utf8'), sandbox, { filename: 'admin-node-config.js' });
assert.equal(typeof sandbox.window.S5MAdminNodeConfig.createNodeConfig, 'function');
const requests = [], messages = [], watchers = [];
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r; }); return { resolve, promise }; };
const ref = value => ({ value });
const module = sandbox.window.S5MAdminNodeConfig.createNodeConfig({
  ref,
  watch: (source, callback) => watchers.push(callback),
  sendBrowserWSControl: payload => { const item = deferred(); requests.push({ payload, ...item }); return item.promise; },
  showMsg: (...args) => messages.push(args),
  yamlHelpers,
  consoleRef: { error() {} }
});
(async () => {
  module.selectedConfigNode.value = 'node-A';
  const oldLoad = module.loadNodeConfig();
  module.selectedConfigNode.value = 'node-B';
  const newLoad = module.loadNodeConfig();
  assert.equal(requests[0].payload.machine_code, 'node-A');
  assert.equal(requests[1].payload.machine_code, 'node-B');
  requests[0].resolve({ data: { config_yaml: 'old: true', candidate_sha256: 'a'.repeat(64) } });
  await oldLoad;
  assert.equal(module.configYaml.value, '', 'a stale node response must not overwrite the newly selected node');
  requests[1].resolve({ data: { config_yaml: 'ipv6: true\ntun:\n  enable: false\ndns:\n  enable: false\n  fake-ip-range6: fdfe:dcba:9876::1/64', candidate_sha256: 'b'.repeat(64) } });
  await newLoad;
  assert.match(module.configYaml.value, /fake-ip-range6/);
  assert.equal(module.savedConfigYaml.value, module.configYaml.value);
  assert.equal(module.configLoading.value, false);

  module.configIpv6Enabled.value = false;
  module.configTunEnabled.value = true;
  module.configDnsEnabled.value = true;
  module.applyConfigQuickSettings();
  assert.match(module.configYaml.value, /^ipv6: false/m);
  assert.match(module.configYaml.value, /tun:\n  enable: true/);
  assert.match(module.configYaml.value, /dns:\n  ipv6: false\n  enable: true/);
  assert.doesNotMatch(module.configYaml.value, /fake-ip-range6/,
    'disabling IPv6 must remove the DNS fake-ip-range6 child');
  assert.ok(messages.some(x => x[0].includes('快捷设置已更新 YAML')));

  module.selectedConfigNode.value = 'node-B';
  module.configYaml.value = 'mixed-port: 7890\n';
  module.candidateConfigSHA256.value = 'c'.repeat(64);
  const save = module.saveNodeConfig();
  assert.equal(requests[2].payload.type, 'node.config.save');
  requests[2].resolve({ ok: false, status: 409, data: { error: 'stale candidate' } });
  await save;
  assert.equal(module.savedConfigYaml.value, '');
  assert.equal(module.candidateConfigSHA256.value, '',
    'a 409 stale candidate must clear saved state and candidate digest');

  const requestCount = requests.length;
  module.configYaml.value = 'draft: changed';
  module.savedConfigYaml.value = 'draft: old';
  await module.applyNodeConfig();
  assert.equal(requests.length, requestCount,
    'Apply must be blocked while editor YAML differs from the saved YAML');

  module.configYaml.value = 'mixed-port: 7890\n';
  module.savedConfigYaml.value = module.configYaml.value;
  const apply = module.applyNodeConfig();
  assert.equal(requests[3].payload.type, 'node.config.apply');
  requests[3].resolve({ ok: true, data: { ok: true, generation: 7, sha256: 'd'.repeat(64) } });
  await apply;
  assert.ok(messages.some(x => x[0].includes('已创建 Apply 快照')));

  const retry = module.retryNodeConfigSync();
  assert.equal(module.retryingNodeConfigSync.value, true);
  assert.equal(requests[4].payload.type, 'nodes.config-sync.retry');
  requests[4].resolve({ ok: true, data: { ok: true, message: 'retry accepted' } });
  await retry;
  assert.equal(module.retryingNodeConfigSync.value, false);
  assert.ok(messages.some(x => x[0] === 'retry accepted'));
  console.log('PASS node config page module regression tests');
})().catch(error => { console.error(error); process.exitCode = 1; });
