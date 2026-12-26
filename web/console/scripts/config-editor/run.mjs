import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { isDeepStrictEqual, parseEnv } from 'node:util';
import { chromium } from 'playwright-core';
import { definition, withFixture } from './fixture.mjs';
import { checkPreview, exerciseEditor } from './flow.mjs';
import { withIsolatedConsole } from './orbstack.mjs';

const gateway = 'http://lattice-hub.localhost';
const readActions = ['groups', 'files', 'state', 'file-template', 'preview'];
const button = (scope, name) => scope.getByRole('button', { name, exact: true });

function gatewayCredentials() {
  const file = new URL('../../../../.env', import.meta.url);
  const local = existsSync(file) ? parseEnv(readFileSync(file, 'utf8')) : {};
  const name = process.env.POLE_CONSOLE_USERNAME || local.USERNAME;
  const password = process.env.POLE_CONSOLE_PASSWORD || local.PASSWORD;
  assert.ok(name && password, '请设置 POLE_CONSOLE_USERNAME 和 POLE_CONSOLE_PASSWORD，或使用仓库根目录 .env');
  return { name, password };
}

async function checkGateway(page) {
  const key = { environment: 'default', group: 'default', name: 'application.yml' };
  await page.getByRole('complementary', { name: '应用导航' }).getByText('配置分组', { exact: true }).click();
  await page.locator('tbody tr td:first-child').getByText(key.group, { exact: true }).click();
  const snapshot = async navigate => {
    const [state, template] = await Promise.all([
      ...['state', 'file-template'].map(action =>
        page.waitForResponse(r => new URL(r.url()).pathname === `/config/v1/${action}`).then(r => r.json())),
      navigate(),
    ]);
    return { state: state.data, template: template.data };
  };
  const before = await snapshot(() => page.getByText(key.name, { exact: true }).click());
  assert.deepEqual(before.template.key, { group: key.group, name: key.name });
  const nav = page.getByRole('navigation', { name: '配置详情' });
  await button(nav, '发布记录').click();
  await button(page, '新增灰度版本').waitFor();
  await button(nav, '接入方式').click();
  await page.getByText('客户端读取', { exact: true }).waitFor();
  await button(nav, '变量与取值').click();
  await button(page, '添加变量').waitFor();
  assert.equal(await page.getByRole('combobox', { name: '编辑环境' }).inputValue(), key.environment);
  const advanced = page.locator('summary').filter({ hasText: '完整 Definition JSON' });
  const raw = page.getByRole('textbox', { name: '完整 Definition JSON', exact: true });
  await advanced.click();
  const original = await raw.inputValue();
  await raw.fill(JSON.stringify(definition(key.environment)));
  await button(page, '应用 JSON').click();
  await page.getByText('未保存', { exact: true }).waitFor();
  assert.ok(await button(page, '发布配置').isDisabled());
  await button(page, '取值预览').click();
  const dialog = page.getByRole('dialog', { name: '取值预览' });
  for (const [label, region] of [['华东', 'east'], ['华东', ''], ['华西', 'west']]) {
    await dialog.getByText(label, { exact: true }).click();
    const expected = region ? `${region}.default.local` : 'default.local';
    await checkPreview(button(dialog, '渲染预览'), key, region ? { region } : {}, 'host', expected);
    await dialog.getByText(expected, { exact: true }).waitFor();
  }
  await button(dialog, '关闭').click();
  page.once('dialog', dialog => dialog.accept());
  const after = await snapshot(() => page.reload());
  assert.ok(isDeepStrictEqual(before, after), '刷新后服务端模板或配置状态发生变化');
  await button(page, '添加变量').waitFor();
  await advanced.click();
  assert.ok((await raw.inputValue()) === original, '刷新后原配置发生变化');
}

async function checkPage(baseURL, credentials, exercise) {
  const readOnly = baseURL === gateway;
  const actions = readOnly ? readActions : ['state', 'file-template', 'preview', 'draft', 'publish', 'stop'];
  const allowedPosts = new Set(['/auth/v1/user/login', ...actions.map(action => `/config/v1/${action}`)]);
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const context = await browser.newContext({ baseURL, locale: 'zh-CN', viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' });
    const page = await context.newPage();
    page.setDefaultTimeout(15_000);
    const errors = [];
    const checks = [];
    const seen = new Set();
    await context.route('**/*', route => {
      const req = route.request();
      const { origin, pathname } = new URL(req.url());
      const allowed = ['GET', 'HEAD'].includes(req.method()) || (req.method() === 'POST' && allowedPosts.has(pathname));
      if (origin === baseURL && allowed) return route.continue();
      errors.push(`拦截未授权请求 ${req.method()} ${pathname}`);
      return route.abort();
    });
    page.on('pageerror', error => errors.push(error.name));
    page.on('request', req => {
      const path = new URL(req.url()).pathname;
      if (!path.startsWith('/config/v1/')) return;
      seen.add(path.slice('/config/v1/'.length));
      checks.push(req.response().then(async response => {
        assert.ok(response, `${path} 未返回响应`);
        assert.equal(response.status(), 200, `${path} HTTP ${response.status()}`);
        const { code } = await response.json();
        assert.equal(code, 200000, `${path} 业务码 ${code}`);
      }).catch(error => errors.push(error.message)));
    });
    await page.goto('/login');
    assert.equal(new URL(page.url()).origin, baseURL, '登录页来源异常');
    try {
      await page.getByPlaceholder('请输入账号').fill(credentials.name);
      await page.getByPlaceholder('请输入登录密码').fill(credentials.password);
    } catch {
      throw new Error('无法填写 Console 登录表单');
    }
    await button(page, '登录').click();
    await page.waitForURL('**/namespace');
    const result = await exercise(page);
    await Promise.all(checks);
    assert.deepEqual(errors, []);
    assert.deepEqual(seen, new Set(actions), '真实接口覆盖不完整');
    console.log(`${readOnly ? '主入口只读预览' : '隔离环境编辑与发布'}通过，${checks.length} 次配置接口请求成功`);
    return result;
  } finally {
    await browser.close();
  }
}

await checkPage(gateway, gatewayCredentials(), checkGateway);
await withIsolatedConsole(baseURL => withFixture(baseURL, (admin, group) =>
  checkPage(baseURL, admin, page => exerciseEditor(page, group))));
