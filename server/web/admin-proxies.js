(function (root) {
  'use strict';
  const createProxies = ({
    ref, reactive, computed, watch, nextTick,
    api, sendBrowserWSControl, showMsg, parseErr,
    ElementPlus, windowRef, agentEntries, isCompactViewport,
    consoleRef = windowRef.console
  }) => {
    const proxies = ref([]);
    const loadingProxies = ref(false);
    const proxyLoadError = ref('');
    let proxyReloadQueued = false;
    const proxyDialog = ref(false);
    const proxyForm = reactive({ id: 0, name: '', type: 'socks5', server: '', port: 1080, machine_codes: [], enabled: true, username: '', password: '', extra_json: '{}' });
    const savingProxy = ref(false);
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
    // Device selector preserves ALL / UNBOUND / machine-code filtering semantics.
    const activeGroup = ref('ALL');
    const activeServer = ref('ALL');
    const unspecifiedServerKey = '__S5M_UNSPECIFIED_SERVER__';
    const availableMachineCodes = computed(() => Array.from(new Set(
      agentEntries.value.filter(agent => agent.authorized === true).map(agent => String(agent.code || '').trim()).filter(Boolean)
    )).sort());
    const proxyGroupCodes = computed(() => Array.from(new Set(
      proxies.value.flatMap(proxy => Array.isArray(proxy.machine_codes) ? proxy.machine_codes : []).map(code => String(code || '').trim()).filter(Boolean)
    )).sort());
    const proxyDeviceCodes = computed(() => proxyGroupCodes.value.filter(code => availableMachineCodes.value.includes(code)));
    // No independent server-category field exists in the current API/domain model.
    // Use proxy.server as the category/group key without changing schema or API.
    const proxyServerOptions = computed(() => {
      const values = new Set(proxies.value.map(proxy => String(proxy.server || '').trim() || unspecifiedServerKey));
      return Array.from(values).sort((a, b) => {
        const left = a === unspecifiedServerKey ? '未设置服务器地址' : a;
        const right = b === unspecifiedServerKey ? '未设置服务器地址' : b;
        return left.localeCompare(right);
      });
    });
    const filteredProxies = computed(() => proxies.value.filter(proxy => {
      const codes = Array.isArray(proxy.machine_codes) ? proxy.machine_codes : [];
      if (activeGroup.value === 'UNBOUND' && codes.length) return false;
      if (activeGroup.value !== 'ALL' && activeGroup.value !== 'UNBOUND' &&
          !codes.some(code => String(code || '').trim() === String(activeGroup.value || '').trim())) return false;
      const serverKey = String(proxy.server || '').trim() || unspecifiedServerKey;
      return activeServer.value === 'ALL' || serverKey === activeServer.value;
    }));
    const proxyServerGroups = computed(() => {
      const groups = new Map();
      filteredProxies.value.forEach(proxy => {
        const server = String(proxy.server || '').trim();
        const key = server || unspecifiedServerKey;
        if (!groups.has(key)) groups.set(key, { key, server, serverLabel: server || '未设置服务器地址', proxies: [] });
        groups.get(key).proxies.push(proxy);
      });
      return Array.from(groups.values()).sort((a, b) => a.serverLabel.localeCompare(b.serverLabel));
    });
    const proxyTableRefs = new Map();
    const setProxyTableRef = (key, instance) => {
      if (instance) proxyTableRefs.set(key, instance);
      else proxyTableRefs.delete(key);
    };
    const getUnboundCount = () => proxies.value.filter(proxy => !(Array.isArray(proxy.machine_codes) && proxy.machine_codes.length)).length;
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
        consoleRef.warn('读取代理列表失败', e);
      } finally {
        loadingProxies.value = false;
        // 删除分组最后一个代理后回到“全部”；Agent 注册记录不会被删除。
        if (activeGroup.value !== 'ALL' && activeGroup.value !== 'UNBOUND' &&
            !proxies.value.some(proxy => (Array.isArray(proxy.machine_codes) ? proxy.machine_codes : []).includes(activeGroup.value))) activeGroup.value = 'ALL';
        if (activeServer.value !== 'ALL' && !proxyServerOptions.value.includes(activeServer.value)) activeServer.value = 'ALL';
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
    const onProxySelectionChange = (rows, serverKey) => {
      const group = serverKey ? proxyServerGroups.value.find(item => item.key === serverKey) : null;
      const visibleIds = group
        ? new Set(group.proxies.map(row => Number(row.id)).filter(id => Number.isInteger(id) && id > 0))
        : visibleProxyIds();
      const next = new Set(selectedProxyIds.value.filter(id => !visibleIds.has(Number(id))));
      (rows || []).forEach(row => {
        const id = Number(row.id);
        if (Number.isInteger(id) && id > 0) next.add(id);
      });
      selectedProxyIds.value = Array.from(next);
    };
    const syncDesktopProxySelection = () => {
      nextTick(() => {
        const selected = new Set(selectedProxyIds.value.map(Number));
        const groups = proxyServerGroups.value;
        if (proxyTableRefs.size) {
          groups.forEach(group => {
            const table = proxyTableRefs.get(group.key);
            if (!table) return;
            table.clearSelection();
            group.proxies.forEach(row => {
              if (selected.has(Number(row.id))) table.toggleRowSelection(row, true);
            });
          });
          return;
        }
        // Compatibility fallback for existing single-table callers.
        const table = proxyTableRef.value;
        if (!table) return;
        table.clearSelection();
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
    watch(() => [activeGroup.value, activeServer.value], () => syncDesktopProxySelection());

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
      if (!windowRef.confirm('确定删除节点 "' + (row.name || row.proxy_name || row.id) + '" ？')) return;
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

    const handleFileUpload = (e) => {
      const file = e.target.files[0]; if (!file) return;
      const reader = new windowRef.FileReader();
      reader.onload = (evt) => {
        const content = evt.target.result;
        if (file.name.toLowerCase().endsWith('.json')) {
          try {
            const parsed = windowRef.S5MAdminProxyImport.parseJSON(content);
            importText.value = parsed.links.join('\n');
            if (parsed.format === 'v2rayn') {
              showMsg(`识别到 V2RayN/V2Ray 配置，成功解析 ${parsed.links.length} 个出站节点`, 'success');
            } else {
              showMsg(`成功解析 ${parsed.links.length} 条节点；导入时将按协议链接格式提交`, 'success');
            }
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


    return Object.freeze({
      proxies, loadingProxies, proxyLoadError, proxyDialog, proxyForm, savingProxy,
      showImport, importTab, importText, importing, importMachineCodes,
      selectedProxyIds, selectedProxyIdSet, proxyTableRef, allFilteredProxiesSelected,
      bulkMachineCodes, bulkProxyBusy, activeGroup, activeServer, availableMachineCodes, proxyGroupCodes,
      proxyDeviceCodes, proxyServerOptions, proxyServerGroups, setProxyTableRef,
      filteredProxies, getUnboundCount, loadProxies, openCreateProxy, openEditProxy, saveProxy,
      onProxySelectionChange, toggleSelectAllFilteredProxies, toggleMobileProxySelection,
      bulkDeleteProxies, bulkBindProxies, deleteProxy, handleFileUpload, importProxies
    });
  };
  root.S5MAdminProxies = Object.freeze({ createProxies });
})(window);
