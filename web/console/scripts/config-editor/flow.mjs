import assert from 'node:assert/strict';

const filename = 'hello.txt';
const savedFallback = 'saved.qa.local';
const button = (scope, name) => scope.getByRole('button', { name, exact: true });
const text = (scope, value) => scope.getByText(value, { exact: true });
const hidden = locator => locator.waitFor({ state: 'hidden' });
const variable = scope => scope.getByRole('button', { name: /^host STRING\b/ });

function waitForLocation(page, group, environment, tab) {
  return page.waitForURL(url => url.pathname === '/configuration/files'
    && url.searchParams.get('group') === group
    && url.searchParams.get('name') === filename
    && url.searchParams.get('environment') === environment
    && url.searchParams.get('tab') === tab);
}

async function switchEnvironment(page, group, environment, tab) {
  const select = page.getByRole('combobox', { name: '编辑环境', exact: true });
  await select.selectOption(environment);
  await waitForLocation(page, group, environment, tab);
  await page.locator('[aria-busy="false"]').getByRole('navigation', { name: '配置详情', exact: true }).waitFor();
  assert.equal(await select.inputValue(), environment);
}

function verifyFallback(page, fallback) {
  return variable(page).filter({ hasText: `兜底：${fallback}` }).waitFor();
}

async function exerciseNavigation(page, group) {
  const summary = variable(page);
  const editor = page.getByRole('textbox', { name: '变量名称', exact: true });
  await verifyFallback(page, 'default.local');
  assert.equal(await summary.getAttribute('aria-expanded'), 'false');
  await summary.press('Enter');
  assert.equal(await editor.inputValue(), 'host');
  assert.equal(await summary.getAttribute('aria-expanded'), 'true');
  await summary.press('Space');
  await hidden(editor);
  assert.equal(await summary.getAttribute('aria-expanded'), 'false');

  await switchEnvironment(page, group, 'qa', 'values');
  await verifyFallback(page, 'qa.local');
  const navigation = page.getByRole('navigation', { name: '配置详情', exact: true });
  const access = button(navigation, '接入方式');
  await access.click();
  await waitForLocation(page, group, 'qa', 'access');
  await page.getByRole('heading', { name: '客户端读取', exact: true }).waitFor();
  assert.equal(await access.getAttribute('aria-current'), 'page');
  const values = button(navigation, '变量与取值');
  await values.click();
  await waitForLocation(page, group, 'qa', 'values');
  await summary.waitFor();
  assert.equal(await values.getAttribute('aria-current'), 'page');
  console.log('通过变量键盘操作、编辑环境切换与接入方式导航');
}

export async function checkPreview(trigger, key, labels, field, expected) {
  const [response] = await Promise.all([
    trigger.page().waitForResponse(r => new URL(r.url()).pathname === '/config/v1/preview'),
    trigger.click(),
  ]);
  const input = response.request().postDataJSON();
  assert.deepEqual(input.key, key);
  assert.deepEqual(input.labels, labels);
  assert.equal((await response.json()).data.values[field].value, expected);
}

async function exercisePreview(page, key) {
  await button(page, '取值预览').click();
  const preview = page.getByRole('dialog', { name: '取值预览', exact: true });
  await preview.waitFor();
  const render = button(preview, '渲染预览');
  const choices = preview.getByRole('checkbox');
  const labels = await choices.evaluateAll(inputs => inputs.map(input => ({
    id: input.id,
    names: Array.from(input.labels, label => label.textContent),
  })));
  assert.deepEqual(labels.map(({ names }) => names), [['华西'], ['华东']]);
  assert(labels.every(({ id }) => id) && new Set(labels.map(({ id }) => id)).size === 2, '条件组需要各自独立的复选框 ID');

  const eastLabel = preview.locator('label').filter({ hasText: /^华东$/ });
  await eastLabel.click();
  await preview.getByRole('checkbox', { name: '华东', exact: true, checked: true }).waitFor();
  assert.deepEqual(await choices.evaluateAll(inputs => inputs.map(input => input.checked)), [false, true]);
  await checkPreview(render, key, { region: 'east' }, 'host', 'east.qa.local');
  await text(preview, 'east.qa.local').waitFor();

  await eastLabel.click();
  await hidden(preview.locator('pre'));
  assert.deepEqual(await choices.evaluateAll(inputs => inputs.map(input => input.checked)), [false, false]);
  await checkPreview(render, key, {}, 'host', 'qa.local');
  await text(preview, 'qa.local').waitFor();
  await button(preview, '关闭').click();
  await hidden(preview);
  console.log('通过条件组标签点击、条件取值、取消后的结果清空与兜底渲染');
}

async function openRawDefinition(page) {
  const editor = page.getByRole('textbox', { name: '完整 Definition JSON', exact: true });
  if (!(await editor.isVisible())) {
    await page.locator('summary').filter({ hasText: '完整 Definition JSON' }).click();
  }
  await editor.waitFor();
  return editor;
}

async function saveDraft(page, group) {
  const fallback = raw => JSON.parse(raw).parameterBindings[0].fallback.value;
  const dirty = text(page, '未保存');
  const save = button(page, '保存草稿');
  const publish = button(page, '发布配置');
  const raw = await openRawDefinition(page);
  const qaOriginal = await raw.inputValue();
  assert.equal(fallback(qaOriginal), 'qa.local');
  await raw.selectText();
  await raw.press('ArrowRight');
  await raw.pressSequentially('  ');
  const qaDraft = qaOriginal + '  ';
  assert.equal(await raw.inputValue(), qaDraft);
  assert(await raw.evaluate(input => input === document.activeElement && input.getBoundingClientRect().height >= 240), '逐字输入后 JSON 编辑区保留焦点和可编辑高度');
  await dirty.waitFor();
  assert(await publish.isDisabled(), '未应用 JSON 时禁止发布');
  assert(await save.isDisabled(), '未应用 JSON 时禁止保存');

  await switchEnvironment(page, group, 'default', 'values');
  await verifyFallback(page, 'default.local');
  await openRawDefinition(page);
  const defaultOriginal = await raw.inputValue();
  assert.equal(fallback(defaultOriginal), 'default.local');

  await switchEnvironment(page, group, 'qa', 'values');
  await verifyFallback(page, 'qa.local');
  await openRawDefinition(page);
  assert.equal(await raw.inputValue(), qaDraft, '切换回 qa 后恢复逐字输入的 JSON');
  const edited = JSON.parse(qaDraft);
  edited.parameterBindings[0].fallback.value = savedFallback;
  await raw.fill(JSON.stringify(edited, null, 2));
  await button(page, '应用 JSON').click();
  await verifyFallback(page, savedFallback);
  assert(await publish.isDisabled(), '已应用且未保存时禁止发布');
  await save.click();
  const results = page.getByRole('region', { name: '保存结果', exact: true });
  await text(results, 'default：已保存').waitFor();
  await text(results, 'qa：已保存').waitFor();
  await hidden(dirty);
  await page.getByRole('button', { name: '发布配置', exact: true, disabled: false }).waitFor();

  await page.reload();
  await verifyFallback(page, savedFallback);
  await openRawDefinition(page);
  assert.equal(fallback(await raw.inputValue()), savedFallback);
  await switchEnvironment(page, group, 'default', 'values');
  await verifyFallback(page, 'default.local');
  await openRawDefinition(page);
  assert.deepEqual(JSON.parse(await raw.inputValue()), JSON.parse(defaultOriginal));
  await switchEnvironment(page, group, 'qa', 'values');
  await verifyFallback(page, savedFallback);
  console.log('通过逐字输入、未保存发布限制、环境草稿恢复和双环境保存回读');
}

async function verifyVersionTabs(scope) {
  const versions = scope.getByRole('tablist', { name: '版本详情', exact: true });
  const content = versions.getByRole('tab', { name: '配置内容', exact: true });
  const values = versions.getByRole('tab', { name: '变量与取值', exact: true });
  const body = scope.locator('.view-line').filter({ hasText: /\{\{\{\s*host\s*\}\}\}/ });
  await body.waitFor();
  assert.equal(await content.getAttribute('aria-selected'), 'true');

  await values.click();
  const declaration = scope.getByRole('heading', { name: '变量声明', exact: true });
  await declaration.waitFor();
  await scope.getByRole('cell', { name: 'VALUE_TYPE_STRING', exact: true }).waitFor();
  await scope.getByRole('cell', { name: '是', exact: true }).waitFor();
  await scope.getByRole('cell', { name: savedFallback, exact: true }).waitFor();
  assert.equal(await values.getAttribute('aria-selected'), 'true');
  await values.press('ArrowLeft');
  await content.press('Enter');
  await hidden(declaration);
  await body.waitFor();
  assert.equal(await content.getAttribute('aria-selected'), 'true');
}

async function exerciseAudience(drawer, key) {
  await text(drawer, '灰度发布').click();
  assert.equal(await drawer.getByRole('combobox', { name: '条件 1 键类型', exact: true }).inputValue(), 'CLIENT_IP');
  assert.equal(await drawer.getByRole('combobox', { name: '条件 1 匹配方式', exact: true }).inputValue(), 'MATCH_TYPE_EXACT');
  const ip = drawer.getByRole('textbox', { name: '条件 1 匹配值', exact: true });
  await ip.fill('10.0.0.1');
  await drawer.locator('summary').filter({ hasText: /^测试匹配$/ }).click();
  const labels = drawer.getByRole('textbox', { name: '客户端标签', exact: true });
  const test = button(drawer, '测试匹配');
  const match = text(drawer, '测试结果：命中');
  for (const [ip, matched] of [['10.0.0.1', true], ['10.0.0.2', false]]) {
    const sample = { CLIENT_IP: ip };
    await labels.fill(JSON.stringify(sample));
    await hidden(match);
    await hidden(text(drawer, '测试结果：未命中'));
    await checkPreview(test, key, sample, 'audience_match', String(matched));
    await text(drawer, matched ? '测试结果：命中' : '测试结果：未命中').waitFor();
  }
  console.log('通过灰度 CLIENT_IP 精确匹配、结果清空和未命中测试');
}

async function publishGray(page, key) {
  await button(page, '发布配置').click();
  const close = button(page, '关闭发布抽屉');
  const drawer = page.getByRole('dialog').filter({ has: close });
  const steps = drawer.getByRole('navigation', { name: '发布步骤', exact: true }).getByRole('button');
  const next = button(drawer, '下一步');
  await drawer.getByRole('checkbox', { name: 'qa', exact: true, checked: true }).waitFor();
  assert.deepEqual(await drawer.getByRole('checkbox', { checked: true }).evaluateAll(inputs =>
    inputs.map(input => Array.from(input.labels, label => label.textContent).join(''))), ['qa']);
  assert.equal(await steps.count(), 4);
  assert.equal(await steps.nth(0).getAttribute('aria-current'), 'step');
  for (const index of [1, 2, 3]) assert(await steps.nth(index).isDisabled(), `第 ${index + 1} 步在选择环境时禁用`);

  await next.click();
  await drawer.getByRole('heading', { name: '选择发布类型', exact: true }).waitFor();
  assert.equal(await steps.nth(1).getAttribute('aria-current'), 'step');
  assert(await steps.nth(2).isDisabled());
  await exerciseAudience(drawer, key);
  await next.click();
  const review = drawer.getByRole('tabpanel', { name: 'qa 环境候选', exact: true });
  await review.getByText(/^草稿修订 2 · 发布集合修订 /).waitFor();
  await drawer.getByText(/CLIENT_IP EXACT "10\.0\.0\.1"/).waitFor();
  assert.equal(await steps.nth(2).getAttribute('aria-current'), 'step');
  assert(await steps.nth(3).isDisabled());
  await verifyVersionTabs(review);
  await button(drawer, '上一步').click();
  await drawer.getByRole('heading', { name: '选择发布类型', exact: true }).waitFor();
  assert.equal(await drawer.getByRole('textbox', { name: '条件 1 匹配值', exact: true }).inputValue(), '10.0.0.1');
  await next.click();
  const [response] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/config/v1/publish'),
    button(drawer, '确认发布').click(),
  ]);
  const { data } = await response.json();
  assert.deepEqual(response.request().postDataJSON().key, key);
  assert.equal(data.activeReleaseIds.length, 1);

  await drawer.getByRole('heading', { name: '发布完成', exact: true }).waitFor();
  await drawer.getByRole('listitem').filter({ hasText: /^qa\s*发布成功$/ }).waitFor();
  assert.equal(await steps.nth(3).getAttribute('aria-current'), 'step');
  assert(await steps.nth(0).isDisabled());
  assert(await steps.nth(1).isDisabled());
  await button(drawer, '查看冻结的发布内容').click();
  await review.waitFor();
  await drawer.getByText(/^候选已冻结；重试只处理失败环境。$/).waitFor();
  await hidden(button(drawer, '确认发布'));
  await button(drawer, '返回发布结果').click();
  await close.click();
  await hidden(drawer);
  console.log('通过禁止跳步、版本页签、返回上一步、仅发布 qa 和发布结果冻结');
  return data.activeReleaseIds[0];
}

async function inspectAndStopGray(page, group, releaseId) {
  const navigation = page.getByRole('navigation', { name: '配置详情', exact: true });
  await button(navigation, '发布记录').click();
  await waitForLocation(page, group, 'qa', 'history');
  await page.reload();

  const history = page.getByRole('row').filter({ hasText: /CLIENT_IP 等于 10\.0\.0\.1/ });
  const active = history.getByRole('cell', { name: '生效中', exact: true });
  const stopped = history.getByRole('cell', { name: '已停止', exact: true });
  const version = history.locator('td[title^="版本 ID："]');
  await active.waitFor();
  await history.getByRole('cell', { name: '灰度', exact: true }).waitFor();
  const title = await version.getAttribute('title');
  assert.equal(title, `版本 ID：${releaseId}`);

  await button(history, '查看').click();
  const detail = page.getByRole('dialog', { name: '版本详情', exact: true });
  await verifyVersionTabs(detail);
  await button(detail, '取消').click();
  await hidden(detail);

  await button(history, '停止灰度').click();
  const confirmation = page.getByRole('dialog', { name: '确认停止灰度', exact: true });
  await button(confirmation, '确认').click();
  await hidden(confirmation);
  await stopped.waitFor();
  await page.reload();
  await stopped.waitFor();
  assert.equal(await version.getAttribute('title'), title);
  await hidden(active);
  await hidden(button(history, '停止灰度'));
  console.log('通过历史版本正文与变量回读、停止灰度及刷新回读');
}

export async function exerciseEditor(page, group) {
  const query = new URLSearchParams({ environment: 'default', group, name: filename, tab: 'values' });
  await page.goto(`/configuration/files?${query}`);
  await exerciseNavigation(page, group);
  const key = { environment: 'qa', group, name: filename };
  await exercisePreview(page, key);
  await saveDraft(page, group);
  const releaseId = await publishGray(page, key);
  await inspectAndStopGray(page, group, releaseId);
  return releaseId;
}
