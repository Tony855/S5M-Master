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

    const createRevisionClock = () => {
      let bindingRevision = 0;
      let statusRevision = 0;
      return Object.freeze({
        getBindingRevision: () => bindingRevision,
        getStatusRevision: () => statusRevision,
        bumpBindingRevision: () => ++bindingRevision,
        bumpStatusRevision: () => ++statusRevision
      });
    };

    const createSessionState = ({ ref, reactive }) => {
      const token = ref(safeStorage.get('s5m_next_token'));
      const loginUser = ref('admin');
      const loginPass = ref('');
      const loggingIn = ref(false);
      const currentUser = ref(safeStorage.get('s5m_next_user'));
      const mustChangePassword = ref(safeStorage.get('s5m_must_change_password') === '1');
      const pwdDialog = ref(mustChangePassword.value);
      const pwdSaving = ref(false);
      const pwdForm = reactive({ old: '', new: '', confirm: '' });
      return Object.freeze({
        token, loginUser, loginPass, loggingIn, currentUser,
        mustChangePassword, pwdDialog, pwdSaving, pwdForm
      });
    };

    const createNavigation = ({ ref, computed, watch, documentRef = windowRef.document, navItems }) => {
      const page = ref('dashboard');
      const pageTitle = computed(() => (navItems.find(item => item.key === page.value) || navItems[0]).label);
      const themeOptions = [
        { key: 'light', label: '经典浅色' },
        { key: 'dark', label: '深色专业' },
        { key: 'soft', label: '柔和灰白' },
        { key: 'ocean', label: '蓝色科技' }
      ];
      const storedTheme = safeStorage.get('s5m_admin_theme');
      const theme = ref(themeOptions.some(item => item.key === storedTheme) ? storedTheme : 'light');
      const currentThemeLabel = computed(() => (themeOptions.find(item => item.key === theme.value) || themeOptions[0]).label);
      const setTheme = value => {
        if (!themeOptions.some(item => item.key === value)) return;
        theme.value = value;
      };
      watch(theme, value => {
        documentRef.documentElement.setAttribute('data-s5m-theme', value);
        safeStorage.set('s5m_admin_theme', value);
      }, { immediate: true });
      return Object.freeze({ page, navItems, pageTitle, theme, themeOptions, currentThemeLabel, setTheme });
    };

    const createSessionActions = ({
      token, loginUser, loginPass, loggingIn, currentUser, mustChangePassword,
      pwdDialog, pwdSaving, pwdForm, storage = safeStorage, showMsg,
      sendBrowserWSControl, windowRef: sessionWindow = windowRef,
      switchPage, startStaleStatusTimer, connectBrowserEvents, stopBrowserEvents,
      TextEncoderImpl = sessionWindow.TextEncoder
    }) => {
      const logout = () => {
        stopBrowserEvents();
        storage.remove('s5m_next_token');
        storage.remove('s5m_next_user');
        storage.remove('s5m_must_change_password');
        mustChangePassword.value = false;
        pwdDialog.value = false;
        token.value = ''; currentUser.value = ''; loginPass.value = '';
      };
      const handleLoginEnter = event => {
        // Chinese/Japanese IMEs emit Enter to commit the composition. Never submit while composing.
        if (event && (event.isComposing || event.keyCode === 229 || event.which === 229)) return;
        return doLogin();
      };
      const resetPwdForm = () => { pwdForm.old = ''; pwdForm.new = ''; pwdForm.confirm = ''; };
      const handleUserMenu = command => {
        if (command === 'password') { resetPwdForm(); pwdDialog.value = true; }
        if (command === 'logout') logout();
      };
      const changeAdminPassword = async () => {
        if (!pwdForm.old) return showMsg('请输入当前密码', 'warning');
        if (Array.from(pwdForm.new).length < 12) return showMsg('新密码至少需要 12 个字符', 'warning');
        if (new TextEncoderImpl().encode(pwdForm.new).length > 72) return showMsg('新密码不能超过 72 个 UTF-8 字节', 'warning');
        if (pwdForm.new !== pwdForm.confirm) return showMsg('两次输入的新密码不一致', 'warning');
        if (pwdForm.old === pwdForm.new) return showMsg('新密码不能与当前密码相同', 'warning');
        pwdSaving.value = true;
        try {
          if (mustChangePassword.value) {
            const response = await sessionWindow.fetch('/api/v1/auth/password', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token.value },
              body: JSON.stringify({ old: pwdForm.old, new: pwdForm.new })
            });
            const data = await response.json().catch(() => ({}));
            if (!response.ok) throw new Error(data.error || data.message || '首次登录密码修改失败');
          } else {
            const result = await sendBrowserWSControl({ type: 'auth.password.change', old: pwdForm.old, new: pwdForm.new });
            const data = result && result.data && typeof result.data === 'object' ? result.data : result;
            if (!result || result.ok !== true || (data && data.ok === false) || (data && data.error)) {
              throw new Error((data && (data.error || data.message)) || '服务器未确认密码修改成功');
            }
          }
          pwdDialog.value = false;
          resetPwdForm();
          logout();
          showMsg('密码已更新，请使用新密码重新登录', 'success');
        } catch (e) { showMsg(e.message || '修改密码失败', 'error'); }
        finally { pwdSaving.value = false; }
      };
      const doLogin = async () => {
        if (!loginUser.value || !loginPass.value) return showMsg('请输入账号密码', 'warning');
        loggingIn.value = true;
        try {
          const res = await sessionWindow.fetch('/api/v1/auth/login', {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ username: loginUser.value, password: loginPass.value })
          });
          const data = await res.json().catch(() => ({}));
          if (res.ok && data.token) {
            const username = data.user.username || loginUser.value;
            mustChangePassword.value = data.user.must_change_password === true;
            storage.set('s5m_must_change_password', mustChangePassword.value ? '1' : '0');
            const tokenStored = storage.set('s5m_next_token', data.token);
            const userStored = storage.set('s5m_next_user', username);
            token.value = data.token; currentUser.value = username;
            if (!tokenStored || !userStored) showMsg('登录成功，但浏览器禁止持久化登录状态；关闭或刷新页面后需要重新登录', 'warning');
            if (mustChangePassword.value) {
              pwdForm.old = loginPass.value;
              pwdForm.new = '';
              pwdForm.confirm = '';
              pwdDialog.value = true;
              loginPass.value = '';
              showMsg('首次登录需要先修改管理员密码', 'warning');
            } else {
              loginPass.value = '';
              switchPage('dashboard');
              startStaleStatusTimer();
              connectBrowserEvents();
            }
          } else { showMsg(data.error || data.message || '账号或密码错误', 'error'); }
        } catch (e) { showMsg('网络错误', 'error'); }
        loggingIn.value = false;
      };
      return Object.freeze({ logout, handleLoginEnter, resetPwdForm, handleUserMenu, changeAdminPassword, doLogin });
    };

    return Object.freeze({
      safeStorage,
      createRevisionClock,
      createSessionState,
      createNavigation,
      createSessionActions,
      createApiClient,
      normalizeMihomoVersion,
      fmtBytes,
      fmtSpeed,
      buildMachineProxyCounts
    });
  };

  root.S5MAdminCore = Object.freeze({ createCore });
})(window);
