'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('server/web/admin-core.js', 'utf8');
const sandbox = { window: {} };
vm.runInNewContext(source, sandbox, { filename: 'admin-core.js' });

assert.equal(typeof sandbox.window.S5MAdminCore.createCore, 'function',
  'admin core must expose an explicit factory');
const core = sandbox.window.S5MAdminCore.createCore();

assert.equal(core.normalizeMihomoVersion('  VvV1.19.3  '), '1.19.3');
assert.equal(core.normalizeMihomoVersion('1.19.3'), '1.19.3');
assert.equal(core.normalizeMihomoVersion(null), '');

assert.equal(core.fmtBytes(0), '0 B');
assert.equal(core.fmtBytes(1023), '1023 B');
assert.equal(core.fmtBytes(1024), '1.00 KB');
assert.equal(core.fmtBytes(1024 * 1024), '1.00 MB');
assert.equal(core.fmtBytes(1024 ** 3), '1.00 GB');
assert.equal(core.fmtBytes(1024 ** 4), '1.00 TB');
assert.equal(core.fmtBytes(-5), '-5 B');
assert.equal(core.fmtBytes(Number.NaN), '0 B');

assert.equal(core.fmtSpeed(0), '0 B/s');
assert.equal(core.fmtSpeed(-5), '0 B/s');
assert.equal(core.fmtSpeed(1023), '1023 B/s');
assert.equal(core.fmtSpeed(1024), '1.00 KB/s');
assert.equal(core.fmtSpeed(1024 ** 2), '1.00 MB/s');
assert.equal(core.fmtSpeed(1024 ** 3), '1.00 GB/s');
assert.equal(core.fmtSpeed(Number.NaN), '0 B/s');

const counts = core.buildMachineProxyCounts([
  { machine_codes: ['A', 'A', ' B ', '', null, '__proto__', 'constructor'] },
  { machine_codes: ['A', 'B', 'C'] },
  { machine_codes: 'not-an-array' },
  null
]);
assert.equal(counts.A, 2, 'one device is counted once per proxy, then across proxies');
assert.equal(counts.B, 2, 'machine codes are trimmed before counting');
assert.equal(counts.C, 1);
assert.equal(counts.__proto__, 1, 'special object property names remain safe keys');
assert.equal(counts.constructor, 1, 'constructor remains a normal count key');
assert.equal(Object.getPrototypeOf(counts), null, 'the count map must remain prototype-free');



const storageValues = new Map();
const storageCore = sandbox.window.S5MAdminCore.createCore({
  windowRef: { localStorage: {
    getItem: key => storageValues.has(key) ? storageValues.get(key) : null,
    setItem: (key, value) => storageValues.set(key, value),
    removeItem: key => storageValues.delete(key)
  } }
});
assert.equal(storageCore.safeStorage.get('missing'), '');
assert.equal(storageCore.safeStorage.set('persisted', 42), true);
assert.equal(storageCore.safeStorage.get('persisted'), '42');
storageCore.safeStorage.remove('persisted');
assert.equal(storageCore.safeStorage.get('persisted'), '');

storageCore.safeStorage.set('s5m_next_token', 'persisted-session-token');
storageCore.safeStorage.set('s5m_next_user', 'persisted-operator');
storageCore.safeStorage.set('s5m_must_change_password', '1');
const persistedSessionState = storageCore.createSessionState({
  ref: value => ({ value }),
  reactive: value => value
});
assert.equal(persistedSessionState.token.value, 'persisted-session-token');
assert.equal(persistedSessionState.currentUser.value, 'persisted-operator');
assert.equal(persistedSessionState.mustChangePassword.value, true);
assert.equal(persistedSessionState.pwdDialog.value, true,
  'a persisted first-login password-change requirement must reopen the password dialog');
const revisionClock = storageCore.createRevisionClock();
assert.equal(revisionClock.getBindingRevision(), 0);
assert.equal(revisionClock.getStatusRevision(), 0);
assert.equal(revisionClock.bumpBindingRevision(), 1);
assert.equal(revisionClock.bumpStatusRevision(), 1);
assert.equal(revisionClock.bumpStatusRevision(), 2);
assert.equal(revisionClock.getBindingRevision(), 1);
assert.equal(revisionClock.getStatusRevision(), 2);

const navigationWrites = [];
const navigationWatchers = [];
const navigation = storageCore.createNavigation({
  ref: value => ({ value }),
  computed: getter => ({ get value() { return getter(); } }),
  watch: (source, callback, options) => {
    navigationWatchers.push({ source, callback });
    if (options && options.immediate) callback(source.value);
  },
  documentRef: { documentElement: { setAttribute: (name, value) => navigationWrites.push([name, value]) } },
  navItems: [{ key: 'dashboard', label: '系统概览' }, { key: 'instances', label: '节点设备管理' }]
});
assert.equal(navigation.page.value, 'dashboard');
assert.equal(navigation.pageTitle.value, '系统概览');
assert.equal(navigation.currentThemeLabel.value, '经典浅色');
assert.deepEqual(navigationWrites[0], ['data-s5m-theme', 'light']);
navigation.setTheme('dark');
navigationWatchers[0].callback(navigation.theme.value);
assert.equal(navigation.currentThemeLabel.value, '深色专业');
assert.deepEqual(navigationWrites[1], ['data-s5m-theme', 'dark']);
assert.equal(storageCore.safeStorage.get('s5m_admin_theme'), 'dark');
navigation.setTheme('unknown');
assert.equal(navigation.theme.value, 'dark', 'unknown theme keys must not replace the active theme');


const blockedWindow = {};
Object.defineProperty(blockedWindow, 'localStorage', { get() { throw new Error('storage blocked'); } });
const blockedCore = sandbox.window.S5MAdminCore.createCore({ windowRef: blockedWindow });
assert.equal(blockedCore.safeStorage.get('token'), '');
assert.equal(blockedCore.safeStorage.set('token', 'secret'), false);
assert.doesNotThrow(() => blockedCore.safeStorage.remove('token'));

(async () => {
  const requests = [];
  let unauthorizedCalls = 0;
  const apiClient = core.createApiClient({
    getToken: () => 'test-token',
    onUnauthorized: () => { unauthorizedCalls++; },
    fetchImpl: async (path, options) => {
      requests.push({ path, options });
      return { status: 200, ok: true };
    }
  });
  const requestOptions = { headers: { 'Content-Type': 'application/json' } };
  const response = await apiClient.api('/api/v1/protected', requestOptions);
  assert.equal(response.status, 200, 'successful API responses must be returned unchanged');
  assert.equal(requests[0].options.headers.Authorization, 'Bearer test-token');
  assert.equal(requests[0].options.headers['Content-Type'], 'application/json');
  assert.equal(requestOptions.headers.Authorization, 'Bearer test-token',
    'the existing API helper mutates opts.headers in place');
  assert.equal(apiClient.authHeaders({ Authorization: 'Custom' }).Authorization, 'Custom',
    'explicit caller authorization must retain the existing override order');

  const unauthorizedClient = core.createApiClient({
    getToken: () => 'expired-token',
    onUnauthorized: () => { unauthorizedCalls++; },
    fetchImpl: async () => ({ status: 401 })
  });
  await assert.rejects(unauthorizedClient.api('/api/v1/protected'), /登录已失效/);
  assert.equal(unauthorizedCalls, 1, 'HTTP 401 must invoke the root logout callback');

  const failingClient = core.createApiClient({
    getToken: () => 'test-token',
    onUnauthorized() {},
    fetchImpl: async () => { throw new Error('network failure'); }
  });
  await assert.rejects(failingClient.api('/api/v1/protected'), /network failure/,
    'fetch rejection must propagate to the original caller');

  const sessionValues = new Map();
  const sessionMessages = [], sessionCalls = [];
  const sessionState = {
    token: { value: '' }, loginUser: { value: 'admin' }, loginPass: { value: 'initial-password' },
    loggingIn: { value: false }, currentUser: { value: '' }, mustChangePassword: { value: false },
    pwdDialog: { value: false }, pwdSaving: { value: false },
    pwdForm: { old: '', new: '', confirm: '' }
  };
  let loginFetches = 0, sessionLogoutCalls = 0;
  const sessionActions = core.createSessionActions({
    ...sessionState,
    storage: { set: (key, value) => { sessionValues.set(key, value); return true; }, remove: key => sessionValues.delete(key) },
    showMsg: (...args) => sessionMessages.push(args),
    sendBrowserWSControl: async payload => { sessionCalls.push(payload); return { ok: true, data: { ok: true } }; },
    windowRef: {
      TextEncoder: class { encode(value) { return new Uint8Array(String(value).length); } },
      fetch: async (path, options) => {
        loginFetches++;
        return { ok: true, status: 200, json: async () => ({ token: 'session-token', user: { username: 'operator', must_change_password: false } }) };
      }
    },
    stopBrowserEvents: () => { sessionLogoutCalls++; },
    switchPage: page => sessionCalls.push({ page }),
    startStaleStatusTimer: () => sessionCalls.push({ timer: true }),
    connectBrowserEvents: () => sessionCalls.push({ connect: true })
  });
  await sessionActions.handleLoginEnter({ isComposing: true, keyCode: 229 });
  assert.equal(loginFetches, 0, 'IME composition Enter must not submit the login form');
  await sessionActions.doLogin();
  assert.equal(sessionState.token.value, 'session-token');
  assert.equal(sessionState.currentUser.value, 'operator');
  assert.equal(sessionState.loginPass.value, '');
  assert.equal(sessionState.loggingIn.value, false);
  assert.equal(sessionValues.get('s5m_next_token'), 'session-token');
  assert.equal(sessionValues.get('s5m_next_user'), 'operator');
  assert.ok(sessionCalls.some(item => item.page === 'dashboard'));
  assert.ok(sessionCalls.some(item => item.timer));
  assert.ok(sessionCalls.some(item => item.connect));

  sessionState.pwdForm.old = 'current-password';
  sessionState.pwdForm.new = 'a-long-new-password';
  sessionState.pwdForm.confirm = 'a-long-new-password';
  await sessionActions.changeAdminPassword();
  assert.equal(sessionLogoutCalls, 1, 'a confirmed password change must terminate the old session');
  assert.equal(sessionState.pwdDialog.value, false);
  assert.equal(sessionState.pwdSaving.value, false);
  assert.ok(sessionCalls.some(item => item.type === 'auth.password.change'));
  assert.ok(sessionMessages.some(item => item[0] === '密码已更新，请使用新密码重新登录'));

  console.log('PASS admin core pure helper, storage and API client tests');
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});

