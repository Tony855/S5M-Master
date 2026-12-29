'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const sandbox = { window: {} };
vm.runInNewContext(fs.readFileSync('server/web/admin-agents.js', 'utf8'), sandbox, { filename: 'admin-agents.js' });
vm.runInNewContext(fs.readFileSync('server/web/admin-templates.js', 'utf8'), sandbox, { filename: 'admin-templates.js' });
assert.equal(typeof sandbox.window.S5MAdminAgents.createAgents, 'function');
assert.equal(typeof sandbox.window.S5MAdminTemplates.createTemplates, 'function');

const deferred = () => {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
};
const response = data => ({ ok: true, status: 200, json: async () => data });
const flushMicrotasks = async () => {
  for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve));
};
const ref = value => ({ value });
const computed = getter => Object.defineProperty({}, 'value', { get: getter });

(async () => {
  {
    const requests = [];
    const api = () => {
      const request = deferred();
      requests.push(request);
      return request.promise;
    };
    const windowRef = { console: { warn() {}, error() {} }, location: { href: 'https://master.example/' } };
    const agents = sandbox.window.S5MAdminAgents.createAgents({
      ref, reactive: value => value, computed, watch() {},
      api, sendBrowserWSControl: async () => ({ data: {} }),
      showMsg() {}, ElementPlus: { ElMessageBox: { confirm: async () => {}, prompt: async () => ({ value: '' }) } },
      windowRef, adminAgentSnapshot: { project: data => Object.values(data || {}) },
      page: ref('instances'),
      getAgentBindingRevision: () => 0, getAgentStatusRevision: () => 0,
      syncServerClock() {}, serverNowSeconds: () => 100,
      isAgentHeartbeatOnline: () => true, normalizeTelemetryFields: value => value,
      normalizeMihomoVersion: value => value, formatAgentTimestamp: value => value,
      selectedConfigNode: ref(''), configYaml: ref(''), safeCopy: async () => true,
      authHeaders: () => ({}), logout() {}, consoleRef: windowRef.console
    });

    const first = agents.loadMachineProxyModes([{ code: 'A' }, { code: 'A' }]);
    assert.equal(requests.length, 1, 'duplicate codes in one batch must produce one request');

    await agents.loadMachineProxyModes([{ code: 'A' }, { code: 'B' }, { code: 'C' }, { code: 'B' }]);
    await agents.loadMachineProxyModes([{ code: 'C' }]);
    assert.equal(requests.length, 1, 'overlapping calls must be coalesced while the first request is pending');
    assert.equal(agents.machineProxyModeLoading.B, true);
    assert.equal(agents.machineProxyModeLoading.C, true);

    requests[0].resolve(response({ A: 'global' }));
    await first;
    await flushMicrotasks();
    assert.equal(requests.length, 2, 'one follow-up request must run after the active batch releases');
    requests[1].resolve(response({ B: 'rule', C: 'split' }));
    await flushMicrotasks();

    assert.equal(agents.machineProxyModes.A, 'global');
    assert.equal(agents.machineProxyModes.B, 'rule');
    assert.equal(agents.machineProxyModes.C, 'split');
    assert.equal(agents.machineProxyModeLoading.A, false);
    assert.equal(agents.machineProxyModeLoading.B, false);
    assert.equal(agents.machineProxyModeLoading.C, false);
  }

  {
    const requests = [];
    const templates = sandbox.window.S5MAdminTemplates.createTemplates({
      ref, computed, api: async () => response({}),
      sendBrowserWSControl: () => {
        const request = deferred();
        requests.push(request);
        return request.promise;
      },
      showMsg() {}, ElementPlus: {}
    });

    const first = templates.loadDnsSettings();
    assert.equal(requests.length, 1);
    await templates.loadDnsSettings();

    requests[0].reject(new Error('old WebSocket request cancelled during reconnect'));
    await first;
    await flushMicrotasks();
    assert.equal(requests.length, 2,
      'the queued DNS refresh must run after the disconnected request settles');

    requests[1].resolve({ data: {
      bootstrap_dns: 'https://bootstrap.example/dns-query',
      mihomo_dns_nameservers: 'https://upstream.example/dns-query'
    }});
    await flushMicrotasks();
    assert.equal(templates.dnsBootstrapResolversText.value, 'https://bootstrap.example/dns-query');
    assert.equal(templates.dnsDefaultResolversText.value, 'https://upstream.example/dns-query');
    assert.equal(templates.dnsSettingsLoading.value, false);
    assert.equal(templates.dnsSettingsLoadError.value, '');
  }

  console.log('PASS admin loader concurrency deferred-promise regression tests');
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
