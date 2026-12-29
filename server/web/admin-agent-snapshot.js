(function (global) {
  'use strict';

  const project = (data, now, helpers) => {
    if (!data || typeof data !== 'object' || Array.isArray(data)) {
      throw new TypeError('Agent snapshot data must be an object map');
    }
    if (!helpers || typeof helpers.isAgentHeartbeatOnline !== 'function' ||
        typeof helpers.normalizeTelemetryFields !== 'function' ||
        typeof helpers.normalizeMihomoVersion !== 'function' ||
        typeof helpers.formatAgentTimestamp !== 'function') {
      throw new TypeError('Agent snapshot projection helpers are required');
    }

    const entries = Object.keys(data).map(code => {
      const item = data[code] || {};
      const last = Number(item.last_seen) || 0;
      const online = helpers.isAgentHeartbeatOnline(last, now);
      const status = item.status && typeof item.status === 'object' ? item.status : {};
      const reportedAt = Number(status.received_at) || 0;
      const hostname = String(status.hostname || '');
      const os = String(status.os || '');
      const arch = String(status.arch || '');
      const mihomoVersion = helpers.normalizeMihomoVersion(status.mihomo_version);
      const runtimeReported = reportedAt > 0 || Boolean(hostname || os || arch || mihomoVersion);
      const lastError = String(status.last_error || '');
      const telemetryFields = helpers.normalizeTelemetryFields(status, Number(status.telemetry_received_at_ms) || 0);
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

      return {
        code,
        remark: String(item.remark || ''),
        authorized: item.authorized === true,
        tokenConfigured: item.token_configured === true,
        ...telemetryFields,
        online,
        connectionState: online ? 'online' : 'offline',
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
        updated_at: helpers.formatAgentTimestamp(last),
        telemetryUpdatedAtLabel: telemetryFields.telemetryUpdatedAt > 0
          ? helpers.formatAgentTimestamp(Math.floor(telemetryFields.telemetryUpdatedAt / 1000))
          : '',
        pendingCommand: item.pending_command && typeof item.pending_command === 'object' ? item.pending_command : null,
        commandResult: item.command_result && typeof item.command_result === 'object' ? item.command_result : null
      };
    });

    entries.sort((a, b) => (b.last_seen || 0) - (a.last_seen || 0));
    return entries;
  };

  global.S5MAdminAgentSnapshot = Object.freeze({ project });
})(window);
