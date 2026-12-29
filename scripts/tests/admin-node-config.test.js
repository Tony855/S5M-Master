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
const nodeConfigModule = sandbox.window.S5MAdminNodeConfig.createNodeConfig({
  ref,
  watch: (source, callback) => watchers.push(callback),
  sendBrowserWSControl: payload => { const item = deferred(); requests.push({ payload, ...item }); return item.promise; },
  showMsg: (...args) => messages.push(args),
  yamlHelpers,
  consoleRef: { error() {} }
});
(async () => {
  nodeConfigModule.selectedConfigNode.value = 'node-A';
  const oldLoad = nodeConfigModule.loadNodeConfig();
  nodeConfigModule.selectedConfigNode.value = 'node-B';
  const newLoad = nodeConfigModule.loadNodeConfig();
  assert.equal(requests[0].payload.machine_code, 'node-A');
  assert.equal(requests[1].payload.machine_code, 'node-B');
  requests[0].resolve({ data: { config_yaml: 'old: true', candidate_sha256: 'a'.repeat(64) } });
  await oldLoad;
  assert.equal(nodeConfigModule.configYaml.value, '', 'a stale node response must not overwrite the newly selected node');
  requests[1].resolve({ data: { config_yaml: 'ipv6: true\ntun:\n  enable: false\ndns:\n  enable: false\n  fake-ip-range6: fdfe:dcba:9876::1/64', candidate_sha256: 'b'.repeat(64) } });
  await newLoad;
  assert.match(nodeConfigModule.configYaml.value, /fake-ip-range6/);
  assert.equal(nodeConfigModule.savedConfigYaml.value, nodeConfigModule.configYaml.value);
  assert.equal(nodeConfigModule.configLoading.value, false);

  nodeConfigModule.configIpv6Enabled.value = false;
  nodeConfigModule.configTunEnabled.value = true;
  nodeConfigModule.configDnsEnabled.value = true;
  nodeConfigModule.applyConfigQuickSettings();
  assert.match(nodeConfigModule.configYaml.value, /^ipv6: false/m);
  assert.match(nodeConfigModule.configYaml.value, /tun:\n  enable: true/);
  assert.match(nodeConfigModule.configYaml.value, /dns:\n  ipv6: false\n  enable: true/);
  assert.doesNotMatch(nodeConfigModule.configYaml.value, /fake-ip-range6/,
    'disabling IPv6 must remove the DNS fake-ip-range6 child');
  assert.ok(messages.some(x => x[0].includes('快捷设置已更新 YAML')));

  nodeConfigModule.selectedConfigNode.value = 'node-B';
  nodeConfigModule.configYaml.value = 'mixed-port: 7890\n';
  nodeConfigModule.candidateConfigSHA256.value = 'c'.repeat(64);
  const save = nodeConfigModule.saveNodeConfig();
  assert.equal(requests[2].payload.type, 'node.config.save');
  requests[2].resolve({ ok: false, status: 409, data: { error: 'stale candidate' } });
  await save;
  assert.equal(nodeConfigModule.savedConfigYaml.value, '');
  assert.equal(nodeConfigModule.candidateConfigSHA256.value, '',
    'a 409 stale candidate must clear saved state and candidate digest');

  const requestCount = requests.length;
  nodeConfigModule.configYaml.value = 'draft: changed';
  nodeConfigModule.savedConfigYaml.value = 'draft: old';
  await nodeConfigModule.applyNodeConfig();
  assert.equal(requests.length, requestCount,
    'Apply must be blocked while editor YAML differs from the saved YAML');

  nodeConfigModule.configYaml.value = 'mixed-port: 7890\n';
  nodeConfigModule.savedConfigYaml.value = nodeConfigModule.configYaml.value;
  const apply = nodeConfigModule.applyNodeConfig();
  assert.equal(requests[3].payload.type, 'node.config.apply');
  requests[3].resolve({ ok: true, data: { ok: true, generation: 7, sha256: 'd'.repeat(64) } });
  await apply;
  assert.ok(messages.some(x => x[0].includes('已创建 Apply 快照')));

  const retry = nodeConfigModule.retryNodeConfigSync();
  assert.equal(nodeConfigModule.retryingNodeConfigSync.value, true);
  assert.equal(requests[4].payload.type, 'nodes.config-sync.retry');
  requests[4].resolve({ ok: true, data: { ok: true, message: 'retry accepted' } });
  await retry;
  assert.equal(nodeConfigModule.retryingNodeConfigSync.value, false);
  assert.ok(messages.some(x => x[0] === 'retry accepted'));
  console.log('PASS node config page module regression tests');
})().catch(error => { console.error(error); process.exitCode = 1; });
