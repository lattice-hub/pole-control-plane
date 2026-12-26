#!/usr/bin/env node

import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const read = (file) => fs.readFileSync(path.join(root, file), 'utf8');

const assert = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};

const componentFile = 'src/components/OperationButton/index.tsx';
assert(fs.existsSync(path.join(root, componentFile)), '缺少统一操作按钮组件 OperationButton');
const styleFile = 'src/components/OperationButton/index.module.less';
assert(fs.existsSync(path.join(root, styleFile)), '缺少统一操作按钮样式');

const component = read(componentFile);
const styles = read(styleFile);
[
  'export type OperationAction',
  'export const OperationButton',
  'export const ConfirmOperationButton',
  'export const OperationButtonGroup',
  'viewEdit',
  'authorize',
  'delete',
  'publish',
  'rollback',
  'copy',
  'tools',
  'token',
  'refresh',
  'Tooltip',
  'Popconfirm',
  'aria-label',
  'title',
].forEach((token) => assert(component.includes(token), `OperationButton 缺少 ${token}`));

assert(component.includes("size = 'small'"), '统一操作按钮必须默认使用 small 尺寸');
assert(styles.includes('flex: 0 0 28px'), '统一操作按钮项必须固定为 28px');
assert(component.includes('joinClassNames(style.operationGroup, className)'), '操作按钮组必须使用共享紧凑样式');
const groupStyle = styles.match(/\.operationGroup\s*\{([^}]*)\}/)?.[1] ?? '';
assert(groupStyle.includes('display: inline-flex') && groupStyle.includes('width: max-content'), '统一操作按钮组必须保持内容宽度');
assert(groupStyle.includes('gap: 4px') && groupStyle.includes('white-space: nowrap'), '操作按钮组必须保持单行和 4px 间距');

for (const [file, count] of [
  ['src/pages/Namespace/index.tsx', 1],
  ['src/pages/Discovery/Services/services.tsx', 2],
]) {
  const columns = read(file).split(/colKey:\s*['"]action['"]/).slice(1);
  assert(columns.length === count, `${file} 应有 ${count} 个操作列`);
  for (const column of columns) {
    const group = column.match(/<OperationButtonGroup\b[^>]*>(.*?)<\/OperationButtonGroup>/s)?.[1];
    assert(group && /<ConfirmOperationButton\s+action="delete"/.test(group), `${file} 每个操作列都必须在紧凑按钮组内提供删除确认`);
  }
}

[
  'Edit1Icon',
  'LockOnIcon',
  'DeleteIcon',
  'SendIcon',
  'RollbackIcon',
  'CopyIcon',
  'ListIcon',
  'UserVisibleIcon',
  'RefreshIcon',
].forEach((icon) => assert(component.includes(icon), `OperationButton 未统一声明 ${icon}`));

assert(component.includes("viewEdit: '查看'"), '查看/编辑合并入口必须展示为查看');
assert(component.includes('viewEdit: <BrowseIcon />'), '查看/编辑合并入口必须使用查看图标');

[
  'src/pages/Namespace/index.tsx',
  'src/pages/Auth/Principal/UserTable.tsx',
  'src/pages/Auth/Principal/GroupTable.tsx',
  'src/pages/Auth/Principal/RoleTable.tsx',
  'src/pages/Auth/Policy/PolicyTable.tsx',
  'src/pages/Discovery/Services/services.tsx',
  'src/pages/Discovery/Services/alias.tsx',
  'src/pages/Governance/Workbench/index.tsx',
  'src/pages/AI/A2A/index.tsx',
  'src/pages/AI/Mcp/index.tsx',
].forEach((file) => {
  const source = read(file);
  assert(source.includes("components/OperationButton"), `${file} 未使用统一操作按钮组件`);
  assert(source.includes('OperationButton'), `${file} 未使用 OperationButton`);
  if (source.includes('<Tooltip')) {
    assert(/import\s+\{[^}]*\bTooltip\b[^}]*\}\s+from\s+['"]components\/Fluent['"]/.test(source), `${file} 使用了 Tooltip 但未从 Fluent 适配入口导入`);
  }
  if (source.includes('Popconfirm')) {
    assert(source.includes('ConfirmOperationButton'), `${file} 的确认操作未使用 ConfirmOperationButton`);
  }
});

const mcpPage = read('src/pages/AI/Mcp/index.tsx');
const mcpDetail = read('src/pages/AI/Mcp/Detail.tsx');
const mcpDetailUrl = mcpPage.match(/case 'detail':\s*navigate\(`([^`]+)`\)/)?.[1];
const detailQuery = ['id', 'namespace', 'name'].map(key => `${key}=\${encodeURIComponent(String(row?.${key} || ''))}`).join('&');
assert(mcpDetailUrl === `/ai/mcps/detail?${detailQuery}`, 'MCP 查看入口必须携带当前行编码后的 ID、命名空间和名称跳转独立详情页');
assert(mcpPage.includes('OperationButton action="view" onClick={() => operateServer(\'detail\', row)}'), 'MCP 操作列主入口必须是查看');
assert(!mcpPage.includes('OperationButton action="edit" onClick={() => operateServer(\'edit\', row)}'), 'MCP 操作列不能再直接暴露编辑按钮');
assert(!mcpPage.includes('OperationButton action="tools"'), 'MCP 操作列不能再单独暴露查看工具按钮');
const editButtons = mcpDetail.split(/<Button\b/).slice(1)
  .map(block => block.split('</Button>', 1)[0])
  .filter(button => button.trimEnd().endsWith('编辑 Server'));
assert(editButtons.length > 0 && editButtons.every(button => button.includes('onClick={openEditor}')), 'MCP 详情页必须提供编辑入口，且每个入口都要打开编辑器');
assert(/const openEditor = .*?dispatch\(editorMCPServer\(server\)\).*?setEditorState\(\{ visible: true, mode: 'edit' \}\)/s.test(mcpDetail),
  'MCP 详情页的编辑按钮必须打开当前服务的编辑器');

[
  'CreditcardIcon',
  'Delete1Icon',
  'FileIcon',
].forEach((icon) => {
  const offenders = [
    'src/pages/Namespace/index.tsx',
    'src/pages/Auth/Principal/UserTable.tsx',
    'src/pages/Auth/Principal/GroupTable.tsx',
    'src/pages/Auth/Principal/RoleTable.tsx',
    'src/pages/Auth/Policy/PolicyTable.tsx',
    'src/pages/Discovery/Services/services.tsx',
    'src/pages/Discovery/Services/alias.tsx',
    'src/pages/Governance/Workbench/index.tsx',
    'src/pages/AI/A2A/index.tsx',
    'src/pages/AI/Mcp/index.tsx',
  ].filter((file) => read(file).includes(icon));
  assert(offenders.length === 0, `${icon} 仍被用于主要操作列：${offenders.join(', ')}`);
});

console.log('Operation button icon rules verified');
