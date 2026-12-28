'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('server/web/app.js', 'utf8');
const loader = source.match(/const loadMachineProxyModes = async \(items\) => \{[\s\S]*?\n    \};/);
assert.ok(loader, 'proxy-mode batch loader must exist');

const deferred = () => {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
};

const createHarness = () => {
  const requests = [];
  const state = {
    machineProxyModes: {},
    machineProxyModeLoadErrors: {},
    machineProxyModeLoading: {},
    machineProxyModeLoadGeneration: {},
    machineProxyModesRequestActive: false,
    machineProxyModesActiveCodes: new Set(),
    machineProxyModesQueuedCodes: new Set()
  };
  const context = {
    ...state,
    api: () => {
      const request = deferred();
      requests.push(request);
      return request.promise;
    },
    console: { warn() {} },
    Promise,
    Set,
    Array,
    Number,
    String,
    Object
  };
  vm.runInNewContext(loader[0] + '\nthis.loadMachineProxyModes = loadMachineProxyModes;', context);
  return { context, requests };
};

const response = data => ({
  ok: true,
  status: 200,
  json: async () => data
});

const flushMicrotasks = async () => {
  for (let i = 0; i < 8; i++) await new Promise(resolve => setImmediate(resolve));
};

(async () => {
  {
    const { context, requests } = createHarness();
    const first = context.loadMachineProxyModes([{ code: 'A' }, { code: 'A' }]);
    assert.equal(requests.length, 1, 'duplicate codes in one batch must produce one request');

    await context.loadMachineProxyModes([{ code: 'A' }, { code: 'B' }, { code: 'C' }, { code: 'B' }]);
    await context.loadMachineProxyModes([{ code: 'C' }]);
    assert.equal(requests.length, 1, 'overlapping calls must be coalesced while the first request is pending');
    assert.deepEqual(Array.from(context.machineProxyModesQueuedCodes).sort(), ['B', 'C'],
      'only distinct codes not already active may enter the queued batch');
    assert.equal(context.machineProxyModeLoading.B, true, 'queued codes must remain visibly loading');
    assert.equal(context.machineProxyModeLoading.C, true, 'repeated queued codes must remain visibly loading');

    requests[0].resolve(response({ A: 'global' }));
    await first;
    await flushMicrotasks();
    assert.equal(requests.length, 2, 'one follow-up request must run after the active batch releases');
    requests[1].resolve(response({ B: 'rule', C: 'split' }));
    await flushMicrotasks();

    assert.equal(context.machineProxyModes.A, 'global');
    assert.equal(context.machineProxyModes.B, 'rule');
    assert.equal(context.machineProxyModes.C, 'split');
    assert.equal(context.machineProxyModeLoading.A, false);
    assert.equal(context.machineProxyModeLoading.B, false);
    assert.equal(context.machineProxyModeLoading.C, false);
    assert.equal(context.machineProxyModesRequestActive, false);
    assert.equal(context.machineProxyModesQueuedCodes.size, 0);
  }

  {
    const { context, requests } = createHarness();
    const active = context.loadMachineProxyModes([{ code: 'A' }]);
    requests[0].resolve(response({ A: 42 }));
    await active;
    assert.match(context.machineProxyModeLoadErrors.A, /格式无效或缺少设备模式/,
      'malformed batch data must surface an explicit per-device error');
    assert.equal(context.machineProxyModeLoading.A, false,
      'failed validation must always release the loading indicator');
    assert.equal(context.machineProxyModesRequestActive, false,
      'failed validation must always release the batch admission lock');
  }


  {
    const requests = [];
    const ref = value => ({ value });
    const state = {
      templateLoadPromise: null,
      templateLoadQueued: false,
      templateLoadGeneration: 0,
      templateProfiles: ref([]),
      selectedTemplateID: ref('default'),
      loadedTemplateID: ref('default'),
      templateDraftYaml: ref('local unsaved draft'),
      templateSavedYaml: ref('previous saved draft'),
      templateCurrentVersion: ref(0),
      templateVersions: ref([]),
      templateNodes: ref([]),
      templateSelectedNodeCodes: ref(['linux-node', 'windows-node']),
      templateSelectedNode: ref(''),
      templateLoading: ref(false),
      templateLoadError: ref(''),
      templateValidation: ref({ ok: true }),
      api: path => {
        const request = deferred();
        requests.push({ path, ...request });
        return request.promise;
      },
      showMsg() {},
      encodeURIComponent,
      Promise,
      Set,
      Array,
      String,
      Number,
      Math
    };
    const templateLoader = source.match(/const loadMihomoTemplate = \(\) => \{[\s\S]*?\n    \};/);
    assert.ok(templateLoader, 'Mihomo template loader must exist');
    const templateContext = vm.createContext(state);
    vm.runInContext(templateLoader[0] + '\nthis.loadMihomoTemplate = loadMihomoTemplate;', templateContext);

    const firstLoad = templateContext.loadMihomoTemplate();
    const coalescedLoad = templateContext.loadMihomoTemplate();
    assert.equal(firstLoad, coalescedLoad, 'concurrent template refreshes must share one in-flight promise');
    assert.equal(requests.length, 1, 'the first template list request must be single-flight');

    requests[0].resolve(response({ templates: [{ template_id: 'default' }] }));
    await flushMicrotasks();
    assert.equal(requests.length, 2, 'a refresh arriving in flight must cause exactly one follow-up list request');
    assert.equal(requests[1].path, '/api/v1/mihomo/templates');

    requests[1].resolve(response({ templates: [{ template_id: 'default' }] }));
    await flushMicrotasks();
    assert.deepEqual(requests.slice(2).map(item => item.path).sort(), [
      '/api/v1/mihomo/templates/default',
      '/api/v1/mihomo/templates/default/nodes',
      '/api/v1/mihomo/templates/default/versions'
    ], 'profile, versions and nodes must load in parallel from the selected template');

    requests.find(item => item.path.endsWith('/default')).resolve(response({
      draft_yaml: 'server saved draft', current_version: 7, platform_scope: 'linux'
    }));
    requests.find(item => item.path.endsWith('/versions')).resolve(response({ versions: [{ version: 7 }] }));
    requests.find(item => item.path.endsWith('/nodes')).resolve(response({ nodes: [
      { machine_code: 'linux-node', runtime_platform: 'linux' },
      { machine_code: 'windows-node', runtime_platform: 'windows' }
    ] }));
    await firstLoad;

    assert.equal(templateContext.templateDraftYaml.value, 'local unsaved draft',
      'refreshing the same template must preserve an unsaved local draft');
    assert.equal(templateContext.templateSavedYaml.value, 'server saved draft',
      'the authoritative saved draft must still advance independently');
    assert.equal(templateContext.templateCurrentVersion.value, 7);
    assert.deepEqual(Array.from(templateContext.templateSelectedNodeCodes.value), ['linux-node'],
      'selected devices outside the template platform scope must be removed');
    assert.equal(templateContext.templateSelectedNode.value, 'linux-node');
    assert.equal(templateContext.templateValidation.value, null);
    assert.equal(templateContext.templateLoading.value, false);
    assert.equal(templateContext.templateLoadPromise, null);
    assert.equal(templateContext.templateLoadQueued, false);
    assert.equal(templateContext.templateLoadError.value, '');
  }


  {
    const agentLoader = source.match(/const loadAgentsData = async \(\) => \{[\s\S]*?\n    \};/);
    assert.ok(agentLoader, 'Agent list loader must exist');
    const requests = [];
    const ref = value => ({ value });
    const state = {
      agentListReloadQueued: false,
      agentBindingRevision: 0,
      agentStatusRevision: 0,
      agentEntries: ref([]),
      agentLoading: ref(false),
      agentRefreshing: ref(false),
      agentLoadError: ref(''),
      selectedAgentCode: ref(''),
      page: ref('dashboard'),
      sendBrowserWSControl: () => {
        const request = deferred();
        requests.push(request);
        return request.promise;
      },
      syncServerClock() {},
      serverNowSeconds: () => 100,
      isAgentHeartbeatOnline() { return true; },
      normalizeTelemetryFields(value) { return value; },
      normalizeMihomoVersion(value) { return value; },
      formatAgentTimestamp(value) { return value; },
      loadMachineProxyModes() {},
      window: {
        S5MAdminAgentSnapshot: {
          project(data) { return Object.values(data); }
        }
      },
      console: { warn() {}, error() {} },
      Promise,
      Object,
      Array,
      Number,
      String
    };
    const agentContext = vm.createContext(state);
    vm.runInContext(agentLoader[0] + '\nthis.loadAgentsData = loadAgentsData;', agentContext);
    const flush = async () => {
      for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve));
    };

    // Multiple refresh requests during one authoritative list fetch collapse
    // into exactly one follow-up request.
    const first = agentContext.loadAgentsData();
    await agentContext.loadAgentsData();
    await agentContext.loadAgentsData();
    assert.equal(requests.length, 1, 'overlapping Agent list refreshes must not start parallel requests');
    assert.equal(agentContext.agentListReloadQueued, true);
    requests[0].resolve({ data: { A: { code: 'A', server_time: 100 } } });
    await first;
    await flush();
    assert.equal(requests.length, 2, 'queued Agent list refreshes must coalesce into one follow-up');
    requests[1].resolve({ data: { A: { code: 'A', server_time: 101 }, B: { code: 'B' } } });
    await flush();
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['A', 'B']);
    assert.equal(agentContext.agentLoading.value, false);
    assert.equal(agentContext.agentRefreshing.value, false);
    assert.equal(agentContext.agentListReloadQueued, false);

    // A revocation event invalidates an in-flight snapshot; stale data must be
    // discarded and replaced with one fresh authoritative response.
    const stale = agentContext.loadAgentsData();
    agentContext.agentBindingRevision += 1;
    requests[2].resolve({ data: { OLD: { code: 'OLD' } } });
    await stale;
    await flush();
    assert.equal(requests.length, 4, 'revocation during fetch must schedule a fresh list request');
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['A', 'B'],
      'stale pre-revocation Agent list must not replace current entries');
    requests[3].resolve({ data: { NEW: { code: 'NEW' } } });
    await flush();
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['NEW']);

    // Heartbeat/status updates also invalidate the snapshot, independently of
    // authorization revision.
    const statusStale = agentContext.loadAgentsData();
    agentContext.agentStatusRevision += 1;
    requests[4].resolve({ data: { OLD_STATUS: { code: 'OLD_STATUS' } } });
    await statusStale;
    await flush();
    assert.equal(requests.length, 6, 'status event during fetch must schedule a fresh list request');
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['NEW']);
    requests[5].resolve({ data: { FRESH: { code: 'FRESH' } } });
    await flush();
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['FRESH']);

    // A failed silent refresh must retain already-rendered data and release
    // both loading flags; it must not erase the usable list.
    const silentFailure = agentContext.loadAgentsData();
    requests[6].reject(new Error('temporary transport failure'));
    await silentFailure;
    assert.deepEqual(Array.from(agentContext.agentEntries.value, item => item.code), ['FRESH']);
    assert.equal(agentContext.agentLoadError.value, '');
    assert.equal(agentContext.agentLoading.value, false);
    assert.equal(agentContext.agentRefreshing.value, false);
  }


  {
    const requests = [];
    const ref = value => ({ value });
    const state = {
      dnsSettingsLoading: ref(false),
      dnsSettingsLoadError: ref(''),
      dnsBootstrapResolversText: ref('old-bootstrap'),
      dnsDefaultResolversText: ref('old-upstream'),
      dnsSettingsLoadGeneration: 0,
      dnsSettingsReloadQueued: false,
      sendBrowserWSControl: () => {
        const request = deferred();
        requests.push(request);
        return request.promise;
      },
      showMsg() {},
      console: { warn() {}, error() {} },
      Promise,
      Object,
      Array,
      String,
      Number
    };
    const dnsLoader = source.match(/const loadDnsSettings = async \\(\\) => \\{[\\s\\S]*?\\n    \\};/);
    assert.ok(dnsLoader, 'DNS settings loader must exist');
    const dnsContext = vm.createContext(state);
    vm.runInContext(dnsLoader[0] + '\\nthis.loadDnsSettings = loadDnsSettings;', dnsContext);

    const first = dnsContext.loadDnsSettings();
    assert.equal(requests.length, 1);
    dnsContext.loadDnsSettings();
    assert.equal(dnsContext.dnsSettingsReloadQueued, true,
      'a refresh arriving during an in-flight DNS read must be queued');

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
    assert.equal(dnsContext.dnsBootstrapResolversText.value, 'https://bootstrap.example/dns-query');
    assert.equal(dnsContext.dnsDefaultResolversText.value, 'https://upstream.example/dns-query');
    assert.equal(dnsContext.dnsSettingsLoading.value, false);
    assert.equal(dnsContext.dnsSettingsReloadQueued, false);
    assert.equal(dnsContext.dnsSettingsLoadError.value, '');
  }

  console.log('PASS admin loader concurrency deferred-promise regression tests');
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
