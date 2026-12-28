const { createApp, ref, reactive, onMounted, onUnmounted, computed, watch, nextTick } = Vue;

createApp({
  setup() {
    const page = ref('dashboard');
    const isCompactViewport = ref(typeof window !== 'undefined' && window.innerWidth <= 760);
    const updateCompactViewport = () => {
      if (typeof window === 'undefined') return;
      const compact = window.innerWidth <= 760;
      if (compact !== isCompactViewport.value) isCompactViewport.value = compact;
    };
    const navItems = [
      { key: 'dashboard', label: '系统概览', icon: ElementPlusIconsVue.DataBoard },
      { key: 'proxies', label: '代理管理', icon: ElementPlusIconsVue.Connection },
      { key: 'instances', label: '节点设备管理', icon: ElementPlusIconsVue.Monitor },
      { key: 'config', label: '配置管理', icon: ElementPlusIconsVue.Setting },
      { key: 'templates', label: 'Mihomo 模板', icon: ElementPlusIconsVue.Document },
      { key: 'system', label: '系统运维', icon: ElementPlusIconsVue.Cpu }
    ];
    const pageTitle = computed(() => (navItems.find(item => item.key === page.value) || navItems[0]).label);
    const themeOptions = [
      { key: 'light', label: '经典浅色' },
      { key: 'dark', label: '深色专业' },
      { key: 'soft', label: '柔和灰白' },
      { key: 'ocean', label: '蓝色科技' }
    ];
    // Browser storage can be disabled or blocked (private mode / strict privacy settings).
    // Keep the console usable for the current tab when persistence is unavailable.
    const safeStorage = {
      get(key) {
        try { return window.localStorage.getItem(key) || ''; } catch (_) { return ''; }
      },
      set(key, value) {
        try { window.localStorage.setItem(key, String(value)); return true; } catch (_) { return false; }
      },
      remove(key) {
        try { window.localStorage.removeItem(key); } catch (_) {}
      }
    };
    const storedTheme = safeStorage.get('s5m_admin_theme');
    const theme = ref(['light', 'dark', 'soft', 'ocean'].includes(storedTheme) ? storedTheme : 'light');
    const currentThemeLabel = computed(() => (themeOptions.find(item => item.key === theme.value) || themeOptions[0]).label);
    const setTheme = (value) => {
      if (!themeOptions.some(item => item.key === value)) return;
      theme.value = value;
    };
    watch(theme, value => {
      document.documentElement.setAttribute('data-s5m-theme', value);
      safeStorage.set('s5m_admin_theme', value);
    }, { immediate: true });
    const token = ref(safeStorage.get('s5m_next_token'));
    const loginUser = ref('admin');
    const loginPass = ref('');
    const loggingIn = ref(false);
    const currentUser = ref(safeStorage.get('s5m_next_user'));
    const mustChangePassword = ref(safeStorage.get('s5m_must_change_password') === '1');
    const pwdDialog = ref(mustChangePassword.value);
    const pwdSaving = ref(false);
    const pwdForm = reactive({ old: '', new: '', confirm: '' });

    const overview = ref({});
    const loadingOverview = ref(false);
    const overviewLoadError = ref('');
    const TELEMETRY_FRESHNESS_MS = 15000;
    // Telemetry freshness is based only on the server receive timestamp. Agent
    // heartbeat and Agent wall-clock sample timestamps are not substitutes.
    const isTelemetryFresh = (node, now = serverNowMilliseconds()) => {
      const receivedAt = Number(node && (node.telemetryUpdatedAt || node.telemetry_updated_at_ms)) || 0;
      return node && node.telemetryStale !== true && node.telemetry_stale !== true
        && receivedAt > 0 && now >= receivedAt && now - receivedAt <= TELEMETRY_FRESHNESS_MS;
    };
    const isAgentHeartbeatOnline = (lastSeen, now) => {
      const ageSeconds = Number(now) - Number(lastSeen);
      return Number(lastSeen) > 0 && Number.isFinite(ageSeconds) && ageSeconds >= -30 && ageSeconds <= 90;
    };

    const formatAgentTimestamp = (unixSeconds) => {
      const seconds = Number(unixSeconds);
      if (!Number.isFinite(seconds) || seconds <= 0) return '';
      const date = new Date(seconds * 1000);
      if (!Number.isFinite(date.getTime())) return '';
      const pad = value => String(value).padStart(2, '0');
      return date.getFullYear() + '/' + pad(date.getMonth() + 1) + '/' + pad(date.getDate()) + ' ' +
        pad(date.getHours()) + ':' + pad(date.getMinutes()) + ':' + pad(date.getSeconds());
    };
    const normalizeTelemetryFields = (status, receivedAt) => {
      const timestamp = Number(receivedAt) || Number(status.telemetry_received_at_ms) || 0;
      const stale = status.telemetry_stale === true || !isTelemetryFresh({ telemetryUpdatedAt: timestamp });
      return {
        connections: stale ? 0 : Math.max(0, Number(status.connections) || 0),
        uploadSpeed: stale ? 0 : Math.max(0, Number(status.upload_speed) || 0),
        downloadSpeed: stale ? 0 : Math.max(0, Number(status.download_speed) || 0),
        uploadTotal: Math.max(0, Number(status.upload_total) || 0),
        downloadTotal: Math.max(0, Number(status.download_total) || 0),
        telemetryError: [status.traffic_error, status.connections_error].filter(Boolean).join('；'),
        telemetryStale: stale,
        telemetrySampledAt: Number(status.telemetry_sampled_at_ms) > 0 ? Number(status.telemetry_sampled_at_ms) : 0,
        telemetryUpdatedAt: timestamp
      };
    };
    const withRemoteNodeCounts = (current, nodes) => {
      // Count both aggregates in one pass. This runs on live heartbeat and
      // telemetry updates, so avoid two filter passes and their temporary arrays.
      let online = 0;
      let mihomoHealthy = 0;
      for (const node of nodes) {
        if (node.online !== true) continue;
        online++;
        if (node.healthy === true) mihomoHealthy++;
      }
      return { ...current, remote_nodes: nodes, agent_online: online, remote_online: online,
        mihomo_healthy: mihomoHealthy, remote_mihomo_healthy: mihomoHealthy };
    };
    const expireStaleRemoteNodes = (nodes, now) => {
      let updatedNodes = null;
      let online = 0;
      let mihomoHealthy = 0;
      for (let index = 0; index < nodes.length; index++) {
        const node = nodes[index];
        let updated = node;
        if (node.online === true && !isAgentHeartbeatOnline(node.last_seen, now)) {
          updated = { ...node, online: false, healthy: false, mihomo_api_online: false, connections: 0, uploadSpeed: 0, downloadSpeed: 0 };
        } else if (node.online === true && !isTelemetryFresh(node) &&
            (node.telemetryStale !== true || Number(node.connections) !== 0 ||
             Number(node.uploadSpeed) !== 0 || Number(node.downloadSpeed) !== 0)) {
          updated = { ...node, telemetryStale: true, connections: 0, uploadSpeed: 0, downloadSpeed: 0 };
        }
        if (updated !== node) {
          if (updatedNodes === null) updatedNodes = nodes.slice();
          updatedNodes[index] = updated;
        }
        if (updated.online === true) {
          online++;
          if (updated.healthy === true) mihomoHealthy++;
        }
      }
      return {
        nodes: updatedNodes || nodes,
        changed: updatedNodes !== null,
        online,
        mihomoHealthy
      };
    };

    // Aggregate only remote Agent Mihomo telemetry; never mix in controller-local traffic.
    const traffic = computed(() => {
      const nodes = Array.isArray(overview.value.remote_nodes) ? overview.value.remote_nodes : [];
      const now = serverNowMilliseconds();
      const totals = { up: 0, down: 0, conns: 0, uploadTotal: 0, downloadTotal: 0, contributingNodes: 0 };
      nodes.forEach(node => {
        totals.uploadTotal += Math.max(0, Number(node.uploadTotal) || 0);
        totals.downloadTotal += Math.max(0, Number(node.downloadTotal) || 0);
        if (node.online === true && node.healthy === true && isTelemetryFresh(node, now)) {
          totals.up += Math.max(0, Number(node.uploadSpeed) || 0);
          totals.down += Math.max(0, Number(node.downloadSpeed) || 0);
          totals.conns += Math.max(0, Number(node.connections) || 0);
          totals.contributingNodes++;
        }
      });
      return totals;
    });
    const realtimeStatus = ref('disconnected');
    let browserEventsSocket = null;
    let browserEventsRetryTimer = null;
    let browserEventsStopped = false;
    let browserEventsConnecting = false;
    let browserEventsGeneration = 0;
    let browserEventsRetryAttempt = 0;
    let browserEventsStableTimer = null;
    let browserEventsTicketController = null;
    let browserEventsConnectTimer = null;
    let staleStatusTimer = null;
    const browserWSRequests = new Map();
    const telemetryLastRenderAt = new Map();
    const telemetryLastReceivedAt = new Map();
    const telemetryLastSeq = new Map();
    let overviewTimer = null;
    let overviewReloadQueued = false;
    let agentListReloadQueued = false;
    let proxyReloadQueued = false;
    let overviewResyncRequested = false;
    const proxies = ref([]);
    const loadingProxies = ref(false);
    const proxyLoadError = ref('');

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
    const overviewRemoteNodeIndexes = new WeakMap();
    const findOverviewRemoteNodeIndex = (nodes, machineCode) => {
      const code = String(machineCode || '');
      if (!code || !Array.isArray(nodes)) return -1;
      let indexes = overviewRemoteNodeIndexes.get(nodes);
      if (!indexes) {
        indexes = new Map();
        for (let index = 0; index < nodes.length; index++) {
          const nodeCode = String(nodes[index] && nodes[index].machine_code || '');
          if (nodeCode && !indexes.has(nodeCode)) indexes.set(nodeCode, index);
        }
        overviewRemoteNodeIndexes.set(nodes, indexes);
      }
      return indexes.has(code) ? indexes.get(code) : -1;
    };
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
    const agentSourceRouting = reactive({});
    const agentSourceRoutingLoading = reactive({});
    const agentSourceRoutingErrors = reactive({});
    const agentSourceRoutingGenerations = new Map();
    const agentSourceRoutingRequestsActive = new Set();
    const agentSourceRoutingRequestsQueued = new Set();
    const sourcePoolDraft = reactive({ name: '', cidr: '' });
    const sourcePoolBusy = reactive({});
    const sourceRoutingDrafts = reactive({});
    const sourceRoutingPreviews = reactive({});
    const sourceRoutingBusy = reactive({});
    const agentSessionHistory = ref([]);
    let agentSessionHistorySequence = 0;
    const agentCommandHistoryKeys = new Set();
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
      if (!key || agentConfigLoading[key]) return { label: '读取中', className: 'is-pending' };
      if (agentConfigErrors[key]) return { label: '读取失败', className: 'is-error' };
      const detail = agentConfigDetails[key];
      if (!detail) return { label: '未读取', className: 'is-muted' };
      if (detail.needsReview) return { label: '待复核', className: 'is-warning' };
      return detail.hasConfig ? { label: '已加载', className: 'is-good' } : { label: '未配置', className: 'is-muted' };
    };
    const agentMihomoStatus = (item) => {
      if (!item || !item.online) return '设备离线，状态未知';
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
        const matchesStatus = agentStatusFilter.value === 'all'
          || (agentStatusFilter.value === 'online' && item.online)
          || (agentStatusFilter.value === 'offline' && !item.online)
          || (agentStatusFilter.value === 'authorized' && item.authorized)
          || (agentStatusFilter.value === 'unauthorized' && !item.authorized);
        return matchesQuery && matchesStatus;
      });
    });
    const selectedAgent = computed(() => filteredAgentEntries.value.find(item => item.code === selectedAgentCode.value) || null);
    watch(selectedAgentCode, code => {
      sourcePoolDraft.name = '';
      sourcePoolDraft.cidr = '';
      if (page.value === 'instances' && code) loadAgentSourceRouting(code);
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
    const invalidateAgentConfigDetail = (code) => {
      const key = String(code || '').trim();
      if (!key) return;
      agentConfigLoadGenerations.set(key, (agentConfigLoadGenerations.get(key) || 0) + 1);
      agentConfigLoading[key] = false;
      delete agentConfigDetails[key];
      delete agentConfigErrors[key];
    };
    const loadAgentConfigDetail = async (code) => {
      const key = String(code || '').trim();
      if (!key || agentConfigLoading[key]) return;
      const generation = (agentConfigLoadGenerations.get(key) || 0) + 1;
      agentConfigLoadGenerations.set(key, generation);
      agentConfigLoading[key] = true;
      delete agentConfigErrors[key];
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.get', machine_code: key });
        const data = result.data || result;
        if (agentConfigLoadGenerations.get(key) !== generation) return;
        agentConfigDetails[key] = {
          needsReview: data.needs_review === true,
          reviewReason: String(data.review_reason || ''),
          candidateSHA: String(data.candidate_sha256 || ''),
          hasConfig: typeof data.config_yaml === 'string' && data.config_yaml.trim().length > 0,
          loadedAt: Date.now()
        };
      } catch (error) {
        if (agentConfigLoadGenerations.get(key) === generation) {
          agentConfigErrors[key] = error && error.message ? error.message : '读取设备配置状态失败。';
        }
      } finally {
        if (agentConfigLoadGenerations.get(key) === generation) agentConfigLoading[key] = false;
      }
    };
    const retryingNodeConfigSync = ref(false);
    const configYaml = ref('');
    const savedConfigYaml = ref('');
    const candidateConfigSHA256 = ref('');
    const configLoading = ref(false);
    const configLoadError = ref('');
    const applyingConfig = ref(false);
    const configTunEnabled = ref(false);
    const configDnsEnabled = ref(false);
    const configIpv6Enabled = ref(true);
    const selectedConfigNode = ref('');
    const savingConfig = ref(false);
    watch(selectedConfigNode, (code) => {
      configYaml.value = '';
      savedConfigYaml.value = '';
      candidateConfigSHA256.value = '';
      syncConfigQuickSettingsFromYaml();
      if (code && String(code).trim()) loadNodeConfig();
    });
    let nodeConfigLoadGeneration = 0;
    const publishing = ref(false);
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
    const systemLogs = ref('');
    const loadingSystemLogs = ref(false);
    let systemLogsReloadQueued = false;
    const restoringBackup = ref(false);
    const dnsBootstrapResolversText = ref('');
    const dnsDefaultResolversText = ref('');
    const dnsSettingsLoading = ref(false);
    const dnsSettingsSaving = ref(false);
    const dnsSettingsLoadError = ref('');
    let dnsSettingsLoadGeneration = 0;

    const templateProfiles = ref([]);
    const selectedTemplateID = ref('default');
    const loadedTemplateID = ref('');
    const templateCreateID = ref('');
    const templateCreateName = ref('');
    const templateCreatePlatform = ref('any');
    const templateCreating = ref(false);
    const templateSelectedNodeCodes = ref([]);
    const templateBatchResults = ref([]);
    const templateDraftYaml = ref('');
    const templateSavedYaml = ref('');
    const templateCurrentVersion = ref(0);
    const templateVersions = ref([]);
    const templateNodes = ref([]);
    const templateSelectedNode = ref('');
    const templatePublishNote = ref('');
    const templateLoading = ref(false);
    const templateBusy = ref(false);
    const templateLoadError = ref('');
    const templateValidation = ref(null);
    let templateLoadGeneration = 0;
    let templateLoadPromise = null;
    let templateLoadQueued = false;

    const proxyDialog = ref(false);
    const proxyForm = reactive({ id: 0, name: '', type: 'socks5', server: '', port: 1080, machine_codes: [], enabled: true, username: '', password: '', extra_json: '{}' });
    const savingProxy = ref(false);
    const machineProxyModes = reactive({});
    const savingMachineProxyMode = reactive({});
    const machineProxyModeLoadErrors = reactive({});
    const machineProxyModeLoading = reactive({});
    const machineProxyModeLoadGeneration = reactive({});
    let machineProxyModesRequestActive = false;
    const machineProxyModesActiveCodes = new Set();
    const machineProxyModesQueuedCodes = new Set();

    const showImport = ref(false);
    const importTab = ref('text');
    const importText = ref('');
    const importing = ref(false);
    const importMachineCodes = ref([]);
    const selectedProxyIds = ref([]);
    const selectedProxyIdSet = computed(() => new Set(selectedProxyIds.value.map(Number)));
    const proxyTableRef = ref(null);
    const allFilteredProxiesSelected = computed(() => filteredProxies.value.length > 0 && filteredProxies.value.every(row => selectedProxyIdSet.value.has(Number(row.id))));
    const bulkMachineCodes = ref([]);
    const bulkProxyBusy = ref(false);

    // ======== 分组管理逻辑 ========
    const activeGroup = ref('ALL');
    
    // Proxy authorization is sourced only from explicit N:M binding data.
    const availableMachineCodes = computed(() => Array.from(new Set(
      agentEntries.value.filter(agent => agent.authorized === true).map(agent => String(agent.code || '').trim()).filter(Boolean)
    )).sort());
    const proxyGroupCodes = computed(() => Array.from(new Set(
      proxies.value.flatMap(proxy => Array.isArray(proxy.machine_codes) ? proxy.machine_codes : []).map(code => String(code || '').trim()).filter(Boolean)
    )).sort());
    const agentEntryByCode = computed(() => {
      const map = {};
      agentEntries.value.forEach(item => { if (item && item.code) map[item.code] = item; });
      return map;
    });
    const machineCodeOptionLabel = (code) => {
      const item = agentEntryByCode.value[code];
      if (!item) return code + '（设备信息暂不可用）';
      return code + (item.hostname ? ' · ' + item.hostname : '') + (item.online ? '（在线）' : '（离线）');
    };
    const machineCodeStatus = (code) => {
      const item = agentEntryByCode.value[code];
      if (!item) return '未找到已授权的节点实例';
      return (item.online ? '在线' : '离线') + (item.hostname ? ' · ' + item.hostname : '');
    };
    const buildMachineProxyCounts = (items) => {
      const counts = Object.create(null);
      (Array.isArray(items) ? items : []).forEach(proxy => {
        const codes = new Set((Array.isArray(proxy && proxy.machine_codes) ? proxy.machine_codes : [])
          .map(code => String(code || '').trim()).filter(Boolean));
        codes.forEach(code => { counts[code] = (counts[code] || 0) + 1; });
      });
      return counts;
    };
    // Build the reverse binding index once per proxy-list change. Instance cards
    // call this accessor more than once per row, so scanning every proxy during
    // each render would otherwise multiply work by instances × proxies.
    const machineProxyCounts = computed(() => buildMachineProxyCounts(proxies.value));
    const getMachineProxyCount = (code) => machineProxyCounts.value[String(code || '').trim()] || 0;
    // Do not infer whether a dedicated YAML exists from the proxy count.
    // The node-config GET endpoint may initialize a default YAML on first access.
    const nodeConfigState = () => '可在配置管理中查看/编辑';
    const openProxiesForMachine = (code) => {
      activeGroup.value = code;
      switchPage('proxies');
    };
    const openNodeConfigForMachine = (code) => {
      switchPage('config');
      selectedConfigNode.value = code;
    };

    const filteredProxies = computed(() => {
      if (activeGroup.value === 'ALL') return proxies.value;
      if (activeGroup.value === 'UNBOUND') return proxies.value.filter(p => !(Array.isArray(p.machine_codes) && p.machine_codes.length));
      return proxies.value.filter(p => (Array.isArray(p.machine_codes) ? p.machine_codes : []).some(code => String(code || '').trim() === String(activeGroup.value || '').trim()));
    });

    const getUnboundCount = () => proxies.value.filter(p => !(Array.isArray(p.machine_codes) && p.machine_codes.length)).length;
    // =============================

    // Normalize upstream Mihomo version strings before the UI adds its display prefix.
    // Accept plain versions and repeated v/V prefixes without rendering vv1.19.33.
    const normalizeMihomoVersion = (value) => {
      return String(value || '').trim().replace(/^(?:v)+/i, '');
    };

    const fmtBytes = (n) => {
      n = Number(n) || 0;
      if (n < 1024) return n + ' B';
      const units = ['KB','MB','GB','TB'];
      let i = -1;
      do { n /= 1024; i++; } while (n >= 1024 && i < units.length - 1);
      return n.toFixed(2) + ' ' + units[i];
    };

    const fmtSpeed = (n) => {
      n = Math.max(0, Number(n) || 0);
      if (n < 1024) return n.toFixed(0) + ' B/s';
      if (n < 1024 * 1024) return (n / 1024).toFixed(2) + ' KB/s';
      if (n < 1024 * 1024 * 1024) return (n / (1024 * 1024)).toFixed(2) + ' MB/s';
      return (n / (1024 * 1024 * 1024)).toFixed(2) + ' GB/s';
    };

    const authHeaders = (extra) => Object.assign({ 'Authorization': 'Bearer ' + token.value }, extra || {});
    const showMsg = (msg, type) => { ElementPlus.ElMessage({ message: msg, type: type || 'info', duration: 3000 }); };

    async function api(path, opts) {
      opts = opts || {};
      opts.headers = authHeaders(opts.headers || {});
      const res = await fetch(path, opts);
      if (res.status === 401) { logout(); throw new Error('登录已失效'); }
      return res;
    }

    const loadAgentSourceRouting = async (code) => {
      const machineCode = String(code || '').trim();
      if (!machineCode) return;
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
        delete sourceRoutingPreviews[machineCode];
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
    const invalidateSourceRoutingPreview = (code) => { delete sourceRoutingPreviews[String(code || '')]; };
    const toggleSourceProxy = (code, proxyID, checked) => {
      const machineCode = String(code || '');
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
      const item = sourceProxyAssignment(code, proxyID);
      if (item) item.pool_id = Number(poolID) || 0;
      invalidateSourceRoutingPreview(code);
    };
    const setSourceProxyMode = (code, proxyID, mode) => {
      const item = sourceProxyAssignment(code, proxyID);
      if (item) item.mode = mode;
      invalidateSourceRoutingPreview(code);
    };
    const previewAgentSourceRouting = async (code) => {
      const machineCode = String(code || '').trim();
      const view = agentSourceRouting[machineCode];
      if (!view || sourceRoutingBusy[machineCode]) return;
      sourceRoutingBusy[machineCode] = true;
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
        sourceRoutingPreviews[machineCode] = { ...data, assignments };
      } catch (e) {
        delete sourceRoutingPreviews[machineCode];
        showMsg(e.message || '预览来源路由失败', 'error');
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
          '确认按预览结果更新该设备的代理授权与来源 IP 分配？此操作只更新主控端策略，不会自动保存完整 YAML 或 Apply。',
          '确认保存设备代理分流',
          { type: 'warning', confirmButtonText: '确认保存', cancelButtonText: '取消' }
        );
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

    async function parseErr(res) {
      try { const d = await res.json(); return d.error || d.message || ('HTTP ' + res.status); }
      catch (e) { return 'HTTP ' + res.status; }
    }

    const sendBrowserWSControl = (payload) => new Promise((resolve, reject) => {
      const socket = browserEventsSocket;
      if (!socket || socket.readyState !== WebSocket.OPEN || realtimeStatus.value !== 'connected') {
        reject(new Error('实时通道未连接；请等待 WebSocket 恢复后重试'));
        return;
      }
      const requestId = (window.crypto && typeof window.crypto.randomUUID === 'function')
        ? window.crypto.randomUUID()
        : String(Date.now()) + '-' + Math.random().toString(16).slice(2);
      const timeout = setTimeout(() => {
        browserWSRequests.delete(requestId);
        reject(new Error('实时操作等待超时，请刷新节点状态后确认任务是否已排队'));
      // Server deadline starts at enqueue and includes queue/slot waits (30s).
      // Leave room for the bounded response write before declaring the result unknown.
      }, 36000);
      browserWSRequests.set(requestId, {
        resolve: (value) => { clearTimeout(timeout); resolve(value); },
        reject: (error) => { clearTimeout(timeout); reject(error); }
      });
      try { socket.send(JSON.stringify({ ...payload, request_id: requestId })); }
      catch (error) {
        clearTimeout(timeout);
        browserWSRequests.delete(requestId);
        reject(new Error('发送实时操作失败：' + (error.message || 'WebSocket 已断开')));
      }
    });

    const rejectPendingBrowserWSRequests = (message) => {
      for (const [requestId, pending] of browserWSRequests.entries()) {
        browserWSRequests.delete(requestId);
        pending.reject(new Error(message));
      }
    };

    const scheduleBrowserEventsReconnect = () => {
      if (browserEventsStopped || !token.value || browserEventsRetryTimer !== null) return;
      browserEventsRetryAttempt += 1;
      const exponent = Math.min(browserEventsRetryAttempt - 1, 5);
      const baseDelay = Math.min(30000, 1000 * Math.pow(2, exponent));
      const delay = Math.min(30000, Math.floor(baseDelay * (0.8 + Math.random() * 0.4)));
      browserEventsRetryTimer = setTimeout(() => {
        browserEventsRetryTimer = null;
        connectBrowserEvents();
      }, delay);
    };

    const stopBrowserEvents = () => {
      browserEventsStopped = true;
      browserEventsRetryAttempt = 0;
      if (browserEventsStableTimer !== null) clearTimeout(browserEventsStableTimer);
      browserEventsStableTimer = null;
      if (browserEventsTicketController !== null) {
        browserEventsTicketController.abort();
        browserEventsTicketController = null;
      }
      if (browserEventsConnectTimer !== null) clearTimeout(browserEventsConnectTimer);
      browserEventsConnectTimer = null;
      browserEventsConnecting = false;
      browserEventsGeneration++;
      realtimeStatus.value = 'disconnected';
      if (browserEventsRetryTimer !== null) clearTimeout(browserEventsRetryTimer);
      browserEventsRetryTimer = null;
      rejectPendingBrowserWSRequests('实时通道已断开，请重新连接后重试');
      if (browserEventsSocket) {
        const socket = browserEventsSocket;
        browserEventsSocket = null;
        socket.onclose = null;
        try { socket.close(); } catch (_) {}
      }
    };

    const updateDashboardAgentStatus = (code, status, lastSeen, nodeIndex) => {
      const current = overview.value || {};
      const nodes = Array.isArray(current.remote_nodes) ? current.remote_nodes.slice() : [];
      if (!Number.isInteger(nodeIndex) || nodeIndex < 0 || nodeIndex >= nodes.length) return;
      const previous = nodes[nodeIndex] || {};
      const apiReported = typeof status.mihomo_api_healthy === 'boolean' || typeof status.mihomo_healthy === 'boolean';
      const processStopped = status.mihomo_process_running === false;
      const healthy = processStopped
        ? false
        : (apiReported
          ? (status.mihomo_api_healthy === true || status.mihomo_healthy === true)
          : previous.healthy === true);
      const telemetryFields = Number(status.telemetry_received_at_ms) > 0
        ? normalizeTelemetryFields(status, Number(status.telemetry_received_at_ms))
        : null;
      nodes.splice(nodeIndex, 1, {
        ...previous,
        hostname: String(status.hostname || previous.hostname || ''),
        online: true,
        healthy,
        mihomo_api_online: healthy,
        mihomo_version: status.mihomo_version || previous.mihomo_version || '',
        // Heartbeat/status events must not refresh or overwrite telemetry. Only
        // an explicit server receive timestamp can advance the telemetry sample.
        ...(telemetryFields ? {
          ...telemetryFields,
          downloadTotal: Number.isFinite(Number(status.download_total)) ? Math.max(0, Number(status.download_total)) : Math.max(0, Number(previous.downloadTotal) || 0),
          uploadTotal: Number.isFinite(Number(status.upload_total)) ? Math.max(0, Number(status.upload_total)) : Math.max(0, Number(previous.uploadTotal) || 0)
        } : {}),
        last_seen: lastSeen,
        updated_at: formatAgentTimestamp(lastSeen),
        last_error: String(status.last_error || '')
      });
      overview.value = withRemoteNodeCounts(current, nodes);
    };

    const expireStaleAgentEntries = (entries, now, onExpired) => {
      let updatedEntries = null;
      for (let index = 0; index < entries.length; index++) {
        const item = entries[index];
        if (item.online && !isAgentHeartbeatOnline(item.last_seen, now)) {
          if (typeof onExpired === 'function') onExpired(item);
          if (updatedEntries === null) updatedEntries = entries.slice();
          updatedEntries[index] = {
            ...item,
            online: false,
            mihomoRunning: false,
            mihomoApiHealthy: false,
            runtimeMessage: '运行状态已记录，但心跳已超时；当前 Mihomo 状态未知'
          };
        }
      }
      return updatedEntries || entries;
    };

    const startStaleStatusTimer = () => {
      if (staleStatusTimer !== null) return;
      staleStatusTimer = setInterval(() => {
        const now = Math.floor(serverNowSeconds());
        let statusChanged = false;
        // Avoid replacing the Agent array on every five-second tick. A new
        // array invalidates the full instance-list render even when no status
        // changed, including while the administrator is viewing another page.
        const currentEntries = agentEntries.value;
        const updatedEntries = expireStaleAgentEntries(currentEntries, now, item => {
          appendAgentSessionHistory(item.code, '连接状态已变为离线', '设备心跳超过有效时限，当前连接状态为离线。', now * 1000);
        });
        if (updatedEntries !== currentEntries) {
          agentEntries.value = updatedEntries;
          statusChanged = true;
        }
        const current = overview.value || {};
        if (Array.isArray(current.remote_nodes)) {
          const expiry = expireStaleRemoteNodes(current.remote_nodes, now);
          if (expiry.changed) {
            statusChanged = true;
            overview.value = {
              ...current,
              remote_nodes: expiry.nodes,
              agent_online: expiry.online,
              remote_online: expiry.online,
              mihomo_healthy: expiry.mihomoHealthy,
              remote_mihomo_healthy: expiry.mihomoHealthy
            };
          }
        }
        // A timeout mutation is newer than any list/overview request already in
        // flight. Invalidate both snapshots so they cannot resurrect stale online state.
        if (statusChanged) agentStatusRevision++;
      }, 5000);
    };

    const connectBrowserEvents = async () => {
      if (!token.value || browserEventsSocket || browserEventsStopped || browserEventsConnecting) return;
      browserEventsConnecting = true;
      const generation = ++browserEventsGeneration;
      realtimeStatus.value = 'connecting';
      try {
        const ticketController = new AbortController();
        browserEventsTicketController = ticketController;
        const ticketTimeout = setTimeout(() => ticketController.abort(), 10000);
        let res;
        try {
          res = await api('/api/v1/events/ticket', { method: 'POST', signal: ticketController.signal });
        } finally {
          clearTimeout(ticketTimeout);
          if (browserEventsTicketController === ticketController) browserEventsTicketController = null;
        }
        const data = await res.json().catch(() => ({}));
        if (!res.ok || !data.ticket) throw new Error(data.error || '获取实时通道授权失败');
        if (generation !== browserEventsGeneration || browserEventsStopped || !token.value) return;
        browserEventsConnecting = false;
        const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const socket = new WebSocket(scheme + '//' + window.location.host + '/api/v1/events/ws?ticket=' + encodeURIComponent(data.ticket));
        browserEventsSocket = socket;
        browserEventsConnectTimer = setTimeout(() => {
          browserEventsConnectTimer = null;
          if (generation === browserEventsGeneration && browserEventsSocket === socket && socket.readyState === WebSocket.CONNECTING) {
            try { socket.close(); } catch (_) {}
          }
        }, 10000);
        socket.onopen = () => {
          if (generation !== browserEventsGeneration || browserEventsStopped || !token.value || browserEventsSocket !== socket) {
            try { socket.close(); } catch (_) {}
            return;
          }
          if (browserEventsConnectTimer !== null) clearTimeout(browserEventsConnectTimer);
          browserEventsConnectTimer = null;
          realtimeStatus.value = 'connected';
          if (browserEventsStableTimer !== null) clearTimeout(browserEventsStableTimer);
          browserEventsStableTimer = setTimeout(() => {
            browserEventsStableTimer = null;
            browserEventsRetryAttempt = 0;
          }, 30000);
          if (browserEventsRetryTimer !== null) clearTimeout(browserEventsRetryTimer);
          browserEventsRetryTimer = null;
          // A reconnect establishes a new event-stream epoch. Drop per-Agent
          // server timestamp watermarks so a server clock correction/restart
          // cannot make every new telemetry sample look older than the old socket.
          telemetryLastReceivedAt.clear();
          telemetryLastSeq.clear();
          telemetryLastRenderAt.clear();
          // Resync only the data required by the active page. Loading the full
          // Agent inventory on the dashboard duplicates a large settings/config
          // read and delays useful first-screen work on every reconnect.
          if (page.value === 'dashboard') loadOverview();
          if (page.value === 'proxies') { loadProxies(); loadAgentsData(); }
          if (page.value === 'instances') {
            loadAgentsData();
            loadProxies();
            if (selectedAgentCode.value) loadAgentSourceRouting(selectedAgentCode.value);
          }
          if (page.value === 'config') loadAgentsData();
          if (page.value === 'templates') loadMihomoTemplate();
          if (page.value === 'system') { loadSystemLogs(); loadDnsSettings(); }
        };
        socket.onmessage = (event) => {
          if (generation !== browserEventsGeneration || browserEventsStopped || !token.value || browserEventsSocket !== socket) return;
          // Resolve browser-originated control requests on the same primary WebSocket.
          let envelope;
          try { envelope = JSON.parse(event.data); } catch (_) { return; }
          if (envelope.type === 'request.result' && envelope.request_id) {
            const pending = browserWSRequests.get(envelope.request_id);
            if (pending) {
              browserWSRequests.delete(envelope.request_id);
              if (envelope.ok) pending.resolve(envelope);
              else {
                const error = new Error(envelope.error || '实时操作失败');
                if (Array.isArray(envelope.bound_nodes)) error.bound_nodes = envelope.bound_nodes;
                pending.reject(error);
              }
            }
            return;
          }
          // The envelope is the event message too; reuse the parsed object.
          // Parsing the same WebSocket payload twice adds avoidable work on
          // high-frequency Agent status/telemetry streams.
          const message = envelope;
          if (message.type === 'agent.binding.revoked' && message.machine_code) {
            const revokedCode = String(message.machine_code);
            appendAgentSessionHistory(revokedCode, '授权已撤销', '服务器已撤销该设备的授权。');
            if (selectedAgentCode.value === revokedCode) selectedAgentCode.value = '';
            // Invalidate snapshots already in flight: an older agents.list.get
            // response must never resurrect a binding removed by this event.
            agentBindingRevision++;
            telemetryLastRenderAt.delete(revokedCode);
            telemetryLastReceivedAt.delete(revokedCode);
            telemetryLastSeq.delete(revokedCode);
            invalidateAgentConfigDetail(revokedCode);
            agentEntries.value = agentEntries.value.filter(item => item.code !== revokedCode);
            loadAgentsData();
            return;
          }
          if (message.type === 'agent.binding.updated') {
            invalidateAgentConfigDetail(message.machine_code);
            appendAgentSessionHistory(message.machine_code, '授权信息已更新', '服务器收到设备绑定或重新绑定事件。');
            // A registration/rebind event must invalidate older list snapshots
            // just like revocation; otherwise the newly authorized node can
            // remain absent until another manual refresh or reconnect.
            agentBindingRevision++;
            loadAgentsData();
            return;
          }
          if (message.type === 'agent.status.updated' && message.machine_code) {
            const code = String(message.machine_code);
            const status = message.status && typeof message.status === 'object' ? message.status : {};
            syncServerClock(message.server_time);
            const receivedAt = Number(message.last_seen) || Math.floor(serverNowSeconds());
            // Resolve each collection index once and reuse it for both ordering
            // checks and state mutation; high-frequency heartbeats must not rescan
            // the same Agent and overview arrays in downstream helpers.
            const agentIndex = findAgentEntryIndex(code);
            const overviewNodes = Array.isArray(overview.value.remote_nodes) ? overview.value.remote_nodes : [];
            const overviewIndex = findOverviewRemoteNodeIndex(overviewNodes, code);
            const currentEntry = agentIndex >= 0 ? agentEntries.value[agentIndex] : null;
            const currentOverviewNode = overviewIndex >= 0 ? overviewNodes[overviewIndex] : null;
            const latestKnownHeartbeat = Math.max(
              Number(currentEntry && currentEntry.last_seen) || 0,
              Number(currentOverviewNode && currentOverviewNode.last_seen) || 0
            );
            // WebSocket delivery can be delayed or reordered. Never let an older
            // authenticated heartbeat move this Agent's liveness backwards.
            if (receivedAt < latestKnownHeartbeat) return;
            if (currentEntry && !currentEntry.online) appendAgentSessionHistory(code, '连接状态已恢复', '设备已重新连接服务器。', receivedAt * 1000);
            agentStatusRevision++;
            // Live telemetry is authoritative per Agent; dashboard totals are
            // derived from all remote_nodes rather than whichever Agent reported last.
            updateDashboardAgentStatus(code, status, receivedAt, overviewIndex);
            if (agentIndex >= 0) {
              const previous = agentEntries.value[agentIndex];
              const updated = {
                ...previous,
                // An authenticated, persisted Agent heartbeat can only arrive
                // after successful dedicated-token registration.
                authorized: true,
                tokenConfigured: true,
                online: true,
                last_seen: receivedAt,
                hostname: String(status.hostname || previous.hostname || ''),
                os: String(status.os || previous.os || ''),
                arch: String(status.arch || previous.arch || ''),
                runtimePlatformReported: typeof status.runtime_platform === 'string' && status.runtime_platform.trim() !== '',
                runtimePlatform: String(status.runtime_platform || previous.runtimePlatform || ''),
                tunSupportedReported: typeof status.tun_supported === 'boolean',
                tunSupported: typeof status.tun_supported === 'boolean' ? status.tun_supported : previous.tunSupported,
                mihomoProcessReported: typeof status.mihomo_process_running === 'boolean' ? true : previous.mihomoProcessReported === true,
                mihomoRunning: typeof status.mihomo_process_running === 'boolean' ? status.mihomo_process_running : previous.mihomoRunning === true,
                mihomoApiReported: (typeof status.mihomo_api_healthy === 'boolean' || typeof status.mihomo_healthy === 'boolean') ? true : previous.mihomoApiReported === true,
                mihomoApiHealthy: (typeof status.mihomo_api_healthy === 'boolean' || typeof status.mihomo_healthy === 'boolean')
                  ? (status.mihomo_api_healthy === true || status.mihomo_healthy === true)
                  : previous.mihomoApiHealthy === true,
                mihomoVersion: normalizeMihomoVersion(status.mihomo_version || previous.mihomoVersion),
                // Heartbeats carry the Agent's cached telemetry snapshot, but do not
                // have the server receive timestamp required to establish freshness.
                // Only agent.telemetry.updated may advance these displayed metrics.
                runtimeReported: true,
                lastError: typeof status.last_error === 'string' ? status.last_error : String(previous.lastError || ''),
                runtimeMessage: (typeof status.mihomo_process_running === 'boolean' && status.mihomo_process_running === false)
                  ? String(status.last_error || 'Agent 已明确报告 Mihomo 进程未运行')
                  : ((typeof status.mihomo_api_healthy === 'boolean' || typeof status.mihomo_healthy === 'boolean')
                    ? ((status.mihomo_api_healthy === true || status.mihomo_healthy === true) ? '' : String(status.last_error || 'Mihomo API 健康检查未通过'))
                    : String(status.last_error || previous.lastError || '')),
                updated_at: formatAgentTimestamp(receivedAt)
              };
              agentEntries.value.splice(agentIndex, 1, updated);
            }
          } else if (message.type === 'agent.telemetry.updated' && message.machine_code) {
            const code = String(message.machine_code);
            const status = message.status && typeof message.status === 'object' ? message.status : {};
            const receivedAt = Number(message.received_at_ms);
            // The server receive timestamp is part of the telemetry event contract.
            // Do not substitute the browser clock: that can disguise malformed
            // events and poison per-Agent ordering when the clocks differ.
            if (!Number.isFinite(receivedAt) || receivedAt <= 0) return;
            const eventSeq = Number(message.event_seq);
            if (!Number.isSafeInteger(eventSeq) || eventSeq <= 0) return;
            const lastEventSeq = telemetryLastSeq.get(code) || 0;
            if (eventSeq <= lastEventSeq) return;
            // Advance the ordering watermark before render throttling. A newer
            // event may be intentionally skipped for UI performance; older events
            // arriving later must still be rejected rather than rolling metrics back.
            telemetryLastSeq.set(code, eventSeq);
            // Throttle rendering with the browser's local clock, independent of
            // server wall-clock corrections.
            const renderedAt = Date.now();
            if (renderedAt - (telemetryLastRenderAt.get(code) || 0) < 450) return;
            telemetryLastReceivedAt.set(code, receivedAt);
            telemetryLastRenderAt.set(code, renderedAt);
            const remoteNodes = Array.isArray(overview.value.remote_nodes) ? overview.value.remote_nodes : [];
            const remoteIndex = findOverviewRemoteNodeIndex(remoteNodes, code);
            const index = findAgentEntryIndex(code);
            // Normalize once and reuse the same timestamp/metrics for both views.
            const telemetryFields = normalizeTelemetryFields(status, receivedAt);
            const telemetryUpdatedAt = formatAgentTimestamp(Math.floor(receivedAt / 1000));
            if (remoteIndex >= 0 || index >= 0) {
              // Invalidate any in-flight Agent list snapshot even when this
              // telemetry event only updates agentEntries (not overview).
              agentStatusRevision++;
            }
            if (remoteIndex >= 0) {
              const previousNode = remoteNodes[remoteIndex];
              const updatedRemoteNodes = remoteNodes.slice();
              updatedRemoteNodes.splice(remoteIndex, 1, {
                ...previousNode,
                // Telemetry refreshes the displayed last-report time, but never
                // changes Agent liveness or the authenticated heartbeat timestamp.
                ...telemetryFields,
                telemetryUpdatedAtLabel: telemetryUpdatedAt
              });
              overview.value = { ...overview.value, remote_nodes: updatedRemoteNodes };
            } else if (!overviewResyncRequested) {
              // A telemetry frame can race the first overview snapshot after reconnect.
              // Coalesce unknown-node resyncs instead of issuing a request every 450ms.
              overviewResyncRequested = true;
              loadOverview().finally(() => { overviewResyncRequested = false; });
            }
            if (index >= 0) {
              const previous = agentEntries.value[index];
              agentEntries.value.splice(index, 1, {
                ...previous,
                ...telemetryFields,
                telemetryUpdatedAtLabel: telemetryUpdatedAt
              });
            }
          } else if ((message.type === 'agent.command.updated' || message.type === 'agent.command.queued') && message.machine_code) {
            const code = String(message.machine_code);
            // Command events also mutate fields returned by agents.list.get.
            // Invalidate snapshots already in flight so they cannot erase a
            // newer queued/success/failed result from the live event stream.
            agentStatusRevision++;
            const index = findAgentEntryIndex(code);
            const queued = message.type === 'agent.command.queued';
            const commandID = String(message.command_id || '');
            const eventAtMs = Number(message.at_ms) || (Number(message.at) > 0 ? Number(message.at) * 1000 : Date.now());
            const eventCommandStatus = queued ? 'queued' : String(message.status || 'unknown');
            appendAgentCommandHistory(code, queued, commandID, String(message.command_type || ''), eventCommandStatus,
              queued ? '等待设备执行' : String(message.message || eventCommandStatus), eventAtMs);
            if (index >= 0) {
              const previous = agentEntries.value[index];
              const previousAtMs = Number(previous.lastCommandAtMs)
                || (Number(previous.lastCommandAt) > 0 ? Number(previous.lastCommandAt) * 1000 : 0);
              // Command events may be delayed or reordered. Keep the newest
              // server event, and never let a duplicate queued event downgrade
              // the terminal result for the same command ID.
              if (eventAtMs < previousAtMs ||
                  (queued && commandID && commandID === String(previous.lastCommandId || '')
                    && previous.lastCommandStatus && previous.lastCommandStatus !== 'queued')) return;
              const pending = previous.pendingCommand && typeof previous.pendingCommand === 'object'
                ? previous.pendingCommand : null;
              const pendingID = String(pending && pending.id || '');
              const matchesPending = Boolean(pending && (!commandID || !pendingID || pendingID === commandID));
              const commandType = String(message.command_type || (pending && pending.type) || '');
              const commandStatus = queued ? 'queued' : String(message.status || 'unknown');
              const pendingCommand = queued
                ? { ...(pending || {}), id: commandID || pendingID, type: commandType || (pending && pending.type) || '', ...(typeof message.enabled === 'boolean' ? { enabled: message.enabled } : {}), ...(typeof message.version === 'string' && message.version.trim() ? { version: message.version.trim() } : {}) }
                : (matchesPending ? null : pending);
              const commandResult = queued ? previous.commandResult : (matchesPending ? {
                type: commandType,
                status: commandStatus,
                message: String(message.message || ''),
                commandId: commandID,
                updated_at: Math.floor(eventAtMs / 1000)
              } : previous.commandResult);
              agentEntries.value.splice(index, 1, {
                ...previous,
                pendingCommand,
                commandResult,
                lastCommandId: commandID || previous.lastCommandId || '',
                lastCommandStatus: commandStatus,
                lastCommandMessage: queued ? ('命令已排队' + (message.version ? '：' + message.version : '')) : String(message.message || ''),
                lastCommandAt: Math.floor(eventAtMs / 1000),
                lastCommandAtMs: eventAtMs
              });
            }
          }
        };
        socket.onerror = () => { try { socket.close(); } catch (_) {} };
        socket.onclose = () => {
          if (generation !== browserEventsGeneration) return;
          if (browserEventsConnectTimer !== null) clearTimeout(browserEventsConnectTimer);
          browserEventsConnectTimer = null;
          const wasCurrentSocket = browserEventsSocket === socket;
          if (wasCurrentSocket) {
            browserEventsSocket = null;
            // Fail pending requests immediately instead of making each caller wait
            // for its 15-second timeout. The server may have completed a write
            // before the reply was lost, so callers must treat the outcome as unknown.
            rejectPendingBrowserWSRequests('实时通道已断开，操作结果未确认；请刷新状态后再决定是否重试');
          }
          if (!wasCurrentSocket || browserEventsStopped || !token.value) return;
          if (browserEventsStableTimer !== null) clearTimeout(browserEventsStableTimer);
          browserEventsStableTimer = null;
          realtimeStatus.value = 'reconnecting';
          scheduleBrowserEventsReconnect();
        };
      } catch (e) {
        if (generation !== browserEventsGeneration) return;
        browserEventsConnecting = false;
        if (browserEventsStopped || !token.value) {
          realtimeStatus.value = 'disconnected';
          return;
        }
        realtimeStatus.value = 'reconnecting';
        if (!browserEventsStopped && token.value) {
          scheduleBrowserEventsReconnect();
        }
      }
    };

    const logout = () => {
      stopBrowserEvents();
      safeStorage.remove('s5m_next_token');
      safeStorage.remove('s5m_next_user');
      safeStorage.remove('s5m_must_change_password');
      mustChangePassword.value = false;
      pwdDialog.value = false;
      token.value = ''; currentUser.value = ''; loginPass.value = '';
    };

    const handleLoginEnter = (event) => {
      // Chinese/Japanese IMEs emit Enter to commit the composition. Never submit while composing.
      if (event && (event.isComposing || event.keyCode === 229 || event.which === 229)) return;
      doLogin();
    };

    const resetPwdForm = () => { pwdForm.old = ''; pwdForm.new = ''; pwdForm.confirm = ''; };
    const handleUserMenu = (command) => {
      if (command === 'password') { resetPwdForm(); pwdDialog.value = true; }
      if (command === 'logout') logout();
    };
    const changeAdminPassword = async () => {
      if (!pwdForm.old) return showMsg('请输入当前密码', 'warning');
      if (Array.from(pwdForm.new).length < 12) return showMsg('新密码至少需要 12 个字符', 'warning');
      if (new TextEncoder().encode(pwdForm.new).length > 72) return showMsg('新密码不能超过 72 个 UTF-8 字节', 'warning');
      if (pwdForm.new !== pwdForm.confirm) return showMsg('两次输入的新密码不一致', 'warning');
      if (pwdForm.old === pwdForm.new) return showMsg('新密码不能与当前密码相同', 'warning');
      pwdSaving.value = true;
      try {
        if (mustChangePassword.value) {
          const response = await fetch('/api/v1/auth/password', {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token.value },
            body: JSON.stringify({ old: pwdForm.old, new: pwdForm.new })
          });
          const data = await response.json().catch(() => ({}));
          if (!response.ok) throw new Error(data.error || data.message || '首次登录密码修改失败');
        } else {
          const result = await sendBrowserWSControl({ type: 'auth.password.change', old: pwdForm.old, new: pwdForm.new });
          const data = result && result.data && typeof result.data === 'object' ? result.data : result;
          if (!result || result.ok !== true || (data && data.ok === false) || (data && data.error)) {
            throw new Error((data && (data.error || data.message)) || '服务器未确认密码修改成功');
          }
        }
        pwdDialog.value = false;
        resetPwdForm();
        logout();
        showMsg('密码已更新，请使用新密码重新登录', 'success');
      } catch (e) { showMsg(e.message || '修改密码失败', 'error'); }
      finally { pwdSaving.value = false; }
    };

    const doLogin = async () => {
      if (!loginUser.value || !loginPass.value) return showMsg('请输入账号密码', 'warning');
      loggingIn.value = true;
      try {
        const res = await fetch('/api/v1/auth/login', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ username: loginUser.value, password: loginPass.value })
        });
        const data = await res.json().catch(() => ({}));
        if (res.ok && data.token) {
          const username = data.user.username || loginUser.value;
          mustChangePassword.value = data.user.must_change_password === true;
          safeStorage.set('s5m_must_change_password', mustChangePassword.value ? '1' : '0');
          const tokenStored = safeStorage.set('s5m_next_token', data.token);
          const userStored = safeStorage.set('s5m_next_user', username);
          token.value = data.token; currentUser.value = username;
          if (!tokenStored || !userStored) showMsg('登录成功，但浏览器禁止持久化登录状态；关闭或刷新页面后需要重新登录', 'warning');
          if (mustChangePassword.value) {
            pwdForm.old = loginPass.value;
            pwdForm.new = '';
            pwdForm.confirm = '';
            pwdDialog.value = true;
            loginPass.value = '';
            showMsg('首次登录需要先修改管理员密码', 'warning');
          } else {
            loginPass.value = ''; browserEventsStopped = false; switchPage('dashboard'); startStaleStatusTimer(); connectBrowserEvents();
          }
        } else { showMsg(data.error || data.message || '账号或密码错误', 'error'); }
      } catch (e) { showMsg('网络错误', 'error'); }
      loggingIn.value = false;
    };

    const PAGES = ['dashboard','proxies','instances','config','templates','system'];
    const switchPage = (v) => {
      if (!PAGES.includes(v)) v = 'dashboard';
      page.value = v;
      // Navigation can happen before the initial/reconnected socket is ready.
      // onopen performs the initial snapshot for the active page.
      if (realtimeStatus.value !== 'connected') return;
      if (v === 'dashboard') loadOverview();
      if (v === 'proxies') { loadProxies(); loadAgentsData(); }
      if (v === 'instances') {
        loadAgentsData();
        loadProxies();
        if (selectedAgentCode.value) loadAgentSourceRouting(selectedAgentCode.value);
      }
      if (v === 'config') loadAgentsData();
      if (v === 'templates') loadMihomoTemplate();
      if (v === 'system') { loadSystemLogs(); loadDnsSettings(); }
    };

    const loadOverview = async () => {
      // The dashboard uses the authenticated browser WebSocket as its primary
      // data channel. Do not silently fall back to repeated HTTP requests.
      // A heartbeat event may arrive while this snapshot is in flight; never
      // let that older snapshot overwrite the newer live node status.
      if (loadingOverview.value) {
        // Coalesce concurrent reconnect/navigation/event refreshes into one
        // follow-up snapshot instead of dropping the newer refresh request.
        overviewReloadQueued = true;
        return;
      }
      const statusRevision = agentStatusRevision;
      loadingOverview.value = true;
      overviewLoadError.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'monitor.overview.get' });
        const snapshot = result.data;
        if (!snapshot || typeof snapshot !== 'object' || Array.isArray(snapshot)) {
          throw new Error('服务器返回的仪表盘数据格式无效');
        }
        if (Object.prototype.hasOwnProperty.call(snapshot, 'remote_nodes') && !Array.isArray(snapshot.remote_nodes)) {
          throw new Error('服务器返回的节点概览格式无效');
        }
        syncServerClock(snapshot.server_time);
        if (statusRevision === agentStatusRevision) {
          overview.value = snapshot;
        } else {
          // A live status event superseded this snapshot. Fetch a fresh snapshot
          // after this request finishes so unrelated nodes/counts also resync.
          overviewReloadQueued = true;
        }
      } catch (e) {
        overviewLoadError.value = e.message || '读取仪表盘概览失败';
        console.warn('通过实时通道读取仪表盘概览失败', e);
      } finally {
        loadingOverview.value = false;
        if (overviewReloadQueued) {
          overviewReloadQueued = false;
          Promise.resolve().then(() => loadOverview());
        }
      }
    };

    const loadSystemLogs = async () => {
      if (loadingSystemLogs.value) {
        systemLogsReloadQueued = true;
        return;
      }
      loadingSystemLogs.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'system.logs.get' });
        const data = result.data;
        if (!data || typeof data !== 'object' || Array.isArray(data) || typeof data.logs !== 'string') {
          throw new Error('服务器返回的系统日志格式无效');
        }
        systemLogs.value = data.logs;
      } catch (e) {
        showMsg(e.message || '读取系统日志失败', 'error');
      } finally {
        loadingSystemLogs.value = false;
        if (systemLogsReloadQueued) {
          systemLogsReloadQueued = false;
          Promise.resolve().then(() => loadSystemLogs());
        }
      }
    };

    const loadDnsSettings = async () => {
      if (dnsSettingsLoading.value) return;
      const generation = ++dnsSettingsLoadGeneration;
      dnsSettingsLoading.value = true;
      dnsSettingsLoadError.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'settings.get' });
        const data = result.data || result;
        if (!data || typeof data !== 'object' || Array.isArray(data) ||
            typeof data.bootstrap_dns !== 'string' || typeof data.mihomo_dns_nameservers !== 'string') {
          throw new Error('服务器返回的主控 DNS 设置格式无效');
        }
        if (generation !== dnsSettingsLoadGeneration) return;
        dnsBootstrapResolversText.value = data.bootstrap_dns;
        dnsDefaultResolversText.value = data.mihomo_dns_nameservers;
      } catch (e) {
        if (generation === dnsSettingsLoadGeneration) {
          dnsSettingsLoadError.value = e.message || '读取主控 DNS 设置失败';
          showMsg(dnsSettingsLoadError.value, 'error');
        }
      } finally {
        if (generation === dnsSettingsLoadGeneration) dnsSettingsLoading.value = false;
      }
    };

    const saveDnsSettings = async () => {
      if (dnsSettingsSaving.value || dnsSettingsLoading.value) return;
      dnsSettingsSaving.value = true;
      dnsSettingsLoadError.value = '';
      try {
        const response = await api('/api/v1/settings', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            bootstrap_dns: dnsBootstrapResolversText.value,
            mihomo_dns_nameservers: dnsDefaultResolversText.value
          })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '保存主控 DNS 设置失败');
        showMsg(data.message || '主控 DNS 设置已保存；受影响设备需要管理员复核并单独 Apply', 'success');
        await loadDnsSettings();
      } catch (e) {
        showMsg(e.message || '保存主控 DNS 设置失败', 'error');
      } finally {
        dnsSettingsSaving.value = false;
      }
    };

    const templateEligibleNodes = computed(() => {
      const scope = templateProfiles.value.find(item => item.template_id === selectedTemplateID.value)?.platform_scope || 'any';
      return templateNodes.value.filter(node =>
        scope === 'any' || node.runtime_platform === scope
      );
    });
    const loadMihomoTemplate = () => {
      if (templateLoadPromise) {
        templateLoadQueued = true;
        templateLoadGeneration += 1;
        return templateLoadPromise;
      }
      templateLoadPromise = (async () => {
        do {
          templateLoadQueued = false;
          const generation = ++templateLoadGeneration;
          const preserveLocalDraft = loadedTemplateID.value === selectedTemplateID.value && templateDraftYaml.value !== templateSavedYaml.value;
          templateLoading.value = true;
          templateLoadError.value = '';
          try {
            const listResponse = await api('/api/v1/mihomo/templates');
            const listData = await listResponse.json().catch(() => ({}));
            if (!listResponse.ok) throw new Error(listData.error || listData.message || '读取模板列表失败');
            if (!listData || !Array.isArray(listData.templates)) throw new Error('服务器返回的模板列表格式无效');
            if (generation !== templateLoadGeneration) continue;
            templateProfiles.value = listData.templates;
            if (!templateProfiles.value.some(item => item.template_id === selectedTemplateID.value)) {
              selectedTemplateID.value = templateProfiles.value.some(item => item.template_id === 'default')
                ? 'default' : (templateProfiles.value[0]?.template_id || '');
            }
            const id = String(selectedTemplateID.value || '').trim();
            if (!id) throw new Error('当前没有可管理的模板');
            const encodedID = encodeURIComponent(id);
            const [profileResponse, versionsResponse, nodesResponse] = await Promise.all([
              api('/api/v1/mihomo/templates/' + encodedID),
              api('/api/v1/mihomo/templates/' + encodedID + '/versions'),
              api('/api/v1/mihomo/templates/' + encodedID + '/nodes')
            ]);
            const [profile, versions, nodes] = await Promise.all([
              profileResponse.json().catch(() => ({})),
              versionsResponse.json().catch(() => ({})),
              nodesResponse.json().catch(() => ({}))
            ]);
            if (!profileResponse.ok) throw new Error(profile.error || profile.message || '读取模板详情失败');
            if (!versionsResponse.ok) throw new Error(versions.error || versions.message || '读取模板版本失败');
            if (!nodesResponse.ok) throw new Error(nodes.error || nodes.message || '读取模板节点状态失败');
            if (generation !== templateLoadGeneration) continue;
            if (typeof profile.draft_yaml !== 'string' || !Array.isArray(versions.versions) || !Array.isArray(nodes.nodes)) {
              throw new Error('服务器返回的模板详情、版本或设备状态格式无效');
            }
            if (!preserveLocalDraft) templateDraftYaml.value = profile.draft_yaml;
            templateSavedYaml.value = profile.draft_yaml;
            loadedTemplateID.value = id;
            templateCurrentVersion.value = Math.max(0, Number(profile.current_version) || 0);
            templateVersions.value = versions.versions;
            templateNodes.value = nodes.nodes;
            const eligible = new Set(templateNodes.value.filter(node =>
              profile.platform_scope === 'any' || node.runtime_platform === profile.platform_scope
            ).map(node => node.machine_code));
            templateSelectedNodeCodes.value = templateSelectedNodeCodes.value.filter(code => eligible.has(code));
            templateSelectedNode.value = templateSelectedNodeCodes.value[0] || '';
            templateValidation.value = null;
          } catch (error) {
            if (generation === templateLoadGeneration) {
              templateLoadError.value = error.message || '读取 Mihomo 模板失败';
              showMsg(templateLoadError.value, 'error');
            }
          }
        } while (templateLoadQueued);
      })().finally(() => {
        templateLoading.value = false;
        templateLoadPromise = null;
        if (templateLoadQueued) void loadMihomoTemplate();
      });
      return templateLoadPromise;
    };

    const createMihomoTemplateProfile = async () => {
      const id = String(templateCreateID.value || '').trim();
      const name = String(templateCreateName.value || '').trim();
      if (!id || !name) return showMsg('请填写模板 ID 和名称', 'warning');
      if (templateCreating.value || templateBusy.value) return;
      templateCreating.value = true;
      try {
        const response = await api('/api/v1/mihomo/templates', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ template_id: id, display_name: name, platform_scope: templateCreatePlatform.value, draft_yaml: '' })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '创建模板失败');
        selectedTemplateID.value = id;
        templateCreateID.value = '';
        templateCreateName.value = '';
        await loadMihomoTemplate();
        showMsg('模板已创建，请编辑并发布首个版本', 'success');
      } catch (error) {
        showMsg(error.message || '创建模板失败', 'error');
      } finally {
        templateCreating.value = false;
      }
    };

    const validateMihomoTemplateDraft = async () => {
      const yaml = String(templateDraftYaml.value || '');
      if (!yaml.trim()) return showMsg('模板 YAML 不能为空', 'warning');
      if (templateBusy.value) return;
      templateBusy.value = true;
      templateValidation.value = null;
      try {
        const response = await api('/api/v1/mihomo/template/validate', {
          method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ yaml })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || data.ok === false) throw new Error(data.error || data.message || '模板校验失败');
        templateValidation.value = { ok: true, message: data.message || 'YAML 结构及 S5M 安全策略校验通过' };
        showMsg(templateValidation.value.message, 'success');
      } catch (error) {
        templateValidation.value = { ok: false, message: error.message || '模板校验失败' };
        showMsg(templateValidation.value.message, 'error');
      } finally {
        templateBusy.value = false;
      }
    };

    const saveMihomoTemplateDraft = async () => {
      const yaml = String(templateDraftYaml.value || '');
      const id = String(selectedTemplateID.value || '').trim();
      if (!id || !yaml.trim()) return showMsg('请先选择模板并填写有效 YAML', 'warning');
      if (templateBusy.value) return;
      templateBusy.value = true;
      try {
        const response = await api('/api/v1/mihomo/templates/' + encodeURIComponent(id) + '/draft', {
          method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ yaml })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '保存模板草稿失败');
        templateSavedYaml.value = yaml;
        templateValidation.value = null;
        showMsg(data.message || '模板草稿已保存；尚未发布，也不会覆盖任何节点', 'success');
        await loadMihomoTemplate();
      } catch (error) {
        showMsg(error.message || '保存模板草稿失败', 'error');
      } finally {
        templateBusy.value = false;
      }
    };

    const publishMihomoTemplate = async () => {
      const yaml = String(templateDraftYaml.value || '');
      const id = String(selectedTemplateID.value || '').trim();
      if (!id || !yaml.trim()) return showMsg('请先选择模板并填写有效 YAML', 'warning');
      if (templateBusy.value) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '发布会创建新的不可变模板版本，但不会自动覆盖任何 Agent 节点。后续仍需明确选择设备并单独应用。',
          '确认发布模板',
          { type: 'warning', confirmButtonText: '确认发布', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      templateBusy.value = true;
      try {
        const validationResponse = await api('/api/v1/mihomo/template/validate', {
          method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ yaml })
        });
        const validation = await validationResponse.json().catch(() => ({}));
        if (!validationResponse.ok || validation.ok === false) throw new Error(validation.error || validation.message || '模板校验失败');
        const saveResponse = await api('/api/v1/mihomo/templates/' + encodeURIComponent(id) + '/draft', {
          method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ yaml })
        });
        const saved = await saveResponse.json().catch(() => ({}));
        if (!saveResponse.ok) throw new Error(saved.error || saved.message || '保存模板草稿失败');
        const response = await api('/api/v1/mihomo/templates/' + encodeURIComponent(id) + '/publish', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ note: templatePublishNote.value })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '发布模板失败');
        templateSavedYaml.value = yaml;
        templateValidation.value = { ok: true, message: '模板校验通过' };
        showMsg(data.message || ('模板 v' + data.version + ' 已发布'), 'success');
        await loadMihomoTemplate();
      } catch (error) {
        showMsg(error.message || '发布模板失败', 'error');
      } finally {
        templateBusy.value = false;
      }
    };

    const toggleTemplateNodeSelection = (code, checked) => {
      const key = String(code || '').trim();
      const selected = new Set(templateSelectedNodeCodes.value);
      if (checked) selected.add(key); else selected.delete(key);
      templateSelectedNodeCodes.value = Array.from(selected);
      templateSelectedNode.value = templateSelectedNodeCodes.value[0] || '';
    };
    const selectAllTemplateNodes = () => {
      templateSelectedNodeCodes.value = templateEligibleNodes.value.map(node => node.machine_code);
      templateSelectedNode.value = templateSelectedNodeCodes.value[0] || '';
    };
    const clearTemplateNodeSelection = () => {
      templateSelectedNodeCodes.value = [];
      templateSelectedNode.value = '';
    };

    const applyMihomoTemplateToNode = async (version) => {
      const codes = templateSelectedNodeCodes.value.slice();
      const targetVersion = Number(version);
      const id = String(selectedTemplateID.value || '').trim();
      if (!id || !codes.length) return showMsg('请至少选择一台符合模板平台范围的已授权设备', 'warning');
      if (!Number.isInteger(targetVersion) || targetVersion < 1) return showMsg('请选择有效的模板版本', 'warning');
      if (templateBusy.value) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '即将使用模板 ' + id + ' v' + targetVersion + ' 覆盖已选择的 ' + codes.length + ' 台设备。每台设备独立创建 Apply V2 Generation；单台失败不会影响其他设备。',
          '确认批量应用模板',
          { type: 'warning', confirmButtonText: '确认批量应用', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      templateBusy.value = true;
      templateBatchResults.value = [];
      try {
        const response = await api('/api/v1/mihomo/templates/' + encodeURIComponent(id) + '/apply-batch', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ machine_codes: codes, version: targetVersion, confirm: true })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '批量应用模板请求失败');
        templateBatchResults.value = Array.isArray(data.results) ? data.results : [];
        showMsg('批量 Apply 已处理：成功 ' + (Number(data.succeeded_count) || 0) + ' 台，失败 ' + (Number(data.failed_count) || 0) + ' 台', Number(data.failed_count) > 0 ? 'warning' : 'success');
        await loadMihomoTemplate();
      } catch (error) {
        showMsg(error.message || '批量应用模板失败', 'error');
      } finally {
        templateBusy.value = false;
      }
    };

    const rollbackMihomoNodeTemplate = async () => {
      const code = String(templateSelectedNode.value || '').trim();
      if (!code) return showMsg('请先选择需要恢复的 Agent 节点', 'warning');
      if (templateBusy.value) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '将恢复节点 ' + code + ' 最近一次模板应用前的配置；当前配置会先备份。此操作会更新节点配置。',
          '确认恢复节点配置',
          { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      templateBusy.value = true;
      try {
        const response = await api('/api/v1/nodes/' + encodeURIComponent(code) + '/template/rollback', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirm: true })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '恢复节点配置失败');
        showMsg(data.message || ('节点 ' + code + ' 的最近一次配置备份已恢复'), 'success');
        await loadMihomoTemplate();
      } catch (error) {
        showMsg(error.message || '恢复节点配置失败', 'error');
      } finally {
        templateBusy.value = false;
      }
    };

    const deleteMihomoTemplateVersion = async (version) => {
      const targetVersion = Number(version);
      const id = String(selectedTemplateID.value || '').trim();
      if (!id || !Number.isInteger(targetVersion) || targetVersion < 1) return;
      if (targetVersion === templateCurrentVersion.value) return showMsg('不能删除当前发布版本；请先发布新版本', 'warning');
      if (templateBusy.value) return;
      try {
        await ElementPlus.ElMessageBox.confirm(
          '确定删除模板 ' + id + ' 的历史版本 v' + targetVersion + '？仍被设备绑定的版本无法删除。',
          '确认删除模板版本',
          { type: 'warning', confirmButtonText: '删除版本', cancelButtonText: '取消' }
        );
      } catch (_) { return; }
      templateBusy.value = true;
      try {
        const response = await api('/api/v1/mihomo/templates/' + encodeURIComponent(id) + '/versions/' + targetVersion, { method: 'DELETE' });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || data.message || '删除模板版本失败');
        showMsg(data.message || ('模板历史版本 v' + targetVersion + ' 已删除'), 'success');
        await loadMihomoTemplate();
      } catch (error) {
        showMsg(error.message || '删除模板版本失败', 'error');
      } finally {
        templateBusy.value = false;
      }
    };


    const downloadBackup = async () => {
      try {
        const res = await fetch('/api/v1/backup', { headers: authHeaders() });
        if (res.status === 401) { logout(); throw new Error('登录已失效'); }
        if (!res.ok) {
          const data = await res.json().catch(() => ({}));
          throw new Error(data.error || data.message || ('HTTP ' + res.status));
        }
        const blob = await res.blob();
        const objectUrl = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.href = objectUrl;
        link.download = 's5m_postgres_backup.dump';
        document.body.appendChild(link);
        link.click();
        link.remove();
        URL.revokeObjectURL(objectUrl);
        showMsg('数据库备份已开始下载', 'success');
      } catch (e) {
        showMsg(e.message || '下载备份失败', 'error');
      }
    };

    const restoreBackup = async (event) => {
      const file = event && event.target && event.target.files && event.target.files[0];
      if (!file) return;
      // Reset the input so the same file can be selected again after an error.
      event.target.value = '';
      if (file.size <= 0 || file.size > 128 * 1024 * 1024) {
        showMsg('备份文件为空或超过 128 MiB 限制', 'warning');
        return;
      }
      try {
        await ElementPlus.ElMessageBox.confirm(
          '恢复数据库会覆盖当前代理、节点、设置和任务数据。请先下载当前备份；恢复后需要重新登录。',
          '确认恢复数据库',
          { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
        );
      } catch (_) {
        return;
      }
      restoringBackup.value = true;
      try {
        const form = new FormData();
        form.append('file', file, file.name);
        const res = await api('/api/v1/restore', { method: 'POST', body: form });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(data.error || data.message || ('HTTP ' + res.status));
        showMsg(data.message || '数据库恢复请求已完成，请重新登录并检查数据', 'success');
        logout();
      } catch (e) {
        showMsg(e.message || '恢复数据库失败', 'error');
      } finally {
        restoringBackup.value = false;
      }
    };

    const loadProxies = async () => {
      if (loadingProxies.value) {
        proxyReloadQueued = true;
        return;
      }
      loadingProxies.value = true;
      proxyLoadError.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'proxies.list.get' });
        if (!Array.isArray(result.data)) throw new Error('服务器返回的代理列表格式无效');
        proxies.value = result.data;
        const availableProxyIds = new Set(proxies.value.map(item => Number(item && item.id)).filter(id => Number.isInteger(id) && id > 0));
        selectedProxyIds.value = selectedProxyIds.value.filter(id => availableProxyIds.has(Number(id)));
        syncDesktopProxySelection();
      } catch (e) {
        proxyLoadError.value = e.message || '读取代理列表失败';
        console.warn('读取代理列表失败', e);
      } finally {
        loadingProxies.value = false;
        // 删除分组最后一个代理后回到“全部”；Agent 注册记录不会被删除。
        if (activeGroup.value !== 'ALL' && activeGroup.value !== 'UNBOUND' &&
            !proxies.value.some(p => (Array.isArray(p.machine_codes) ? p.machine_codes : []).includes(activeGroup.value))) activeGroup.value = 'ALL';
        if (proxyReloadQueued) {
          proxyReloadQueued = false;
          Promise.resolve().then(() => loadProxies());
        }
      }
    };

    const openCreateProxy = () => {
      Object.assign(proxyForm, { id: 0, name: '', type: 'socks5', server: '', port: 1080, machine_codes: [], enabled: true, username: '', password: '', extra_json: '{}' });
      // 如果当前正在看某个机器的分组，默认绑定该机器
      if (activeGroup.value !== 'ALL' && activeGroup.value !== 'UNBOUND') {
        proxyForm.machine_codes = [activeGroup.value];
      }
      proxyDialog.value = true;
    };

    const openEditProxy = (row) => {
      const extra = row.extra && typeof row.extra === 'object' && !Array.isArray(row.extra) ? row.extra : {};
      Object.assign(proxyForm, {
        id: row.id || 0, name: row.name || row.proxy_name || '',
        type: row.type || row.proxy_type || 'socks5',
        server: row.server || '', port: row.port || 1080, machine_codes: Array.isArray(row.machine_codes) ? row.machine_codes.slice() : [],
        enabled: row.enabled === true || row.enabled === 1,
        username: extra.username || '', password: extra.password || '',
        extra_json: JSON.stringify(extra, null, 2)
      });
      proxyDialog.value = true;
    };

    const saveProxy = async () => {
      if (!proxyForm.name || !proxyForm.server || !proxyForm.port) return showMsg('请填写名称/服务器/端口', 'warning');
      savingProxy.value = true;
      try {
        const isEdit = proxyForm.id > 0;
        const url = isEdit ? ('/api/v1/proxies/' + proxyForm.id) : '/api/v1/proxies';
        let extra;
        try {
          extra = JSON.parse(proxyForm.extra_json || '{}');
        } catch (_) {
          showMsg('高级参数 JSON 格式无效，请检查后再保存', 'warning');
          savingProxy.value = false;
          return;
        }
        if (!extra || typeof extra !== 'object' || Array.isArray(extra)) {
          showMsg('高级参数必须是 JSON 对象，例如 {"uuid":"..."}', 'warning');
          savingProxy.value = false;
          return;
        }
        // Non-empty credential fields override JSON; empty inputs never silently erase
        // existing credentials while editing unrelated properties.
        if (proxyForm.username) extra.username = proxyForm.username;
        if (proxyForm.password) extra.password = proxyForm.password;

        await sendBrowserWSControl({
          type: 'proxy.save',
          proxy_id: isEdit ? String(proxyForm.id) : '',
          proxy: {
            name: proxyForm.name, type: proxyForm.type, server: proxyForm.server, port: proxyForm.port,
            agent_machine_codes: Array.isArray(proxyForm.machine_codes) ? proxyForm.machine_codes : [],
            enabled: Boolean(proxyForm.enabled), extra: extra
          }
        });
        proxyDialog.value = false;
        await loadProxies();
        showMsg('保存成功', 'success');
      } catch (e) {
        const message = e.message || '网络错误';
        // Proxy persistence may succeed even when downstream node sync fails.
        if (message.includes('同步失败') || message.includes('已保存') || message.includes('已更新')) {
          proxyDialog.value = false;
          await loadProxies();
          showMsg('代理数据已保存，但节点策略复核检查失败：' + message + '。请打开对应节点配置，复核并显式保存后再 Apply。', 'warning');
        } else {
          showMsg(message, 'error');
        }
      }
      savingProxy.value = false;
    };

    const visibleProxyIds = () => new Set(filteredProxies.value.map(row => Number(row.id)).filter(id => Number.isInteger(id) && id > 0));
    const onProxySelectionChange = (rows) => {
      const visibleIds = visibleProxyIds();
      const next = new Set(selectedProxyIds.value.filter(id => !visibleIds.has(Number(id))));
      (rows || []).forEach(row => {
        const id = Number(row.id);
        if (Number.isInteger(id) && id > 0) next.add(id);
      });
      selectedProxyIds.value = Array.from(next);
    };
    const syncDesktopProxySelection = () => {
      nextTick(() => {
        const table = proxyTableRef.value;
        if (!table) return;
        table.clearSelection();
        const selected = new Set(selectedProxyIds.value.map(Number));
        filteredProxies.value.forEach(row => {
          if (selected.has(Number(row.id))) table.toggleRowSelection(row, true);
        });
      });
    };
    // The desktop table and mobile cards are alternative render trees. Restore
    // the canonical selected-ID state when the desktop table is mounted again.
    watch(isCompactViewport, compact => {
      if (!compact) syncDesktopProxySelection();
    });

    const toggleSelectAllFilteredProxies = () => {
      const visibleIds = visibleProxyIds();
      const next = new Set(selectedProxyIds.value);
      const shouldSelect = !allFilteredProxiesSelected.value;
      visibleIds.forEach(id => shouldSelect ? next.add(id) : next.delete(id));
      selectedProxyIds.value = Array.from(next);
      syncDesktopProxySelection();
    };
    const toggleMobileProxySelection = (id, checked) => {
      const next = new Set(selectedProxyIds.value);
      if (checked) next.add(Number(id)); else next.delete(Number(id));
      selectedProxyIds.value = Array.from(next);
      syncDesktopProxySelection();
    };
    const bulkDeleteProxies = async () => {
      const ids = selectedProxyIds.value.slice();
      if (!ids.length || bulkProxyBusy.value) return;
      if (proxyLoadError.value) return showMsg('代理列表读取失败，请先重新加载并确认当前数据。', 'warning');
      try { await ElementPlus.ElMessageBox.confirm('确定批量删除已选择的 ' + ids.length + ' 个代理？删除后会从关联实例配置中同步移除。', '确认批量删除', { type: 'warning', confirmButtonText: '删除 ' + ids.length + ' 个', cancelButtonText: '取消' }); }
      catch (_) { return; }
      bulkProxyBusy.value = true;
      try {
        const response = await api('/api/v1/proxies/bulk-delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }) });
        if (!response.ok) throw new Error(await parseErr(response));
        const data = await response.json();
        selectedProxyIds.value = [];
        await loadProxies();
        showMsg(data.message || ('已删除 ' + (data.deleted || ids.length) + ' 个代理'), 'success');
      } catch (e) {
        const message = e.message || '批量删除失败';
        if (message.includes('已批量删除')) { selectedProxyIds.value = []; await loadProxies(); showMsg(message + '，请在配置管理重试同步。', 'warning'); }
        else showMsg(message, 'error');
      } finally { bulkProxyBusy.value = false; }
    };
    const bulkBindProxies = async () => {
      const ids = selectedProxyIds.value.slice();
      const machineCodes = Array.isArray(bulkMachineCodes.value) ? bulkMachineCodes.value.slice() : [];
      if (!ids.length) return showMsg('请先选择代理', 'warning');
      if (!machineCodes.length) return showMsg('请至少选择一个授权 Agent；如需撤销全部授权，请使用单个代理编辑功能', 'warning');
      if (bulkProxyBusy.value) return;
      if (proxyLoadError.value) return showMsg('代理列表读取失败，请先重新加载并确认当前数据。', 'warning');
      bulkProxyBusy.value = true;
      try {
        const response = await api('/api/v1/proxies/bulk-bind', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, agent_machine_codes: machineCodes }) });
        if (!response.ok) throw new Error(await parseErr(response));
        const data = await response.json();
        selectedProxyIds.value = [];
        await loadProxies();
        showMsg(data.message || ('已将 ' + ids.length + ' 个代理授权给 ' + machineCodes.join(', ')), 'success');
      } catch (e) {
        const message = e.message || '批量关联失败';
        if (message.includes('已关联')) { selectedProxyIds.value = []; await loadProxies(); showMsg(message + '，请在配置管理重试同步。', 'warning'); }
        else showMsg(message, 'error');
      } finally { bulkProxyBusy.value = false; }
    };

    const deleteProxy = async (row) => {
      if (!row.id) return showMsg('该节点无 id，无法删除', 'warning');
      if (!confirm('确定删除节点 "' + (row.name || row.proxy_name || row.id) + '" ？')) return;
      try {
        await sendBrowserWSControl({ type: 'proxy.delete', proxy_id: String(row.id) });
        // Reflect the committed deletion immediately, then reload the authoritative list.
        proxies.value = proxies.value.filter(p => String(p.id) !== String(row.id));
        await loadProxies();
        showMsg('已删除', 'success');
      } catch (e) {
        const message = e.message || '删除失败';
        // The backend may commit the delete before reporting a node-sync failure.
        if (message.includes('代理已删除')) {
          proxies.value = proxies.value.filter(p => String(p.id) !== String(row.id));
          await loadProxies();
          showMsg(message + '。请进入配置管理点击“立即重试同步所有节点”。', 'warning');
          return;
        }
        showMsg(message, 'error');
      }
    };

    const findProxyArray = (obj) => {
      if (Array.isArray(obj)) {
        if (obj.length > 0 && typeof obj[0] === 'object' && (obj[0].server || obj[0].address)) return obj;
        for (let item of obj) { const res = findProxyArray(item); if (res) return res; }
      } else if (obj !== null && typeof obj === 'object') {
        for (let key of ['proxies', 'nodes', 'servers', 'list', 'items', 'data']) {
          if (obj[key]) { const res = findProxyArray(obj[key]); if (res) return res; }
        }
        for (let key in obj) { if (Object.prototype.hasOwnProperty.call(obj, key)) { const res = findProxyArray(obj[key]); if (res) return res; } }
      }
      return null;
    };

    const v2rayNOutboundLinks = (root) => {
      const candidates = [];
      const walk = (value) => {
        if (!value || typeof value !== 'object') return;
        if (Array.isArray(value)) { value.forEach(walk); return; }
        if (Array.isArray(value.outbounds)) candidates.push(...value.outbounds);
        for (const child of Object.values(value)) if (child && typeof child === 'object') walk(child);
      };
      walk(root);
      // Older v2rayN exports use a root-level servers[] array with address/id
      // and omit both protocol and outbounds. Normalize that schema to the
      // same outbound converter so uploads and server-side imports agree.
      if (!candidates.length && root && !Array.isArray(root) && Array.isArray(root.servers)) {
        for (const server of root.servers) {
          if (!server || typeof server !== 'object') continue;
          const id = String(server.id || server.uuid || '').trim();
          const address = String(server.address || server.server || '').trim();
          const port = Number(server.port || server.server_port || 0);
          if (!id || !address || !Number.isInteger(port) || port < 1 || port > 65535) continue;
          const network = String(server.network || server.net || 'tcp').toLowerCase();
          const user = { id, alterId: server.alterId ?? server.aid ?? 0, security: server.security || server.cipher || 'auto' };
          const streamSettings = { network };
          if (network === 'ws') {
            streamSettings.wsSettings = { path: String(server.path || ''), headers: server.host ? { Host: String(server.host) } : {} };
          } else if (network === 'grpc') {
            streamSettings.grpcSettings = { serviceName: String(server.serviceName || server.path || '') };
          }
          candidates.push({
            tag: String(server.remarks || server.remark || server.name || ''),
            protocol: 'vmess',
            settings: { vnext: [{ address, port, users: [user] }] },
            streamSettings
          });
        }
      }
      const links = [];
      for (const [index, outbound] of candidates.entries()) {
        const protocol = String(outbound.protocol || outbound.type || '').toLowerCase();
        if (!['vmess', 'vless', 'trojan', 'shadowsocks', 'socks', 'http'].includes(protocol)) continue;
        const settings = outbound.settings || {};
        const endpoint = (settings.vnext || [])[0] || (settings.servers || [])[0] || {};
        const user = (endpoint.users || [])[0] || {};
        const server = String(endpoint.address || endpoint.server || '').trim();
        const port = Number(endpoint.port || 0);
        if (!server || !Number.isInteger(port) || port < 1 || port > 65535) continue;
        const host = server.includes(':') && !server.startsWith('[') ? '[' + server + ']' : server;
        const name = String(outbound.tag || outbound.name || `节点-${index + 1}`).replace(/[\r\n#]/g, ' ');
        const stream = outbound.streamSettings || {};
        const network = String(stream.network || 'tcp').toLowerCase();
        const security = String(stream.security || '').toLowerCase();
        const tls = stream.tlsSettings || {};
        const reality = stream.realitySettings || {};
        const sni = String(tls.serverName || reality.serverName || '');
        const query = new URLSearchParams();
        if (network) query.set('type', network);
        if (security === 'tls' || security === 'reality') query.set('security', security);
        if (sni) query.set('sni', sni);
        if (tls.fingerprint || reality.fingerprint) query.set('fp', tls.fingerprint || reality.fingerprint);
        if (user.flow) query.set('flow', user.flow);
        if (network === 'ws') {
          const ws = stream.wsSettings || {};
          if (ws.path) query.set('path', ws.path);
          const host = ws.headers && (ws.headers.Host || ws.headers.host);
          if (host) query.set('host', host);
        } else if (network === 'grpc') {
          const grpc = stream.grpcSettings || {};
          if (grpc.serviceName) query.set('serviceName', grpc.serviceName);
        }
        const fragment = encodeURIComponent(name);
        if (protocol === 'vmess') {
          const ws = stream.wsSettings || {};
          const tcpHeader = (stream.tcpSettings || {}).header || {};
          const tcpRequest = tcpHeader.request || {};
          const tcpHeaders = tcpRequest.headers || {};
          const tcpHost = tcpHeaders.Host || tcpHeaders.host || [];
          const grpc = stream.grpcSettings || {};
          const alpn = Array.isArray(tls.alpn) ? tls.alpn.join(',') : String(tls.alpn || '');
          const fingerprint = String(tls.fingerprint || '');
          const vmess = {
            v: '2', ps: name, add: server, port: String(port),
            id: String(user.id || ''), aid: String(user.alterId ?? 0),
            scy: String(user.security || 'auto'), net: network,
            type: String(tcpHeader.type || 'none'),
            tls: security === 'tls' ? 'tls' : '', sni,
            host: String(ws.headers?.Host || ws.headers?.host || tcpHost[0] || ''),
            path: String(ws.path || (Array.isArray(tcpRequest.path) ? tcpRequest.path[0] : tcpRequest.path) || grpc.serviceName || ''),
            alpn, fp: fingerprint
          };
          if (!vmess.id) continue;
          links.push('vmess://' + btoa(unescape(encodeURIComponent(JSON.stringify(vmess)))));
        } else if (protocol === 'vless') {
          const id = String(user.id || '');
          if (!id) continue;
          if (security === 'reality') {
            if (reality.publicKey) query.set('pbk', reality.publicKey);
            if (reality.shortId) query.set('sid', reality.shortId);
          }
          links.push('vless://' + encodeURIComponent(id) + '@' + host + ':' + port + '?' + query.toString() + '#' + fragment);
        } else if (protocol === 'trojan') {
          const password = String(endpoint.password || '');
          if (!password) continue;
          links.push('trojan://' + encodeURIComponent(password) + '@' + host + ':' + port + '?' + query.toString() + '#' + fragment);
        } else if (protocol === 'shadowsocks') {
          const method = String(endpoint.method || '');
          const password = String(endpoint.password || '');
          if (!method || !password) continue;
          const auth = btoa(unescape(encodeURIComponent(method + ':' + password)));
          links.push('ss://' + auth + '@' + host + ':' + port + '#' + fragment);
        } else {
          const users = endpoint.users || [];
          const auth = users[0] ? encodeURIComponent(String(users[0].user || '')) + ':' + encodeURIComponent(String(users[0].pass || '')) + '@' : '';
          links.push((protocol === 'socks' ? 'socks5' : 'http') + '://' + auth + host + ':' + port + '#' + fragment);
        }
      }
      return links;
    };

    const handleFileUpload = (e) => {
      const file = e.target.files[0]; if (!file) return;
      const reader = new FileReader();
      reader.onload = (evt) => {
        const content = evt.target.result;
        if (file.name.toLowerCase().endsWith('.json')) {
          try {
            const parsedJSON = JSON.parse(content);
            const v2rayLinks = v2rayNOutboundLinks(parsedJSON);
            if (v2rayLinks.length) {
              importText.value = v2rayLinks.join('\n');
              showMsg(`识别到 V2RayN/V2Ray 配置，成功解析 ${v2rayLinks.length} 个出站节点`, 'success');
              return;
            }
            const arr = findProxyArray(parsedJSON);
            if (!arr || !arr.length) throw new Error('找不到包含 server/address 的节点数组');
            const inheritedProtocol = String(parsedJSON && !Array.isArray(parsedJSON) ? (parsedJSON.protocol || parsedJSON.type || parsedJSON.scheme || '') : '').trim().toLowerCase();
            const lines = arr.map((item, index) => {
              const name = String(item.name || item.remark || item.remarks || item.proxy_name || item.ps || `节点-${index + 1}`).trim().replace(/[\r\n#]/g, ' ');
              const directURI = String(item.uri || item.url || item.link || item.proxy || item.vmess_link || item.vmessLink || '').trim();
              if (directURI && /^(socks5|socks|http|https|ss|vmess|vless|trojan):\/\//i.test(directURI)) {
                return directURI.includes('#') ? directURI : directURI + '#' + encodeURIComponent(name);
              }
              let type = String(item.type || item.protocol || item.scheme || item.configType || item.config_type || item.protocolType || inheritedProtocol || '').trim().toLowerCase();
              // Legacy v2rayN export: {version, remarks, servers:[{address,port,id,alterId,security,network,path}]}
              // does not declare a protocol. An id plus VMess transport fields identifies VMess.
              if (!type && (item.id || item.uuid) && (item.alterId !== undefined || item.aid !== undefined || item.network || item.net)) type = 'vmess';
              if (type === 'socks') type = 'socks5';
              if (type === 'https') type = 'http';
              const server = String(item.server || item.address || item.host || item.add || '').trim();
              const port = Number(item.port || item.server_port || item.serverPort || 0);
              if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return '';
              if (!['socks5', 'socks', 'http', 'https', 'ss', 'vmess', 'vless', 'trojan'].includes(type)) return '';
              const host = server.includes(':') && !server.startsWith('[') ? '[' + server + ']' : server;
              const fragment = encodeURIComponent(name);
              const username = item.username == null ? '' : String(item.username);
              const password = item.password == null ? '' : String(item.password);
              const tls = item.tls === true || String(item.tls).toLowerCase() === 'true' || ['tls', 'reality'].includes(String(item.security || item.streamSecurity || '').toLowerCase());
              if (type === 'vmess') {
                const ws = item['ws-opts'] || item.wsOpts || {};
                const headers = ws.headers || {};
                const uuid = String(item.uuid || item.id || '');
                if (!uuid) return '';
                const vmess = {
                  v: '2', ps: name, add: server, port: String(port),
                  id: uuid, aid: String(item.alterId ?? item.aid ?? 0),
                  scy: String(item.cipher || item.scy || (['tls', 'reality'].includes(String(item.security || '').toLowerCase()) ? 'auto' : (item.security || 'auto'))),
                  net: String(item.network || item.net || 'tcp'),
                  type: String(item.headerType || 'none'),
                  tls: tls ? 'tls' : '',
                  sni: String(item.servername || item.sni || ''),
                  host: String(headers.Host || headers.host || item.host || item.requestHost || ''),
                  path: String(ws.path || item.path || '')
                };
                const encoded = btoa(unescape(encodeURIComponent(JSON.stringify(vmess))));
                return 'vmess://' + encoded;
              }
              if (type === 'ss') {
                const cipher = String(item.cipher || item.method || '');
                if (!cipher || !password) return '';
                const auth = btoa(unescape(encodeURIComponent(cipher + ':' + password)));
                return 'ss://' + auth + '@' + host + ':' + port + '#' + fragment;
              }
              const query = new URLSearchParams();
              const network = String(item.network || item.net || '');
              if (network) query.set('type', network);
              if (tls) query.set('security', item.security || item.streamSecurity || 'tls');
              const sni = String(item.servername || item.sni || '');
              if (sni) query.set('sni', sni);
              const publicKey = String(item.publicKey || item.public_key || item.pbk || '');
              const shortId = String(item.shortId || item.short_id || item.sid || '');
              const fingerprint = String(item.fingerprint || item.fp || '');
              if (publicKey) query.set('pbk', publicKey);
              if (shortId) query.set('sid', shortId);
              if (fingerprint) query.set('fp', fingerprint);
              const flow = String(item.flow || '');
              if (flow) query.set('flow', flow);
              const ws = item['ws-opts'] || item.wsOpts || {};
              const headers = ws.headers || {};
              if (network === 'ws') {
                if (headers.Host || headers.host || item.requestHost) query.set('host', headers.Host || headers.host || item.requestHost);
                if (ws.path || item.path) query.set('path', ws.path || item.path);
              }
              const auth = type === 'vless'
                ? encodeURIComponent(String(item.uuid || item.id || username))
                : (type === 'trojan'
                  ? encodeURIComponent(password || username)
                  : ((username || password) ? encodeURIComponent(username) + ':' + encodeURIComponent(password) : ''));
              const queryString = query.toString();
              return type + '://' + auth + (auth ? '@' : '') + host + ':' + port + (queryString ? '?' + queryString : '') + '#' + fragment;
            }).filter(Boolean);
            if (!lines.length) throw new Error('无法识别代理协议或缺少有效服务器/端口。请确保 JSON 节点包含 type/protocol，或提供完整代理链接。');
            importText.value = lines.join('\n'); showMsg(`成功解析 ${lines.length} 条节点；导入时将按协议链接格式提交`, 'success');
          } catch (err) { showMsg('JSON 解析失败：' + err.message, 'error'); importText.value = ''; }
        } else {
          importText.value = content; showMsg('文件读取成功，请点击导入', 'success');
        }
      };
      reader.readAsText(file);
    };

    const importProxies = async () => {
      const content = String(importText.value || '').trim();
      if (!content) return showMsg('请输入或上传代理链接', 'warning');
      if (importing.value) return;
      importing.value = true;
      try {
        // Large imports use authenticated HTTP rather than the realtime WebSocket.
        // This keeps the browser event loop free while the server validates and syncs
        // a large batch, and avoids the short WebSocket RPC timeout.
        const response = await api('/api/v1/proxies/import', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ content, agent_machine_codes: importMachineCodes.value || [] })
        });
        if (!response.ok) throw new Error(await parseErr(response));
        const data = await response.json();
        const success = Number(data.success) || 0;
        const fail = Number(data.fail) || 0;
        if (data.sync_failed) {
          showMsg(`代理导入已完成：成功 ${success} 条，失败 ${fail} 条。${data.message || ''}。请进入配置管理点击“立即重试同步所有节点”。`, 'warning');
        } else if (success === 0) {
          showMsg(data.message || '没有成功导入节点，请检查格式和服务端日志', 'warning');
        } else if (fail > 0) {
          showMsg(`导入完成：成功 ${success} 条，跳过重复 ${Number(data.skipped) || 0} 条，失败 ${fail} 条。${data.message || ''}`, 'warning');
        } else if (Number(data.skipped) > 0) {
          showMsg(`导入完成：新增 ${success} 条，跳过已存在的相同节点 ${Number(data.skipped)} 条`, 'success');
        } else {
          showMsg(`导入成功 ${success} 条`, 'success');
        }
        await loadProxies();
        if (success > 0) showImport.value = false;
      } catch (e) {
        showMsg((e && e.name === 'TypeError') ? '导入请求连接中断，结果暂时无法确认。请先刷新代理列表；再次导入时系统会跳过已存在的相同节点。' : (e.message || '导入失败'), 'error');
      } finally {
        importing.value = false;
      }
    };

    const agentRefreshing = ref(false);
    let agentBindingRevision = 0;
    let agentStatusRevision = 0;
    let serverClockOffsetMs = 0;
    const serverNowMilliseconds = () => Date.now() + serverClockOffsetMs;
    const serverNowSeconds = () => serverNowMilliseconds() / 1000;
    const syncServerClock = (serverTime) => {
      const value = Number(serverTime) || 0;
      if (value > 0) serverClockOffsetMs = value * 1000 - Date.now();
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
      const revocationRevision = agentBindingRevision;
      const statusRevision = agentStatusRevision;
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
        const now = Math.floor(serverNowSeconds());
        const list = [];
        Object.keys(data || {}).forEach(code => {
          const item = data[code] || {};
          const last = Number(item.last_seen) || 0;
          const online = isAgentHeartbeatOnline(last, now);
          const status = item.status && typeof item.status === 'object' ? item.status : {};
          const reportedAt = Number(status.received_at) || 0;
          const hostname = String(status.hostname || '');
          const os = String(status.os || '');
          const arch = String(status.arch || '');
          const mihomoVersion = normalizeMihomoVersion(status.mihomo_version);
          const runtimeReported = reportedAt > 0 || Boolean(hostname || os || arch || mihomoVersion);
          const lastError = String(status.last_error || '');
          const telemetryFields = normalizeTelemetryFields(status, Number(status.telemetry_received_at_ms) || 0);
          const mihomoProcessReported = typeof status.mihomo_process_running === 'boolean';
          const mihomoApiReported = typeof status.mihomo_api_healthy === 'boolean' || typeof status.mihomo_healthy === 'boolean';

          let runtimeMessage = '';
          if (!runtimeReported) {
            runtimeMessage = last > 0
              ? '有认证通信记录，但没有有效运行状态；请检查 Agent 心跳上报日志、版本和主控地址'
              : '尚无通信记录；请检查 Agent 是否启动、绑定 Token 和主控地址';
          } else if (!online) {
            runtimeMessage = '运行状态已记录，但心跳已超时；请检查 Agent 进程和网络连接';
          } else if (mihomoProcessReported && status.mihomo_process_running === false) {
            runtimeMessage = lastError || 'Agent 已明确报告 Mihomo 进程未运行';
          } else if (mihomoApiReported && !(status.mihomo_api_healthy === true || status.mihomo_healthy === true)) {
            runtimeMessage = lastError || 'Mihomo API 健康检查未通过';
          }

          list.push({
            code,
            remark: String(item.remark || ''),
            authorized: item.authorized === true,
            tokenConfigured: item.token_configured === true,
            ...telemetryFields,
            online,
            last_seen: last,
            hostname,
            os,
            arch,
            runtimePlatformReported: typeof status.runtime_platform === 'string' && status.runtime_platform.trim() !== '',
            runtimePlatform: String(status.runtime_platform || ''),
            tunSupportedReported: typeof status.tun_supported === 'boolean',
            tunSupported: typeof status.tun_supported === 'boolean' ? status.tun_supported : null,
            mihomoProcessReported,
            mihomoRunning: online && status.mihomo_process_running === true,
            mihomoApiReported,
            mihomoApiHealthy: online && (status.mihomo_api_healthy === true || status.mihomo_healthy === true),
            mihomoVersion,
            ImageIncludedReported: typeof status._image_included === 'boolean',
            ImageIncluded: status._image_included === true,
            CapabilityReported: typeof status._available === 'boolean',
            ControlSupportedReported: typeof status._control_supported === 'boolean',
            ControlSupported: status._control_supported === true,
            RunningReported: online && typeof status._running === 'boolean',
            BinaryAvailable: status._available === true,
            Available: status._available === true && status._control_supported === true,
            EnabledReported: typeof item._enabled === 'boolean' || typeof status._enabled === 'boolean',
            Enabled: typeof item._enabled === 'boolean'
              ? item._enabled
              : (typeof status._enabled === 'boolean' ? status._enabled : false),
            Running: online && status._running === true,
            DNSHealthReported: typeof status._dns_healthy === 'boolean',
            DomesticListener: online && status._domestic_listener === true,
            DomesticReported: online && typeof status._domestic_listener === 'boolean',
            DNSHealthy: online && status._dns_healthy === true,
            LastError: String(status._last_error || ''),
            Version: String(status._version || ''),
            ConfigHash: String(status._config_sha256 || ''),
            runtimeReported,
            runtimeMessage,
            lastError,
            updated_at: formatAgentTimestamp(last),
            telemetryUpdatedAtLabel: telemetryFields.telemetryUpdatedAt > 0 ? formatAgentTimestamp(Math.floor(telemetryFields.telemetryUpdatedAt / 1000)) : '',
            pendingCommand: item.pending_command && typeof item.pending_command === 'object' ? item.pending_command : null,
            commandResult: item.command_result && typeof item.command_result === 'object' ? item.command_result : null
          });
        });
        list.sort((a, b) => (b.last_seen || 0) - (a.last_seen || 0));
        if (revocationRevision !== agentBindingRevision) {
          // A revoke event arrived while this snapshot was loading. Discard it
          // and fetch a fresh authoritative snapshot after releasing the lock.
          retryAfterRevocation = true;
        } else if (statusRevision !== agentStatusRevision) {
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
          if (page.value === 'instances') Promise.resolve().then(() => loadMachineProxyModes(list));
        }
      } catch (e) {
        if (!hasExistingData) {
          agentLoadError.value = '读取实例失败：网络连接异常，请检查主控服务和浏览器连接。';
        } else {
          console.warn('静默刷新实例失败，保留现有列表', e);
        }
        console.error('读取实例失败', e);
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
        console.warn('批量读取机器代理模式失败', e);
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
      if (!enabled && (!state.enabled || !window.confirm('关闭后将删除该 Agent 主机上的 S5M 专属防护规则，Docker 已发布端口将不再受此白名单保护。确定关闭吗？'))) return;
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
      if (!confirm('确定删除机器码 "' + code + '" 的 Token？')) return;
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
        const response = await fetch('/api/v1/agents/' + encodeURIComponent(code) + '/subscription-token', {
          method: 'POST',
          headers: authHeaders()
        });
        const data = await response.json().catch(() => ({}));
        if (response.status === 401) { logout(); throw new Error('登录已失效，请重新登录'); }
        if (!response.ok || !data.token) throw new Error(data.error || '生成设备订阅链接失败');
        const url = new URL('/api/v1/subscribe', window.location.href);
        url.searchParams.set('token', data.token);
        await safeCopy(url.toString());
      } catch (e) {
        showMsg(e.message || '生成设备订阅链接失败', 'error');
      } finally {
        subscriptionTokenBusy[code] = false;
      }
    };

    const yamlIndent = line => {
      const match = String(line || '').match(/^ */);
      return match ? match[0].length : 0;
    };
    // Parse only the simple scalar flow-sequence form used by Mihomo nameserver.
    // Nested collections/tags are intentionally rejected instead of being rewritten
    // by this lightweight editor.
    const yamlSectionBounds = (lines, section) => {
      const start = lines.findIndex(line => new RegExp('^' + section + ':\\s*(?:#.*)?$').test(line));
      if (start < 0) return null;
      const sectionIndent = yamlIndent(lines[start]);
      let end = start + 1;
      while (end < lines.length) {
        const line = lines[end];
        if (line.trim() && !/^\s*#/.test(line) && yamlIndent(line) <= sectionIndent) break;
        end++;
      }
      return { start, end, sectionIndent };
    };
    const assertUniqueYamlSections = (lines, sections) => {
      for (const section of sections) {
        const count = lines.filter(line => new RegExp('^' + section + ':\\s*(?:#.*)?$').test(line)).length;
        if (count > 1) throw new Error('YAML 存在重复的顶层 ' + section + ' 配置块；请先重新加载原始 YAML 并检查');
      }
    };
    const yamlChildIndent = (lines, bounds) => {
      let childIndent = Infinity;
      for (let i = bounds.start + 1; i < bounds.end; i++) {
        const line = lines[i];
        if (!line.trim() || /^\s*#/.test(line)) continue;
        const indent = yamlIndent(line);
        if (indent > bounds.sectionIndent) childIndent = Math.min(childIndent, indent);
      }
      return Number.isFinite(childIndent) ? childIndent : bounds.sectionIndent + 2;
    };
    const findYamlChild = (lines, bounds, key) => {
      const childIndent = yamlChildIndent(lines, bounds);
      const keyPattern = new RegExp('^' + key + ':(?:\\s|$)');
      const index = lines.findIndex((line, i) =>
        i > bounds.start && i < bounds.end &&
        yamlIndent(line) === childIndent &&
        keyPattern.test(line.trim())
      );
      return { index, indent: index >= 0 ? yamlIndent(lines[index]) : childIndent };
    };
    const setYamlScalar = (yaml, section, key, value) => {
      const lines = String(yaml || '').split(/\r?\n/);
      const bounds = yamlSectionBounds(lines, section);
      if (!bounds) {
        if (lines.length && lines[lines.length - 1].trim()) lines.push('');
        lines.push(section + ':', '  ' + key + ': ' + value);
      } else {
        const child = findYamlChild(lines, bounds, key);
        if (child.index >= 0) {
          const original = lines[child.index];
          const inlineComment = original.match(/\s+#.*$/);
          lines[child.index] = ' '.repeat(child.indent) + key + ': ' + value + (inlineComment ? inlineComment[0] : '');
        }
        else lines.splice(bounds.start + 1, 0, ' '.repeat(child.indent) + key + ': ' + value);
      }
      return lines.join('\n');
    };
    const readYamlScalar = (yaml, section, key) => {
      const lines = String(yaml || '').split(/\r?\n/), bounds = yamlSectionBounds(lines, section);
      if (!bounds) return '';
      const child = findYamlChild(lines, bounds, key);
      return child.index >= 0
        ? lines[child.index].trim().slice(key.length + 1).split('#')[0].trim().replace(/^['"]|['"]$/g, '')
        : '';
    };
    const readYamlRootScalar = (yaml, key) => {
      const line = String(yaml || '').split(/\r?\n/).find(item =>
        item.trim() && !/^\s*#/.test(item) && yamlIndent(item) === 0 && new RegExp('^' + key + '\\s*:').test(item.trim())
      );
      return line ? line.trim().slice(key.length + 1).split('#')[0].trim().replace(/^['"]|['"]$/g, '') : '';
    };
    const setYamlRootScalar = (yaml, key, value) => {
      const lines = String(yaml || '').split(/\r?\n/);
      const index = lines.findIndex(item =>
        item.trim() && !/^\s*#/.test(item) && yamlIndent(item) === 0 && new RegExp('^' + key + '\\s*:').test(item.trim())
      );
      if (index >= 0) {
        const original = lines[index];
        const inlineComment = original.match(/\s+#.*$/);
        lines[index] = key + ': ' + value + (inlineComment ? inlineComment[0] : '');
      } else {
        lines.unshift(key + ': ' + value);
      }
      return lines.join('\n');
    };
    const syncConfigQuickSettingsFromYaml = () => {
      const isYamlEnabled = value => /^(?:true|yes|on)$/i.test(String(value || '').trim().replace(/^['"]|['"]$/g, ''));
      const ipv6Value = readYamlRootScalar(configYaml.value, 'ipv6');
      configIpv6Enabled.value = ipv6Value === '' ? true : isYamlEnabled(ipv6Value);
      configTunEnabled.value = isYamlEnabled(readYamlScalar(configYaml.value, 'tun', 'enable'));
      configDnsEnabled.value = isYamlEnabled(readYamlScalar(configYaml.value, 'dns', 'enable'));
    };
    const applyConfigQuickSettings = () => {
      if (!selectedConfigNode.value) return showMsg('请先选择节点', 'warning');
      try {
        const lines = String(configYaml.value || '').split(/\r?\n/);
        assertUniqueYamlSections(lines, ['tun', 'dns']);
        let yaml = setYamlRootScalar(lines.join('\n'), 'ipv6', configIpv6Enabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'tun', 'enable', configTunEnabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'dns', 'enable', configDnsEnabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'dns', 'ipv6', configIpv6Enabled.value ? 'true' : 'false');
        if (configIpv6Enabled.value) {
          yaml = setYamlScalar(yaml, 'dns', 'fake-ip-range6', 'fdfe:dcba:9876::1/64');
        } else {
          const disabledLines = yaml.split(/\r?\n/);
          const dnsBounds = yamlSectionBounds(disabledLines, 'dns');
          if (dnsBounds) {
            const range6 = findYamlChild(disabledLines, dnsBounds, 'fake-ip-range6');
            if (range6.index >= 0) disabledLines.splice(range6.index, 1);
          }
          yaml = disabledLines.join('\n');
        }
        configYaml.value = yaml.replace(/\n*$/, '\n');
        syncConfigQuickSettingsFromYaml();
        showMsg('快捷设置已更新 YAML（尚未保存），请检查后保存', 'success');
      } catch (error) {
        showMsg('快捷设置未写入：' + (error.message || String(error)), 'error');
      }
    };

    const loadNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim();
      const generation = ++nodeConfigLoadGeneration;
      configYaml.value = '';
      savedConfigYaml.value = '';
      candidateConfigSHA256.value = '';
      configLoadError.value = '';
      configLoading.value = false;
      syncConfigQuickSettingsFromYaml();
      if (!code) return;
      configLoading.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.get', machine_code: code });
        const data = result.data || result;
        if (generation !== nodeConfigLoadGeneration || String(selectedConfigNode.value || '').trim() !== code) return;
        configYaml.value = String(data.config_yaml || '');
        candidateConfigSHA256.value = String(data.candidate_sha256 || '');
        savedConfigYaml.value = data.needs_review === true ? '' : configYaml.value;
        syncConfigQuickSettingsFromYaml();
        if (data.needs_review === true) {
          showMsg('该节点策略待复核：' + String(data.review_reason || '代理授权或路由输入已变化') + '。复核并保存完整 YAML 后才允许 Apply。', 'warning');
        } else {
          showMsg('已加载节点 ' + code + ' 的独立 YAML', 'success');
        }
      } catch (e) {
        if (generation !== nodeConfigLoadGeneration || String(selectedConfigNode.value || '').trim() !== code) return;
        configYaml.value = '';
        savedConfigYaml.value = '';
        candidateConfigSHA256.value = '';
        configLoadError.value = e.message || '节点配置读取失败，请检查实时连接后重试';
        syncConfigQuickSettingsFromYaml();
        showMsg('读取节点配置失败：' + configLoadError.value, 'error');
      } finally {
        if (generation === nodeConfigLoadGeneration) configLoading.value = false;
      }
    };

    const saveNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim(), yaml = String(configYaml.value || '');
      if (!code) return showMsg('保存失败：请先选择节点机器码', 'warning');
      if (!yaml.trim()) return showMsg('保存失败：YAML 配置不能为空', 'warning');
      if (!/^[a-f0-9]{64}$/i.test(candidateConfigSHA256.value)) return showMsg('保存失败：候选版本摘要缺失，请重新加载候选配置', 'warning');
      if (savingConfig.value) return;
      savingConfig.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.save', machine_code: code, config_yaml: yaml, candidate_sha256: candidateConfigSHA256.value });
        const data = result.data || result;
        if (result.ok === false || data.ok === false || data.error) {
          if (Number(result.status || data.status) === 409) {
            savedConfigYaml.value = '';
            candidateConfigSHA256.value = '';
            showMsg('策略版本已变化，陈旧候选未保存；请重新加载候选配置后再保存', 'warning');
            return;
          }
          throw new Error(result.error || data.error || data.message || '服务器拒绝保存配置');
        }
        const verifyResult = await sendBrowserWSControl({ type: 'node.config.get', machine_code: code });
        const verify = verifyResult.data || verifyResult;
        if (String(verify.config_yaml || '') !== yaml) {
          showMsg('保存已返回，但 WebSocket 回读内容不一致；请重新加载核对', 'error');
          return;
        }
        if (String(selectedConfigNode.value || '').trim() !== code) return;
        if (String(configYaml.value || '') !== yaml) {
          showMsg('已保存并验证提交时的 YAML；编辑器内容在保存期间发生变化，请再次保存最新修改', 'warning');
          return;
        }
        candidateConfigSHA256.value = String(verify.candidate_sha256 || '');
        if (verify.needs_review === true) {
          savedConfigYaml.value = '';
          showMsg('配置已保存，但当前生成策略仍与批准内容不一致；请复核候选后再 Apply', 'warning');
          return;
        }
        savedConfigYaml.value = yaml;
        showMsg(data.message || '节点 YAML 已保存为草稿；需要单独点击“应用配置”才会创建 Apply 快照', 'success');
      } catch (e) {
        if (String(selectedConfigNode.value || '').trim() === code) showMsg('保存失败：' + (e.message || String(e)), 'error');
        console.error('[S5M node config] WebSocket save failed', { code, error: e });
      } finally { savingConfig.value = false; }
    };

    const applyNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim();
      const yaml = String(configYaml.value || '');
      if (!code) return showMsg('Apply 失败：请先选择节点机器码', 'warning');
      if (!yaml.trim() || yaml !== savedConfigYaml.value) {
        return showMsg('当前 YAML 尚未保存或已被修改；请先保存并回读验证，再单独点击应用配置', 'warning');
      }
      if (savingConfig.value || applyingConfig.value) return;
      applyingConfig.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.apply', machine_code: code });
        const data = result.data || {};
        if (!result.ok || data.ok === false || result.error || data.error) {
          throw new Error(result.error || data.error || data.message || '主控端拒绝创建 Apply 快照');
        }
        if (String(selectedConfigNode.value || '').trim() !== code) return;
        showMsg(
          '已创建 Apply 快照：generation ' + data.generation + '，SHA-256 ' + String(data.sha256 || '').slice(0, 16) +
          '…；等待 Agent 拉取、应用并返回 Activated 回执。',
          'success'
        );
      } catch (e) {
        if (String(selectedConfigNode.value || '').trim() === code) {
          showMsg('Apply 失败：' + (e.message || String(e)), 'error');
        }
      } finally {
        applyingConfig.value = false;
      }
    };

    const safeCopy = async (text) => {
      try {
        if (navigator.clipboard && window.isSecureContext) {
          await navigator.clipboard.writeText(String(text ?? ''));
        } else {
          const t = document.createElement('textarea');
          t.value = String(text ?? '');
          t.style.position = 'fixed';
          t.style.left = '-9999px';
          document.body.appendChild(t);
          t.select();
          const ok = document.execCommand('copy');
          document.body.removeChild(t);
          if (!ok) throw new Error('浏览器复制操作失败');
        }
        showMsg('复制成功', 'success');
      } catch (e) {
        showMsg('复制失败：' + (e.message || '请检查浏览器权限'), 'error');
      }
    };

    const retryNodeConfigSync = async () => {
      if (retryingNodeConfigSync.value) return;
      retryingNodeConfigSync.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'nodes.config-sync.retry' });
        const data = result.data || {};
        if (!result.ok || data.ok === false) throw new Error(result.error || data.error || data.message || '节点配置同步失败');
        showMsg(data.message || '已重新检查节点候选配置', 'success');
      } catch (e) {
        showMsg(e.message || '节点配置同步失败', 'error');
      } finally {
        retryingNodeConfigSync.value = false;
      }
    };


    onMounted(() => {
      window.addEventListener('resize', updateCompactViewport, { passive: true });
      updateCompactViewport();
      if (token.value && !mustChangePassword.value) {
        // The authenticated ticket request validates the saved session. The
        // active page snapshot is loaded after the WebSocket opens.
        browserEventsStopped = false;
        connectBrowserEvents();
        startStaleStatusTimer();
      }
    });

    onUnmounted(() => {
      window.removeEventListener('resize', updateCompactViewport);
      if (overviewTimer !== null) clearInterval(overviewTimer);
      overviewTimer = null;
      if (staleStatusTimer !== null) clearInterval(staleStatusTimer);
      staleStatusTimer = null;
      stopBrowserEvents();
    });

    return {
      page, pageTitle, navItems, isCompactViewport, theme, themeOptions, currentThemeLabel, setTheme, token, loginUser, loginPass, loggingIn, currentUser,
      pwdDialog, pwdSaving, pwdForm, mustChangePassword, handleLoginEnter, handleUserMenu, resetPwdForm, changeAdminPassword,
      overview, loadingOverview, overviewLoadError, traffic, realtimeStatus, connectBrowserEvents, proxies, loadingProxies, proxyLoadError, filteredProxies, availableMachineCodes, proxyGroupCodes, activeGroup,
      getUnboundCount, getMachineProxyCount, machineCodeOptionLabel, machineCodeStatus, nodeConfigState, openProxiesForMachine, openNodeConfigForMachine,
      newMachineCode, generatedToken, generating, agentEntries, agentLoading, agentRefreshing, agentSearch, agentStatusFilter, filteredAgentEntries,
      selectedAgentCode, selectedAgent, visibleAgentEntries, showMoreAgentEntries, selectAgentDevice,
      agentSourceRouting, agentSourceRoutingLoading, agentSourceRoutingErrors, sourcePoolDraft, sourcePoolBusy,
      sourceRoutingDrafts, sourceRoutingPreviews, sourceRoutingBusy,
      loadAgentSourceRouting, sourcePoolAllocationCount, createAgentSourcePool, disableAgentSourcePool,
      sourceProxyAssignment, isSourceProxySelected, toggleSourceProxy, setSourceProxyPool, setSourceProxyMode,
      previewAgentSourceRouting, saveAgentSourceRouting,
      agentConfigDetails, agentConfigLoading, agentConfigErrors, agentConfigStatus, agentMihomoStatus, loadAgentConfigDetail,
      agentSessionHistory, clearAgentSessionHistory,
      retryingNodeConfigSync, retryNodeConfigSync,
      machineProxyModes, machineProxyModeLoadErrors, machineProxyModeLoading, loadMachineProxyModes,
      configYaml, configLoading, configLoadError, configTunEnabled, configDnsEnabled, configIpv6Enabled, syncConfigQuickSettingsFromYaml, applyConfigQuickSettings,
      selectedConfigNode, savingConfig, savedConfigYaml, applyingConfig, applyNodeConfig, publishing,
      kernelUpdateDialog, kernelUpdateMachineCode, kernelUpdateVersion, kernelUpdateSHA256, queueingKernelUpdate, kernelUpdateInfo, kernelUpdateInfoLoading,
      openAgentKernelUpdate, loadAgentKernelUpdateInfo, queueAgentKernelUpdate,
      hostIsolationDialog, hostIsolationMachineCode, hostIsolationLoading, hostIsolationSaving, hostIsolationRetrying, hostIsolationError, hostIsolationState, hostIsolationInput, hostIsolationAudit, hostIsolationParsed, openAgentHostIsolation, saveAgentHostIsolation, retryAgentHostIsolation,
      systemLogs, loadingSystemLogs, restoringBackup, loadSystemLogs, downloadBackup, restoreBackup,
      dnsBootstrapResolversText, dnsDefaultResolversText, dnsSettingsLoading, dnsSettingsSaving, dnsSettingsLoadError, loadDnsSettings, saveDnsSettings,
      templateProfiles, selectedTemplateID, templateCreateID, templateCreateName, templateCreatePlatform, templateCreating, templateSelectedNodeCodes, templateBatchResults, templateEligibleNodes, toggleTemplateNodeSelection, selectAllTemplateNodes, clearTemplateNodeSelection, createMihomoTemplateProfile,
      templateDraftYaml, templateSavedYaml, templateCurrentVersion, templateVersions, templateNodes, templateSelectedNode,
      templatePublishNote, templateLoading, templateBusy, templateLoadError, templateValidation,
      loadMihomoTemplate, validateMihomoTemplateDraft, saveMihomoTemplateDraft, publishMihomoTemplate,
      applyMihomoTemplateToNode, rollbackMihomoNodeTemplate, deleteMihomoTemplateVersion,
      proxyDialog, proxyForm, savingProxy,
      savingMachineProxyMode, saveMachineProxyMode,
      showImport, importTab, importText, importing, importMachineCodes, selectedProxyIds, proxyTableRef, selectedProxyIdSet, allFilteredProxiesSelected, toggleSelectAllFilteredProxies, bulkMachineCodes, bulkProxyBusy, onProxySelectionChange, toggleMobileProxySelection, bulkDeleteProxies, bulkBindProxies,
      switchPage, doLogin, logout, loadOverview,
      loadProxies, openCreateProxy, openEditProxy, saveProxy, deleteProxy, importProxies, handleFileUpload,
      loadAgentsData, generateAgentToken, deleteAgent, editAgentRemark, safeCopy, rotateAgentSubscriptionToken, subscriptionTokenBusy,
      loadNodeConfig, saveNodeConfig,
      fmtBytes, fmtSpeed
    };
  }
}).use(ElementPlus).mount('#app');
