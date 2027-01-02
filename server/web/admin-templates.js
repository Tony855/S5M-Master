(function (root) {
  'use strict';
  const createTemplates = ({ ref, computed, api, sendBrowserWSControl, showMsg, ElementPlus }) => {
    const dnsBootstrapResolversText = ref('');
    const dnsDefaultResolversText = ref('');
    const dnsProxyEnabled = ref(false);
    const dnsSettingsLoading = ref(false);
    const dnsSettingsSaving = ref(false);
    const dnsSettingsLoadError = ref('');
    let dnsSettingsLoadGeneration = 0;
    let dnsSettingsReloadQueued = false;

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

    const loadDnsSettings = async () => {
      if (dnsSettingsLoading.value) {
        // A reconnect or explicit refresh during an in-flight settings read
        // must not be dropped; retry once after the current request settles.
        dnsSettingsReloadQueued = true;
        return;
      }
      const generation = ++dnsSettingsLoadGeneration;
      dnsSettingsLoading.value = true;
      dnsSettingsLoadError.value = '';
      try {
        const result = await sendBrowserWSControl({ type: 'settings.get' });
        const data = result.data || result;
        if (!data || typeof data !== 'object' || Array.isArray(data) ||
            typeof data.bootstrap_dns !== 'string' || typeof data.mihomo_dns_nameservers !== 'string' ||
            (data.mihomo_dns_proxy_enabled !== 'true' && data.mihomo_dns_proxy_enabled !== 'false')) {
          throw new Error('服务器返回的主控 DNS 设置格式无效');
        }
        if (generation !== dnsSettingsLoadGeneration) return;
        dnsBootstrapResolversText.value = data.bootstrap_dns;
        dnsDefaultResolversText.value = data.mihomo_dns_nameservers;
        dnsProxyEnabled.value = data.mihomo_dns_proxy_enabled === 'true';
      } catch (e) {
        if (generation === dnsSettingsLoadGeneration) {
          dnsSettingsLoadError.value = e.message || '读取主控 DNS 设置失败';
          showMsg(dnsSettingsLoadError.value, 'error');
        }
      } finally {
        if (generation === dnsSettingsLoadGeneration) {
          dnsSettingsLoading.value = false;
          if (dnsSettingsReloadQueued) {
            dnsSettingsReloadQueued = false;
            void loadDnsSettings();
          }
        }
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
            mihomo_dns_nameservers: dnsDefaultResolversText.value,
            mihomo_dns_proxy_enabled: dnsProxyEnabled.value ? 'true' : 'false'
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



    return Object.freeze({
      dnsBootstrapResolversText, dnsDefaultResolversText, dnsProxyEnabled, dnsSettingsLoading, dnsSettingsSaving, dnsSettingsLoadError,
      templateProfiles, selectedTemplateID, templateCreateID, templateCreateName, templateCreatePlatform,
      templateCreating, templateSelectedNodeCodes, templateBatchResults, templateEligibleNodes,
      templateDraftYaml, templateSavedYaml, templateCurrentVersion, templateVersions, templateNodes,
      templateSelectedNode, templatePublishNote, templateLoading, templateBusy, templateLoadError, templateValidation,
      loadDnsSettings, saveDnsSettings, loadMihomoTemplate, validateMihomoTemplateDraft, saveMihomoTemplateDraft,
      publishMihomoTemplate, applyMihomoTemplateToNode, rollbackMihomoNodeTemplate, deleteMihomoTemplateVersion,
      toggleTemplateNodeSelection, selectAllTemplateNodes, clearTemplateNodeSelection, createMihomoTemplateProfile
    });
  };
  root.S5MAdminTemplates = Object.freeze({ createTemplates });
})(window);
