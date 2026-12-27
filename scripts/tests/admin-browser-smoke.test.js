const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const baseURL = process.env.ADMIN_BASE_URL || 'http://127.0.0.1:4173/';
const artifactDir = process.env.ADMIN_BROWSER_ARTIFACT_DIR || path.join(process.cwd(), 'artifacts', 'admin-browser');
const viewports = [
  { name: 'desktop', width: 1440, height: 1000 },
  { name: 'tablet', width: 768, height: 1024 },
  { name: 'mobile', width: 390, height: 844 }
];
const themes = ['light', 'dark', 'soft', 'ocean'];

(async () => {
  fs.mkdirSync(artifactDir, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const page = await browser.newPage();
  await page.addInitScript(() => {
    const theme = new URL(window.location.href).searchParams.get('theme');
    if (['light', 'dark', 'soft', 'ocean'].includes(theme)) {
      localStorage.setItem('s5m_admin_theme', theme);
    }
  });
  const pageErrors = [];
  const failedRequests = [];
  page.on('pageerror', error => pageErrors.push(error.message));
  page.on('requestfailed', request => failedRequests.push({
    url: request.url(),
    error: request.failure()?.errorText || 'request failed'
  }));

  try {
    await page.route('**/api/v1/auth/login', route => route.fulfill({
      status: 401,
      contentType: 'application/json',
      body: JSON.stringify({ error: '浏览器验收模拟凭据无效' })
    }));

    for (const viewport of viewports) {
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      for (const theme of themes) {
        await page.goto(`${baseURL}?theme=${theme}`, { waitUntil: 'networkidle' });
        await page.locator('.login-wrap').waitFor({ state: 'visible' });
        await page.getByText('欢迎登录', { exact: true }).waitFor();
        await page.locator('input[placeholder="账号 (默认 admin)"]').waitFor({ state: 'visible' });
        await page.locator('input[placeholder="密码"]').waitFor({ state: 'visible' });

        const state = await page.evaluate(() => ({
          theme: document.documentElement.getAttribute('data-s5m-theme'),
          viewportWidth: window.innerWidth,
          documentWidth: document.documentElement.scrollWidth,
          bodyWidth: document.body.scrollWidth,
          title: document.title,
          stylesheets: Array.from(document.styleSheets).map(sheet => sheet.href).filter(Boolean)
        }));
        assert.equal(state.theme, theme, `theme did not initialize: ${theme}`);
        assert.ok(state.documentWidth <= state.viewportWidth,
          `${viewport.name}/${theme}: document horizontal overflow ${state.documentWidth} > ${state.viewportWidth}`);
        assert.ok(state.bodyWidth <= state.viewportWidth,
          `${viewport.name}/${theme}: body horizontal overflow ${state.bodyWidth} > ${state.viewportWidth}`);
        assert.ok(state.stylesheets.some(url => url.endsWith('/app.css')), 'app.css did not load');
        assert.ok(state.stylesheets.some(url => url.endsWith('/admin-theme.css')), 'admin-theme.css did not load');
        await page.screenshot({
          path: path.join(artifactDir, `${viewport.name}-${theme}.png`),
          fullPage: true
        });
      }
    }

    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(`${baseURL}?theme=light`, { waitUntil: 'networkidle' });
    await page.locator('input[placeholder="密码"]').fill('intentionally-invalid');
    await page.getByRole('button', { name: /登\s*录/ }).click();
    await page.getByText('浏览器验收模拟凭据无效', { exact: true }).waitFor({ timeout: 5000 });

    assert.deepEqual(pageErrors, [], `uncaught browser errors: ${pageErrors.join('; ')}`);
    assert.deepEqual(failedRequests, [], `failed browser requests: ${JSON.stringify(failedRequests)}`);
    console.log(`PASS Chromium admin login-shell acceptance: ${viewports.length} viewports × ${themes.length} themes, login error interaction, no horizontal overflow, no page errors`);
  } finally {
    await browser.close();
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
