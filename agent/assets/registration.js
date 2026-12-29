// 修改此变量即可更换 Agent 默认连接的服务器地址。
  const DEFAULT_SERVER_URL = 'https://bind.v2net.cc';

  let currentMachineID = '';
  let bindingInProgress = false;
  function updateBindButton() {
    const btn = document.getElementById('btn');
    const secret = document.getElementById('secret').value.trim();
    btn.disabled = bindingInProgress || !secret;
  }
  function fetchWithTimeout(url, options = {}, timeout = 3000) {
    return Promise.race([ fetch(url, options), new Promise((_, reject) => setTimeout(() => reject(new Error('timeout')), timeout)) ]);
  }
  async function loadSupportLinks() {
    const section = document.getElementById('supportSection');
    const container = document.getElementById('supportLinks');
    try {
      const response = await fetchWithTimeout('/api/support-links', {}, 3000);
      if (!response.ok) return;
      const data = await response.json();
      const links = Array.isArray(data.links) ? data.links : [];
      const icons = { telegram: '➤', whatsapp: '◉', website: '↗', docs: '▤' };
      for (const item of links) {
        if (!item || typeof item.title !== 'string' || typeof item.url !== 'string') continue;
        let parsed;
        try { parsed = new URL(item.url); } catch (_) { continue; }
        const type = String(item.type || '');
        const host = parsed.hostname.toLowerCase().replace(/\.$/, '');
        const allowed = parsed.protocol === 'https:' && !parsed.username && !parsed.password && (
          (type === 'telegram' && ['t.me', 'telegram.me'].includes(host)) ||
          (type === 'whatsapp' && ['wa.me', 'api.whatsapp.com'].includes(host)) ||
          (['website', 'docs'].includes(type) && !!host)
        );
        if (!allowed || ((type === 'telegram' || type === 'whatsapp') && (!parsed.pathname || parsed.pathname === '/'))) continue;
        const link = document.createElement('a');
        link.className = 'support-link';
        link.href = parsed.href;
        link.target = '_blank';
        link.rel = 'noopener noreferrer';
        const icon = document.createElement('span');
        icon.className = 'support-icon';
        icon.textContent = icons[type] || '↗';
        const copy = document.createElement('span');
        copy.className = 'support-copy';
        const title = document.createElement('strong');
        title.textContent = item.title;
        copy.appendChild(title);
        if (typeof item.description === 'string' && item.description.trim()) {
          const description = document.createElement('small');
          description.textContent = item.description;
          copy.appendChild(description);
        }
        const arrow = document.createElement('span');
        arrow.className = 'support-arrow';
        arrow.textContent = '↗';
        link.append(icon, copy, arrow);
        container.appendChild(link);
      }
      section.hidden = container.childElementCount === 0;
    } catch (_) {
      section.hidden = true;
    }
  }

  window.onload = async () => {
    void loadSupportLinks();
    try {
      try {
        const hostRes = await fetchWithTimeout('/api/hostname');
        const hostData = await hostRes.json();
        document.getElementById('hostname').innerText = hostRes.ok && hostData.hostname ? hostData.hostname : '未知';
      } catch (_) {
        document.getElementById('hostname').innerText = '暂不可用';
      }

      const idRes = await fetchWithTimeout('/api/machine-id');
      const idData = await idRes.json();
      if (!idRes.ok || !idData.machine_id) throw new Error(idData.error || '机器标识不可用');
      currentMachineID = idData.machine_id;
      document.getElementById('machineId').innerText = currentMachineID;
      
      // Read binding state from the Agent API; server address is configured in
      // DEFAULT_SERVER_URL and is intentionally not exposed in the registration UI.
      await refreshBindingStatus();
      window.setInterval(refreshBindingStatus, 3000);
    } catch(e) { document.getElementById('machineId').innerText = '获取失败'; if (!document.getElementById('hostname').innerText || document.getElementById('hostname').innerText === '读取主机名中...') document.getElementById('hostname').innerText = '读取失败'; setStatus('error', '设备状态暂时无法读取，正在自动重试。'); }
  };
  let bindingStatusRequest = false;
  let bindingStatusRevision = 0;
  let bindingStatusRefreshQueued = false;
  async function refreshBindingStatus() {
    if (bindingStatusRequest) { bindingStatusRefreshQueued = true; return; }
    bindingStatusRequest = true;
    const requestRevision = bindingStatusRevision;
    try {
      const res = await fetchWithTimeout('/api/config?t=' + Date.now(), {}, 4000);
      if (!res.ok) throw new Error('状态查询失败');
      const data = await res.json();
      // Ignore status responses started before a bind/rebind transition.
      if (requestRevision !== bindingStatusRevision) return;
      const btn = document.getElementById('btn');
      if (data.config_readable === false) {
        btn.innerText = data.has_token ? '重新绑定服务器' : '绑定服务器';
        setStatusValue('authorizationStatus', 'error', '暂不可用');
        setStatusValue('connectionStatus', 'error', '未知');
        setStatus('error', '设备绑定状态暂不可用，请稍后重试或联系管理员');
      } else if (data.config_valid === false) {
        btn.innerText = '重试绑定';
        setStatusValue('authorizationStatus', 'error', '暂不可用');
        setStatusValue('connectionStatus', 'error', '未知');
        setStatus('error', '绑定信息异常，请联系管理员处理');
      } else if (!data.has_token) {
        btn.innerText = '绑定服务器';
        setStatusValue('authorizationStatus', 'pending', '未授权');
        setStatusValue('connectionStatus', 'pending', '未连接');
        setStatus('error', '设备尚未授权，请联系管理员完成设备授权后重试。');
      } else {
        btn.innerText = '重新绑定服务器';
        const authorized = data.authorization_state === 'authorized';
        setStatusValue('authorizationStatus', authorized ? 'active' : 'pending', authorized ? '已授权' : '待确认');
        if (data.connection_state === 'online' || data.connected === true) {
          setStatusValue('connectionStatus', 'active', '在线');
          setStatus('');
          const msg = document.getElementById('msg');
          if (msg) msg.style.display = 'none';
        } else if (data.connection_state === 'reconnecting' || data.connection_error === true) {
          setStatusValue('connectionStatus', 'pending', '重连中');
          setStatus('error', authorized ? '服务器连接暂时中断，Agent 正在自动重试。' : '服务器连接暂未建立，Agent 正在自动重试。');
        } else {
          setStatusValue('connectionStatus', 'pending', '连接中');
          setStatus('', '绑定信息已保存，等待服务器确认认证心跳…');
        }
      }
      updateBindButton();
    } catch (_) {
      if (requestRevision === bindingStatusRevision) {
        setStatus('error', '设备状态暂时无法读取，正在自动重试。');
      }
    } finally {
      bindingStatusRequest = false;
      if (bindingStatusRefreshQueued) {
        bindingStatusRefreshQueued = false;
        void refreshBindingStatus();
      }
    }
  }

  function copyMachineId() {
    if (!currentMachineID) return;
    var t = document.createElement("textarea"); t.value = currentMachineID; document.body.appendChild(t); t.select();
    try { document.execCommand('copy'); showMsg('已复制', true); setTimeout(() => document.getElementById('msg').style.display = 'none', 2000); }
    catch (err) { showMsg('复制失败，请长按选择', false); }
    document.body.removeChild(t);
  }
  function setStatus(state, text) {
    const note = document.getElementById('statusText');
    if (!note) return;
    note.className = 'status-banner' + (state === 'error' ? ' error' : state === 'success' ? ' success' : '');
    note.textContent = text || '';
  }
  function setStatusValue(id, state, text) {
    const el = document.getElementById(id);
    if (!el) return;
    el.className = 'status-value ' + state;
    el.innerText = text;
    const icon = document.getElementById(id === 'authorizationStatus' ? 'authorizationIcon' : 'connectionIcon');
    if (!icon) return;
    const glyph = id === 'authorizationStatus'
      ? (text === '已授权' ? '✓' : text === '未授权' ? '!' : text === '待确认' ? '◷' : '?')
      : (text === '在线' ? '⌁' : text === '重连中' ? '↻' : text === '未连接' ? '⊘' : text === '连接中' ? '◷' : '?');
    icon.textContent = glyph;
  }
  async function save() {
    let url = String(DEFAULT_SERVER_URL || '').trim().replace(/\/$/, '');
    const secret = document.getElementById('secret').value.trim();
    if (!secret) { updateBindButton(); return; }
    if (!url) return showMsg('服务器地址未配置，请联系管理员。', false);
    if (!/^https?:\/\//i.test(url)) url = 'https://' + url;
    if (/^https?:\/\/$/i.test(url)) return showMsg('服务器地址配置无效，请联系管理员。', false);
    const btn = document.getElementById('btn'); bindingStatusRevision++; bindingInProgress = true; btn.innerText = '正在绑定...'; updateBindButton(); setStatus('', '正在绑定服务器…');
    try {
      const res = await fetchWithTimeout('/api/bind', { method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({central_url: url, secret: secret}) }, 20000);
      const text = await res.text(); let data = {};
      try { data = JSON.parse(text); } catch { data = { message: text }; }
      if (!res.ok) throw new Error(data.error || data.message || '绑定失败');
      const msg = document.getElementById('msg');
      if (msg) msg.style.display = 'none';
      document.getElementById('secret').value = '';
      // Registration only persists credentials; the WebSocket connects asynchronously.
      // Re-enable the button so a failed/expired connection can be retried without reload.
      btn.innerText = '重新绑定服务器';
      bindingStatusRevision++;
      setStatus('', '绑定信息已保存，正在等待服务器确认。');
      await refreshBindingStatus();
    } catch (e) {
      // The local Agent returns an allowlisted, non-secret diagnostic from the controller.
      const reason = e && e.message ? e.message : '';
      const safeReason = /设备尚未授权|具体原因暂时无法确认|机器码格式|服务器|HTTP [1-5][0-9]{2}|HTTPS|TLS|连接服务器/.test(reason)
        ? reason : '绑定请求超时或网络中断，请检查节点到服务器的 DNS、HTTPS/TLS 和网络连通性。';
      showMsg('绑定失败：' + safeReason, false);
      btn.innerText = '重试绑定';
      setStatus('error', safeReason);
    } finally {
      bindingInProgress = false;
      updateBindButton();
    }
  }
  function showMsg(text, isSuccess) { const msg = document.getElementById('msg'); msg.innerText = text; msg.className = isSuccess ? 'msg-success' : 'msg-error'; msg.style.display = 'block'; }
