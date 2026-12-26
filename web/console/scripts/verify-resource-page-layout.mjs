import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const root = process.cwd();
const read = (relativePath) => fs.readFileSync(path.join(root, relativePath), 'utf8');

const resourceLayout = read('src/components/ResourceLayout/index.tsx');
const resourceLayoutStyle = read('src/components/ResourceLayout/index.module.less');

assert.match(resourceLayout, /export const ResourceHeader/, '必须提供统一资源页页头组件 ResourceHeader。');
assert.match(resourceLayout, /export const ResourceToolbar/, '必须提供统一资源页列表工具栏组件 ResourceToolbar。');
assert.doesNotMatch(resourceLayout, /filtersClassName/, 'ResourceToolbar 不应再为单个资源页暴露搜索区特例布局入口。');
assert.match(resourceLayoutStyle, /\.resourceHeader[\s\S]*justify-content: space-between/, '统一页头必须固定左标题右操作结构。');
assert.match(resourceLayoutStyle, /\.resourceToolbar[\s\S]*justify-content: space-between/, '统一工具栏必须固定左列表标题右查询筛选结构。');
assert.match(resourceLayoutStyle, /\.headerActions[\s\S]*white-space: nowrap/, '页头操作区不能因文字换行导致按钮错位。');
assert.match(resourceLayoutStyle, /\.toolbarFilters[\s\S]*justify-content: flex-end/, '查询筛选区在宽屏下必须右对齐。');

const queryComposer = read('src/components/QueryComposer/index.tsx');
assert.match(queryComposer, /mode = 'explicit'/, '复合查询默认应通过查询按钮提交。');
assert.match(queryComposer, /mode === 'explicit' && \(\s*<Button[^>]*onClick=\{submit\}>\s*查询\s*<\/Button>/,
  '复合查询必须提供查询按钮。');
assert.match(queryComposer, /hasConditions && \(\s*<Button[^>]*onClick=\{reset\}>\s*重置\s*<\/Button>/,
  '存在筛选条件时必须提供重置按钮。');
assert.match(queryComposer, /const submit = .*?onSubmit\?\.\(snapshot\)/s, '查询必须提交当前条件。');
assert.match(queryComposer, /const reset = .*?onReset\(\)/s, '重置必须通知当前资源页。');

const parse = (file) => ts.createSourceFile(file, read(file), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);

function findElement(root, tag, matches = () => true) {
  function visit(node) {
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
      const opening = node.openingElement ?? node;
      if (opening.tagName.getText() === tag && matches(node)) return node;
    }
    return ts.forEachChild(node, visit);
  }
  return root && visit(root);
}

function prop(element, key) {
  const opening = element.openingElement ?? element;
  const attr = opening.attributes.properties.find(item => ts.isJsxAttribute(item) && item.name.text === key);
  return attr?.initializer?.expression ?? attr?.initializer;
}

function expression(element, key) {
  const node = prop(element, key);
  if (!node) return '';
  return ts.isStringLiteral(node) ? JSON.stringify(node.text) : node.getText().replace(/\s+/g, ' ');
}

const pages = [
  {
    name: '环境空间',
    file: 'src/pages/Namespace/index.tsx',
    title: /^"环境与系统空间"$/,
    toolbar: '"业务环境"',
    create: [['新建业务环境', "operateNamespace('create')"]],
    refresh: 'refreshTable(page, limit, query)',
  },
  {
    name: '注册发现服务',
    file: 'src/pages/Discovery/Services/index.tsx',
    companion: 'src/pages/Discovery/Services/services.tsx',
    title: /^systemNamespace \? `\$\{systemNamespace\} 系统服务` : businessNamespace \? `\$\{businessNamespace\} 环境服务` : '服务'$/,
    toolbar: "activeTab === 'logical' ? '逻辑服务清单' : '未关联环境服务'",
    create: [['新建逻辑服务', 'setCreatorVisible(true)'], ['新建环境服务', 'setEnvironmentCreatorVisible(true)']],
    refresh: 'refresh(page, keyword)',
    count: '共 ${currentTotal} 条',
    submit: /refresh\(1, nextKeyword\)/,
    reset: /refresh\(1, ''\)/,
  },
  {
    name: 'MCP 服务',
    file: 'src/pages/AI/Mcp/index.tsx',
    title: /^"MCP 服务"$/,
    toolbar: "requestedNamespace ? `${requestedNamespace} / MCP 环境实例` : 'MCP 环境实例'",
    create: [['新建 MCP 环境实例', "operateServer('create')"]],
    refresh: 'refreshTable(page, limit)',
  },
  {
    name: 'A2A Agent',
    file: 'src/pages/AI/A2A/index.tsx',
    title: /^"A2A Agent"$/,
    toolbar: "requestedNamespace ? `${requestedNamespace} / Agent 环境实例` : 'Agent 环境实例'",
    create: [['新建 A2A 环境实例', "operateAgent('create')"]],
    refresh: 'refreshTable(page, limit)',
  },
  {
    name: '治理工作台',
    file: 'src/pages/Governance/Workbench/index.tsx',
    title: /^"(?:规则)?治理工作台"$/,
    toolbar: "embedded ? '关联规则' : '规则清单'",
    create: [['新建规则', 'openCreateWizard']],
    refresh: 'refreshData(search)',
    count: '当前显示 ${filteredRules.length} / ${scopedRules.length} 条',
    submit: /refreshData\(keyword, nextNamespace\)/,
    reset: /setTypeFilters\(\[\]\).*setStatusFilter\(''\).*setSearch\(''\).*refreshData\('', nextNamespace\)/,
  },
];

for (const page of pages) {
  const source = parse(page.file);
  const list = page.companion ? parse(page.companion) : source;
  const header = findElement(source, 'ResourceHeader');
  const toolbar = findElement(list, 'ResourceToolbar');
  assert.match(source.text, /components\/ResourceLayout/, `${page.name} 必须引用统一 ResourceLayout。`);
  assert.ok(header, `${page.name} 必须使用 ResourceHeader。`);
  assert.equal(prop(header, 'placement')?.text, 'app-header', `${page.name} 标题应放在应用顶栏。`);
  assert.match(expression(header, 'title'), page.title, `${page.name} 页头标题与当前资源不符。`);
  assert.ok(toolbar, `${page.name} 必须使用 ResourceToolbar。`);
  assert.equal(expression(toolbar, 'title'), page.toolbar, `${page.name} 清单标题与当前资源不符。`);
  assert.ok(expression(toolbar, 'count').includes(page.count ?? '当前显示 ${datas.length} 条'), `${page.name} 必须展示当前清单数量。`);

  const query = findElement(prop(toolbar, 'filters'), 'QueryComposer');
  assert.ok(query, `${page.name} 清单筛选区必须接入 QueryComposer。`);
  assert.equal(prop(query, 'mode')?.text ?? 'explicit', 'explicit', `${page.name} 应使用显式查询。`);
  assert.match(expression(query, 'onSubmit'), page.submit ?? /^submitFilter$/, `${page.name} 必须接通查询。`);
  assert.match(expression(query, 'onReset'), page.reset ?? /^resetFilter$/, `${page.name} 必须接通重置。`);

  const actions = prop(query, 'actions');
  const refresh = findElement(actions, 'Button', button => findElement(button, 'RefreshIcon'));
  assert.ok(refresh, `${page.name} 查询工具栏必须提供刷新按钮。`);
  assert.equal(prop(refresh, 'shape')?.text, 'square', `${page.name} 刷新按钮必须为方形。`);
  assert.equal(prop(refresh, 'variant')?.text, 'outline', `${page.name} 刷新按钮必须使用描边样式。`);
  assert.ok(expression(refresh, 'onClick').includes(page.refresh), `${page.name} 刷新必须保留当前查询条件。`);
  for (const [label, handler] of page.create) {
    const button = findElement(actions, 'Button', item => item.children?.some(child => ts.isJsxText(child) && child.text.trim() === label));
    assert.ok(button, `${page.name} 查询工具栏缺少“${label}”。`);
    assert.equal(prop(button, 'theme')?.text, 'primary', `“${label}”应为主操作。`);
    assert.ok(expression(button, 'onClick').includes(handler), `“${label}”必须接通创建操作。`);
  }
}

const governance = read('src/pages/Governance/Workbench/index.tsx');
const governanceStyle = read('src/pages/Governance/Workbench/index.module.less');
assert.doesNotMatch(governance, /description="点击规则行查看详情/, '治理工作台列表工具栏不能保留额外说明行，必须和其它资源页保持单行结构。');
assert.doesNotMatch(governance, /filtersClassName=\{style\.panelToolbarFilters\}/, '治理工作台不能再使用专用搜索区布局分支。');
assert.match(governance, /const statusOptions = \[[\s\S]*已启用[\s\S]*已停用/, '治理工作台必须提供已启用和已停用两种状态筛选。');
assert.match(governance, /<QueryComposer\s+keyword=\{search\}\s+keywordPlaceholder="搜索规则名、服务或条件"/,
  '治理工作台必须提供规则关键字查询。');
assert.match(governance, /fields=\{\[.*?key: 'namespace'.*?options: namespaceOptions.*?key: 'types'.*?options: typeOptions.*?key: 'status'.*?options: statusOptions/s,
  '治理工作台应依次提供环境、规则类型和状态筛选。');
assert.match(governance, /values=\{\{.*?types: typeFilters,\s*status: statusFilter,.*?onValuesChange=.*?setTypeFilters\(.*?setStatusFilter\(String\(values\.status/s,
  '治理工作台必须将查询条件接入类型和状态筛选。');
assert.match(governance, /const statusMatched = !statusFilter \|\| rule\.status === statusFilter/, '治理工作台状态筛选必须参与本地过滤。');
const governanceToolbarIndex = governance.indexOf('<ResourceToolbar');
const governanceListPanelIndex = governance.indexOf('<div className={style.listPanel}>');
const governanceTableIndex = governance.indexOf('<Table', governanceListPanelIndex);
assert.ok(
  governanceToolbarIndex > -1
    && governanceListPanelIndex > governanceToolbarIndex
    && governanceTableIndex > governanceListPanelIndex,
  '治理工作台查询工具栏必须在表格白色面板外，和配置分组等资源页保持同一页面结构。',
);
assert.match(governanceStyle, /\.panelToolbar\s*\{[^}]*align-items: center/, '治理工作台工具栏必须回到共享资源页的单行居中结构。');
assert.doesNotMatch(governanceStyle, /\.panelToolbar\s*\{[^}]*(padding|border-bottom):/, '治理工作台工具栏不能有面板内 padding 或底部分割线，必须在灰色页面背景上独立展示。');
assert.doesNotMatch(governanceStyle, /\.panelToolbarFilters/, '治理工作台不能保留专用搜索区网格样式。');
assert.match(governanceStyle, /\.searchInput\s*\{[\s\S]*width: 340px/, '治理工作台搜索输入应使用固定宽度，和其它资源页查询区保持同一语言。');
assert.match(governanceStyle, /\.typeSelect\s*\{[\s\S]*width: 260px/, '治理工作台规则类型筛选宽度应与其它资源页筛选控件接近。');
assert.match(governanceStyle, /\.statusSelect\s*\{[\s\S]*width: 180px/, '治理工作台状态筛选必须使用稳定宽度。');

console.log('resource page layout checks passed');
