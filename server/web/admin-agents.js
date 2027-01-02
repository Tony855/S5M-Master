(function (root) {
  'use strict';
  const createAgents = ({
    ref, reactive, computed, watch, api, sendBrowserWSControl, showMsg, ElementPlus,
    windowRef, adminAgentSnapshot, page,
    getAgentBindingRevision, getAgentStatusRevision,
    syncServerClock, serverNowSeconds, isAgentHeartbeatOnline,
    normalizeTelemetryFields, normalizeMihomoVersion, formatAgentTimestamp,
    selectedConfigNode, configYaml, safeCopy, authHeaders, logout,
    consoleRef = windowRef.console
  }) => {
    let agentListReloadQueued = false;
    const agentRefreshing = ref(false);
    const newMachineCode = ref('');
    const generatedToken = ref('');
    const generating = ref(false);
    const agentEntries = ref([]);
    // Live status/telemetry/command events repeatedly look up the same Agent.
    // Cache indexes by the current array identity: immutable snapshot replacement
    // naturally invalidates the cache, while in-place row replacement keeps the
    // machine-code-to-index mapping valid.
    const agentEntryIndexes = new WeakMap();
    const findAgentEntryIndex = (machineCode) => {
      const code = String(machineCode || '');
      if (!code) return -1;
      const entries = agentEntries.value;
      let indexes = agentEntryIndexes.get(entries);
      if (!indexes) {
        indexes = new Map();
        for (let index = 0; index < entries.length; index++) {
          const entryCode = String(entries[index] && entries[index].code || '');
          if (entryCode && !indexes.has(entryCode)) indexes.set(entryCode, index);
        }
        agentEntryIndexes.set(entries, indexes);
      }
      return indexes.has(code) ? indexes.get(code) : -1;
    };
    // Overview snapshots are immutable too: every status/telemetry update
    // publishes a replacement remote_nodes array. Cache its machine-code index
    // by array identity so repeated live events do not rescan every dashboard row.
    const agentLoadError = ref('');
    const agentLoading = ref(false);
    const agentSearch = ref('');
    const agentStatusFilter = ref('all');
    const subscriptionTokenBusy = reactive({});
    const selectedAgentCode = ref('');
    const AGENT_LIST_INITIAL_RENDER_COUNT = 30;
    const AGENT_LIST_RENDER_BATCH_SIZE = 30;
    const visibleAgentCount = ref(AGENT_LIST_INITIAL_RENDER_COUNT);
    const agentConfigDetails = reactive({});
    const agentConfigLoading = reactive({});
    const agentConfigErrors = reactive({});
    const agentConfigLoadGenerations = new Map();
    const agentConfigInflight = new Map();
    const agentConfigQueue = [];
    const AGENT_CONFIG_MAX_CONCURRENCY = 3;
    let agentConfigActive = 0;
    const pumpAgentConfigQueue = () => {
      while (agentConfigActive < AGENT_CONFIG_MAX_CONCURRENCY && agentConfigQueue.length) {
        const job = agentConfigQueue.shift();
        agentConfigActive++;
        Promise.resolve().then(job.run).then(job.resolve, job.reject).finally(() => {
          agentConfigActive--;
          pumpAgentConfigQueue();
        });
      }
    };
    const agentSourceRouting = reactive({});
    const agentSourceRoutingLoading = reactive({});
    const agentSourceRoutingErrors = reactive({});
    const agentSourceRoutingGenerations = new Map();
    const agentSourceRoutingRequestsActive = new Set();
    const agentSourceRoutingRequestsQueued = new Set();
    const sourcePoolDraft = reactive({ name: '', cidr: '' });
    const sourcePoolBusy = reactive({});
    const sourceRoutingDrafts = reactive({});
    const sourceRoutingBulkDrafts = reactive({});
    const sourceRoutingPreviews = reactive({});
    const sourceRoutingPreviewErrors = reactive({});
    const sourceRoutingBusy = reactive({});
    const sourceRoutingDraftVersions = new Map();
    const agentSessionHistory = ref([]);
    let agentSessionHistorySequence = 0;
    const agentCommandHistoryKeys = new Set();
    const hostIsolationDialog = ref(false);
    const hostIsolationMachineCode = ref('');
    const hostIsolationLoading = ref(false);
    const hostIsolationSaving = ref(false);
    const hostIsolationRetrying = ref(false);
    const hostIsolationError = ref('');
    const hostIsolationState = ref(null);
    const hostIsolationInput = ref('');
    const hostIsolationAudit = ref([]);
    let hostIsolationLoadGeneration = 0;
    const hostIsolationParsed = computed(() => {
      const ipv4 = [], ipv6 = [], invalid = [], duplicates = [];
      const seen = new Set();
      String(hostIsolationInput.value || '').split(/\r?\n/).forEach((raw, index) => {
        const value = raw.trim();
        if (!value || value.startsWith('#') || value.startsWith(';')) return;
        const key = value.toLowerCase();
        if (seen.has(key)) { duplicates.push(value); return; }
        seen.add(key);
        if (/^[0-9.]+(?:\/[0-9]+)?$/.test(value)) ipv4.push(value);
        else if (/^[0-9a-f:.]+(?:\/[0-9]+)?$/i.test(value) && value.includes(':')) ipv6.push(value);
        else invalid.push({ line: index + 1, value });
      });
      return { ipv4, ipv6, invalid, duplicates };
    });
    const kernelUpdateDialog = ref(false);
    const kernelUpdateMachineCode = ref('');
    const kernelUpdateVersion = ref('');
    const kernelUpdateSHA256 = ref('');
    const kernelUpdateInfo = ref(null);
    const kernelUpdateInfoLoading = ref(false);
    let kernelUpdateLoadGeneration = 0;
    const queueingKernelUpdate = ref(false);
    const machineProxyModes = reactive({});
    const savingMachineProxyMode = reactive({});
    const machineProxyModeLoadErrors = reactive({});
    const machineProxyModeLoading = reactive({});
    const machineProxyModeLoadGeneration = reactive({});
    let machineProxyModesRequestActive = false;
    const machineProxyModesActiveCodes = new Set();
    const machineProxyModesQueuedCodes = new Set();


    const appendAgentCommandHistory = (code, queued, commandID, commandType, commandStatus, detail, at) => {
      const eventKey = [String(code || ''), String(commandID || Number(at) || ''), queued ? 'queued' : String(commandStatus || 'unknown')].join(':');
      if (agentCommandHistoryKeys.has(eventKey)) return;
      agentCommandHistoryKeys.add(eventKey);
      if (agentCommandHistoryKeys.size > 300) agentCommandHistoryKeys.delete(agentCommandHistoryKeys.values().next().value);
      appendAgentSessionHistory(code, queued ? '操作已排队' : '操作结果已返回',
        String(commandType || '设备操作') + '：' + String(detail || (queued ? '等待设备执行' : commandStatus || '未知结果')), at);
    };
    const appendAgentSessionHistory = (code, title, detail, at = Date.now()) => {
      const machineCode = String(code || '').trim();
      if (!machineCode) return;
      agentSessionHistory.value.unshift({
        id: ++agentSessionHistorySequence,
        code: machineCode,
        title: String(title || '设备事件'),
        detail: String(detail || '状态已更新'),
        time: new Date(Number(at) || Date.now()).toLocaleString()
      });
      if (agentSessionHistory.value.length > 30) agentSessionHistory.value.length = 30;
    };
    const clearAgentSessionHistory = () => { agentSessionHistory.value = []; };
    const agentConfigStatus = (code) => {
      const key = String(code || '').trim();
      const entry = agentEntries.value.find(item => String(item && item.code || '').trim() === key);
      if (entry && !entry.authorized) return { label: '未授权', className: 'is-muted' };
      if (!key || agentConfigLoading[key]) return { label: '读取中', className: 'is-pending' };
      if (agentConfigErrors[key]) return { label: '读取失败', className: 'is-error' };
      const detail = agentConfigDetails[key];
      if (!detail) return { label: '未读取', className: 'is-muted' };
      if (detail.needsReview) return { label: '待复核', className: 'is-warning' };
      return detail.hasConfig ? { label: '已加载', className: 'is-good' } : { label: '未配置', className: 'is-muted' };
    };
    const agentMihomoStatus = (item) => {
      const connectionState = item && (item.connectionState || (item.online ? 'online' : 'offline'));
      if (connectionState === 'unknown') return '主控实时通道断开，Mihomo 状态暂不可确认';
      if (!item || connectionState !== 'online') return '设备离线，状态未知';
      if (item.mihomoProcessReported && item.mihomoRunning === false) return '进程未运行';
      if (item.mihomoProcessReported && item.mihomoRunning === true) {
        if (item.mihomoApiReported && item.mihomoApiHealthy) return '运行正常';
        if (item.mihomoApiReported && !item.mihomoApiHealthy) return '进程运行中，API 健康检查未通过';
        return '进程运行中，API 状态未知';
      }
      if (item.mihomoApiReported && item.mihomoApiHealthy) return 'API 健康检查正常';
      if (item.mihomoApiReported && !item.mihomoApiHealthy) return 'API 健康检查未通过';
      return '状态未知';
    };
    const filteredAgentEntries = computed(() => {
      const query = String(agentSearch.value || '').trim().toLowerCase();
      return agentEntries.value.filter(item => {
        const matchesQuery = !query || [item.code, item.remark, item.hostname, item.os, item.arch, item.runtimePlatform].some(value => String(value || '').toLowerCase().includes(query));
        const connectionState = item.connectionState || (item.online ? 'online' : 'offline');
        const matchesStatus = agentStatusFilter.value === 'all'
          || (agentStatusFilter.value === 'online' && connectionState === 'online')
          || (agentStatusFilter.value === 'offline' && connectionState === 'offline')
          || (agentStatusFilter.value === 'unknown' && connectionState === 'unknown')
          || (agentStatusFilter.value === 'authorized' && item.authorized)
          || (agentStatusFilter.value === 'unauthorized' && !item.authorized);
        return matchesQuery && matchesStatus;
      });
    });
    const selectedAgent = computed(() => filteredAgentEntries.value.find(item => item.code === selectedAgentCode.value) || null);
    watch(selectedAgentCode, code => {
      sourcePoolDraft.name = '';
      sourcePoolDraft.cidr = '';
      if (page.value === 'instances' && code) {
        loadAgentSourceRouting(code);
        const entry = agentEntries.value.find(item => String(item && item.code || '').trim() === String(code).trim());
        if (entry && entry.authorized) loadAgentConfigDetail(code);
      }
    });
    const visibleAgentEntries = computed(() => filteredAgentEntries.value.slice(0, visibleAgentCount.value));
    const showMoreAgentEntries = () => {
      visibleAgentCount.value = Math.min(filteredAgentEntries.value.length, visibleAgentCount.value + AGENT_LIST_RENDER_BATCH_SIZE);
    };
    const selectAgentDevice = (code) => {
      selectedAgentCode.value = String(code || '').trim();
    };
    watch([agentSearch, agentStatusFilter], () => { visibleAgentCount.value = AGENT_LIST_INITIAL_RENDER_COUNT; });
    watch(filteredAgentEntries, (items) => {
      if (!items.some(item => item.code === selectedAgentCode.value)) {
        selectedAgentCode.value = items.length ? items[0].code : '';
      }
    });
    watch([visibleAgentCount, filteredAgentEntries], () => {
      if (page.value === 'instances') {
        loadAgentConfigDetails(filteredAgentEntries.value.slice(0, visibleAgentCount.value));
      }
    });
    watch(page, pageName => {
      if (pageName === 'instances') {
        loadAgentConfigDetails(filteredAgentEntries.value.slice(0, visibleAgentCount.value));
        // Proxy grants can change while the administrator is on another page.
        // Re-read the selected device's authorization-backed candidate list on
        // every return to Instances so revoked/unbound proxies are not left in
        // the per-device view from an earlier visit.
        if (selectedAgentCode.value) loadAgentSourceRouting(selectedAgentCode.value);
      }
    });
    const invalidateAgentConfigDetail = (code) => {
      const key = String(code || '').trim();
      if (!key) return;
      agentConfigLoadGenerations.set(key, (agentConfigLoadGenerations.get(key) || 0) + 1);
      agentConfigInflight.delete(key);
      agentConfigLoading[key] = false;
      delete agentConfigDetails[key];
      delete agentConfigErrors[key];
    };
    const loadAgentConfigDetail = (code, options = {}) => {
      const key = String(code || '').trim();
      if (!key) return Promise.resolve(null);
      const current = agentConfigInflight.get(key);
      if (current) return current;
      if (!options.force && agentConfigDetails[key]) return Promise.resolve(agentConfigDetails[key]);
      const generation = (agentConfigLoadGenerations.get(key) || 0) + 1;
      agentConfigLoadGenerations.set(key, generation);
      agentConfigLoading[key] = true;
      delete agentConfigErrors[key];
      let resolveRequest;
      let rejectRequest;
      const request = new Promise((resolve, reject) => {
        resolveRequest = resolve;
        rejectRequest = reject;
      });
      const trackedRequest = request.finally(() => {
        if (agentConfigInflight.get(key) === trackedRequest) agentConfigInflight.delete(key);
      });
      agentConfigInflight.set(key, trackedRequest);
      agentConfigQueue.push({
        resolve: resolveRequest,
        reject: rejectRequest,
        run: async () => {
          if (agentConfigLoadGenerations.get(key) !== generation) return null;
          try {
            const result = await sendBrowserWSControl({ type: 'node.config.get', machine_code: key });
            const data = result && result.data ? result.data : result;
            if (!data || typeof data !== 'object' || Array.isArray(data)) throw new Error('服务器返回的设备配置数据格式无效');
            if (agentConfigLoadGenerations.get(key) !== generation) return null;
            const detail = {
              needsReview: data.needs_review === true,
              reviewReason: String(data.review_reason || ''),
              candidateSHA: String(data.candidate_sha256 || ''),
              hasConfig: typeof data.config_yaml === 'string' && data.config_yaml.trim().length > 0,
              loadedAt: Date.now()
            };
            agentConfigDetails[key] = detail;
            delete agentConfigErrors[key];
            return detail;
          } catch (error) {
            if (agentConfigLoadGenerations.get(key) === generation) {
              agentConfigErrors[key] = error && error.message ? error.message : '读取设备配置状态失败。';
            }
            return null;
          } finally {
            if (agentConfigLoadGenerations.get(key) === generation) agentConfigLoading[key] = false;
          }
        }
      });
      pumpAgentConfigQueue();
      return trackedRequest;
    };
    const loadAgentConfigDetails = (items) => {
      const eligible = (Array.isArray(items) ? items : [])
        .filter(item => item && item.authorized && item.code)
        .slice(0, AGENT_LIST_INITIAL_RENDER_COUNT);
      return Promise.all(eligible.map(item => loadAgentConfigDetail(item.code)));
    };
    const loadAgentSourceRouting = async (code) => {
      const machineCode = String(code || '').trim();
      if (!machineCode) return;
      bumpSourceRoutingDraftVersion(machineCode);
      if (agentSourceRoutingRequestsActive.has(machineCode)) {
        agentSourceRoutingRequestsQueued.add(machineCode);
        return;
      }
      agentSourceRoutingRequestsActive.add(machineCode);
      const generation = (agentSourceRoutingGenerations.get(machineCode) || 0) + 1;
      agentSourceRoutingGenerations.set(machineCode, generation);
      agentSourceRoutingLoading[machineCode] = true;
      agentSourceRoutingErrors[machineCode] = '';
      try {
        const response = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/source-routing');
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '读取设备来源地址池失败');
        if (agentSourceRoutingGenerations.get(machineCode) !== generation) return;
        if (!data || !Array.isArray(data.pools) || !Array.isArray(data.proxies)) throw new Error('服务器返回的来源地址池数据格式无效');
        agentSourceRouting[machineCode] = data;
        sourceRoutingDrafts[machineCode] = data.proxies.filter(item => item.selected).map(item => ({
          proxy_id: Number(item.proxy_id),
          pool_id: Number(item.pool_id) || (data.pools.find(pool => pool.enabled) || {}).id || 0,
          mode: item.allocation_mode || 'single'
        }));
        const firstEnabledPool = data.pools.find(pool => pool.enabled);
        if (!sourceRoutingBulkDrafts[machineCode]) sourceRoutingBulkDrafts[machineCode] = {
          pool_id: firstEnabledPool ? Number(firstEnabledPool.id) : 0,
          mode: 'single'
        };
        delete sourceRoutingPreviews[machineCode];
        delete sourceRoutingPreviewErrors[machineCode];
      } catch (e) {
        if (agentSourceRoutingGenerations.get(machineCode) === generation) {
          agentSourceRoutingErrors[machineCode] = e.message || '读取设备来源地址池失败';
        }
      } finally {
        if (agentSourceRoutingGenerations.get(machineCode) === generation) agentSourceRoutingLoading[machineCode] = false;
        agentSourceRoutingRequestsActive.delete(machineCode);
        if (agentSourceRoutingRequestsQueued.delete(machineCode)) {
          Promise.resolve().then(() => loadAgentSourceRouting(machineCode));
        }
      }
    };
    const sourcePoolAllocationCount = (code, poolID) => {
      const view = agentSourceRouting[String(code || '')];
      return view && Array.isArray(view.proxies) ? view.proxies.filter(item => item.selected && Number(item.pool_id) === Number(poolID)).length : 0;
    };
    const sourceProxyAssignment = (code, proxyID) => {
      const list = sourceRoutingDrafts[String(code || '')] || [];
      return list.find(item => Number(item.proxy_id) === Number(proxyID)) || null;
    };
    const isSourceProxySelected = (code, proxyID) => Boolean(sourceProxyAssignment(code, proxyID));
    const bumpSourceRoutingDraftVersion = (code) => {
      const machineCode = String(code || '').trim();
      const next = (sourceRoutingDraftVersions.get(machineCode) || 0) + 1;
      sourceRoutingDraftVersions.set(machineCode, next);
      delete sourceRoutingPreviews[machineCode];
      delete sourceRoutingPreviewErrors[machineCode];
      return next;
    };
    const invalidateSourceRoutingPreview = (code) => bumpSourceRoutingDraftVersion(code);
    const toggleSourceProxy = (code, proxyID, checked) => {
      const machineCode = String(code || '').trim();
      if (sourceRoutingBusy[machineCode]) return;
      const list = sourceRoutingDrafts[machineCode] || (sourceRoutingDrafts[machineCode] = []);
      const index = list.findIndex(item => Number(item.proxy_id) === Number(proxyID));
      if (checked && index < 0) {
        const view = agentSourceRouting[machineCode];
        const firstPool = view && view.pools.find(pool => pool.enabled);
        list.push({ proxy_id: Number(proxyID), pool_id: firstPool ? Number(firstPool.id) : 0, mode: 'single' });
      } else if (!checked && index >= 0) {
        list.splice(index, 1);
      }
      invalidateSourceRoutingPreview(machineCode);
    };
    const setSourceProxyPool = (code, proxyID, poolID) => {
      const machineCode = String(code || '').trim();
      if (sourceRoutingBusy[machineCode]) return;
      const item = sourceProxyAssignment(machineCode, proxyID);
      if (item) item.pool_id = Number(poolID) || 0;
      invalidateSourceRoutingPreview(code);
    };
    const setSourceProxyMode = (code, proxyID, mode) => {
      const machineCode = String(code || '').trim();
      if (sourceRoutingBusy[machineCode]) return;
      const item = sourceProxyAssignment(machineCode, proxyID);
      if (item) item.mode = mode;
      invalidateSourceRoutingPreview(code);
    };
    const sourceRoutingSelectableProxyIDs = (code) => {
      const machineCode = String(code || '').trim();
      const view = agentSourceRouting[machineCode];
      if (!view || !Array.isArray(view.proxies)) return [];
      return view.proxies
        .filter(item => item.selected || (item.enabled && item.mode !== 'direct' && item.mode !== 'reject'))
        .map(item => Number(item.proxy_id))
        .filter(id => Number.isSafeInteger(id) && id > 0);
    };
    const sourceRoutingAllProxiesSelected = (code) => {
      const ids = sourceRoutingSelectableProxyIDs(code);
      if (!ids.length) return false;
      const selected = new Set((sourceRoutingDrafts[String(code || '').trim()] || []).map(item => Number(item.proxy_id)));
      return ids.every(id => selected.has(id));
    };
    const toggleAllSourceProxies = (code) => {
      const machineCode = String(code || '').trim();
      if (!machineCode || sourceRoutingBusy[machineCode]) return false;
      const ids = sourceRoutingSelectableProxyIDs(machineCode);
      if (!ids.length) {
        showMsg('当前设备没有可批量选择的已授权代理节点', 'warning');
        return false;
      }
      const list = sourceRoutingDrafts[machineCode] || (sourceRoutingDrafts[machineCode] = []);
      const idSet = new Set(ids);
      if (sourceRoutingAllProxiesSelected(machineCode)) {
        sourceRoutingDrafts[machineCode] = list.filter(item => !idSet.has(Number(item.proxy_id)));
      } else {
        const selected = new Set(list.map(item => Number(item.proxy_id)));
        const view = agentSourceRouting[machineCode];
        const firstPool = view && view.pools.find(pool => pool.enabled);
        ids.forEach(proxyID => {
          if (!selected.has(proxyID)) {
            list.push({ proxy_id: proxyID, pool_id: firstPool ? Number(firstPool.id) : 0, mode: 'single' });
          }
        });
      }
      invalidateSourceRoutingPreview(machineCode);
      return true;
    };
    const sourceRoutingSelectedCount = (code) => (sourceRoutingDrafts[String(code || '').trim()] || []).length;
    const applySourceProxyBulkSettings = (code) => {
      const machineCode = String(code || '').trim();
      const selected = sourceRoutingDrafts[machineCode] || [];
      const bulk = sourceRoutingBulkDrafts[machineCode];
      const view = agentSourceRouting[machineCode];
      if (sourceRoutingBusy[machineCode]) return false;
      if (!machineCode || !view || !bulk || selected.length < 2) {
        showMsg('请至少勾选两个已授权代理节点后再批量设置', 'warning');
        return false;
      }
      const poolID = Number(bulk.pool_id);
      const pool = view.pools.find(item => item.enabled && Number(item.id) === poolID);
      if (!pool) {
        showMsg('请选择当前设备已启用的地址池', 'warning');
        return false;
      }
      const mode = String(bulk.mode || '');
      if (!['single', 'pool'].includes(mode)) {
        showMsg('地址分配模式无效', 'warning');
        return false;
      }
      selected.forEach(item => { item.pool_id = poolID; item.mode = mode; });
      invalidateSourceRoutingPreview(machineCode);
      showMsg('已将地址池和分配模式应用到 ' + selected.length + ' 个代理节点；请预览后统一保存。', 'success');
      return true;
    };
    const previewAgentSourceRouting = async (code) => {
      const machineCode = String(code || '').trim();
      const view = agentSourceRouting[machineCode];
      if (!view || sourceRoutingBusy[machineCode]) return;
      sourceRoutingBusy[machineCode] = true;
      const draftVersion = sourceRoutingDraftVersions.get(machineCode) || 0;
      const expectedRevision = Number(view.revision);
      try {
        const assignments = (sourceRoutingDrafts[machineCode] || []).map(item => ({
          proxy_id: Number(item.proxy_id), pool_id: Number(item.pool_id), mode: item.mode
        }));
        const response = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/source-routing/preview', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ expected_revision: Number(view.revision), assignments })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '预览来源路由失败');
        if (!data || typeof data !== 'object' || Array.isArray(data) ||
            !Number.isFinite(Number(data.revision)) ||
            (data.allocations != null && !Array.isArray(data.allocations)) ||
            (data.added_proxy_ids != null && !Array.isArray(data.added_proxy_ids)) ||
            (data.removed_proxy_ids != null && !Array.isArray(data.removed_proxy_ids)) ||
            (data.changed_proxy_ids != null && !Array.isArray(data.changed_proxy_ids))) {
          throw new Error('服务器返回的分配预览数据格式无效，请刷新设备数据后重试');
        }
        const currentView = agentSourceRouting[machineCode];
        if ((sourceRoutingDraftVersions.get(machineCode) || 0) !== draftVersion ||
            !currentView || Number(currentView.revision) !== expectedRevision || Number(data.revision) !== expectedRevision) {
          throw new Error('预览期间草稿或设备版本已变化，请重新预览');
        }
        sourceRoutingPreviews[machineCode] = {
          revision: Number(data.revision),
          draft_version: draftVersion,
          allocations: Array.isArray(data.allocations) ? data.allocations : [],
          added_proxy_ids: Array.isArray(data.added_proxy_ids) ? data.added_proxy_ids : [],
          removed_proxy_ids: Array.isArray(data.removed_proxy_ids) ? data.removed_proxy_ids : [],
          changed_proxy_ids: Array.isArray(data.changed_proxy_ids) ? data.changed_proxy_ids : [],
          assignments
        };
        delete sourceRoutingPreviewErrors[machineCode];
      } catch (e) {
        delete sourceRoutingPreviews[machineCode];
        sourceRoutingPreviewErrors[machineCode] = e.message || '预览来源路由失败';
        showMsg(sourceRoutingPreviewErrors[machineCode], 'error');
      } finally {
        sourceRoutingBusy[machineCode] = false;
      }
    };
    const saveAgentSourceRouting = async (code) => {
      const machineCode = String(code || '').trim();
      const preview = sourceRoutingPreviews[machineCode];
      if (!preview || sourceRoutingBusy[machineCode]) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '确认按预览结果更新该设备已授权代理的来源 IP 分配？此操作不会新增或撤销代理授权，也不会自动保存完整 YAML 或 Apply。',
          '确认保存设备代理分流',
          { type: 'warning', confirmButtonText: '确认保存', cancelButtonText: '取消' }
        );
        const currentView = agentSourceRouting[machineCode];
        const currentAssignments = (sourceRoutingDrafts[machineCode] || []).map(item => ({
          proxy_id: Number(item.proxy_id), pool_id: Number(item.pool_id), mode: item.mode
        }));
        if (!currentView ||
            (sourceRoutingDraftVersions.get(machineCode) || 0) !== Number(preview.draft_version) ||
            Number(currentView.revision) !== Number(preview.revision) ||
            JSON.stringify(currentAssignments) !== JSON.stringify(preview.assignments)) {
          invalidateSourceRoutingPreview(machineCode);
          showMsg('确认期间草稿或设备版本已变化，请重新预览后保存', 'warning');
          return;
        }
        sourceRoutingBusy[machineCode] = true;
        const response = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/source-routing', {
          method: 'PUT', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ expected_revision: Number(preview.revision), assignments: preview.assignments })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '保存设备代理分流失败');
        delete sourceRoutingPreviews[machineCode];
        await loadAgentSourceRouting(machineCode);
        showMsg(data.message || '设备代理分流已保存，等待管理员复核配置', 'success');
      } catch (e) {
        if (e !== 'cancel' && e !== 'close') showMsg(e.message || '保存设备代理分流失败', 'error');
      } finally {
        sourceRoutingBusy[machineCode] = false;
      }
    };

    const createAgentSourcePool = async (code) => {
      const machineCode = String(code || '').trim();
      const name = String(sourcePoolDraft.name || '').trim();
      const cidr = String(sourcePoolDraft.cidr || '').trim();
      if (!name || !cidr) return showMsg('请填写地址池名称和 IPv4 CIDR', 'warning');
      if (sourcePoolBusy[machineCode]) return;
      sourcePoolBusy[machineCode] = true;
      try {
        const response = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/source-pools', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ name, cidr })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '创建地址池失败');
        sourcePoolDraft.name = '';
        sourcePoolDraft.cidr = '';
        await loadAgentSourceRouting(machineCode);
        showMsg('设备地址池已创建', 'success');
      } catch (e) {
        showMsg(e.message || '创建设备地址池失败', 'error');
      } finally {
        sourcePoolBusy[machineCode] = false;
      }
    };
    const disableAgentSourcePool = async (code, pool) => {
      const machineCode = String(code || '').trim();
      if (!pool || sourcePoolBusy[machineCode]) return;
      try {
        await ElementPlus.ElMessageBox.confirm('停用地址池不会删除历史分配记录。请确认该地址池当前没有代理分配。', '停用地址池', { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' });
        sourcePoolBusy[machineCode] = true;
        const response = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/source-pools/' + encodeURIComponent(pool.id), {
          method: 'DELETE',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ expected_revision: pool.revision })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '停用地址池失败');
        await loadAgentSourceRouting(machineCode);
        showMsg('地址池已停用', 'success');
      } catch (e) {
        if (e !== 'cancel' && e !== 'close') showMsg(e.message || '停用地址池失败', 'error');
      } finally {
        sourcePoolBusy[machineCode] = false;
      }
    };

    const loadAgentsData = async () => {
      // Never overlap instance requests. Once data exists, refresh silently so
      // the current list and expanded cards remain mounted while the request runs.
      if (agentLoading.value || agentRefreshing.value) {
        // Keep one follow-up refresh when a heartbeat, binding event, or
        // manual refresh arrives while the authoritative list is in flight.
        agentListReloadQueued = true;
        return;
      }
      const revocationRevision = getAgentBindingRevision();
      const statusRevision = getAgentStatusRevision();
      let retryAfterRevocation = false;
      let retryAfterStatusEvent = false;
      const hasExistingData = agentEntries.value.length > 0;
      if (hasExistingData) agentRefreshing.value = true;
      else agentLoading.value = true;
      if (!hasExistingData) agentLoadError.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'agents.list.get' });
        const data = result.data;
        if (!data || typeof data !== 'object' || Array.isArray(data)) {
          throw new Error('服务器返回的 Agent 列表格式无效');
        }
        const firstAgent = Object.values(data).find(item => item && Number(item.server_time) > 0);
        if (firstAgent) syncServerClock(firstAgent.server_time);
        const list = adminAgentSnapshot.project(data, Math.floor(serverNowSeconds()), {
          isAgentHeartbeatOnline,
          normalizeTelemetryFields,
          normalizeMihomoVersion,
          formatAgentTimestamp
        });
        if (revocationRevision !== getAgentBindingRevision()) {
          // A revoke event arrived while this snapshot was loading. Discard it
          // and fetch a fresh authoritative snapshot after releasing the lock.
          retryAfterRevocation = true;
        } else if (statusRevision !== getAgentStatusRevision()) {
          // A live heartbeat arrived while this snapshot was in flight. Its
          // newer status must not be overwritten by the older list response.
          retryAfterStatusEvent = true;
        } else {
          agentEntries.value = list;
          if (!selectedAgentCode.value || !list.some(item => item.code === selectedAgentCode.value)) {
            selectedAgentCode.value = list.length ? list[0].code : '';
          }
          // Render the authoritative Agent list immediately. Proxy-mode data
          // is secondary and must not hold the first-render loading state open.
          if (page.value === 'instances') Promise.resolve().then(() => {
            loadMachineProxyModes(list);
            loadAgentConfigDetails(list);
          });
        }
      } catch (e) {
        if (!hasExistingData) {
          agentLoadError.value = '读取实例失败：网络连接异常，请检查主控服务和浏览器连接。';
        } else {
          consoleRef.warn('静默刷新实例失败，保留现有列表', e);
        }
        consoleRef.error('读取实例失败', e);
        if (!hasExistingData) agentEntries.value = [];
      } finally {
        agentLoading.value = false;
        agentRefreshing.value = false;
        if (retryAfterRevocation || retryAfterStatusEvent || agentListReloadQueued) {
          agentListReloadQueued = false;
          Promise.resolve().then(() => loadAgentsData());
        }
      }
    };

    const loadMachineProxyModes = async (items) => {
      const codes = Array.from(new Set((Array.isArray(items) ? items : [])
        .map(item => String(item && item.code || '').trim()).filter(Boolean)));
      if (!codes.length) return;
      if (machineProxyModesRequestActive) {
        codes.forEach(code => {
          if (machineProxyModesActiveCodes.has(code) || machineProxyModesQueuedCodes.has(code)) return;
          machineProxyModesQueuedCodes.add(code);
          machineProxyModeLoading[code] = true;
          delete machineProxyModeLoadErrors[code];
        });
        return;
      }
      machineProxyModesRequestActive = true;
      machineProxyModesActiveCodes.clear();
      codes.forEach(code => machineProxyModesActiveCodes.add(code));
      const generations = {};
      codes.forEach(code => {
        generations[code] = (Number(machineProxyModeLoadGeneration[code]) || 0) + 1;
        machineProxyModeLoadGeneration[code] = generations[code];
        machineProxyModeLoading[code] = true;
        delete machineProxyModeLoadErrors[code];
      });
      const isCurrent = code => machineProxyModeLoadGeneration[code] === generations[code];
      try {
        const res = await api('/api/v1/nodes/proxy-modes');
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || data.message || 'HTTP ' + res.status);
        if (!data || typeof data !== 'object' || Array.isArray(data) || codes.some(code => typeof data[code] !== 'string')) {
          throw new Error('服务器返回的代理模式数据格式无效或缺少设备模式');
        }
        codes.forEach(code => {
          if (!isCurrent(code)) return;
          machineProxyModes[code] = data[code];
          delete machineProxyModeLoadErrors[code];
        });
      } catch (e) {
        const message = e.message || '读取机器代理模式失败';
        codes.forEach(code => { if (isCurrent(code)) machineProxyModeLoadErrors[code] = message; });
        consoleRef.warn('批量读取机器代理模式失败', e);
      } finally {
        codes.forEach(code => {
          if (isCurrent(code) && !machineProxyModesQueuedCodes.has(code)) machineProxyModeLoading[code] = false;
        });
        machineProxyModesRequestActive = false;
        machineProxyModesActiveCodes.clear();
        if (machineProxyModesQueuedCodes.size > 0) {
          const queuedCodes = Array.from(machineProxyModesQueuedCodes);
          machineProxyModesQueuedCodes.clear();
          Promise.resolve().then(() => loadMachineProxyModes(queuedCodes.map(code => ({ code }))));
        }
      }
    };

    const saveMachineProxyMode = async (code) => {
      const machineCode = String(code || '').trim();
      if (!machineCode || savingMachineProxyMode[machineCode] || machineProxyModeLoading[machineCode] || machineProxyModeLoadErrors[machineCode]) return;
      const mode = String(machineProxyModes[machineCode] || '').trim();
      if (!['global', 'split', 'rule', 'return', 'game'].includes(mode)) {
        showMsg('机器代理模式尚未成功读取，请重新读取后再保存', 'warning');
        return;
      }
      savingMachineProxyMode[machineCode] = true;
      try {
        const res = await api('/api/v1/nodes/' + encodeURIComponent(machineCode) + '/proxy-mode', {
          method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ routing_mode: mode })
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || data.message || '保存机器代理模式失败');
        showMsg(data.message || '机器代理模式已保存', 'success');
      } catch (e) { showMsg(e.message || '保存机器代理模式失败', 'error'); await loadMachineProxyModes([{ code: machineCode }]); }
      finally { savingMachineProxyMode[machineCode] = false; }
    };


    const openAgentHostIsolation = async (code) => {
      const machineCode = String(code || '').trim();
      if (!machineCode) return;
      const generation = ++hostIsolationLoadGeneration;
      hostIsolationMachineCode.value = machineCode;
      hostIsolationDialog.value = true;
      hostIsolationLoading.value = true;
      hostIsolationError.value = '';
      hostIsolationState.value = null;
      hostIsolationAudit.value = [];
      hostIsolationInput.value = '';
      try {
        const [stateResponse, auditResponse] = await Promise.all([
          api('/api/v1/agents/' + encodeURIComponent(machineCode) + '/host-isolation'),
          api('/api/v1/agents/' + encodeURIComponent(machineCode) + '/host-isolation/audit?limit=30')
        ]);
        const stateData = await stateResponse.json().catch(() => ({}));
        if (!stateResponse.ok) throw new Error(stateData.error || stateData.message || '读取主机白名单失败');
        if (generation !== hostIsolationLoadGeneration || hostIsolationMachineCode.value !== machineCode) return;
        hostIsolationState.value = stateData;
        hostIsolationInput.value = [
          ...(stateData.policy?.trusted_sources?.ipv4 || []),
          ...(stateData.policy?.trusted_sources?.ipv6 || [])
        ].join('\n');
        const auditData = await auditResponse.json().catch(() => ({}));
        if (generation !== hostIsolationLoadGeneration || hostIsolationMachineCode.value !== machineCode) return;
        if (auditResponse.ok) hostIsolationAudit.value = Array.isArray(auditData.items) ? auditData.items : [];
      } catch (e) {
        if (generation === hostIsolationLoadGeneration && hostIsolationMachineCode.value === machineCode) {
          hostIsolationError.value = e.message || '读取主机白名单失败';
        }
      } finally {
        if (generation === hostIsolationLoadGeneration) hostIsolationLoading.value = false;
      }
    };

    const saveAgentHostIsolation = async (enabled = true) => {
      const machineCode = String(hostIsolationMachineCode.value || '').trim();
      const state = hostIsolationState.value;
      if (!machineCode || !state || hostIsolationSaving.value) return;
      if (!enabled && (!state.enabled || !windowRef.confirm('关闭后将删除该 Agent 主机上的 S5M 专属防护规则，Docker 已发布端口将不再受此白名单保护。确定关闭吗？'))) return;
      const parsed = hostIsolationParsed.value;
      if (enabled && parsed.invalid.length) {
        hostIsolationError.value = '第 ' + parsed.invalid.map(item => item.line).join('、') + ' 行格式无法识别，请检查后再保存。';
        return;
      }
      if (enabled && parsed.ipv4.length === 0 && parsed.ipv6.length === 0) {
        hostIsolationError.value = '白名单为空时保持网络隔离关闭；请至少添加一个 IPv4 或 IPv6 地址/CIDR。';
        return;
      }
      hostIsolationSaving.value = true;
      hostIsolationError.value = '';
      try {
        const response = await api('/api/v1/agents/' + encodeURIComponent(machineCode) + '/host-isolation', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            expected_generation: Number(state.generation) || 0,
            enabled,
            policy: enabled
              ? { version: 1, trusted_sources: { ipv4: parsed.ipv4, ipv6: parsed.ipv6 } }
              : state.policy
          })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '保存主机白名单失败');
        showMsg(enabled ? '白名单已保存并排队，等待 Agent 验证。' : '关闭隔离命令已排队，等待 Agent 确认清理完成。', 'success');
        if (hostIsolationMachineCode.value === machineCode) await openAgentHostIsolation(machineCode);
        await loadAgentsData();
      } catch (e) {
        if (hostIsolationMachineCode.value === machineCode) {
          hostIsolationError.value = e.message || '保存主机白名单失败';
          showMsg(hostIsolationError.value, 'error');
        }
      } finally {
        hostIsolationSaving.value = false;
      }
    };

    const retryAgentHostIsolation = async () => {
      const machineCode = String(hostIsolationMachineCode.value || '').trim();
      if (hostIsolationRetrying.value || !machineCode) return;
      hostIsolationRetrying.value = true;
      hostIsolationError.value = '';
      try {
        const response = await api('/api/v1/agents/' + encodeURIComponent(machineCode) + '/host-isolation/retry', { method: 'POST' });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '重试排队失败');
        showMsg('重试命令已排队，等待 Agent 在线执行。', 'success');
        if (hostIsolationMachineCode.value === machineCode) await openAgentHostIsolation(machineCode);
        await loadAgentsData();
      } catch (e) {
        if (hostIsolationMachineCode.value === machineCode) hostIsolationError.value = e.message || '重试排队失败';
      } finally {
        hostIsolationRetrying.value = false;
      }
    };

    const generateAgentToken = async () => {
      if (!newMachineCode.value) return showMsg('请输入机器码', 'warning');
      generating.value = true;
      try {
        const machineCode = String(newMachineCode.value || '').trim();
        if (!machineCode) throw new Error('请输入机器码');
        const result = await sendBrowserWSControl({ type: 'agent.binding.generate', machine_code: machineCode });
        const data = result && result.data && typeof result.data === 'object' ? result.data : result;
        if (!data || typeof data !== 'object' || Array.isArray(data) || typeof data.token !== 'string' || !data.token.trim()) {
          throw new Error((data && (data.error || data.message)) || '服务器未返回有效 Token');
        }
        generatedToken.value = data.token;
        newMachineCode.value = '';
        await loadAgentsData();
      } catch (e) { showMsg(e.message || '网络错误', 'error'); }
      finally { generating.value = false; }
    };

    const loadAgentKernelUpdateInfo = async () => {
      const machineCode = String(kernelUpdateMachineCode.value || '').trim();
      if (!machineCode) return;
      const generation = ++kernelUpdateLoadGeneration;
      kernelUpdateInfoLoading.value = true;
      kernelUpdateInfo.value = null;
      kernelUpdateVersion.value = '';
      kernelUpdateSHA256.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'agent.mihomo.update-info', machine_code: machineCode });
        const data = result.data || result;
        if (generation !== kernelUpdateLoadGeneration || kernelUpdateMachineCode.value !== machineCode) return;
        kernelUpdateInfo.value = data;
        kernelUpdateVersion.value = String(data.latest_version || '');
        kernelUpdateSHA256.value = String(data.sha256 || '').toLowerCase();
      } catch (e) {
        if (generation === kernelUpdateLoadGeneration && kernelUpdateMachineCode.value === machineCode) {
          kernelUpdateInfo.value = { error: e.message || '查询官方版本失败' };
        }
      } finally {
        if (generation === kernelUpdateLoadGeneration) kernelUpdateInfoLoading.value = false;
      }
    };

    const openAgentKernelUpdate = (code) => {
      ++kernelUpdateLoadGeneration;
      kernelUpdateInfoLoading.value = false;
      kernelUpdateMachineCode.value = String(code || '').trim();
      kernelUpdateVersion.value = '';
      kernelUpdateSHA256.value = '';
      kernelUpdateInfo.value = null;
      kernelUpdateDialog.value = Boolean(kernelUpdateMachineCode.value);
      if (kernelUpdateDialog.value) loadAgentKernelUpdateInfo();
    };

    const queueAgentKernelUpdate = async () => {
      const machineCode = String(kernelUpdateMachineCode.value || '').trim();
      const generation = kernelUpdateLoadGeneration;
      const version = String(kernelUpdateVersion.value || '').trim();
      const sha256 = String(kernelUpdateSHA256.value || '').trim().toLowerCase();
      if (!machineCode) return showMsg('请先选择目标 Agent', 'warning');
      if (kernelUpdateInfoLoading.value) return showMsg('正在查询官方版本和校验值，请稍候', 'warning');
      if (kernelUpdateInfo.value && kernelUpdateInfo.value.error) return showMsg('请先成功获取官方更新信息', 'warning');
      if (!/^v\d+\.\d+\.\d+$/.test(version)) return showMsg('官方版本信息无效，请重新查询', 'warning');
      if (!/^[a-f0-9]{64}$/.test(sha256)) return showMsg('官方 SHA-256 信息无效，请重新查询', 'warning');
      if (queueingKernelUpdate.value) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '确认将 Agent ' + machineCode + '（' + (kernelUpdateInfo.value?.arch || '未知架构') + '）从 ' + (kernelUpdateInfo.value?.current_version || '未知版本') + ' 更新到官方稳定版 ' + version + '？Agent 在线时会下载、校验并测试新内核后应用。',
          '确认更新 Mihomo 内核',
          { type: 'warning', confirmButtonText: '一键更新', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      if (generation !== kernelUpdateLoadGeneration || kernelUpdateMachineCode.value !== machineCode) return;
      queueingKernelUpdate.value = true;
      try {
        const data = await sendBrowserWSControl({
          type: 'agent.mihomo.update',
          machine_code: machineCode,
          version,
          sha256
        });
        if (kernelUpdateMachineCode.value === machineCode) kernelUpdateDialog.value = false;
        showMsg(data.message || '更新任务已排队；Agent 在线时将执行', 'success');
      } catch (e) {
        showMsg(e.message || '排队更新失败', 'error');
      } finally {
        queueingKernelUpdate.value = false;
      }
    };

    const editAgentRemark = async (item) => {
      const machineCode = String(item && item.code || '').trim();
      if (!machineCode) return;
      try {
        const result = await ElementPlus.ElMessageBox.prompt(
          '备注名仅用于管理后台识别设备，不会修改主机名、机器码或 Agent 身份。留空可清除备注。',
          '设置设备备注名',
          { inputValue: String(item.remark || ''), inputPlaceholder: '例如：新加坡边缘节点',
            inputValidator: value => String(value || '').trim().length <= 64 || '备注名不能超过 64 个字符',
            confirmButtonText: '保存', cancelButtonText: '取消' }
        );
        await sendBrowserWSControl({ type: 'agent.remark.set', machine_code: machineCode, remark: String(result.value || '').trim() });
        await loadAgentsData();
        showMsg('设备备注名已保存', 'success');
      } catch (e) { if (e !== 'cancel' && e !== 'close') showMsg(e.message || '保存设备备注名失败', 'error'); }
    };
    const deleteAgent = async (code) => {
      if (!windowRef.confirm('确定删除机器码 "' + code + '" 的 Token？')) return;
      try {
        await sendBrowserWSControl({ type: 'agent.binding.revoke', machine_code: code });
        if (selectedConfigNode.value === code) { selectedConfigNode.value = ''; configYaml.value = ''; }
        await loadAgentsData();
        showMsg('已撤销绑定；旧 Token 已失效', 'success');
      } catch (e) { showMsg(e.message || '删除失败', 'error'); }
    };

    const rotateAgentSubscriptionToken = async (code) => {
      if (subscriptionTokenBusy[code]) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '重新生成后，机器 ' + code + ' 的旧订阅链接将立即失效。确认继续？',
          '生成/轮换设备订阅链接',
          { type: 'warning', confirmButtonText: '生成并复制', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      subscriptionTokenBusy[code] = true;
      try {
        const response = await windowRef.fetch('/api/v1/agents/' + encodeURIComponent(code) + '/subscription-token', {
          method: 'POST',
          headers: authHeaders()
        });
        const data = await response.json().catch(() => ({}));
        if (response.status === 401) { logout(); throw new Error('登录已失效，请重新登录'); }
        if (!response.ok || !data.token) throw new Error(data.error || '生成设备订阅链接失败');
        const url = new windowRef.URL('/api/v1/subscribe', windowRef.location.href);
        url.searchParams.set('token', data.token);
        await safeCopy(url.toString());
      } catch (e) {
        showMsg(e.message || '生成设备订阅链接失败', 'error');
      } finally {
        subscriptionTokenBusy[code] = false;
      }
    };


    return Object.freeze({
      newMachineCode, generatedToken, generating, agentEntries, agentLoadError, agentLoading, agentRefreshing,
      agentSearch, agentStatusFilter, filteredAgentEntries, selectedAgentCode, selectedAgent,
      visibleAgentEntries, showMoreAgentEntries, selectAgentDevice, findAgentEntryIndex,
      agentConfigDetails, agentConfigLoading, agentConfigErrors, agentConfigStatus, agentMihomoStatus,
      loadAgentConfigDetail, loadAgentConfigDetails, invalidateAgentConfigDetail,
      agentSourceRouting, agentSourceRoutingLoading, agentSourceRoutingErrors, sourcePoolDraft, sourcePoolBusy,
      sourceRoutingDrafts, sourceRoutingBulkDrafts, sourceRoutingPreviews, sourceRoutingPreviewErrors, sourceRoutingBusy, loadAgentSourceRouting,
      sourcePoolAllocationCount, sourceProxyAssignment, isSourceProxySelected, invalidateSourceRoutingPreview,
      toggleSourceProxy, toggleAllSourceProxies, sourceRoutingSelectableProxyIDs, sourceRoutingAllProxiesSelected,
      setSourceProxyPool, setSourceProxyMode, sourceRoutingSelectedCount, applySourceProxyBulkSettings, previewAgentSourceRouting,
      saveAgentSourceRouting, createAgentSourcePool, disableAgentSourcePool,
      agentSessionHistory, appendAgentSessionHistory, appendAgentCommandHistory, clearAgentSessionHistory,
      machineProxyModes, savingMachineProxyMode, machineProxyModeLoadErrors, machineProxyModeLoading,
      loadMachineProxyModes, saveMachineProxyMode,
      hostIsolationDialog, hostIsolationMachineCode, hostIsolationLoading, hostIsolationSaving,
      hostIsolationRetrying, hostIsolationError, hostIsolationState, hostIsolationInput, hostIsolationAudit,
      hostIsolationParsed, openAgentHostIsolation, saveAgentHostIsolation, retryAgentHostIsolation,
      kernelUpdateDialog, kernelUpdateMachineCode, kernelUpdateVersion, kernelUpdateSHA256,
      kernelUpdateInfo, kernelUpdateInfoLoading, queueingKernelUpdate,
      openAgentKernelUpdate, loadAgentKernelUpdateInfo, queueAgentKernelUpdate,
      loadAgentsData, generateAgentToken, editAgentRemark, deleteAgent, rotateAgentSubscriptionToken,
      subscriptionTokenBusy
    });
  };
  root.S5MAdminAgents = Object.freeze({ createAgents });
})(window);
