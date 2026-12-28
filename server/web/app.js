const { createApp, ref, reactive, onMounted, onUnmounted, computed, watch, nextTick } = Vue;
const adminCore = window.S5MAdminCore.createCore({ windowRef: window });
const adminConfig = window.S5MAdminConfig.createConfig();
const adminProxiesFactory = window.S5MAdminProxies.createProxies;
const adminAgentsFactory = window.S5MAdminAgents.createAgents;

createApp({
  setup() {
    const { safeStorage, createApiClient, normalizeMihomoVersion, fmtBytes, fmtSpeed, buildMachineProxyCounts } = adminCore;
    const { yamlIndent, yamlSectionBounds, assertUniqueYamlSections, yamlChildIndent, findYamlChild, setYamlScalar, readYamlScalar, readYamlRootScalar, setYamlRootScalar } = adminConfig;
    const page = ref('dashboard');
    const isCompactViewport = ref(typeof window !== 'undefined' && window.innerWidth <= 760);
    const updateCompactViewport = () => {
      if (typeof window === 'undefined') return;
      const compact = window.innerWidth <= 760;
      if (compact !== isCompactViewport.value) isCompactViewport.value = compact;
    };
    const navItems = [
      { key: 'dashboard', label: '系统概览', icon: ElementPlusIconsVue.DataBoard },
      { key: 'instances', label: '节点设备管理', icon: ElementPlusIconsVue.Monitor },
      { key: 'proxies', label: '代理管理', icon: ElementPlusIconsVue.Connection },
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
    const adminApi = createApiClient({
      getToken: () => token.value,
      onUnauthorized: () => logout(),
      fetchImpl: (path, opts) => window.fetch(path, opts)
    });
    const { authHeaders, api } = adminApi;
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
    let browserWSRPC = null;
    const browserWSTransport = window.S5MAdminWSTransport.createTransport({
      getToken: () => Boolean(token.value),
      onStatus: status => { realtimeStatus.value = status; },
      onDisconnect: () => browserWSRPC.rejectAll('实时通道已断开，请重新连接后重试'),
      onRetry: () => connectBrowserEvents()
    });
    browserWSRPC = window.S5MAdminWSRPC.createRequestManager({
      getSocket: () => browserWSTransport.getSocket(),
      isConnected: () => realtimeStatus.value === 'connected',
      openState: WebSocket.OPEN,
      createRequestId: () => (window.crypto && typeof window.crypto.randomUUID === 'function')
        ? window.crypto.randomUUID()
        : String(Date.now()) + '-' + Math.random().toString(16).slice(2),
      timeoutMs: 36000
    });
    let staleStatusTimer = null;
    const telemetryLastRenderAt = new Map();
    const telemetryLastReceivedAt = new Map();
    const telemetryLastSeq = new Map();
    let overviewTimer = null;
    let overviewReloadQueued = false;
    let overviewResyncRequested = false;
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
    const publishing = ref(false);
    const showMsg = (msg, type) => { ElementPlus.ElMessage({ message: msg, type: type || 'info', duration: 3000 }); };
    async function parseErr(res) {
      try { const d = await res.json(); return d.error || d.message || ('HTTP ' + res.status); }
      catch (e) { return 'HTTP ' + res.status; }
    }

    const sendBrowserWSControl = (payload) => browserWSRPC.send(payload);

    const stopBrowserEvents = () => {
      browserWSTransport.stop();
    };
    const adminNodeConfig = window.S5MAdminNodeConfig.createNodeConfig({
      ref, watch, sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      showMsg, yamlHelpers: adminConfig, consoleRef: console
    });
    const {
      retryingNodeConfigSync, configYaml, savedConfigYaml, candidateConfigSHA256,
      configLoading, configLoadError, applyingConfig, configTunEnabled, configDnsEnabled,
      configIpv6Enabled, selectedConfigNode, savingConfig,
      syncConfigQuickSettingsFromYaml, applyConfigQuickSettings,
      loadNodeConfig, saveNodeConfig, applyNodeConfig, retryNodeConfigSync
    } = adminNodeConfig;

    const adminAgents = adminAgentsFactory({
      ref, reactive, computed, watch, api,
      sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      showMsg, ElementPlus, windowRef: window, adminAgentSnapshot: window.S5MAdminAgentSnapshot,
      page,
      getAgentBindingRevision: () => agentBindingRevision,
      getAgentStatusRevision: () => agentStatusRevision,
      syncServerClock: value => syncServerClock(value),
      serverNowSeconds: () => serverNowSeconds(),
      isAgentHeartbeatOnline: (lastSeen, now) => isAgentHeartbeatOnline(lastSeen, now),
      normalizeTelemetryFields: (status, receivedAt) => normalizeTelemetryFields(status, receivedAt),
      normalizeMihomoVersion,
      formatAgentTimestamp: value => formatAgentTimestamp(value),
      selectedConfigNode, configYaml, safeCopy: value => safeCopy(value),
      authHeaders, logout: () => logout(), consoleRef: console
    });
    const {
      newMachineCode, generatedToken, generating, agentEntries, agentLoadError, agentLoading, agentRefreshing,
      agentSearch, agentStatusFilter, filteredAgentEntries, selectedAgentCode, selectedAgent,
      visibleAgentEntries, showMoreAgentEntries, selectAgentDevice, findAgentEntryIndex,
      agentConfigDetails, agentConfigLoading, agentConfigErrors, agentConfigStatus, agentMihomoStatus,
      loadAgentConfigDetail, invalidateAgentConfigDetail,
      agentSourceRouting, agentSourceRoutingLoading, agentSourceRoutingErrors, sourcePoolDraft, sourcePoolBusy,
      sourceRoutingDrafts, sourceRoutingPreviews, sourceRoutingBusy, loadAgentSourceRouting,
      sourcePoolAllocationCount, sourceProxyAssignment, isSourceProxySelected, invalidateSourceRoutingPreview,
      toggleSourceProxy, setSourceProxyPool, setSourceProxyMode, previewAgentSourceRouting,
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
    } = adminAgents;

    const adminProxies = adminProxiesFactory({
      ref, reactive, computed, watch, nextTick, api,
      sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      showMsg, parseErr, ElementPlus, windowRef: window, agentEntries, isCompactViewport, consoleRef: console
    });
    const {
      proxies, loadingProxies, proxyLoadError, proxyDialog, proxyForm, savingProxy,
      showImport, importTab, importText, importing, importMachineCodes,
      selectedProxyIds, selectedProxyIdSet, proxyTableRef, allFilteredProxiesSelected,
      bulkMachineCodes, bulkProxyBusy, activeGroup, availableMachineCodes, proxyGroupCodes,
      filteredProxies, getUnboundCount, loadProxies, openCreateProxy, openEditProxy, saveProxy,
      onProxySelectionChange, toggleSelectAllFilteredProxies, toggleMobileProxySelection,
      bulkDeleteProxies, bulkBindProxies, deleteProxy, handleFileUpload, importProxies
    } = adminProxies;
    const machineProxyCounts = computed(() => buildMachineProxyCounts(proxies.value));
    const getMachineProxyCount = code => machineProxyCounts.value[String(code || '').trim()] || 0;
    const openProxiesForMachine = code => {
      activeGroup.value = code;
      switchPage('proxies');
    };
    const adminTemplates = window.S5MAdminTemplates.createTemplates({
      ref, computed, api, sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      showMsg, ElementPlus
    });
    const {
      dnsBootstrapResolversText, dnsDefaultResolversText, dnsSettingsLoading, dnsSettingsSaving, dnsSettingsLoadError,
      templateProfiles, selectedTemplateID, templateCreateID, templateCreateName, templateCreatePlatform,
      templateCreating, templateSelectedNodeCodes, templateBatchResults, templateEligibleNodes,
      templateDraftYaml, templateSavedYaml, templateCurrentVersion, templateVersions, templateNodes,
      templateSelectedNode, templatePublishNote, templateLoading, templateBusy, templateLoadError, templateValidation,
      loadDnsSettings, saveDnsSettings, loadMihomoTemplate, validateMihomoTemplateDraft, saveMihomoTemplateDraft,
      publishMihomoTemplate, applyMihomoTemplateToNode, rollbackMihomoNodeTemplate, deleteMihomoTemplateVersion,
      toggleTemplateNodeSelection, selectAllTemplateNodes, clearTemplateNodeSelection, createMihomoTemplateProfile
    } = adminTemplates;
    const adminSystem = window.S5MAdminSystem.createSystem({
      ref, sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      api, authHeaders, logout: () => logout(), showMsg, ElementPlus, windowRef: window
    });
    const { systemLogs, loadingSystemLogs, restoringBackup, loadSystemLogs, downloadBackup, restoreBackup } = adminSystem;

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
    const nodeConfigState = () => '可在配置管理中查看/编辑';
    const openNodeConfigForMachine = (code) => {
      switchPage('config');
      selectedConfigNode.value = code;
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

    const onOpen = () => {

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
        if (page.value === 'templates') { loadMihomoTemplate(); loadDnsSettings(); }
        if (page.value === 'system') loadSystemLogs();
    };
    const onMessage = (event) => {

        // Resolve browser-originated control requests on the same primary WebSocket.
        let envelope;
        try { envelope = JSON.parse(event.data); } catch (_) { return; }
        if (envelope.type === 'request.result' && envelope.request_id) {
          browserWSRPC.resolve(envelope);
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
    const onClose = () => {
      browserWSRPC.rejectAll('实时通道已断开，操作结果未确认；请刷新状态后再决定是否重试');
    };

    const connectBrowserEvents = async () => {
      browserWSTransport.resume();
      const generation = browserWSTransport.beginAttempt();
      if (generation === null) return;
      try {
        const ticket = browserWSTransport.beginTicket(generation);
        let res;
        try {
          res = await api('/api/v1/events/ticket', { method: 'POST', signal: ticket.signal });
        } finally {
          browserWSTransport.finishTicket(ticket);
        }
        const data = await res.json().catch(() => ({}));
        if (!res.ok || !data.ticket) throw new Error(data.error || '获取实时通道授权失败');
        if (!browserWSTransport.isCurrent(generation)) return;
        const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const socket = new WebSocket(scheme + '//' + window.location.host + '/api/v1/events/ws?ticket=' + encodeURIComponent(data.ticket));
        browserWSTransport.attachSocket(generation, socket, {
          open: onOpen,
          message: onMessage,
          close: onClose
        });
      } catch (e) {
        if (!browserWSTransport.isCurrent(generation)) return;
        browserWSTransport.fail(generation);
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
            loginPass.value = ''; switchPage('dashboard'); startStaleStatusTimer(); connectBrowserEvents();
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
      if (v === 'templates') { loadMihomoTemplate(); loadDnsSettings(); }
      if (v === 'system') loadSystemLogs();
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

    // System logs and database backup/restore handlers are owned by admin-system.js.

    // Mihomo template lifecycle and Master DNS settings are owned by admin-templates.js.

    // Proxy CRUD, filtering, selection and import handlers are owned by admin-proxies.js.

    let agentBindingRevision = 0;
    let agentStatusRevision = 0;
    let serverClockOffsetMs = 0;
    const serverNowMilliseconds = () => Date.now() + serverClockOffsetMs;
    const {
      isTelemetryFresh,
      isAgentHeartbeatOnline,
      formatAgentTimestamp,
      normalizeTelemetryFields,
      withRemoteNodeCounts,
      expireStaleRemoteNodes
    } = window.S5MAdminTelemetry.create(serverNowMilliseconds);
    const serverNowSeconds = () => serverNowMilliseconds() / 1000;
    const syncServerClock = (serverTime) => {
      const value = Number(serverTime) || 0;
      if (value > 0) serverClockOffsetMs = value * 1000 - Date.now();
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
