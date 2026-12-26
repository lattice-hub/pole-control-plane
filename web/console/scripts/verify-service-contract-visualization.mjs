import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const componentFile = path.join(
  root,
  'src/pages/Discovery/Services/Instance/ServiceContractPanel.tsx',
);
const styleFile = path.join(
  root,
  'src/pages/Discovery/Services/Instance/ServiceContractPanel.module.less',
);

assert.ok(fs.existsSync(componentFile), '服务详情必须提供独立的服务契约展示组件');
assert.ok(fs.existsSync(styleFile), '服务契约展示组件必须使用独立样式，避免污染服务详情页');

const component = fs.readFileSync(componentFile, 'utf8');
const fluent = fs.readFileSync(path.join(root, 'src/components/Fluent/index.tsx'), 'utf8');
const style = fs.readFileSync(styleFile, 'utf8');

assert.match(
  component,
  /from ['"]components\/Fluent['"]/,
  '服务契约展示必须复用 Fluent 适配层',
);
assert.match(
  component,
  /describeGovernanceServiceContracts|DescribeGovernanceServiceContracts/,
  '服务契约展示必须使用 service.ts 导出的契约查询函数',
);
assert.match(
  component,
  /describeGovernanceServiceContractVersions|DescribeGovernanceServiceContractVersions/,
  '服务契约展示必须使用 service.ts 导出的版本查询函数',
);

for (const protocol of ['HTTP / OpenAPI', 'Dubbo', 'gRPC', 'Thrift']) {
  assert.match(component, new RegExp(protocol.replace('/', '\\/')), `必须展示 ${protocol} 协议标签`);
}

for (const anchor of [
  '契约定义',
  '契约版本',
  '接口清单',
  '原始契约',
  '加载服务契约中',
  '服务契约加载失败',
  '暂无服务契约',
]) {
  assert.match(component, new RegExp(anchor), `服务契约组件必须覆盖“${anchor}”`);
}

assert.match(
  component,
  /protocolOperationLabel/,
  '接口行必须通过协议化文案函数解释 path/method',
);
assert.match(
  component,
  /selectedContractId/,
  '同一服务存在多个契约时必须允许选择契约',
);
assert.match(
  component,
  /selectedVersion/,
  '同一契约存在多个版本时必须允许选择版本',
);
const viewTabsStart = component.indexOf('className={style.viewTabs}');
const viewTabsEnd = component.indexOf('</div>', viewTabsStart);
assert.ok(viewTabsStart >= 0 && viewTabsEnd > viewTabsStart, '必须能定位契约视图切换');
const viewTabs = component.slice(viewTabsStart, viewTabsEnd);
assert.match(viewTabs, /role="tablist"[^>]*aria-label="契约展示方式"/,
  '视图切换必须提供有名称的 tablist');
for (const view of ['interfaces', 'raw']) {
  assert.match(viewTabs, new RegExp(`<Button\\s+role="tab"\\s+aria-selected=\\{activeView === '${view}'\\}[\\s\\S]*?onClick=\\{\\(\\) => setActiveView\\('${view}'\\)\\}`),
    `${view} 页签必须展示选中状态并切换到对应视图`);
}
assert.match(component, /role="tabpanel" aria-label="接口清单"/,
  '接口清单必须暴露有名称的视图面板');
assert.match(component, /role="tabpanel" aria-label="原始契约"/,
  '原始契约必须暴露有名称的视图面板');
assert.match(
  component,
  /<pre[\s\S]*selectedContract\?\.content/,
  '原始契约必须以保留格式的代码区域展示',
);
assert.match(
  component,
  /selectedOperation/,
  '接口清单必须维护当前选中的接口，不能停留在不可交互的静态摘要',
);
const interfaceRowsStart = component.indexOf('interfaces.map((operation, index) => (');
const interfaceRowsEnd = component.indexOf('</Button>', interfaceRowsStart);
assert.ok(interfaceRowsStart >= 0 && interfaceRowsEnd > interfaceRowsStart, '必须能定位接口行按钮');
const interfaceRow = component.slice(interfaceRowsStart, interfaceRowsEnd);
assert.match(interfaceRow, /<Button\s+[\s\S]*type="button"[\s\S]*className=\{style\.interfaceRow\}/,
  '每个接口必须使用 Fluent 按钮作为可操作行');
assert.match(interfaceRow, /aria-label=\{`查看接口详情：\$\{protocolOperationLabel\(selectedContract\?\.protocol, operation\)\}`\}/,
  '接口行必须提供包含当前接口标识的可访问名称');
assert.match(interfaceRow, /onClick=\{\(\) => setSelectedOperation\(operation\)\}/,
  '接口行必须以当前接口打开详情');
assert.match(component, /import \{[^}]*\bButton\b[^}]*\} from 'components\/Fluent';/,
  '接口行按钮必须来自共享 Fluent 适配层');
const fluentButtonStart = fluent.indexOf('export const Button = React.forwardRef');
const fluentButtonEnd = fluent.indexOf("Button.displayName = 'Button';", fluentButtonStart);
assert.ok(fluentButtonStart >= 0 && fluentButtonEnd > fluentButtonStart, '必须能定位共享 Fluent 按钮');
const fluentButton = fluent.slice(fluentButtonStart, fluentButtonEnd);
assert.match(fluent, /Button as FluentButton,[\s\S]*from '@fluentui\/react-components'/,
  '共享按钮必须使用 Fluent UI 按钮');
assert.match(fluentButton, /\.\.\.rest\s*\} = props;[\s\S]*<FluentButton\s+\{\.\.\.rest\}/,
  '共享 Fluent 按钮必须透传其余原生按钮属性');
const buttonProps = fluentButton.slice(0, fluentButton.indexOf('} = props;'));
assert.doesNotMatch(buttonProps, /\bonClick\b|\btype\b|['"]aria-label['"]/,
  '共享 Fluent 按钮不能截留 type、可访问名称或点击处理器');
assert.match(
  component,
  /<Drawer[\s\S]*header="接口详情"[\s\S]*visible=\{Boolean\(selectedOperation\)\}[\s\S]*onClose=\{\(\) => setSelectedOperation\(null\)\}/,
  '选择接口后必须由同一个 selectedOperation 状态打开并关闭详情区域',
);
assert.match(
  component,
  /Dubbo 元数据/,
  'Dubbo 契约详情必须显式展示原生元数据，而不是只显示通用 IDL',
);
assert.match(
  component,
  /dubboMetadataFields\(selectedContract, selectedOperation\)/,
  'Dubbo 元数据必须绑定当前接口的原生片段，不能只读取契约级 metadata',
);
assert.match(
  component,
  /operationNativeMetadata/,
  'Dubbo application snapshot 的接口级 params 必须进入详情投影',
);

assert.match(
  style,
  /\.panel[\s\S]*display: grid/,
  '服务契约面板必须建立独立布局',
);
assert.match(
  style,
  /\.protocolGrid[\s\S]*grid-template-columns: repeat\(4, minmax\(0, 1fr\)\)/,
  '四类协议能力必须在宽屏保持稳定四列展示',
);
assert.match(
  style,
  /\.rawContent[\s\S]*overflow: auto[\s\S]*font-family:/,
  '原始契约需要独立滚动并使用等宽字体',
);
assert.match(
  style,
  /@media \(max-width: 760px\)[\s\S]*\.protocolGrid[\s\S]*grid-template-columns: repeat\(2, minmax\(0, 1fr\)\)/,
  '窄屏下四协议标签必须收敛为两列',
);

console.log('service contract visualization verification passed');
