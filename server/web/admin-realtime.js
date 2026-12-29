(function (root) {
  'use strict';
  const createRealtime = ({
    browserWSRPC, sendBrowserWSControl, loadingOverview, overviewLoadError, revisions,
    page, overview, agentEntries, selectedAgentCode,
    findAgentEntryIndex, appendAgentSessionHistory, appendAgentCommandHistory,
    invalidateAgentConfigDetail, loadAgentsData, loadProxies,
    loadAgentSourceRouting, loadMihomoTemplate, loadDnsSettings, loadSystemLogs,
    syncServerClock, serverNowSeconds, isAgentHeartbeatOnline,
    normalizeTelemetryFields, normalizeMihomoVersion, formatAgentTimestamp,
    withRemoteNodeCounts, expireStaleRemoteNodes, getRealtimeStatus = () => 'connected', consoleRef = console,
    setIntervalRef = setInterval, clearIntervalRef = clearInterval
  }) => {
    let overviewReloadQueued = false;
    let staleStatusTimer = null;
    const telemetryLastRenderAt = new Map();
    const telemetryLastSeq = new Map();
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
    const updateDashboardAgentStatus = (code, status, lastSeen, nodeIndex) => {
      const current = overview.value || {};
      const nodes = Array.isArray(current.remote_nodes) ? current.remote_nodes.slice() : [];
      if (!Number.isInteger(nodeIndex) || nodeIndex < 0 || nodeIndex >= nodes.length) {
        overview.value = { ...current, master_connection_state: 'connected' };
        return;
      }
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
        connection_state: 'online',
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
      overview.value = { ...withRemoteNodeCounts(current, nodes), master_connection_state: 'connected' };
    };

    const expireStaleAgentEntries = (entries, now, onExpired) => {
      let updatedEntries = null;
      for (let index = 0; index < entries.length; index++) {
        const item = entries[index];
        const previousState = item.connectionState || (item.online ? 'online' : 'offline');
        const heartbeatOnline = isAgentHeartbeatOnline(item.last_seen, now);
        const expired = item.online && !heartbeatOnline;
        const reconcileUnknown = previousState === 'unknown';
        if (!expired && !reconcileUnknown) continue;
        const nextState = heartbeatOnline ? 'online' : 'offline';
        if (item.online === heartbeatOnline && previousState === nextState) continue;
        if (expired && typeof onExpired === 'function') onExpired(item);
        if (updatedEntries === null) updatedEntries = entries.slice();
        updatedEntries[index] = {
          ...item,
          online: heartbeatOnline,
          connectionState: nextState,
          mihomoRunning: heartbeatOnline ? item.mihomoRunning : false,
          mihomoApiHealthy: heartbeatOnline ? item.mihomoApiHealthy : false,
          runtimeMessage: heartbeatOnline ? String(item.runtimeMessage || '') : '运行状态已记录，但心跳已超时；当前 Mihomo 状态未知'
        };
      }
      return updatedEntries || entries;
    };

    const markAgentConnectionsUnknown = () => {
      let changed = false;
      const currentEntries = agentEntries.value;
      let updatedEntries = null;
      for (let index = 0; index < currentEntries.length; index++) {
        const item = currentEntries[index];
        if (!(Number(item.last_seen) > 0 || item.online === true) || item.connectionState === 'unknown') continue;
        if (updatedEntries === null) updatedEntries = currentEntries.slice();
        updatedEntries[index] = { ...item, connectionState: 'unknown' };
      }
      if (updatedEntries !== null) { agentEntries.value = updatedEntries; changed = true; }
      const currentOverview = overview.value || {};
      if (Array.isArray(currentOverview.remote_nodes)) {
        let updatedNodes = null;
        for (let index = 0; index < currentOverview.remote_nodes.length; index++) {
          const node = currentOverview.remote_nodes[index];
          if (!(Number(node.last_seen) > 0 || node.online === true) || node.connection_state === 'unknown') continue;
          if (updatedNodes === null) updatedNodes = currentOverview.remote_nodes.slice();
          updatedNodes[index] = { ...node, connection_state: 'unknown' };
        }
        if (updatedNodes !== null) {
          overview.value = { ...currentOverview, remote_nodes: updatedNodes, master_connection_state: 'unknown' };
          changed = true;
        } else if (currentOverview.master_connection_state !== 'unknown') {
          overview.value = { ...currentOverview, master_connection_state: 'unknown' };
          changed = true;
        }
      } else if (currentOverview.master_connection_state !== 'unknown') {
        overview.value = { ...currentOverview, master_connection_state: 'unknown' };
        changed = true;
      }
      if (changed) revisions.bumpStatusRevision();
    };
    const startStaleStatusTimer = () => {
      if (staleStatusTimer !== null) return;
      staleStatusTimer = setIntervalRef(() => {
        if (getRealtimeStatus() !== 'connected') { markAgentConnectionsUnknown(); return; }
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
        if (statusChanged) revisions.bumpStatusRevision();
      }, 5000);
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
      const statusRevision = revisions.getStatusRevision();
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
        const remoteNodes = Array.isArray(snapshot.remote_nodes)
          ? snapshot.remote_nodes.map(node => ({ ...node, connection_state: node.online === true ? 'online' : 'offline' }))
          : snapshot.remote_nodes;
        if (statusRevision === revisions.getStatusRevision()) {
          overview.value = { ...snapshot, remote_nodes: remoteNodes, master_connection_state: 'connected' };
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
    const onOpen = () => {

        // A reconnect establishes a new event-stream epoch. Drop per-Agent
        // server timestamp watermarks so a server clock correction/restart
        // cannot make every new telemetry sample look older than the old socket.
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
          revisions.bumpBindingRevision();
          telemetryLastRenderAt.delete(revokedCode);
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
          revisions.bumpBindingRevision();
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
          if (currentEntry && (currentEntry.connectionState || (currentEntry.online ? 'online' : 'offline')) !== 'online') appendAgentSessionHistory(code, '连接状态已恢复', '设备已重新连接服务器。', receivedAt * 1000);
          revisions.bumpStatusRevision();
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
              connectionState: 'online',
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
            revisions.bumpStatusRevision();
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
          revisions.bumpStatusRevision();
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
      markAgentConnectionsUnknown();
      browserWSRPC.rejectAll('实时通道已断开，操作结果未确认；请刷新状态后再决定是否重试');
    };
    const stopStaleStatusTimer = () => {
      if (staleStatusTimer === null) return;
      clearIntervalRef(staleStatusTimer);
      staleStatusTimer = null;
    };
    return Object.freeze({
      loadOverview, onOpen, onMessage, onClose, startStaleStatusTimer, stopStaleStatusTimer,
      getAgentBindingRevision: revisions.getBindingRevision,
      getAgentStatusRevision: revisions.getStatusRevision
    });
  };
  root.S5MAdminRealtime = Object.freeze({ createRealtime });
})(window);
