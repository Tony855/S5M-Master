(function (root) {
  'use strict';

  // Pure helpers shared by the admin application. No Vue, DOM, storage or API
  // dependencies are allowed in this module.
  const createCore = () => {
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
      normalizeMihomoVersion,
      fmtBytes,
      fmtSpeed,
      buildMachineProxyCounts
    });
  };

  root.S5MAdminCore = Object.freeze({ createCore });
})(window);
