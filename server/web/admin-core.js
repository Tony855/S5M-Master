(function (root) {
  'use strict';

  // Shared helpers and dependency-injected browser services. No Vue state or
  // application lifecycle is owned by this module.
  const createCore = ({ windowRef = root } = {}) => {
    const safeStorage = {
      get(key) {
        try { return windowRef.localStorage.getItem(key) || ''; } catch (_) { return ''; }
      },
      set(key, value) {
        try { windowRef.localStorage.setItem(key, String(value)); return true; } catch (_) { return false; }
      },
      remove(key) {
        try { windowRef.localStorage.removeItem(key); } catch (_) {}
      }
    };

    const createApiClient = ({ getToken, onUnauthorized, fetchImpl } = {}) => {
      const authHeaders = extra => Object.assign({ 'Authorization': 'Bearer ' + getToken() }, extra || {});
      async function api(path, opts) {
        opts = opts || {};
        opts.headers = authHeaders(opts.headers || {});
        const res = await fetchImpl(path, opts);
        if (res.status === 401) {
          if (typeof onUnauthorized === 'function') onUnauthorized();
          throw new Error('登录已失效');
        }
        return res;
      }
      return Object.freeze({ authHeaders, api });
    };
    // Normalize upstream Mihomo version strings before the UI adds its display
    // prefix. Accept plain versions and repeated v/V prefixes.
    const normalizeMihomoVersion = value => String(value || '').trim().replace(/^(?:v)+/i, '');

    const fmtBytes = value => {
      let bytes = Number(value) || 0;
      if (bytes < 1024) return bytes + ' B';
      const units = ['KB', 'MB', 'GB', 'TB'];
      let unitIndex = -1;
      do {
        bytes /= 1024;
        unitIndex++;
      } while (bytes >= 1024 && unitIndex < units.length - 1);
      return bytes.toFixed(2) + ' ' + units[unitIndex];
    };

    const fmtSpeed = value => {
      const speed = Math.max(0, Number(value) || 0);
      if (speed < 1024) return speed.toFixed(0) + ' B/s';
      if (speed < 1024 * 1024) return (speed / 1024).toFixed(2) + ' KB/s';
      if (speed < 1024 * 1024 * 1024) return (speed / (1024 * 1024)).toFixed(2) + ' MB/s';
      return (speed / (1024 * 1024 * 1024)).toFixed(2) + ' GB/s';
    };

    const buildMachineProxyCounts = items => {
      const counts = Object.create(null);
      (Array.isArray(items) ? items : []).forEach(proxy => {
        const codes = new Set((Array.isArray(proxy && proxy.machine_codes) ? proxy.machine_codes : [])
          .map(code => String(code || '').trim()).filter(Boolean));
        codes.forEach(code => { counts[code] = (counts[code] || 0) + 1; });
      });
      return counts;
    };

    return Object.freeze({
      safeStorage,
      createApiClient,
      normalizeMihomoVersion,
      fmtBytes,
      fmtSpeed,
      buildMachineProxyCounts
    });
  };

  root.S5MAdminCore = Object.freeze({ createCore });
})(window);
