(function (global) {
  'use strict';

  const create = (serverNowMilliseconds) => {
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

    return {
      isTelemetryFresh,
      isAgentHeartbeatOnline,
      formatAgentTimestamp,
      normalizeTelemetryFields,
      withRemoteNodeCounts,
      expireStaleRemoteNodes
    };
  };

  global.S5MAdminTelemetry = Object.freeze({ create });
})(window);
