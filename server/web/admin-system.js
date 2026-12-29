(function (root) {
  'use strict';
  const createSystem = ({ ref, sendBrowserWSControl, api, authHeaders, logout, showMsg, ElementPlus, windowRef }) => {
    const systemLogs = ref('');
    const loadingSystemLogs = ref(false);
    let systemLogsReloadQueued = false;
    const restoringBackup = ref(false);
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

    const downloadBackup = async () => {
      try {
        const res = await windowRef.fetch('/api/v1/backup', { headers: authHeaders() });
        if (res.status === 401) { logout(); throw new Error('登录已失效'); }
        if (!res.ok) {
          const data = await res.json().catch(() => ({}));
          throw new Error(data.error || data.message || ('HTTP ' + res.status));
        }
        const blob = await res.blob();
        const objectUrl = windowRef.URL.createObjectURL(blob);
        const link = windowRef.document.createElement('a');
        link.href = objectUrl;
        link.download = 's5m_postgres_backup.dump';
        windowRef.document.body.appendChild(link);
        link.click();
        link.remove();
        windowRef.URL.revokeObjectURL(objectUrl);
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
        const form = new windowRef.FormData();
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


    return Object.freeze({ systemLogs, loadingSystemLogs, restoringBackup, loadSystemLogs, downloadBackup, restoreBackup });
  };
  root.S5MAdminSystem = Object.freeze({ createSystem });
})(window);
