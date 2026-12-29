const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

const baseURL = process.env.ADMIN_E2E_BASE_URL;
const username = process.env.ADMIN_E2E_USERNAME;
const allowedHost = process.env.ADMIN_E2E_ALLOWED_HOST;
const currentPassword = process.env.ADMIN_E2E_CURRENT_PASSWORD;
const rotatedPassword = process.env.ADMIN_E2E_ROTATED_PASSWORD;
const artifactDir = process.env.ADMIN_E2E_ARTIFACT_DIR || path.join(process.cwd(), 'artifacts', 'admin-real-login');

function required(value, name) {
  if (!value) throw new Error('Missing required environment variable: ' + name);
  return value;
}

function validateTarget(value, expectedHost) {
  const url = new URL(value);
  assert.equal(url.protocol, 'https:', 'Real-login acceptance requires HTTPS');
  assert.notEqual(url.hostname, 'bind.v2net.cc', 'Production host is blocked for password-rotation acceptance');
  assert.ok(expectedHost, 'ADMIN_E2E_ALLOWED_HOST is required');
  assert.equal(url.hostname, expectedHost, 'Staging URL must exactly match the explicitly allowed hostname');
  return url;
}

(async () => {
  required(baseURL, 'ADMIN_E2E_BASE_URL');
  required(username, 'ADMIN_E2E_USERNAME');
  required(allowedHost, 'ADMIN_E2E_ALLOWED_HOST');
  required(currentPassword, 'ADMIN_E2E_CURRENT_PASSWORD');
  required(rotatedPassword, 'ADMIN_E2E_ROTATED_PASSWORD');
  validateTarget(baseURL, allowedHost);
  assert.ok(Array.from(rotatedPassword).length >= 12, 'Rotated password must contain at least 12 characters');
  assert.ok(Buffer.byteLength(rotatedPassword, 'utf8') <= 72, 'Rotated password must not exceed 72 UTF-8 bytes');
  assert.notEqual(currentPassword, rotatedPassword, 'Current and rotated passwords must differ');

  fs.mkdirSync(artifactDir, { recursive: true });
  const browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  const pageErrors = [];
  const failedRequests = [];
  page.on('pageerror', error => pageErrors.push(error.message));
  page.on('requestfailed', request => {
    const url = new URL(request.url());
    failedRequests.push({ path: url.pathname, error: request.failure()?.errorText || 'request failed' });
  });

  try {
    await page.goto(baseURL, { waitUntil: 'domcontentloaded', timeout: 30000 });
    assert.equal(new URL(page.url()).hostname, allowedHost, 'Browser navigation must remain on the explicitly allowed staging hostname');
    await page.locator('.login-wrap').waitFor({ state: 'visible', timeout: 15000 });
    await page.locator('input[placeholder="账号 (默认 admin)"]').fill(username);
    await page.locator('input[placeholder="密码"]').fill(currentPassword);
    await page.getByRole('button', { name: /登\s*录/ }).click();

    const passwordDialog = page.getByRole('dialog');
    await passwordDialog.getByText('首次登录：请修改管理员密码', { exact: true }).waitFor({ timeout: 15000 });
    const passwordInputs = passwordDialog.locator('input[type="password"]');
    await passwordInputs.nth(0).fill(currentPassword);
    await passwordInputs.nth(1).fill(rotatedPassword);
    await passwordInputs.nth(2).fill(rotatedPassword);
    await passwordDialog.getByRole('button', { name: '保存新密码' }).click();

    await page.locator('.login-wrap').waitFor({ state: 'visible', timeout: 15000 });
    await page.getByRole('button', { name: /登\s*录/ }).waitFor();
    const changedNotice = page.getByText('密码已更新，请使用新密码重新登录', { exact: true });
    await changedNotice.waitFor({ timeout: 10000 });

    const oldLogin = await context.request.post(new URL('/api/v1/auth/login', baseURL).toString(), {
      data: { username, password: currentPassword },
      headers: { 'Content-Type': 'application/json' }
    });
    assert.equal(oldLogin.status(), 401, 'Old password must be rejected after rotation');

    const newLogin = await context.request.post(new URL('/api/v1/auth/login', baseURL).toString(), {
      data: { username, password: rotatedPassword },
      headers: { 'Content-Type': 'application/json' }
    });
    assert.equal(newLogin.status(), 200, 'Rotated password must authenticate');
    const newLoginData = await newLogin.json();
    assert.ok(newLoginData.token, 'Successful login must return an access token');
    assert.equal(newLoginData.user?.must_change_password, false, 'Rotated password must clear first-login requirement');

    await page.locator('input[placeholder="密码"]').fill(rotatedPassword);
    await page.getByRole('button', { name: /登\s*录/ }).click();
    await page.locator('.layout').waitFor({ state: 'visible', timeout: 15000 });
    await page.getByText('实时通道已连接', { exact: true }).waitFor({ timeout: 20000 });

    const pages = [
      ['系统概览', 'dashboard'],
      ['代理管理', 'proxies'],
      ['节点设备管理', 'instances'],
      ['配置管理', 'config'],
      ['Mihomo 模板', 'templates'],
      ['系统运维', 'system']
    ];
    for (const [title] of pages) {
      await page.getByRole('menuitem', { name: title }).click();
      await page.locator('.page-heading h1').getByText(title, { exact: true }).waitFor({ timeout: 10000 });
    }

    await page.screenshot({ path: path.join(artifactDir, 'admin-real-login-desktop.png'), fullPage: true });
    assert.deepEqual(pageErrors, [], 'Browser must not emit uncaught page errors');
    assert.deepEqual(failedRequests, [], 'Real admin page must not produce failed network requests');
    fs.writeFileSync(path.join(artifactDir, 'result.json'), JSON.stringify({
      targetHost: new URL(baseURL).hostname,
      username,
      passwordRotation: 'passed',
      oldPasswordRejected: true,
      newPasswordAccepted: true,
      firstLoginFlagCleared: true,
      websocketConnected: true,
      visitedPages: pages.map(([title]) => title),
      pageErrors,
      failedRequests
    }, null, 2));
    process.stdout.write('Real staging login acceptance passed. Password values were not logged.\n');
  } catch (error) {
    await page.screenshot({ path: path.join(artifactDir, 'failure.png'), fullPage: true }).catch(() => {});
    fs.writeFileSync(path.join(artifactDir, 'diagnostics.json'), JSON.stringify({
      targetHost: baseURL ? new URL(baseURL).hostname : '',
      error: error.message,
      pageErrors,
      failedRequests
    }, null, 2));
    throw error;
  } finally {
    await context.close();
    await browser.close();
  }
})().catch(error => {
  process.stderr.write('Real staging login acceptance failed: ' + error.message + '\n');
  process.exitCode = 1;
});
