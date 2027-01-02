const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const baseURL = process.env.ADMIN_BASE_URL || 'http://127.0.0.1:4173/';
const artifactDir = process.env.ADMIN_BROWSER_ARTIFACT_DIR || path.join(process.cwd(), 'artifacts', 'admin-browser');
const viewports = [
  { name: 'desktop-wide', width: 1920, height: 1080 },
  { name: 'desktop', width: 1440, height: 1000 },
  { name: 'desktop-compact', width: 1280, height: 900 },
  { name: 'desktop-narrow', width: 1024, height: 900 },
  { name: 'tablet', width: 768, height: 1024 },
  { name: 'mobile', width: 390, height: 844 },
  { name: 'narrow-mobile', width: 320, height: 740 }
];
const themes = ['light', 'dark', 'soft', 'ocean'];
const pages = [
  { key: 'dashboard', title: '系统概览', rpc: ['monitor.overview.get'] },
  { key: 'proxies', title: '代理管理', rpc: ['proxies.list.get', 'agents.list.get'] },
  { key: 'instances', title: '节点设备管理', rpc: ['agents.list.get', 'proxies.list.get'] },
  { key: 'config', title: '配置管理', rpc: ['agents.list.get'] },
  {
    key: 'templates',
    title: 'Mihomo 模板',
    rpc: ['settings.get'],
    rest: [
      '/api/v1/mihomo/templates',
      '/api/v1/mihomo/templates/default',
      '/api/v1/mihomo/templates/default/versions',
      '/api/v1/mihomo/templates/default/nodes'
    ]
  },
  { key: 'system', title: '系统运维', rpc: ['system.logs.get'] }
];

const fixtureMachineCode = 'A1B2C3D4E5F60708';
const fixtureNowSeconds = () => Math.floor(Date.now() / 1000);

function rpcData(type) {
  switch (type) {
    case 'monitor.overview.get':
      return { server_time: fixtureNowSeconds(), remote_nodes: [], remote_node_total: 0 };
    case 'agents.list.get': {
      const now = fixtureNowSeconds();
      return {
        [fixtureMachineCode]: {
          remark: '浏览器验收设备',
          authorized: true,
          token_configured: true,
          last_seen: now,
          server_time: now,
          _enabled: true,
          status: {
            received_at: now,
            hostname: 'acceptance-agent',
            os: 'linux',
            arch: 'amd64',
            runtime_platform: 'linux_container',
            tun_supported: true,
            mihomo_process_running: true,
            mihomo_api_healthy: true,
            mihomo_version: '1.19.0',
            _available: true,
            _control_supported: true,
            _running: true,
            _enabled: true
          }
        }
      };
    }
    case 'proxies.list.get':
      return [
        { id: 101, name: '验收代理 A', type: 'socks5', server: '192.0.2.10', port: 1080, enabled: true, machine_codes: [fixtureMachineCode] },
        { id: 102, name: '验收代理 B', type: 'http', server: '192.0.2.11', port: 8080, enabled: true, machine_codes: [fixtureMachineCode] }
      ];
    case 'settings.get':
      return { bootstrap_dns: '', mihomo_dns_nameservers: '' };
    case 'system.logs.get':
      return { logs: '' };
    case 'node.config.get':
      return { config_yaml: '', candidate_sha256: '', needs_review: false };
    default:
      return {};
  }
}

(async () => {
  fs.mkdirSync(artifactDir, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const failures = [];
  let checkedPages = 0;
  let checkedCombos = 0;
  const performanceMetrics = [];

  try {
    const combinations = viewports.flatMap(viewport => themes.map(theme => ({ viewport, theme })));
    const concurrency = Math.min(3, combinations.length);
    let nextCombination = 0;
    let stopScheduling = false;

    async function runCombination({ viewport, theme }) {
        const context = await browser.newContext({
          viewport: { width: viewport.width, height: viewport.height }
        });
        const pageErrors = [];
        const consoleMessages = [];
        const failedResponses = [];
        const failedRequests = [];
        let appReady = false;
        const rpcSeen = new Set();
        const restSeen = new Set();
        const websocketDiagnostics = [];
        let websocketRouteMatched = false;

        // Register at context scope before creating the page. This ensures the
        // route is installed before any page can create its WebSocket, and the
        // URL predicate compares parsed path/query fields without glob syntax.
        context.routeWebSocket(
          url => url.pathname === '/api/v1/events/ws' && url.searchParams.has('ticket'),
          socket => {
            websocketRouteMatched = true;
            socket.send(JSON.stringify({ type: 'connected', at: Math.floor(Date.now() / 1000) }));
            socket.onMessage(message => {
              let request;
              try {
                request = JSON.parse(String(message));
              } catch (_) {
                return;
              }
              if (!request || typeof request.type !== 'string' || typeof request.request_id !== 'string') return;
              rpcSeen.add(request.type);
              socket.send(JSON.stringify({
                type: 'request.result',
                request_id: request.request_id,
                ok: true,
                data: rpcData(request.type)
              }));
            });
          }
        );

        const page = await context.newPage();

        page.on('pageerror', error => pageErrors.push(error.message));
        page.on('console', message => { if (message.type() === 'error' || message.type() === 'warning') consoleMessages.push({ type: message.type(), text: message.text().slice(0, 1000) }); });
        page.on('response', response => { if (response.status() >= 400) failedResponses.push({ url: response.url(), status: response.status() }); });
        page.on('requestfailed', request => failedRequests.push({
          url: request.url(),
          error: request.failure()?.errorText || 'request failed'
        }));
        page.on('websocket', socket => {
          const diagnostic = { url: socket.url(), opened: false, closed: false, sent: [], received: [], errors: [] };
          websocketDiagnostics.push(diagnostic);
          socket.on('open', () => { diagnostic.opened = true; });
          socket.on('close', () => { diagnostic.closed = true; });
          socket.on('framereceived', frame => diagnostic.received.push(String(frame).slice(0, 500)));
          socket.on('framesent', frame => diagnostic.sent.push(String(frame).slice(0, 500)));
          socket.on('socketerror', error => diagnostic.errors.push(String(error)));
        });

        await page.addInitScript(selectedTheme => {
          // Test-only authenticated UI fixture. This runs in an isolated
          // Playwright browser context against a static local server; it does
          // not add or enable an authentication bypass in application code.
          localStorage.setItem('s5m_admin_theme', selectedTheme);
          localStorage.setItem('s5m_next_token', 'isolated-ui-acceptance-token');
          localStorage.setItem('s5m_next_user', 'admin');
          localStorage.setItem('s5m_must_change_password', '0');
        }, theme);

        await page.route('**/api/v1/**', async route => {
          const request = route.request();
          const url = new URL(request.url());
          const pathname = url.pathname;
          const method = request.method();

          if (pathname === '/api/v1/events/ticket' && method === 'POST') {
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ ticket: 'a'.repeat(64) })
            });
            return;
          }

          if (pathname === '/api/v1/nodes/proxy-modes' && method === 'GET') {
            restSeen.add(pathname);
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ [fixtureMachineCode]: 'rule' })
            });
            return;
          }

          const sourceRoutingPreviewMatch = pathname.match(/^\/api\/v1\/nodes\/([^/]+)\/source-routing\/preview$/);
          if (sourceRoutingPreviewMatch && method === 'POST') {
            restSeen.add('/api/v1/nodes/:code/source-routing/preview');
            // Hold the response briefly so the test can inspect editor locking.
            await new Promise(resolve => setTimeout(resolve, 300));
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ revision: 0, allocations: [], added_proxy_ids: [], removed_proxy_ids: [], changed_proxy_ids: [] })
            });
            return;
          }

          const sourceRoutingMatch = pathname.match(/^\/api\/v1\/nodes\/([^/]+)\/source-routing$/);
          if (sourceRoutingMatch && method === 'GET') {
            restSeen.add('/api/v1/nodes/:code/source-routing');
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({
                machine_code: decodeURIComponent(sourceRoutingMatch[1]),
                revision: 0,
                pools: [{ id: 1, name: 'LAN', cidr: '192.0.2.0/24', enabled: true, revision: 1 }],
                proxies: [
                  { proxy_id: 11, name: 'Proxy 11', enabled: true, mode: 'rule', selected: false },
                  { proxy_id: 12, name: 'Proxy 12', enabled: true, mode: 'rule', selected: false }
                ]
              })
            });
            return;
          }

          if (pathname === '/api/v1/mihomo/templates' && method === 'GET') {
            restSeen.add(pathname);
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ templates: [{ template_id: 'default', display_name: '默认模板', platform_scope: 'any' }] })
            });
            return;
          }

          if (pathname === '/api/v1/mihomo/templates/default' && method === 'GET') {
            restSeen.add(pathname);
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ template_id: 'default', draft_yaml: '', current_version: 0, platform_scope: 'any' })
            });
            return;
          }

          if (pathname === '/api/v1/mihomo/templates/default/versions' && method === 'GET') {
            restSeen.add(pathname);
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ versions: [] })
            });
            return;
          }

          if (pathname === '/api/v1/mihomo/templates/default/nodes' && method === 'GET') {
            restSeen.add(pathname);
            await route.fulfill({
              status: 200,
              contentType: 'application/json',
              body: JSON.stringify({ nodes: [] })
            });
            return;
          }

          restSeen.add(pathname);
          await route.fulfill({
            status: 200,
            contentType: 'application/json',
            body: JSON.stringify({})
          });
        });



        try {
          const navigationStartedAt = Date.now();
          await page.goto(baseURL + '?theme=' + theme, { waitUntil: 'domcontentloaded', timeout: 15000 });
          // The no-auth UI suite starts from the isolated token fixture and
          // verifies the authenticated application shell directly.
          await page.locator('.layout').waitFor({ state: 'visible', timeout: 10000 });
          const navigationMetrics = await page.evaluate(() => {
            const navigation = performance.getEntriesByType('navigation')[0];
            const resources = performance.getEntriesByType('resource');
            const assets = resources.filter(entry => /\.(?:js|css)(?:$|\?)/i.test(new URL(entry.name).pathname));
            return {
              domContentLoadedMs: navigation ? Math.round(navigation.domContentLoadedEventEnd - navigation.startTime) : null,
              loadEventMs: navigation ? Math.round(navigation.loadEventEnd - navigation.startTime) : null,
              assetCount: assets.length,
              javascriptBytes: assets.filter(entry => /\.js$/i.test(new URL(entry.name).pathname)).reduce((sum, entry) => sum + entry.encodedBodySize, 0),
              stylesheetBytes: assets.filter(entry => /\.css$/i.test(new URL(entry.name).pathname)).reduce((sum, entry) => sum + entry.encodedBodySize, 0)
            };
          });
          // Authentication is intentionally not exercised in this UI suite.
          // The token fixture exists only in this isolated browser context.
          await page.locator('.layout').waitFor({ state: 'visible' });
          try {
            await page.getByText('实时通道已连接', { exact: true }).waitFor({ timeout: 10000 });
          } catch (error) {
            throw new Error('WebSocket connection did not reach connected state; routeMatched=' + websocketRouteMatched + '; sockets=' + JSON.stringify(websocketDiagnostics) + '; realtimeText=' + JSON.stringify(await page.locator('body').innerText().catch(() => '')) + '; cause=' + error.message);
          }

          appReady = true;
          const primaryNavigation = await page.locator('.aside').evaluate(sidebar => {
            const menu = sidebar.querySelector('.el-menu');
            const items = Array.from(menu?.querySelectorAll(':scope > .el-menu-item') || []);
            const sidebarRect = sidebar.getBoundingClientRect();
            return {
              sidebarWidth: Math.round(sidebarRect.width),
              sidebarVisible: sidebarRect.width > 0 && sidebarRect.height > 0,
              menuVisible: Boolean(menu && menu.getBoundingClientRect().width > 0),
              menuClientWidth: menu?.clientWidth || 0,
              menuScrollWidth: menu?.scrollWidth || 0,
              labels: items.map(item => item.innerText.trim()),
              itemRects: items.map(item => {
                const rect = item.getBoundingClientRect();
                return { width: rect.width, left: rect.left, right: rect.right };
              }),
              sidebarLeft: sidebarRect.left,
              sidebarRight: sidebarRect.right
            };
          });
          assert.equal(primaryNavigation.sidebarVisible, true,
            viewport.name + '/' + theme + ': primary navigation sidebar must remain visible');
          assert.equal(primaryNavigation.menuVisible, true,
            viewport.name + '/' + theme + ': primary navigation menu must remain visible');
          assert.deepEqual(primaryNavigation.labels,
            ['系统概览', '节点设备管理', '代理管理', '配置管理', 'Mihomo 模板', '系统运维'],
            viewport.name + '/' + theme + ': all six primary navigation entries must remain present and ordered');
          assert.ok(primaryNavigation.itemRects.every(rect => rect.width > 0),
            viewport.name + '/' + theme + ': every primary navigation entry must have a measurable visible layout');
          if (viewport.width > 760) {
            assert.ok(primaryNavigation.itemRects.every(rect =>
              rect.left >= primaryNavigation.sidebarLeft - 1 &&
              rect.right <= primaryNavigation.sidebarRight + 1),
            viewport.name + '/' + theme + ': desktop navigation entries must fit inside the sidebar');
            const expectedSidebarWidth = viewport.width > 1100 ? 236 : 218;
            assert.equal(primaryNavigation.sidebarWidth, expectedSidebarWidth,
              viewport.name + '/' + theme + ': desktop sidebar width must follow the declared breakpoint');
            assert.ok(primaryNavigation.menuScrollWidth <= primaryNavigation.menuClientWidth + 1,
              viewport.name + '/' + theme + ': desktop primary navigation must not overflow horizontally');
          }

          performanceMetrics.push({
            viewport: viewport.name,
            theme,
            navigation: navigationMetrics,
            dashboardReadyMs: Date.now() - navigationStartedAt
          });

          for (const item of pages) {
            await page.getByRole('menuitem', { name: item.title }).click();
            await page.locator('.page-heading h1').getByText(item.title, { exact: true }).waitFor();

            if (item.rpc) {
              await page.waitForTimeout(100);
              for (const rpc of item.rpc) {
                assert.ok(rpcSeen.has(rpc), viewport.name + '/' + theme + '/' + item.key + ': missing WebSocket RPC ' + rpc);
              }
            }
            if (item.key === 'proxies') {
              await page.locator('.proxy-filter-bar').waitFor({ state: 'visible' });
              assert.equal(await page.locator('#proxy-device-filter').count(), 1,
                viewport.name + '/' + theme + ': node-device selector must render once');
              assert.equal(await page.locator('#proxy-server-filter').count(), 1,
                viewport.name + '/' + theme + ': server-category selector must render once');
              const groups = page.locator('.proxy-server-group-details');
              assert.equal(await groups.count(), 2,
                viewport.name + '/' + theme + ': proxies must be grouped by server address');
              assert.deepEqual(await groups.evaluateAll(items => items.map(item => item.open)), [true, true],
                viewport.name + '/' + theme + ': all server groups must start expanded');
              assert.equal(await page.locator('.proxy-server-group-count').count(), 2,
                viewport.name + '/' + theme + ': server group counts must render');
              if (viewport.name === 'desktop' && theme === 'light') {
                const serverSelectInput = page.locator('#proxy-server-filter');
                await serverSelectInput.focus();
                await serverSelectInput.press('ArrowDown');
                await page.locator('.el-select-dropdown__item').filter({ hasText: '192.0.2.10' }).last().click();
                await page.waitForFunction(() => document.querySelectorAll('.proxy-server-group-details').length === 1);
                assert.equal(await page.locator('.proxy-server-group-title').innerText(), '192.0.2.10',
                  'server selector must filter to the selected server group');
                await serverSelectInput.focus();
                await serverSelectInput.press('ArrowDown');
                await page.locator('.el-select-dropdown__item').filter({ hasText: '全部服务器' }).last().click();
                await page.waitForFunction(() => document.querySelectorAll('.proxy-server-group-details').length === 2);
              }
            }
            if (item.rest) {
              const restDeadline = Date.now() + 5000;
              let missingRestEndpoints = item.rest.filter(endpoint => !restSeen.has(endpoint));
              while (missingRestEndpoints.length > 0 && Date.now() < restDeadline) {
                await page.waitForTimeout(25);
                missingRestEndpoints = item.rest.filter(endpoint => !restSeen.has(endpoint));
              }
              assert.deepEqual(missingRestEndpoints, [],
                viewport.name + '/' + theme + '/' + item.key + ': missing REST requests ' + missingRestEndpoints.join(', '));
            }
            if (item.key === 'templates') {
              const dnsCard = page.locator('.mihomo-template-workspace > .card-panel').filter({ hasText: '主控 DNS 策略' });
              assert.equal(await dnsCard.count(), 1,
                viewport.name + '/' + theme + ': master DNS policy must be present on the Mihomo templates page');
              const firstCardTitle = await page.locator('.mihomo-template-workspace > .card-panel').first().locator('.card-title').innerText();
              assert.ok(firstCardTitle.includes('主控 DNS 策略'),
                viewport.name + '/' + theme + ': master DNS policy must be the first section on the Mihomo templates page');
            }
            if (item.key === 'system') {
              assert.equal(await page.locator('body').innerText().then(text => text.includes('主控 DNS 策略')), false,
                viewport.name + '/' + theme + ': master DNS policy must not remain under system operations');
            }

            const state = await page.evaluate(() => ({
              theme: document.documentElement.getAttribute('data-s5m-theme'),
              viewportWidth: window.innerWidth,
              documentWidth: document.documentElement.scrollWidth,
              bodyWidth: document.body.scrollWidth,
              pageTitle: document.querySelector('.page-heading h1')?.textContent?.trim() || '',
              adminMenuLabel: document.querySelector('.admin-menu-trigger')?.getAttribute('aria-label') || '',
              adminAvatarWidth: document.querySelector('.admin-avatar') ? getComputedStyle(document.querySelector('.admin-avatar')).width : '',
              duplicateIds: Array.from(document.querySelectorAll('[id]')).map(element => element.id).filter((id, index, ids) => ids.indexOf(id) !== index),
              themeBackground: getComputedStyle(document.documentElement).getPropertyValue('--theme-bg').trim(),
              themeSurface: getComputedStyle(document.documentElement).getPropertyValue('--theme-surface').trim(),
              stylesheets: Array.from(document.styleSheets).map(sheet => sheet.href).filter(Boolean)
            }));
            if (item.key === 'instances') {
              const tokenCardPosition = await page.evaluate(() => {
                const token = document.querySelector('.agent-token-inline');
                const toolbar = document.querySelector('.agent-workspace-toolbar');
                const workspace = document.querySelector('.agent-workspace');
                const history = document.querySelector('.agent-history-panel');
                return {
                  tokenVisible: Boolean(token && token.getBoundingClientRect().width > 0),
                  tokenIsFirst: Boolean(token && workspace && workspace.firstElementChild === token),
                  tokenBeforeToolbar: Boolean(token && toolbar && (token.compareDocumentPosition(toolbar) & Node.DOCUMENT_POSITION_FOLLOWING)),
                  tokenBeforeHistory: Boolean(token && history && (token.compareDocumentPosition(history) & Node.DOCUMENT_POSITION_FOLLOWING))
                };
              });
              assert.deepEqual(tokenCardPosition, { tokenVisible: true, tokenIsFirst: true, tokenBeforeToolbar: true, tokenBeforeHistory: true },
                viewport.name + '/' + theme + ': device authorization token card must be the first section at the top of the instances page');
              assert.equal(await page.locator('body').innerText().then(text => text.includes('服务器返回的来源地址池数据格式无效')), false,
                viewport.name + '/' + theme + ': source-routing mock must satisfy the server response contract');
              const bulkToolbar = page.locator('.agent-source-bulk-toolbar');
              await bulkToolbar.waitFor({ state: 'visible' });
              const bulkLayout = await bulkToolbar.evaluate(element => {
                const rect = element.getBoundingClientRect();
                const style = getComputedStyle(element);
                return { width: rect.width, right: rect.right, viewport: window.innerWidth, display: style.display,
                  columns: style.gridTemplateColumns.split(' ').length,
                  controls: [...element.querySelectorAll('.el-select, .el-button')].map(control => {
                    const box = control.getBoundingClientRect();
                    return { width: box.width, right: box.right, visible: box.width > 0 && box.height > 0 };
                  }) };
              });
              assert.ok(bulkLayout.width > 0 && bulkLayout.right <= bulkLayout.viewport + 1,
                viewport.name + '/' + theme + ': bulk proxy toolbar must fit inside the viewport');
              assert.ok(bulkLayout.controls.length === 3 && bulkLayout.controls.every(control => control.visible && control.right <= bulkLayout.viewport + 1),
                viewport.name + '/' + theme + ': bulk proxy controls must be visible and not overflow');
              const bulkApplyLabel = await page.locator('.agent-source-bulk-apply-button .agent-source-bulk-apply-label').evaluate(element => {
                const style = getComputedStyle(element);
                const rect = element.getBoundingClientRect();
                return { text: element.textContent.trim(), color: style.color, fontSize: style.fontSize,
                  visible: rect.width > 0 && rect.height > 0 && style.visibility !== 'hidden' && Number(style.opacity) > 0 };
              });
              assert.equal(bulkApplyLabel.text, '应用到已选代理',
                viewport.name + '/' + theme + ': bulk apply button label must render');
              assert.ok(bulkApplyLabel.visible && bulkApplyLabel.fontSize !== '0px' && bulkApplyLabel.color !== 'rgba(0, 0, 0, 0)',
                viewport.name + '/' + theme + ': bulk apply button label must remain visibly styled');

              const selectAllProxyButton = page.getByRole('button', { name: '全选代理节点' });
              await selectAllProxyButton.waitFor({ state: 'visible' });
              await selectAllProxyButton.click();
              assert.ok(await page.locator('.agent-source-proxy-assignment .el-checkbox.is-checked').count() >= 2,
                viewport.name + '/' + theme + ': select-all must check every eligible proxy row');
              await page.getByRole('button', { name: '取消全选' }).click();
              assert.equal(await page.locator('.agent-source-proxy-assignment .el-checkbox.is-checked').count(), 0,
                viewport.name + '/' + theme + ': cancel select-all must clear the eligible proxy selection');
              await page.getByRole('button', { name: '全选代理节点' }).click();
              const disabledSaveStyle = await page.locator('.agent-source-routing-actions .el-button--primary').evaluate(element => {
                const style = getComputedStyle(element);
                return { disabled: element.disabled || element.classList.contains('is-disabled'),
                  background: style.backgroundColor, color: style.color };
              });
              assert.ok(disabledSaveStyle.disabled,
                viewport.name + '/' + theme + ': save association must remain disabled until preview is ready');
              assert.equal(disabledSaveStyle.background, 'rgb(82, 123, 210)',
                viewport.name + '/' + theme + ': disabled save association must use the stronger blue background');
              assert.equal(disabledSaveStyle.color, 'rgb(255, 255, 255)',
                viewport.name + '/' + theme + ': disabled save association text must remain white');

              // Return every proxy row to its unselected state before the individual
              // checkbox interaction. Selected rows mount per-proxy Element Plus
              // selectors beside the checkbox; their labels can intercept a center click.
              await page.getByRole('button', { name: '取消全选' }).click();
              assert.equal(await page.locator('.agent-source-proxy-assignment .el-checkbox.is-checked').count(), 0,
                viewport.name + '/' + theme + ': preview setup must start with no selected proxy rows');

              // Exercise the preview busy state and verify every editor is locked.
              // A previous Element Plus select may leave its popup mounted over the proxy rows.
              // Close any active dropdown before exercising the checkbox's real pointer path.
              // The previous page's Element Plus popper can outlive navigation and retain pointer interception.
              // Move focus with a real outside click, then prove every select dropdown is hidden.
              await page.locator('.page-heading h1').click();
              await page.waitForFunction(() => Array.from(document.querySelectorAll('.el-select-dropdown')).every(element => {
                const style = getComputedStyle(element);
                const rect = element.getBoundingClientRect();
                return style.display === 'none' || style.visibility === 'hidden' || rect.width === 0 || rect.height === 0;
              }));
              const firstProxyCheckbox = page.locator('.agent-source-proxy-assignment .el-checkbox').first();
              await firstProxyCheckbox.click();
              const previewRequest = page.waitForRequest(request =>
                request.method() === 'POST' && request.url().includes('/source-routing/preview'));
              await page.getByRole('button', { name: '预览分配结果' }).click();
              await previewRequest;
              // Let Vue flush the busy-state props after the request is observed.
              await page.waitForTimeout(50);
              const busyEditors = await page.evaluate(() => {
                const disabled = element => element.disabled === true ||
                  element.getAttribute('aria-disabled') === 'true' ||
                  element.classList.contains('is-disabled') ||
                  Boolean(element.querySelector('[disabled], [aria-disabled="true"], .is-disabled'));
                return {
                  bulkSelects: Array.from(document.querySelectorAll('.agent-source-bulk-toolbar .el-select')).map(disabled),
                  proxyChecks: Array.from(document.querySelectorAll('.agent-source-proxy-assignment .el-checkbox')).map(disabled),
                  proxySelects: Array.from(document.querySelectorAll('.agent-source-proxy-assignment .el-select')).map(disabled),
                  diagnostics: Array.from(document.querySelectorAll('.agent-source-bulk-toolbar .el-select, .agent-source-proxy-assignment .el-checkbox, .agent-source-proxy-assignment .el-select'))
                    .map(element => ({ tag: element.tagName, className: String(element.className), ariaDisabled: element.getAttribute('aria-disabled'),
                      inner: element.querySelector('[aria-disabled], [disabled]')?.outerHTML?.slice(0, 240) || '' }))
                };
              });
              assert.ok(busyEditors.bulkSelects.length >= 2 && busyEditors.bulkSelects.every(Boolean),
                viewport.name + '/' + theme + ': bulk selectors must be disabled while preview is pending: ' + JSON.stringify(busyEditors));
              assert.ok(busyEditors.proxyChecks.length >= 2 && busyEditors.proxyChecks.every(Boolean),
                viewport.name + '/' + theme + ': proxy checkboxes must be disabled while preview is pending');
              assert.ok(busyEditors.proxySelects.length >= 2 && busyEditors.proxySelects.every(Boolean),
                viewport.name + '/' + theme + ': per-proxy selectors must be disabled while preview is pending');
              await page.getByText('分配预览', { exact: true }).waitFor({ state: 'visible' });
              if (viewport.width <= 760) {
                assert.equal(bulkLayout.display, 'grid', viewport.name + '/' + theme + ': bulk proxy toolbar must use the mobile grid layout');
                assert.equal(bulkLayout.columns, 1, viewport.name + '/' + theme + ': bulk proxy controls must stack on mobile');
              } else {
                assert.equal(bulkLayout.display, 'grid', viewport.name + '/' + theme + ': desktop bulk proxy toolbar must use grid layout');
                assert.equal(bulkLayout.columns, 2, viewport.name + '/' + theme + ': desktop bulk proxy controls must use a two-column grid with full-width action');
              }
              const proxyModeSelect = page.locator('.agent-proxy-mode-panel .el-select');
              if (await proxyModeSelect.count()) {
                await proxyModeSelect.click();
                const optionItems = page.locator('.agent-proxy-mode-popper:visible .el-select-dropdown__item');
                await optionItems.first().waitFor({ state: 'visible' });
                const expectedOptionMinHeight = viewport.width <= 600 ? 42 : 38;
                await page.waitForFunction(expectedHeight => {
                  return [...document.querySelectorAll('.agent-proxy-mode-popper')].some(popper => {
                    const popperStyle = getComputedStyle(popper);
                    const popperRect = popper.getBoundingClientRect();
                    const items = [...popper.querySelectorAll('.el-select-dropdown__item')];
                    if (popperStyle.display === 'none'
                      || popperStyle.visibility === 'hidden'
                      || Number(popperStyle.opacity) < 0.999
                      || popperRect.width <= 0
                      || items.length !== 5) return false;
                    return items.every(item => {
                      const style = getComputedStyle(item);
                      const rect = item.getBoundingClientRect();
                      const minHeight = Number.parseFloat(style.minHeight);
                      const computedHeight = Number.parseFloat(style.height);
                      return style.display !== 'none'
                        && style.visibility !== 'hidden'
                        && rect.width > 0
                        && Number.isFinite(minHeight)
                        && minHeight >= expectedHeight
                        && Number.isFinite(computedHeight)
                        && computedHeight >= expectedHeight
                        && Math.abs(rect.height - computedHeight) <= 0.1;
                    });
                  });
                }, expectedOptionMinHeight);
                const optionDetails = await optionItems.evaluateAll(items => items.map(item => ({
                  innerText: item.innerText || '',
                  textContent: item.textContent || '',
                  dataValue: item.getAttribute('data-value') || '',
                  ariaLabel: item.getAttribute('aria-label') || '',
                  parentTag: item.parentElement?.tagName || '',
                  parentId: item.parentElement?.id || '',
                  html: item.outerHTML.slice(0, 500)
                })));
                const optionStructure = await optionItems.evaluateAll(items => ({
                  count: items.length,
                  sameParent: items.length === 5 && items.every(item => item.parentElement === items[0].parentElement),
                  parentTag: items[0]?.parentElement?.tagName || ''
                }));
                assert.deepEqual(optionStructure, { count: 5, sameParent: true, parentTag: 'UL' },
                  viewport.name + '/' + theme + ': five proxy mode options must be sibling list items; actual=' + JSON.stringify(optionDetails));
                const normalizeOptionText = value => String(value || '').normalize('NFKC').replace(/\s+/g, '');
                const optionLabels = optionDetails.map(item => normalizeOptionText(item.innerText || item.textContent));
                assert.equal(optionLabels.length, 5,
                  viewport.name + '/' + theme + ': all five device proxy modes must be rendered in the dropdown; actual=' + JSON.stringify(optionDetails));
                const expectedLabels = ['规则模式', '分流模式', '全局模式', '回国模式', '游戏模式'];
                assert.ok(expectedLabels.every(label => optionLabels.some(actual => actual.includes(label))),
                  viewport.name + '/' + theme + ': device proxy mode dropdown labels are incomplete; actual=' + JSON.stringify(optionDetails));
                const optionGeometry = await optionItems.evaluateAll(items => items.map(item => {
                  const rect = item.getBoundingClientRect();
                  const style = getComputedStyle(item);
                  return {
                    height: rect.height,
                    minHeight: style.minHeight,
                    computedHeight: style.height,
                    paddingTop: style.paddingTop,
                    paddingBottom: style.paddingBottom,
                    display: style.display,
                    visibility: style.visibility,
                    width: rect.width,
                    visible: rect.width > 0 && rect.height > 0 && style.visibility !== 'hidden' && style.display !== 'none'
                  };
                }));
                assert.ok(optionGeometry.every(item => {
                  const minHeight = Number.parseFloat(item.minHeight);
                  const computedHeight = Number.parseFloat(item.computedHeight);
                  return item.visible
                    && Number.isFinite(minHeight)
                    && minHeight >= expectedOptionMinHeight
                    && Number.isFinite(computedHeight)
                    && computedHeight >= expectedOptionMinHeight
                    && Math.abs(item.height - computedHeight) <= 0.1;
                }), viewport.name + '/' + theme + ': device proxy mode options must meet the CSS minimum row height after the transition; actual=' + JSON.stringify(optionGeometry));
                await page.keyboard.press('Escape');
              }
              const detailActions = await page.locator('.agent-detail-actions').evaluate(root => {
                const style = getComputedStyle(root);
                return {
                  display: style.display,
                  columns: style.gridTemplateColumns,
                  buttons: Array.from(root.querySelectorAll(':scope > .el-button')).map(button => {
                    const box = button.getBoundingClientRect();
                    return { width: box.width, height: box.height, text: button.innerText.trim() };
                  })
                };
              });
              assert.ok(detailActions.buttons.length >= 5,
                viewport.name + '/' + theme + ': fixture Agent detail must render real device action buttons');
              if (viewport.width <= 600) {
                assert.equal(detailActions.display, 'grid',
                  viewport.name + '/' + theme + ': mobile device actions must use grid alignment');
                const expectedColumns = viewport.width <= 380 ? 1 : 2;
                assert.equal(detailActions.columns.split(' ').length, expectedColumns,
                  viewport.name + '/' + theme + ': device action column count must match the mobile breakpoint');
                const widths = detailActions.buttons.map(button => button.width);
                assert.ok(widths.every(width => width > 0 && Math.abs(width - widths[0]) <= 1),
                  viewport.name + '/' + theme + ': device action buttons must have equal widths');
                assert.ok(detailActions.buttons.every(button => button.height >= 42),
                  viewport.name + '/' + theme + ': device action buttons must have at least 42px touch height');
              } else {
                assert.equal(detailActions.display, 'flex',
                  viewport.name + '/' + theme + ': desktop/tablet device actions must retain horizontal flex layout');
              }
            }

            if (item.key === 'dashboard') {
              const contrast = await page.evaluate(() => {
                const root = getComputedStyle(document.documentElement);
                const parse = value => {
                  const probe = document.createElement('span');
                  probe.style.color = value;
                  document.body.append(probe);
                  const computed = getComputedStyle(probe).color;
                  probe.remove();
                  const match = computed.match(/[\d.]+/g) || [];
                  return match.slice(0, 3).map(Number).map(channel => {
                    const normalized = channel / 255;
                    return normalized <= 0.04045 ? normalized / 12.92 : Math.pow((normalized + 0.055) / 1.055, 2.4);
                  });
                };
                const luminance = value => {
                  const [r, g, b] = parse(value);
                  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
                };
                const ratio = (a, b) => {
                  const x = luminance(a), y = luminance(b);
                  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
                };
                const sub = root.getPropertyValue('--theme-sub').trim();
                const subProbe = document.createElement('span');
                subProbe.style.color = sub;
                document.body.append(subProbe);
                const subComputed = getComputedStyle(subProbe).color;
                subProbe.remove();
                const background = root.getPropertyValue('--theme-bg').trim();
                const surface = root.getPropertyValue('--theme-surface').trim();
                const muted = root.getPropertyValue('--theme-muted').trim();
                const legacyGraySelectors = [
                  '.dashboard-metric-heading',
                  '.card-title small',
                  '.remote-mihomo-table th',
                  '.remote-node-card-name small',
                  '.remote-node-metrics small',
                  '.remote-node-updated',
                  '.docker-mobile-name small',
                  '.docker-mobile-field span',
                  '.stat-total'
                ];
                const legacyGray = legacyGraySelectors.map(selector => {
                  const probe = document.createElement('span');
                  probe.className = selector === '.stat-total' ? 'stat-total' : '';
                  if (selector.includes(' ')) {
                    const [parentClass, childTag] = selector.slice(1).split(' ');
                    const parent = document.createElement('div');
                    parent.className = parentClass;
                    const child = document.createElement(childTag);
                    parent.append(child);
                    probe.remove();
                    document.body.append(parent);
                    const color = getComputedStyle(child).color;
                    parent.remove();
                    return {selector, color};
                  }
                  probe.className = selector.slice(1);
                  document.body.append(probe);
                  const color = getComputedStyle(probe).color;
                  probe.remove();
                  return {selector, color};
                });
                return {
                  background: ratio(sub, background),
                  surface: ratio(sub, surface),
                  muted: ratio(sub, muted),
                  sub: subComputed,
                  legacyGray
                };
              });
              assert.ok(contrast.background >= 4.5,
                viewport.name + '/' + theme + ': secondary text must reach WCAG AA 4.5:1 on theme backgrounds; got ' + contrast.background.toFixed(2));
              assert.ok(contrast.surface >= 4.5,
                viewport.name + '/' + theme + ': secondary text must reach WCAG AA 4.5:1 on theme surfaces; got ' + contrast.surface.toFixed(2));
              assert.ok(contrast.muted >= 4.5,
                viewport.name + '/' + theme + ': secondary text must reach WCAG AA 4.5:1 on muted surfaces; got ' + contrast.muted.toFixed(2));
              if (theme === 'dark') {
                for (const item of contrast.legacyGray) {
                  assert.equal(item.color, contrast.sub,
                    viewport.name + '/' + theme + ': legacy gray text ' + item.selector + ' must use the accessible semantic secondary token; got ' + item.color);
                }
              }
            }
            assert.equal(state.theme, theme, viewport.name + '/' + theme + '/' + item.key + ': theme mismatch');
            assert.equal(state.pageTitle, item.title, viewport.name + '/' + theme + '/' + item.key + ': page title mismatch');
            assert.equal(state.adminMenuLabel, '管理员菜单', viewport.name + '/' + theme + '/' + item.key + ': administrator menu must remain accessible');
            assert.equal(state.adminAvatarWidth, viewport.width <= 760 ? '32px' : '36px',
              viewport.name + '/' + theme + '/' + item.key + ': administrator avatar must use the correct desktop/mobile dimensions');
            assert.deepEqual(state.duplicateIds, [], viewport.name + '/' + theme + '/' + item.key + ': duplicate DOM ids');
            assert.ok(state.themeBackground && state.themeSurface, viewport.name + '/' + theme + '/' + item.key + ': theme design tokens did not resolve');
            assert.ok(state.documentWidth <= state.viewportWidth,
              viewport.name + '/' + theme + '/' + item.key + ': document horizontal overflow ' + state.documentWidth + ' > ' + state.viewportWidth);
            assert.ok(state.bodyWidth <= state.viewportWidth,
              viewport.name + '/' + theme + '/' + item.key + ': body horizontal overflow ' + state.bodyWidth + ' > ' + state.viewportWidth);
            assert.ok(state.stylesheets.some(url => url.endsWith('/app.css')), 'app.css did not load');
            assert.ok(state.stylesheets.some(url => url.endsWith('/admin-theme.css')), 'admin-theme.css did not load');
            if (item.key === 'config') {
              const configLayout = await page.locator('.config-node-selector').evaluate(element => {
                const toolbar = document.querySelector('.node-config-toolbar');
                const actions = document.querySelector('.node-config-actions');
                const actionButton = actions?.querySelector('.el-button');
                return {
                  selectorDisplay: getComputedStyle(element).display,
                  toolbarAlignItems: getComputedStyle(toolbar).alignItems,
                  toolbarButtonFlexBasis: getComputedStyle(toolbar.querySelector('.el-button')).flexBasis,
                  toolbarButtonMinHeight: getComputedStyle(toolbar.querySelector('.el-button')).minHeight,
                  actionsDisplay: getComputedStyle(actions).display,
                  actionButtonWidth: actionButton.getBoundingClientRect().width,
                  actionsContentWidth: actions.clientWidth
                    - parseFloat(getComputedStyle(actions).paddingLeft)
                    - parseFloat(getComputedStyle(actions).paddingRight),
                  actionButtonMinHeight: getComputedStyle(actionButton).minHeight
                };
              });
              if (viewport.width <= 600) {
                assert.equal(configLayout.selectorDisplay, 'grid', viewport.name + '/' + theme + ': node selector must stack on mobile');
                assert.equal(configLayout.toolbarAlignItems, 'stretch', viewport.name + '/' + theme + ': mobile node toolbar must stretch controls');
                assert.equal(configLayout.toolbarButtonFlexBasis, '100%', viewport.name + '/' + theme + ': mobile node toolbar buttons must occupy their own row');
                assert.ok(parseFloat(configLayout.toolbarButtonMinHeight) >= 40, viewport.name + '/' + theme + ': mobile node toolbar buttons need at least 40px minimum height');
                assert.equal(configLayout.actionsDisplay, 'grid', viewport.name + '/' + theme + ': node config actions must stack on mobile');
                assert.equal(configLayout.actionButtonMinHeight, '42px', viewport.name + '/' + theme + ': mobile node config actions need 42px touch height');
                assert.ok(Math.abs(configLayout.actionButtonWidth - configLayout.actionsContentWidth) <= 1,
                  viewport.name + '/' + theme + ': mobile node config actions must fill available width');
              } else {
                assert.equal(configLayout.selectorDisplay, 'flex', viewport.name + '/' + theme + ': desktop/tablet node selector must retain flex layout');
                assert.equal(configLayout.toolbarAlignItems, 'center', viewport.name + '/' + theme + ': desktop/tablet node toolbar must vertically center controls');
                assert.notEqual(configLayout.toolbarButtonFlexBasis, '100%', viewport.name + '/' + theme + ': desktop/tablet node toolbar buttons must not be forced into full rows');
                assert.equal(configLayout.actionsDisplay, 'flex', viewport.name + '/' + theme + ': desktop/tablet node config actions must retain horizontal flex layout');
                assert.ok(configLayout.actionButtonWidth < configLayout.actionsContentWidth - 1,
                  viewport.name + '/' + theme + ': desktop/tablet node config action buttons must not stretch to full row');
              }
            }



            const navigationLayout = await page.locator('.aside .el-menu').evaluate(element => {
              const style = getComputedStyle(element);
              const rect = element.getBoundingClientRect();
              return {
                display: style.display,
                flexDirection: style.flexDirection,
                flexWrap: style.flexWrap,
                overflowX: style.overflowX,
                scrollbarWidth: style.scrollbarWidth,
                width: rect.width,
                right: rect.right
              };
            });
            if (viewport.width <= 760) {
              assert.equal(navigationLayout.display, 'flex',
                viewport.name + '/' + theme + ': mobile navigation must remain a flex row');
              assert.equal(navigationLayout.flexDirection, 'row',
                viewport.name + '/' + theme + ': mobile navigation must remain horizontally arranged');
              assert.equal(navigationLayout.flexWrap, 'nowrap',
                viewport.name + '/' + theme + ': mobile navigation items must stay in one scrollable row');
              assert.equal(navigationLayout.overflowX, 'auto',
                viewport.name + '/' + theme + ': mobile navigation must scroll horizontally');
              assert.equal(navigationLayout.scrollbarWidth, 'thin',
                viewport.name + '/' + theme + ': mobile navigation must retain its compact scrollbar');
              assert.ok(navigationLayout.right <= viewport.width + 1,
                viewport.name + '/' + theme + ': mobile navigation must not extend beyond the viewport');
            } else {
              assert.notEqual(navigationLayout.overflowX, 'auto',
                viewport.name + '/' + theme + ': desktop/tablet navigation must not inherit mobile horizontal scrolling');
            }

            if (item.key === 'dashboard') {
              const dashboardShell = await page.evaluate(() => {
                const topbar = document.querySelector('.top-bar');
                const logo = document.querySelector('.logo');
                const metric = document.querySelector('.stat-card');
                const panel = document.querySelector('.card-panel');
                const value = document.querySelector('.stat-value');
                const topbarStyle = getComputedStyle(topbar);
                const logoStyle = getComputedStyle(logo);
                const metricStyle = getComputedStyle(metric);
                const panelStyle = getComputedStyle(panel);
                return {
                  panelPaddingTop: panelStyle.paddingTop,
                  panelPaddingLeft: panelStyle.paddingLeft,
                  topbarMinHeight: topbarStyle.minHeight,
                  topbarMarginBottom: topbarStyle.marginBottom,
                  logoPaddingTop: logoStyle.paddingTop,
                  logoPaddingLeft: logoStyle.paddingLeft,
                  logoPaddingBottom: logoStyle.paddingBottom,
                  metricPaddingTop: metricStyle.paddingTop,
                  metricPaddingLeft: metricStyle.paddingLeft,
                  metricValueFontSize: parseFloat(getComputedStyle(value).fontSize)
                };
              });
              if (viewport.width <= 760) {
                assert.equal(dashboardShell.panelPaddingTop, '15px',
                  viewport.name + '/' + theme + ': mobile content panels must retain 15px padding');
                assert.equal(dashboardShell.panelPaddingLeft, '15px',
                  viewport.name + '/' + theme + ': mobile content panels must retain 15px horizontal padding');
                assert.equal(dashboardShell.topbarMinHeight, '56px',
                  viewport.name + '/' + theme + ': mobile dashboard top bar must retain 56px minimum height');
                assert.equal(dashboardShell.topbarMarginBottom, '16px',
                  viewport.name + '/' + theme + ': mobile dashboard top bar spacing must remain 16px');
                assert.deepEqual(
                  [dashboardShell.logoPaddingTop, dashboardShell.logoPaddingLeft, dashboardShell.logoPaddingBottom],
                  ['13px', '16px', '10px'],
                  viewport.name + '/' + theme + ': mobile logo spacing must use its authoritative padding');
                assert.equal(dashboardShell.metricPaddingTop, '14px',
                  viewport.name + '/' + theme + ': mobile dashboard cards must retain 14px vertical padding');
                assert.equal(dashboardShell.metricPaddingLeft, '13px',
                  viewport.name + '/' + theme + ': mobile dashboard cards must retain 13px horizontal padding');
                assert.ok(dashboardShell.metricValueFontSize >= 19 && dashboardShell.metricValueFontSize <= 24,
                  viewport.name + '/' + theme + ': mobile dashboard metric values must stay within the responsive font range');
              } else {
                assert.equal(dashboardShell.panelPaddingTop, '21px',
                  viewport.name + '/' + theme + ': desktop/tablet content panels must retain 21px padding');
                assert.equal(dashboardShell.panelPaddingLeft, '21px',
                  viewport.name + '/' + theme + ': desktop/tablet content panels must retain 21px horizontal padding');
                assert.equal(dashboardShell.topbarMinHeight, '64px',
                  viewport.name + '/' + theme + ': desktop/tablet dashboard top bar must retain 64px minimum height');
                assert.equal(dashboardShell.logoPaddingTop, '28px',
                  viewport.name + '/' + theme + ': desktop/tablet logo must retain its top spacing');
                assert.equal(dashboardShell.metricPaddingTop, '22px',
                  viewport.name + '/' + theme + ': desktop/tablet dashboard cards must retain 22px padding');
                assert.equal(dashboardShell.metricPaddingLeft, '22px',
                  viewport.name + '/' + theme + ': desktop/tablet dashboard cards must retain 22px horizontal padding');
                assert.ok(dashboardShell.metricValueFontSize >= 23 && dashboardShell.metricValueFontSize <= 30,
                  viewport.name + '/' + theme + ': desktop/tablet dashboard metric values must stay within the responsive font range');
              }
            }


            if (item.key === 'proxies') {
              const bulkControlsLayout = await page.evaluate(() => {
                const root = document.createElement('div');
                root.className = 'docker-controls proxy-bulk-controls';
                const hint = document.createElement('span');
                hint.className = 'section-hint';
                hint.textContent = '已选择 2 个代理';
                const select = document.createElement('div');
                select.className = 'el-select proxy-bulk-agent-select';
                select.textContent = '选择 Agent';
                const assign = document.createElement('button');
                assign.className = 'el-button';
                assign.textContent = '批量关联';
                const clear = document.createElement('button');
                clear.className = 'el-button';
                clear.textContent = '清除选择';
                root.append(hint, select, assign, clear);
                document.body.append(root);
                const style = getComputedStyle(root);
                const contentWidth = root.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
                const result = {
                  display: style.display,
                  direction: style.flexDirection,
                  flexWrap: style.flexWrap,
                  minWidth: style.minWidth,
                  hintWidth: hint.getBoundingClientRect().width,
                  selectWidth: select.getBoundingClientRect().width,
                  selectMinWidth: getComputedStyle(select).minWidth,
                  assignWidth: assign.getBoundingClientRect().width,
                  clearWidth: clear.getBoundingClientRect().width,
                  contentWidth
                };
                root.remove();
                return result;
              });
              if (viewport.width <= 600) {
                assert.equal(bulkControlsLayout.display, 'grid', viewport.name + '/' + theme + ': mobile proxy bulk controls must use the aligned grid');
                assert.equal(bulkControlsLayout.selectMinWidth, '0px', viewport.name + '/' + theme + ': mobile bulk Agent selector must release desktop minimum width');
                const expectedButtonWidth = viewport.width <= 380
                  ? bulkControlsLayout.contentWidth
                  : (bulkControlsLayout.contentWidth - 8) / 2;
                for (const [label, width] of [['hint', bulkControlsLayout.hintWidth], ['selector', bulkControlsLayout.selectWidth]]) {
                  assert.ok(width > 0 && Math.abs(width - bulkControlsLayout.contentWidth) <= 1,
                    viewport.name + '/' + theme + ': mobile proxy bulk ' + label + ' must span the full row');
                }
                for (const [label, width] of [['assign', bulkControlsLayout.assignWidth], ['clear', bulkControlsLayout.clearWidth]]) {
                  assert.ok(width > 0 && Math.abs(width - expectedButtonWidth) <= 1,
                    viewport.name + '/' + theme + ': mobile proxy bulk ' + label + ' must align to the ' + (viewport.width <= 380 ? 'single-column' : 'two-column') + ' grid');
                }
              } else {
                assert.equal(bulkControlsLayout.display, 'flex', viewport.name + '/' + theme + ': desktop proxy bulk controls must remain horizontal flex');
                assert.notEqual(bulkControlsLayout.direction, 'column', viewport.name + '/' + theme + ': desktop proxy bulk controls must not inherit mobile stacking');
                assert.equal(bulkControlsLayout.selectMinWidth, '260px', viewport.name + '/' + theme + ': desktop Agent selector must retain readable minimum width');
                assert.ok(bulkControlsLayout.selectWidth >= 260,
                  viewport.name + '/' + theme + ': desktop Agent selector must remain readable');
              }

              const proxyFilterLayout = await page.locator('.proxy-filter-bar').evaluate(root => {
                const style = getComputedStyle(root);
                const fields = Array.from(root.querySelectorAll('.proxy-filter-field'));
                return {
                  display: style.display,
                  columns: style.gridTemplateColumns,
                  fieldCount: fields.length,
                  fieldWidths: fields.map(field => field.getBoundingClientRect().width),
                  summaryWidth: root.querySelector('.proxy-filter-summary')?.getBoundingClientRect().width || 0,
                  width: root.getBoundingClientRect().width
                };
              });
              assert.equal(proxyFilterLayout.display, 'grid',
                viewport.name + '/' + theme + ': proxy filters must use the responsive grid layout');
              assert.equal(proxyFilterLayout.fieldCount, 2,
                viewport.name + '/' + theme + ': both device and server filters must remain visible');
              assert.ok(proxyFilterLayout.fieldWidths.every(width => width > 0),
                viewport.name + '/' + theme + ': both proxy selector columns must have measurable width');
              if (viewport.width <= 760) {
                assert.equal(proxyFilterLayout.columns.split(' ').length, 1,
                  viewport.name + '/' + theme + ': mobile proxy selectors must stack in one column');
              } else {
                assert.equal(proxyFilterLayout.columns.split(' ').length, 3,
                  viewport.name + '/' + theme + ': desktop/tablet proxy selectors and summary must use three columns');
                assert.ok(proxyFilterLayout.summaryWidth > 0,
                  viewport.name + '/' + theme + ': desktop proxy filter summary must remain visible');
              }

              if (viewport.width <= 600) {
                await page.locator('.proxy-mobile-card .el-checkbox').first().click();
                const liveBulk = page.locator('.proxy-bulk-controls');
                await liveBulk.waitFor({ state: 'visible', timeout: 3000 });
                const liveGeometry = await liveBulk.evaluate(root => {
                  const rect = element => {
                    const box = element.getBoundingClientRect();
                    return { width: box.width, height: box.height };
                  };
                  const buttons = Array.from(root.querySelectorAll(':scope > .el-button')).map(rect);
                  return {
                    hint: rect(root.querySelector(':scope > .section-hint')),
                    selector: rect(root.querySelector(':scope > .el-select')),
                    buttons,
                    contentWidth: root.clientWidth - parseFloat(getComputedStyle(root).paddingLeft) - parseFloat(getComputedStyle(root).paddingRight)
                  };
                });
                assert.equal(liveGeometry.buttons.length, 3,
                  viewport.name + '/' + theme + ': real selected-proxy bulk actions must render all three buttons');
                assert.ok(Math.abs(liveGeometry.hint.width - liveGeometry.contentWidth) <= 1,
                  viewport.name + '/' + theme + ': live bulk selection summary must align to the content edges');
                assert.ok(Math.abs(liveGeometry.selector.width - liveGeometry.contentWidth) <= 1,
                  viewport.name + '/' + theme + ': live bulk Agent selector must align to the content edges');
                const expectedLiveButtonWidth = viewport.width <= 380
                  ? liveGeometry.contentWidth
                  : (liveGeometry.contentWidth - 8) / 2;
                for (const [index, button] of liveGeometry.buttons.entries()) {
                  assert.ok(Math.abs(button.width - expectedLiveButtonWidth) <= 1,
                    viewport.name + '/' + theme + ': live bulk action ' + index + ' has inconsistent width');
                  assert.ok(button.height >= 42,
                    viewport.name + '/' + theme + ': live bulk action ' + index + ' must have at least 42px touch height');
                }
              }

              const proxyCardLayout = await page.evaluate(() => {
                const card = document.createElement('div');
                card.className = 'proxy-mobile-card';
                const row = document.createElement('div');
                row.className = 'proxy-mobile-row';
                const label = document.createElement('span');
                label.className = 'proxy-mobile-label';
                const value = document.createElement('span');
                value.className = 'proxy-mobile-value';
                row.append(label, value);
                card.append(row);
                document.body.append(card);
                const cardStyle = getComputedStyle(card);
                const rowStyle = getComputedStyle(row);
                const labelStyle = getComputedStyle(label);
                const valueStyle = getComputedStyle(value);
                const result = {
                  cardDisplay: cardStyle.display,
                  cardPadding: cardStyle.padding,
                  rowDisplay: rowStyle.display,
                  rowGap: rowStyle.columnGap,
                  rowMarginBottom: rowStyle.marginBottom,
                  rowPaddingTop: rowStyle.paddingTop,
                  labelFontSize: labelStyle.fontSize,
                  valueFontSize: valueStyle.fontSize,
                  valueMinWidth: valueStyle.minWidth
                };
                card.remove();
                return result;
              });
              if (viewport.width <= 760) {
                assert.equal(proxyCardLayout.cardDisplay, 'block',
                  viewport.name + '/' + theme + ': mobile proxy cards must be visible');
                assert.equal(proxyCardLayout.cardPadding, '14px',
                  viewport.name + '/' + theme + ': mobile proxy cards must use theme-owned 14px padding');
                assert.equal(proxyCardLayout.rowDisplay, 'grid',
                  viewport.name + '/' + theme + ': mobile proxy rows must use the theme grid layout');
                assert.equal(proxyCardLayout.rowGap, '12px',
                  viewport.name + '/' + theme + ': mobile proxy row columns must retain 12px spacing');
                assert.equal(proxyCardLayout.rowMarginBottom, '0px',
                  viewport.name + '/' + theme + ': mobile proxy rows must not retain obsolete flex-row margins');
                assert.equal(proxyCardLayout.rowPaddingTop, '7px',
                  viewport.name + '/' + theme + ': mobile proxy rows must retain compact vertical padding');
                assert.equal(proxyCardLayout.labelFontSize, '12px',
                  viewport.name + '/' + theme + ': mobile proxy labels must retain 12px typography');
                assert.equal(proxyCardLayout.valueFontSize, '13px',
                  viewport.name + '/' + theme + ': mobile proxy values must retain 13px typography');
                assert.equal(proxyCardLayout.valueMinWidth, '0px',
                  viewport.name + '/' + theme + ': mobile proxy values must shrink without horizontal overflow');
              } else {
                assert.equal(proxyCardLayout.cardDisplay, 'none',
                  viewport.name + '/' + theme + ': desktop/tablet must keep mobile proxy cards hidden');
              }
            }


            if (item.key === 'config') {
              const configLayout = await page.evaluate(() => {
                const selector = document.createElement('div');
                selector.className = 'config-node-selector';
                const select = document.createElement('div');
                select.className = 'config-node-select';
                selector.append(select);
                const toolbar = document.createElement('div');
                toolbar.className = 'node-config-toolbar';
                const refresh = document.createElement('button');
                refresh.className = 'el-button';
                refresh.textContent = '刷新配置';
                toolbar.append(refresh);
                const actions = document.createElement('div');
                actions.className = 'node-config-actions';
                const save = document.createElement('button');
                save.className = 'el-button node-config-action-button';
                save.textContent = '保存配置';
                actions.append(save);
                document.body.append(selector, toolbar, actions);
                const result = {
                  selectorDisplay: getComputedStyle(selector).display,
                  selectorContentWidth: selector.clientWidth - parseFloat(getComputedStyle(selector).paddingLeft) - parseFloat(getComputedStyle(selector).paddingRight),
                  selectWidth: select.getBoundingClientRect().width,
                  selectMinWidth: getComputedStyle(select).minWidth,
                  toolbarDisplay: getComputedStyle(toolbar).display,
                  refreshWidth: refresh.getBoundingClientRect().width,
                  actionsDisplay: getComputedStyle(actions).display,
                  actionWidth: save.getBoundingClientRect().width,
                  actionMinHeight: getComputedStyle(save).minHeight
                };
                selector.remove();
                toolbar.remove();
                actions.remove();
                return result;
              });
              if (viewport.width <= 600) {
                assert.equal(configLayout.selectorDisplay, 'grid',
                  viewport.name + '/' + theme + ': configuration target selector must become a single-column grid on mobile');
                assert.ok(configLayout.selectorContentWidth > 0 && configLayout.selectWidth > 0,
                  viewport.name + '/' + theme + ': mobile configuration selector must have measurable width');
                assert.ok(Math.abs(configLayout.selectorContentWidth - configLayout.selectWidth) <= 1,
                  viewport.name + '/' + theme + ': mobile configuration target select must fill its container');
                assert.equal(configLayout.selectMinWidth, '0px',
                  viewport.name + '/' + theme + ': mobile configuration target select must release desktop minimum width');
                assert.ok(configLayout.refreshWidth > 0,
                  viewport.name + '/' + theme + ': mobile configuration toolbar action must remain visible');
                assert.equal(configLayout.actionsDisplay, 'grid',
                  viewport.name + '/' + theme + ': mobile configuration actions must stack vertically');
                assert.ok(configLayout.actionWidth > 0,
                  viewport.name + '/' + theme + ': mobile configuration action must remain visible');
              } else {
                assert.equal(configLayout.selectorDisplay, 'flex',
                  viewport.name + '/' + theme + ': desktop/tablet configuration target selector must retain horizontal layout');
                assert.equal(configLayout.selectMinWidth, '240px',
                  viewport.name + '/' + theme + ': desktop/tablet configuration target select must retain readable minimum width');
                assert.equal(configLayout.toolbarDisplay, 'flex',
                  viewport.name + '/' + theme + ': desktop/tablet configuration toolbar must retain horizontal layout');
                assert.equal(configLayout.actionsDisplay, 'flex',
                  viewport.name + '/' + theme + ': desktop/tablet configuration actions must retain horizontal layout');
              }
            }

            if (item.key === 'instances') {
              const deviceLayout = await page.evaluate(() => {
                const root = document.createElement('section');
                root.className = 'agent-workspace';
                const toolbar = document.createElement('div');
                toolbar.className = 'agent-workspace-toolbar';
                const heading = document.createElement('div');
                heading.className = 'agent-workspace-heading';
                heading.innerHTML = '<div><h2>Agent 设备管理</h2><p>设备授权、连接和配置状态</p></div><button class="el-button">刷新设备</button>';
                const filters = document.createElement('div');
                filters.className = 'agent-workspace-filters';
                filters.innerHTML = '<input class="el-input"><select class="el-select"><option>全部状态</option></select><span class="agent-workspace-count">共 2 台</span>';
                toolbar.append(heading, filters);
                const grid = document.createElement('div');
                grid.className = 'agent-workspace-grid';
                const list = document.createElement('section');
                list.className = 'agent-list-panel';
                const tableWrap = document.createElement('div');
                tableWrap.className = 'agent-device-table-wrap';
                const table = document.createElement('table');
                table.className = 'agent-device-table';
                table.innerHTML = '<thead><tr><th>设备名称</th><th>机器码</th><th>授权状态</th><th>连接状态</th><th>配置状态</th></tr></thead><tbody><tr><td>设备</td><td>1234567890123456</td><td>已授权</td><td>在线</td><td>已同步</td></tr></tbody>';
                tableWrap.append(table);
                list.append(tableWrap);
                const detail = document.createElement('section');
                detail.className = 'agent-detail-panel';
                const sections = document.createElement('div');
                sections.className = 'agent-detail-sections';
                sections.innerHTML = '<section class="agent-detail-block"><h4>设备信息</h4></section><section class="agent-detail-block"><h4>授权详情</h4></section>';
                const actions = document.createElement('div');
                actions.className = 'agent-detail-actions';
                actions.innerHTML = '<button class="el-button">关联代理</button><button class="el-button">打开独立配置</button><button class="el-button">设置设备名称</button><button class="el-button">撤销授权</button>';
                detail.append(sections, actions);
                grid.append(list, detail);
                const history = document.createElement('section');
                history.className = 'agent-history-panel';
                const historyWrap = document.createElement('div');
                historyWrap.className = 'agent-history-table-wrap';
                const historyTable = document.createElement('table');
                historyTable.className = 'agent-history-table';
                historyTable.innerHTML = '<thead><tr><th>时间</th><th>设备</th><th>事件</th><th>结果</th></tr></thead>';
                historyWrap.append(historyTable);
                history.append(historyWrap);
                root.append(toolbar, grid, history);
                document.body.append(root);
                const style = selector => getComputedStyle(root.querySelector(selector));
                const result = {
                  gridColumns: style('.agent-workspace-grid').gridTemplateColumns.trim().split(' ').length,
                  filtersDisplay: style('.agent-workspace-filters').display,
                  detailColumns: style('.agent-detail-sections').gridTemplateColumns.trim().split(' ').length,
                  actionsDisplay: style('.agent-detail-actions').display,
                  tableMinWidth: style('.agent-device-table').minWidth,
                  tableWrapClientWidth: tableWrap.clientWidth,
                  tableWrapScrollWidth: tableWrap.scrollWidth,
                  tableWrapRight: tableWrap.getBoundingClientRect().right,
                  historyMinWidth: style('.agent-history-table').minWidth,
                  historyWrapClientWidth: historyWrap.clientWidth,
                  historyWrapScrollWidth: historyWrap.scrollWidth,
                  historyWrapRight: historyWrap.getBoundingClientRect().right,
                  filterInputWidth: filters.querySelector('input').getBoundingClientRect().width,
                  filterSelectWidth: filters.querySelector('select').getBoundingClientRect().width
                };
                root.remove();
                return result;
              });
              if (viewport.width <= 760) {
                assert.equal(deviceLayout.gridColumns, 1, viewport.name + '/' + theme + ': device list and detail must stack on mobile');
                assert.equal(deviceLayout.filtersDisplay, 'grid', viewport.name + '/' + theme + ': device filters must use a mobile grid');
                assert.equal(deviceLayout.detailColumns, 1, viewport.name + '/' + theme + ': device detail sections must stack on mobile');
                assert.equal(deviceLayout.actionsDisplay, 'grid', viewport.name + '/' + theme + ': device actions must use a mobile grid');
                assert.equal(deviceLayout.tableMinWidth, '660px', viewport.name + '/' + theme + ': mobile device table must preserve readable columns inside its scroll region');
                assert.equal(deviceLayout.historyMinWidth, '560px', viewport.name + '/' + theme + ': mobile history table must preserve readable columns inside its scroll region');
                assert.ok(deviceLayout.tableWrapScrollWidth > deviceLayout.tableWrapClientWidth, viewport.name + '/' + theme + ': device table must scroll inside its bounded wrapper');
                assert.ok(deviceLayout.historyWrapScrollWidth > deviceLayout.historyWrapClientWidth, viewport.name + '/' + theme + ': history table must scroll inside its bounded wrapper');
                assert.ok(deviceLayout.tableWrapRight <= viewport.width + 1 && deviceLayout.historyWrapRight <= viewport.width + 1,
                  viewport.name + '/' + theme + ': mobile table wrappers must remain inside the viewport');
                assert.ok(deviceLayout.filterInputWidth > 0 && deviceLayout.filterSelectWidth > 0,
                  viewport.name + '/' + theme + ': mobile device filters must remain visible');
              } else {
                assert.equal(deviceLayout.gridColumns, viewport.width > 1100 ? 2 : 1,
                  viewport.name + '/' + theme + ': desktop device workspace columns must follow the wide/tablet breakpoint');
                assert.equal(deviceLayout.filtersDisplay, 'flex', viewport.name + '/' + theme + ': desktop/tablet device filters must remain horizontal');
                assert.equal(deviceLayout.detailColumns, 2, viewport.name + '/' + theme + ': desktop/tablet device detail sections must retain two columns');
                assert.equal(deviceLayout.actionsDisplay, 'flex', viewport.name + '/' + theme + ': desktop/tablet device actions must remain a wrapping row');
                assert.notEqual(deviceLayout.tableMinWidth, '660px', viewport.name + '/' + theme + ': desktop device table must not inherit the mobile minimum width');
                assert.notEqual(deviceLayout.historyMinWidth, '560px', viewport.name + '/' + theme + ': desktop history table must not inherit the mobile minimum width');
              }
            }

            if (item.key === 'instances') {
              const sourceRoutingTextColors = await page.evaluate(() => {
                const root = document.createElement('section');
                root.innerHTML = '<div class="agent-source-pool-row"><div><small>来源地址池辅助说明</small></div></div><div class="agent-source-routing-preview"><p>来源地址分流预览说明</p></div>';
                const expected = document.createElement('span');
                expected.style.color = 'var(--theme-sub)';
                root.append(expected);
                document.body.append(root);
                const expectedColor = getComputedStyle(expected).color;
                const poolHintColor = getComputedStyle(root.querySelector('.agent-source-pool-row small')).color;
                const routingHintColor = getComputedStyle(root.querySelector('.agent-source-routing-preview p')).color;
                root.remove();
                return { expectedColor, poolHintColor, routingHintColor };
              });
              assert.equal(sourceRoutingTextColors.poolHintColor, sourceRoutingTextColors.expectedColor,
                viewport.name + '/' + theme + ': source-pool helper text must use the semantic secondary text color');
              assert.equal(sourceRoutingTextColors.routingHintColor, sourceRoutingTextColors.expectedColor,
                viewport.name + '/' + theme + ': source-routing preview text must use the semantic secondary text color');

              const sourcePoolForm = page.locator('.agent-source-pool-create');
              assert.equal(await sourcePoolForm.count(), 1,
                viewport.name + '/' + theme + ': device address-pool creation form must render exactly once');
              const sourcePoolFormLayout = await sourcePoolForm.evaluate(root => {
                const name = root.querySelector('[aria-label="地址池名称"]');
                const cidr = root.querySelector('[aria-label="IPv4 CIDR"]');
                const hint = root.querySelector('.agent-source-pool-create-hint');
                const actions = root.querySelector('.agent-source-pool-create-actions');
                const button = root.querySelector('.agent-source-pool-create-button');
                const rect = element => {
                  const box = element.getBoundingClientRect();
                  return { left: box.left, right: box.right, top: box.top, bottom: box.bottom, width: box.width, height: box.height };
                };
                return { name: rect(name), cidr: rect(cidr), hint: rect(hint), actions: rect(actions), button: rect(button), form: rect(root) };
              });
              for (const [field, rect] of Object.entries(sourcePoolFormLayout)) {
                assert.ok(rect.width > 0 && rect.height > 0,
                  viewport.name + '/' + theme + ': address-pool ' + field + ' must have a visible layout box');
              }
              assert.ok(sourcePoolFormLayout.name.right <= sourcePoolFormLayout.cidr.left + 1
                || sourcePoolFormLayout.name.bottom <= sourcePoolFormLayout.cidr.top + 1,
                viewport.name + '/' + theme + ': address-pool text inputs must not overlap');
              assert.ok(sourcePoolFormLayout.hint.top >= Math.max(sourcePoolFormLayout.name.bottom, sourcePoolFormLayout.cidr.bottom) - 1,
                viewport.name + '/' + theme + ': address-pool helper text must be placed below both inputs');
              assert.ok(sourcePoolFormLayout.button.top >= sourcePoolFormLayout.hint.bottom - 1,
                viewport.name + '/' + theme + ': add-pool button must be placed below helper text');
              assert.ok(sourcePoolFormLayout.button.right <= sourcePoolFormLayout.form.right + 1,
                viewport.name + '/' + theme + ': add-pool button must stay inside the form');
              if (viewport.width <= 760) {
                assert.ok(Math.abs(sourcePoolFormLayout.button.width - sourcePoolFormLayout.form.width) <= 1,
                  viewport.name + '/' + theme + ': mobile add-pool button must fill the form width');
              }
            }

            if (item.key === 'templates') {
              const templateWorkspaceLayout = await page.evaluate(() => {
                const root = document.createElement('section');
                root.className = 'mihomo-template-workspace';
                const summary = document.createElement('div');
                summary.className = 'template-summary-grid';
                summary.innerHTML = '<div><strong>12</strong><span>版本数量</span></div><div><strong>8</strong><span>节点数量</span></div><div><strong>3</strong><span>待发布</span></div>';
                const actions = document.createElement('div');
                actions.className = 'template-action-row';
                actions.innerHTML = '<button class="el-button">校验模板</button><button class="el-button">发布模板</button>';
                const version = document.createElement('article');
                version.className = 'template-version-row';
                const main = document.createElement('div');
                main.className = 'template-version-main';
                main.innerHTML = '<strong>版本 12</strong><small>更新时间与变更说明</small>';
                const versionActions = document.createElement('div');
                versionActions.className = 'template-version-actions';
                versionActions.innerHTML = '<button class="el-button">查看</button><button class="el-button">回滚</button>';
                version.append(main, versionActions);
                root.append(summary, actions, version);
                document.body.append(root);
                const summaryStyle = getComputedStyle(summary);
                const actionStyle = getComputedStyle(actions);
                const versionStyle = getComputedStyle(version);
                const versionActionsStyle = getComputedStyle(versionActions);
                const buttons = Array.from(root.querySelectorAll('.template-action-row .el-button,.template-version-actions .el-button'));
                const result = {
                  summaryColumns: summaryStyle.gridTemplateColumns.trim().split(' ').filter(Boolean).length,
                  summaryGap: summaryStyle.gap,
                  summaryCardPadding: getComputedStyle(summary.firstElementChild).padding,
                  actionDisplay: actionStyle.display,
                  actionColumns: actionStyle.gridTemplateColumns,
                  actionButtonWidths: Array.from(actions.querySelectorAll('.el-button')).map(el => el.getBoundingClientRect().width),
                  actionContentWidth: actions.clientWidth - parseFloat(actionStyle.paddingLeft) - parseFloat(actionStyle.paddingRight),
                  versionDirection: versionStyle.flexDirection,
                  versionActionsDisplay: versionActionsStyle.display,
                  versionActionButtonMinHeight: getComputedStyle(versionActions.querySelector('.el-button')).minHeight,
                  allButtonsVisible: buttons.every(el => el.getBoundingClientRect().width > 0)
                };
                root.remove();
                return result;
              });
              if (viewport.width <= 680) {
                assert.equal(templateWorkspaceLayout.summaryColumns, 3, viewport.name + '/' + theme + ': mobile template summary must retain three compact metric columns');
                assert.equal(templateWorkspaceLayout.summaryGap, '7px', viewport.name + '/' + theme + ': mobile template summary gap must be compact');
                assert.equal(templateWorkspaceLayout.summaryCardPadding, '9px', viewport.name + '/' + theme + ': mobile template summary cards must use compact padding');
                assert.equal(templateWorkspaceLayout.actionDisplay, 'grid', viewport.name + '/' + theme + ': mobile template actions must stack in a single column');
                assert.equal(templateWorkspaceLayout.versionDirection, 'column', viewport.name + '/' + theme + ': mobile template version rows must stack');
                assert.equal(templateWorkspaceLayout.versionActionsDisplay, 'grid', viewport.name + '/' + theme + ': mobile version actions must use a grid');
                assert.ok(parseFloat(templateWorkspaceLayout.versionActionButtonMinHeight) >= 40, viewport.name + '/' + theme + ': mobile version actions must be at least 40px high');
                assert.ok(templateWorkspaceLayout.actionButtonWidths.every(width => width > 0),
                  viewport.name + '/' + theme + ': mobile template action buttons must remain visible');
                assert.ok(templateWorkspaceLayout.actionContentWidth > 0 && templateWorkspaceLayout.actionButtonWidths.every(width => Math.abs(width - templateWorkspaceLayout.actionContentWidth) <= 1),
                  viewport.name + '/' + theme + ': mobile template action buttons must fill their own row');
              } else {
                assert.equal(templateWorkspaceLayout.summaryColumns, 3, viewport.name + '/' + theme + ': desktop template summary must retain three columns');
                assert.equal(templateWorkspaceLayout.actionDisplay, 'flex', viewport.name + '/' + theme + ': desktop template actions must remain horizontal');
                assert.equal(templateWorkspaceLayout.versionDirection, 'row', viewport.name + '/' + theme + ': desktop template version rows must remain horizontal');
                assert.equal(templateWorkspaceLayout.versionActionsDisplay, 'flex', viewport.name + '/' + theme + ': desktop version actions must remain horizontal');
                assert.ok(templateWorkspaceLayout.actionButtonWidths[0] < viewport.width,
                  viewport.name + '/' + theme + ': desktop template actions must not stretch to viewport width');
                assert.ok(templateWorkspaceLayout.actionButtonWidths.every(width => width > 0 && width < templateWorkspaceLayout.actionContentWidth),
                  viewport.name + '/' + theme + ': desktop template actions must retain intrinsic button widths');
              }
              assert.equal(templateWorkspaceLayout.allButtonsVisible, true,
                viewport.name + '/' + theme + ': template actions must remain visible in every viewport');

              const templateNodeLayout = await page.evaluate(() => {
                const row = document.createElement('div');
                row.className = 'template-node-row';
                const select = document.createElement('button');
                select.className = 'template-node-select';
                select.textContent = '测试节点';
                row.append(select);
                document.body.append(row);
                const rowStyle = getComputedStyle(row);
                const selectStyle = getComputedStyle(select);
                const result = {
                  rowDirection: rowStyle.flexDirection,
                  rowGap: rowStyle.gap,
                  selectWidth: selectStyle.width,
                  selectRectWidth: select.getBoundingClientRect().width,
                  rowContentWidth: row.clientWidth - parseFloat(rowStyle.paddingLeft) - parseFloat(rowStyle.paddingRight),
                  selectMinWidth: selectStyle.minWidth,
                  selectDisplay: selectStyle.display,
                  selectTextAlign: selectStyle.textAlign
                };
                row.remove();
                return result;
              });
              if (viewport.width <= 680) {
                assert.equal(templateNodeLayout.rowDirection, 'column',
                  viewport.name + '/' + theme + ': template node cards must stack on mobile');
                assert.ok(templateNodeLayout.rowContentWidth > 0 && templateNodeLayout.selectRectWidth > 0,
                  viewport.name + '/' + theme + ': mobile template selector and card content must have measurable width');
                assert.ok(Math.abs(templateNodeLayout.selectRectWidth - templateNodeLayout.rowContentWidth) <= 1,
                  viewport.name + '/' + theme + ': mobile template node selector must fill the card content width');
                assert.equal(templateNodeLayout.selectMinWidth, '0px',
                  viewport.name + '/' + theme + ': mobile template selector must release the desktop minimum width');
                assert.equal(templateNodeLayout.selectDisplay, 'grid',
                  viewport.name + '/' + theme + ': template node identity must retain its readable grid layout');
              } else {
                assert.equal(templateNodeLayout.rowDirection, 'row',
                  viewport.name + '/' + theme + ': desktop/tablet template node cards must retain horizontal layout');
                assert.equal(templateNodeLayout.selectMinWidth, '220px',
                  viewport.name + '/' + theme + ': desktop/tablet template selector must retain its minimum readable width');
                assert.equal(templateNodeLayout.selectDisplay, 'grid',
                  viewport.name + '/' + theme + ': desktop/tablet template node identity must retain its grid layout');
              }
              assert.equal(templateNodeLayout.selectTextAlign, 'left',
                viewport.name + '/' + theme + ': template node selector text must remain left aligned');
            }

            if (item.key === 'system') {
              const logLayout = await page.locator('.system-log-viewer').evaluate(element => {
                const style = getComputedStyle(element);
                const rect = element.getBoundingClientRect();
                return {
                  maxHeight: parseFloat(style.maxHeight),
                  minHeight: parseFloat(style.minHeight),
                  overflowY: style.overflowY,
                  whiteSpace: style.whiteSpace,
                  overflowWrap: style.overflowWrap,
                  width: rect.width,
                  right: rect.right
                };
              });
              assert.equal(logLayout.overflowY, 'auto', viewport.name + '/' + theme + ': system log viewer must remain independently scrollable');
              assert.equal(logLayout.whiteSpace, 'pre-wrap', viewport.name + '/' + theme + ': system logs must preserve line breaks and wrap long lines');
              assert.equal(logLayout.overflowWrap, 'anywhere', viewport.name + '/' + theme + ': long log tokens must wrap without page overflow');
              assert.ok(logLayout.width > 0 && logLayout.right <= viewport.width + 1,
                viewport.name + '/' + theme + ': system log viewer must remain within the viewport');
              if (viewport.width <= 600) {
                assert.equal(logLayout.minHeight, 160, viewport.name + '/' + theme + ': mobile system log viewer must retain a 160px minimum height');
                assert.ok(logLayout.maxHeight <= viewport.height * 0.46,
                  viewport.name + '/' + theme + ': mobile system log viewer must stay within 45dvh');
              } else {
                assert.equal(logLayout.minHeight, 180, viewport.name + '/' + theme + ': desktop/tablet system log viewer must retain a 180px minimum height');
                assert.ok(logLayout.maxHeight <= viewport.height * 0.56,
                  viewport.name + '/' + theme + ': desktop/tablet system log viewer must stay within 55vh');
              }

              const backupLayout = await page.locator('.backup-actions').evaluate(element => {
                const button = element.querySelector('.el-button');
                const buttonRect = button.getBoundingClientRect();
                const containerStyle = getComputedStyle(element);
                const availableWidth = element.clientWidth
                  - parseFloat(containerStyle.paddingLeft)
                  - parseFloat(containerStyle.paddingRight);
                return {
                  display: containerStyle.display,
                  flexWrap: containerStyle.flexWrap,
                  buttonMinHeight: getComputedStyle(button).minHeight,
                  buttonWidth: buttonRect.width,
                  availableWidth,
                  actionCount: element.querySelectorAll(':scope > .el-button').length
                };
              });
              if (viewport.width <= 600) {
                assert.equal(backupLayout.display, 'grid', viewport.name + '/' + theme + ': backup actions must stack on mobile');
                assert.equal(backupLayout.buttonMinHeight, '42px', viewport.name + '/' + theme + ': mobile backup buttons need a 42px minimum touch height');
                assert.ok(backupLayout.actionCount >= 2, viewport.name + '/' + theme + ': mobile backup actions must keep all controls');
                assert.ok(Math.abs(backupLayout.buttonWidth - backupLayout.availableWidth) <= 1, viewport.name + '/' + theme + ': mobile backup buttons must fill the available row width');
              } else {
                assert.equal(backupLayout.display, 'flex', viewport.name + '/' + theme + ': desktop/tablet backup actions must retain the horizontal layout');
                assert.equal(backupLayout.flexWrap, 'wrap', viewport.name + '/' + theme + ': desktop/tablet backup actions must allow wrapping');
                assert.ok(backupLayout.actionCount >= 2, viewport.name + '/' + theme + ': desktop/tablet backup actions must keep all controls');
                assert.ok(backupLayout.buttonWidth < backupLayout.availableWidth - 1, viewport.name + '/' + theme + ': desktop/tablet backup buttons must retain intrinsic horizontal sizing');
              }
            }

            await page.screenshot({
              path: path.join(artifactDir, viewport.name + '-' + theme + '-' + item.key + '.png'),
              fullPage: true
            });
            checkedPages++;
          }

          assert.ok(restSeen.has('/api/v1/nodes/proxy-modes'),
            viewport.name + '/' + theme + ': device proxy-mode API fixture must be exercised by the instances page');
          assert.ok(restSeen.has('/api/v1/nodes/:code/source-routing'),
            viewport.name + '/' + theme + ': device source-routing API fixture must be exercised by the instances page');
          assert.deepEqual(pageErrors, [], viewport.name + '/' + theme + ': uncaught browser errors: ' + pageErrors.join('; '));
          assert.deepEqual(failedRequests, [], viewport.name + '/' + theme + ': failed browser requests: ' + JSON.stringify(failedRequests));
          checkedCombos++;
        } catch (error) {
          const diagnostic = { viewport: viewport.name, theme, appReady, url: page.url(),
            title: await page.title().catch(() => ''),
            bodyText: await page.locator('body').innerText().catch(() => ''),
            documentState: await page.evaluate(() => ({ readyState: document.readyState, appRootPresent: Boolean(document.querySelector('#app')), appRootText: document.querySelector('#app')?.innerText?.slice(0, 3000) || '', layoutPresent: Boolean(document.querySelector('.layout')), scripts: Array.from(document.scripts).map(item => item.src), stylesheets: Array.from(document.styleSheets).map(item => item.href).filter(Boolean) })).catch(e => ({ evaluationError: e.message })),
            pageErrors, consoleMessages, failedRequests, failedResponses, websocketRouteMatched, websocketDiagnostics, error: error.stack || error.message };
          fs.writeFileSync(path.join(artifactDir, 'startup-diagnostic-' + viewport.name + '-' + theme + '.json'), JSON.stringify(diagnostic, null, 2) + '\n');
          await page.screenshot({ path: path.join(artifactDir, 'startup-failure-' + viewport.name + '-' + theme + '.png'), fullPage: true }).catch(() => {});
          console.error('ADMIN_BROWSER_FAILURE_DIAGNOSTIC ' + JSON.stringify(diagnostic));
          failures.push(viewport.name + '/' + theme + ': ' + (error.stack || error.message));
          if (!appReady) stopScheduling = true;
        } finally {
          await context.close();
        }
    }

    async function worker() {
      while (!stopScheduling) {
        const index = nextCombination++;
        if (index >= combinations.length) return;
        await runCombination(combinations[index]);
      }
    }

    await Promise.all(Array.from({ length: concurrency }, () => worker()));
    assert.deepEqual(failures, [], 'browser acceptance failures:\n' + failures.join('\n\n'));
    assert.equal(checkedCombos, viewports.length * themes.length, 'not all viewport/theme combinations completed');
    assert.equal(checkedPages, viewports.length * themes.length * pages.length, 'not all business pages were checked');
    performanceMetrics.sort((a, b) =>
      (viewports.findIndex(item => item.name === a.viewport) - viewports.findIndex(item => item.name === b.viewport)) ||
      (themes.indexOf(a.theme) - themes.indexOf(b.theme))
    );
    const performanceReport = {
      measurement: 'Chromium static-admin smoke with API and WebSocket routes mocked; not a production network latency measurement',
      concurrency,
      combinations: performanceMetrics
    };
    fs.writeFileSync(path.join(artifactDir, 'performance-metrics.json'), JSON.stringify(performanceReport, null, 2) + '\n');
    console.log('ADMIN_BROWSER_PERFORMANCE ' + JSON.stringify(performanceReport));
    console.log('PASS Chromium admin acceptance: ' + checkedPages + ' page states (' + pages.length + ' pages × ' + themes.length + ' themes × ' + viewports.length + ' viewports), test-only authenticated UI fixture (no credential flow), ticket + WebSocket RPC, no horizontal overflow, no page errors');
  } finally {
    await browser.close();
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
