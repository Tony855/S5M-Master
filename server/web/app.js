const { createApp, ref, reactive, onMounted, onUnmounted, computed, watch, nextTick } = Vue;
const adminCore = window.S5MAdminCore.createCore({ windowRef: window });
const adminConfig = window.S5MAdminConfig.createConfig();
const adminProxiesFactory = window.S5MAdminProxies.createProxies;
const adminAgentsFactory = window.S5MAdminAgents.createAgents;

createApp({
  setup() {
    const { safeStorage, createApiClient, normalizeMihomoVersion, fmtBytes, fmtSpeed, buildMachineProxyCounts } = adminCore;
    const { yamlIndent, yamlSectionBounds, assertUniqueYamlSections, yamlChildIndent, findYamlChild, setYamlScalar, readYamlScalar, readYamlRootScalar, setYamlRootScalar } = adminConfig;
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
    const adminNavigation = adminCore.createNavigation({ ref, computed, watch, documentRef: document, navItems });
    const { page, pageTitle, theme, themeOptions, currentThemeLabel, setTheme } = adminNavigation;
    const adminSessionState = adminCore.createSessionState({ ref, reactive });
    const {
      token, loginUser, loginPass, loggingIn, currentUser,
      mustChangePassword, pwdDialog, pwdSaving, pwdForm
    } = adminSessionState;
    let logout = () => {};
    const adminApi = createApiClient({
      getToken: () => token.value,
      onUnauthorized: () => logout(),
      fetchImpl: (path, opts) => window.fetch(path, opts)
    });
    const { authHeaders, api } = adminApi;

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
        if (node.connection_state !== 'unknown' && node.online === true && node.healthy === true && isTelemetryFresh(node, now)) {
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
    let adminRealtime = null;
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

    const agentRevisions = adminCore.createRevisionClock();
    const adminAgents = adminAgentsFactory({
      ref, reactive, computed, watch, api,
      sendBrowserWSControl: payload => sendBrowserWSControl(payload),
      showMsg, ElementPlus, windowRef: window, adminAgentSnapshot: window.S5MAdminAgentSnapshot,
      page,
      getAgentBindingRevision: agentRevisions.getBindingRevision,
      getAgentStatusRevision: agentRevisions.getStatusRevision,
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
      bulkMachineCodes, bulkProxyBusy, activeGroup, activeServer, availableMachineCodes, proxyGroupCodes,
      proxyDeviceCodes, proxyServerOptions, proxyServerGroups, setProxyTableRef,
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
      const state = item.connectionState || (item.online ? 'online' : 'offline');
      const label = state === 'unknown' ? '状态未知' : (state === 'online' ? '在线' : '离线');
      return code + (item.hostname ? ' · ' + item.hostname : '') + '（' + label + '）';
    };
    const machineCodeStatus = (code) => {
      const item = agentEntryByCode.value[code];
      if (!item) return '未找到已授权的节点实例';
      const state = item.connectionState || (item.online ? 'online' : 'offline');
      const label = state === 'unknown' ? '状态未知' : (state === 'online' ? '在线' : '离线');
      return label + (item.hostname ? ' · ' + item.hostname : '');
    };
    const nodeConfigState = () => '可在配置管理中查看/编辑';
    const openNodeConfigForMachine = (code) => {
      switchPage('config');
      selectedConfigNode.value = code;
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
          open: () => adminRealtime.onOpen(),
          message: event => adminRealtime.onMessage(event),
          close: () => adminRealtime.onClose()
        });
      } catch (e) {
        if (!browserWSTransport.isCurrent(generation)) return;
        browserWSTransport.fail(generation);
      }
    };


    const PAGES = ['dashboard','proxies','instances','config','templates','system'];
    const switchPage = (v) => {
      if (!PAGES.includes(v)) v = 'dashboard';
      page.value = v;
      // Navigation can happen before the initial/reconnected socket is ready.
      // onopen performs the initial snapshot for the active page.
      if (realtimeStatus.value !== 'connected') return;
      if (v === 'dashboard') adminRealtime.loadOverview();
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
    const adminSessionActions = adminCore.createSessionActions({
      token, loginUser, loginPass, loggingIn, currentUser, mustChangePassword,
      pwdDialog, pwdSaving, pwdForm, storage: safeStorage, showMsg,
      sendBrowserWSControl: payload => sendBrowserWSControl(payload), windowRef: window, logout,
      switchPage: value => switchPage(value),
      startStaleStatusTimer: () => adminRealtime.startStaleStatusTimer(),
      connectBrowserEvents: () => connectBrowserEvents(),
      stopBrowserEvents: () => stopBrowserEvents(),
      TextEncoderImpl: TextEncoder
    });
    logout = adminSessionActions.logout;
    const { handleLoginEnter, resetPwdForm, handleUserMenu, changeAdminPassword, doLogin } = adminSessionActions;

    // System logs and database backup/restore handlers are owned by admin-system.js.

    // Mihomo template lifecycle and Master DNS settings are owned by admin-templates.js.

    // Proxy CRUD, filtering, selection and import handlers are owned by admin-proxies.js.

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
    adminRealtime = window.S5MAdminRealtime.createRealtime({
      browserWSRPC, sendBrowserWSControl: payload => sendBrowserWSControl(payload), loadingOverview, overviewLoadError, revisions: agentRevisions,
      page, overview, agentEntries, selectedAgentCode,
      findAgentEntryIndex, appendAgentSessionHistory, appendAgentCommandHistory,
      invalidateAgentConfigDetail, loadAgentsData, loadProxies,
      loadAgentSourceRouting, loadMihomoTemplate, loadDnsSettings, loadSystemLogs,
      syncServerClock, serverNowSeconds, isAgentHeartbeatOnline,
      getRealtimeStatus: () => realtimeStatus.value,
      normalizeTelemetryFields, normalizeMihomoVersion, formatAgentTimestamp,
      withRemoteNodeCounts, expireStaleRemoteNodes, consoleRef: console
    });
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
        connectBrowserEvents();
        adminRealtime.startStaleStatusTimer();
      }
    });

    onUnmounted(() => {
      window.removeEventListener('resize', updateCompactViewport);
      adminRealtime.stopStaleStatusTimer();
      stopBrowserEvents();
    });

    return {
      sourceRoutingPreviewErrors,
      page, pageTitle, navItems, isCompactViewport, theme, themeOptions, currentThemeLabel, setTheme, token, loginUser, loginPass, loggingIn, currentUser,
      pwdDialog, pwdSaving, pwdForm, mustChangePassword, handleLoginEnter, handleUserMenu, resetPwdForm, changeAdminPassword,
      overview, loadingOverview, overviewLoadError, traffic, realtimeStatus, connectBrowserEvents, proxies, loadingProxies, proxyLoadError, filteredProxies, availableMachineCodes, proxyGroupCodes, activeGroup, activeServer,
      proxyDeviceCodes, proxyServerOptions, proxyServerGroups, setProxyTableRef,
      getUnboundCount, getMachineProxyCount, machineCodeOptionLabel, machineCodeStatus, nodeConfigState, openProxiesForMachine, openNodeConfigForMachine,
      newMachineCode, generatedToken, generating, agentEntries, agentLoading, agentRefreshing, agentSearch, agentStatusFilter, filteredAgentEntries,
      selectedAgentCode, selectedAgent, visibleAgentEntries, showMoreAgentEntries, selectAgentDevice,
      agentSourceRouting, agentSourceRoutingLoading, agentSourceRoutingErrors, sourcePoolDraft, sourcePoolBusy,
      sourceRoutingDrafts, sourceRoutingBulkDrafts, sourceRoutingPreviews, sourceRoutingBusy,
      loadAgentSourceRouting, sourcePoolAllocationCount, createAgentSourcePool, disableAgentSourcePool,
      sourceProxyAssignment, isSourceProxySelected, toggleSourceProxy, toggleAllSourceProxies,
      sourceRoutingSelectableProxyIDs, sourceRoutingAllProxiesSelected, setSourceProxyPool, setSourceProxyMode,
      sourceRoutingSelectedCount, applySourceProxyBulkSettings, previewAgentSourceRouting, saveAgentSourceRouting,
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
      switchPage, doLogin, logout, loadOverview: adminRealtime.loadOverview,
      loadProxies, openCreateProxy, openEditProxy, saveProxy, deleteProxy, importProxies, handleFileUpload,
      loadAgentsData, generateAgentToken, deleteAgent, editAgentRemark, safeCopy, rotateAgentSubscriptionToken, subscriptionTokenBusy,
      loadNodeConfig, saveNodeConfig,
      fmtBytes, fmtSpeed
    };
  }
}).use(ElementPlus).mount('#app');
