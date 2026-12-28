(function (root) {
  'use strict';

  const createNodeConfig = ({
    ref, watch, sendBrowserWSControl, showMsg, yamlHelpers,
    consoleRef = root.console
  }) => {
    const {
      yamlSectionBounds, assertUniqueYamlSections, findYamlChild,
      setYamlScalar, readYamlScalar, readYamlRootScalar, setYamlRootScalar
    } = yamlHelpers;
    const retryingNodeConfigSync = ref(false);
    const configYaml = ref('');
    const savedConfigYaml = ref('');
    const candidateConfigSHA256 = ref('');
    const configLoading = ref(false);
    const configLoadError = ref('');
    const applyingConfig = ref(false);
    const configTunEnabled = ref(false);
    const configDnsEnabled = ref(false);
    const configIpv6Enabled = ref(true);
    const selectedConfigNode = ref('');
    const savingConfig = ref(false);
    watch(selectedConfigNode, (code) => {
      configYaml.value = '';
      savedConfigYaml.value = '';
      candidateConfigSHA256.value = '';
      syncConfigQuickSettingsFromYaml();
      if (code && String(code).trim()) loadNodeConfig();
    });
    let nodeConfigLoadGeneration = 0;
    // YAML text parsing and mutation helpers are owned by admin-config.js.
    const syncConfigQuickSettingsFromYaml = () => {
      const isYamlEnabled = value => /^(?:true|yes|on)$/i.test(String(value || '').trim().replace(/^['"]|['"]$/g, ''));
      const ipv6Value = readYamlRootScalar(configYaml.value, 'ipv6');
      configIpv6Enabled.value = ipv6Value === '' ? true : isYamlEnabled(ipv6Value);
      configTunEnabled.value = isYamlEnabled(readYamlScalar(configYaml.value, 'tun', 'enable'));
      configDnsEnabled.value = isYamlEnabled(readYamlScalar(configYaml.value, 'dns', 'enable'));
    };
    const applyConfigQuickSettings = () => {
      if (!selectedConfigNode.value) return showMsg('请先选择节点', 'warning');
      try {
        const lines = String(configYaml.value || '').split(/\r?\n/);
        assertUniqueYamlSections(lines, ['tun', 'dns']);
        let yaml = setYamlRootScalar(lines.join('\n'), 'ipv6', configIpv6Enabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'tun', 'enable', configTunEnabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'dns', 'enable', configDnsEnabled.value ? 'true' : 'false');
        yaml = setYamlScalar(yaml, 'dns', 'ipv6', configIpv6Enabled.value ? 'true' : 'false');
        if (configIpv6Enabled.value) {
          yaml = setYamlScalar(yaml, 'dns', 'fake-ip-range6', 'fdfe:dcba:9876::1/64');
        } else {
          const disabledLines = yaml.split(/\r?\n/);
          const dnsBounds = yamlSectionBounds(disabledLines, 'dns');
          if (dnsBounds) {
            const range6 = findYamlChild(disabledLines, dnsBounds, 'fake-ip-range6');
            if (range6.index >= 0) disabledLines.splice(range6.index, 1);
          }
          yaml = disabledLines.join('\n');
        }
        configYaml.value = yaml.replace(/\n*$/, '\n');
        syncConfigQuickSettingsFromYaml();
        showMsg('快捷设置已更新 YAML（尚未保存），请检查后保存', 'success');
      } catch (error) {
        showMsg('快捷设置未写入：' + (error.message || String(error)), 'error');
      }
    };

    const loadNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim();
      const generation = ++nodeConfigLoadGeneration;
      configYaml.value = '';
      savedConfigYaml.value = '';
      candidateConfigSHA256.value = '';
      configLoadError.value = '';
      configLoading.value = false;
      syncConfigQuickSettingsFromYaml();
      if (!code) return;
      configLoading.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.get', machine_code: code });
        const data = result.data || result;
        if (generation !== nodeConfigLoadGeneration || String(selectedConfigNode.value || '').trim() !== code) return;
        configYaml.value = String(data.config_yaml || '');
        candidateConfigSHA256.value = String(data.candidate_sha256 || '');
        savedConfigYaml.value = data.needs_review === true ? '' : configYaml.value;
        syncConfigQuickSettingsFromYaml();
        if (data.needs_review === true) {
          showMsg('该节点策略待复核：' + String(data.review_reason || '代理授权或路由输入已变化') + '。复核并保存完整 YAML 后才允许 Apply。', 'warning');
        } else {
          showMsg('已加载节点 ' + code + ' 的独立 YAML', 'success');
        }
      } catch (e) {
        if (generation !== nodeConfigLoadGeneration || String(selectedConfigNode.value || '').trim() !== code) return;
        configYaml.value = '';
        savedConfigYaml.value = '';
        candidateConfigSHA256.value = '';
        configLoadError.value = e.message || '节点配置读取失败，请检查实时连接后重试';
        syncConfigQuickSettingsFromYaml();
        showMsg('读取节点配置失败：' + configLoadError.value, 'error');
      } finally {
        if (generation === nodeConfigLoadGeneration) configLoading.value = false;
      }
    };

    const saveNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim(), yaml = String(configYaml.value || '');
      if (!code) return showMsg('保存失败：请先选择节点机器码', 'warning');
      if (!yaml.trim()) return showMsg('保存失败：YAML 配置不能为空', 'warning');
      if (!/^[a-f0-9]{64}$/i.test(candidateConfigSHA256.value)) return showMsg('保存失败：候选版本摘要缺失，请重新加载候选配置', 'warning');
      if (savingConfig.value) return;
      savingConfig.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.save', machine_code: code, config_yaml: yaml, candidate_sha256: candidateConfigSHA256.value });
        const data = result.data || result;
        if (result.ok === false || data.ok === false || data.error) {
          if (Number(result.status || data.status) === 409) {
            savedConfigYaml.value = '';
            candidateConfigSHA256.value = '';
            showMsg('策略版本已变化，陈旧候选未保存；请重新加载候选配置后再保存', 'warning');
            return;
          }
          throw new Error(result.error || data.error || data.message || '服务器拒绝保存配置');
        }
        const verifyResult = await sendBrowserWSControl({ type: 'node.config.get', machine_code: code });
        const verify = verifyResult.data || verifyResult;
        if (String(verify.config_yaml || '') !== yaml) {
          showMsg('保存已返回，但 WebSocket 回读内容不一致；请重新加载核对', 'error');
          return;
        }
        if (String(selectedConfigNode.value || '').trim() !== code) return;
        if (String(configYaml.value || '') !== yaml) {
          showMsg('已保存并验证提交时的 YAML；编辑器内容在保存期间发生变化，请再次保存最新修改', 'warning');
          return;
        }
        candidateConfigSHA256.value = String(verify.candidate_sha256 || '');
        if (verify.needs_review === true) {
          savedConfigYaml.value = '';
          showMsg('配置已保存，但当前生成策略仍与批准内容不一致；请复核候选后再 Apply', 'warning');
          return;
        }
        savedConfigYaml.value = yaml;
        showMsg(data.message || '节点 YAML 已保存为草稿；需要单独点击“应用配置”才会创建 Apply 快照', 'success');
      } catch (e) {
        if (String(selectedConfigNode.value || '').trim() === code) showMsg('保存失败：' + (e.message || String(e)), 'error');
        consoleRef.error('[S5M node config] WebSocket save failed', { code, error: e });
      } finally { savingConfig.value = false; }
    };

    const applyNodeConfig = async () => {
      const code = String(selectedConfigNode.value || '').trim();
      const yaml = String(configYaml.value || '');
      if (!code) return showMsg('Apply 失败：请先选择节点机器码', 'warning');
      if (!yaml.trim() || yaml !== savedConfigYaml.value) {
        return showMsg('当前 YAML 尚未保存或已被修改；请先保存并回读验证，再单独点击应用配置', 'warning');
      }
      if (savingConfig.value || applyingConfig.value) return;
      applyingConfig.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'node.config.apply', machine_code: code });
        const data = result.data || {};
        if (!result.ok || data.ok === false || result.error || data.error) {
          throw new Error(result.error || data.error || data.message || '主控端拒绝创建 Apply 快照');
        }
        if (String(selectedConfigNode.value || '').trim() !== code) return;
        showMsg(
          '已创建 Apply 快照：generation ' + data.generation + '，SHA-256 ' + String(data.sha256 || '').slice(0, 16) +
          '…；等待 Agent 拉取、应用并返回 Activated 回执。',
          'success'
        );
      } catch (e) {
        if (String(selectedConfigNode.value || '').trim() === code) {
          showMsg('Apply 失败：' + (e.message || String(e)), 'error');
        }
      } finally {
        applyingConfig.value = false;
      }
    };

    const retryNodeConfigSync = async () => {
      if (retryingNodeConfigSync.value) return;
      retryingNodeConfigSync.value = true;
      try {
        const result = await sendBrowserWSControl({ type: 'nodes.config-sync.retry' });
        const data = result.data || {};
        if (!result.ok || data.ok === false) throw new Error(result.error || data.error || data.message || '节点配置同步失败');
        showMsg(data.message || '已重新检查节点候选配置', 'success');
      } catch (e) {
        showMsg(e.message || '节点配置同步失败', 'error');
      } finally {
        retryingNodeConfigSync.value = false;
      }
    };



    return Object.freeze({
      retryingNodeConfigSync, configYaml, savedConfigYaml, candidateConfigSHA256,
      configLoading, configLoadError, applyingConfig, configTunEnabled, configDnsEnabled,
      configIpv6Enabled, selectedConfigNode, savingConfig,
      syncConfigQuickSettingsFromYaml, applyConfigQuickSettings,
      loadNodeConfig, saveNodeConfig, applyNodeConfig, retryNodeConfigSync
    });
  };

  root.S5MAdminNodeConfig = Object.freeze({ createNodeConfig });
})(window);
