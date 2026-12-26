import fs from 'node:fs';
import path from 'node:path';

const root = process.cwd();
const read = (file) => fs.readFileSync(path.join(root, file), 'utf8');
const declarations = (source, selector) => (source.split(`${selector} {`)[1]?.split(/[{}]/, 1)[0] ?? '')
  .split(';').map((declaration) => declaration.trim());
const assert = (condition, message) => {
  if (!condition) throw new Error(message);
};

const fluent = read('src/components/Fluent/index.tsx');
const editorDrawer = read('src/components/EditorDrawer/index.tsx');
const drawer = read('src/pages/Governance/RuleRelease/RuleDetailDrawer.tsx');
const drawerStyle = read('src/pages/Governance/RuleRelease/RuleDetailDrawer.module.less');
const action = read('src/pages/Governance/RuleRelease/RuleStickyAction.tsx');
const publish = read('src/pages/Governance/RuleRelease/PublishForm.tsx');
const publishStyle = read('src/pages/Governance/RuleRelease/PublishForm.module.less');
const laneStyle = read('src/pages/Governance/Router/LaneGroupEditor.module.less');
const routeStyle = read('src/pages/Governance/Router/CustomRouteEditor.module.less');
const securityStyle = read('src/pages/Governance/Security/index.module.less');
const rateLimitTable = read('src/pages/Governance/RateLimit/RateLimitTable.tsx');
const circuitBreakerEditor = read('src/pages/Governance/CircuitBreaker/CircuitBreakerEditor.tsx');

assert(fluent.includes('const resolvedSize = presetSizes[String(size)] || size;')
  && fluent.includes("{ ...style, width: resolvedSize, maxWidth: 'calc(100vw - 32px)' }")
  && /<OverlayDrawer\b[^>]*\bstyle=\{drawerStyle\}/.test(fluent), 'Fluent Drawer must preserve custom governance drawer widths and keep size authoritative');
assert(fluent.includes('<DrawerHeader className={headerClassName}>')
  && fluent.includes('<DrawerBody className={bodyClassName}>')
  && fluent.includes('<DrawerFooter className={footerClassName}>'), 'Fluent Drawer must apply stable layout classes');
assert(fluent.includes('<Dismiss20Regular />'), 'Fluent Drawer must use the Fluent dismiss icon');

assert(drawer.includes('RuleDetailActionHostContext'), 'Rule detail drawer must expose a shared header action host');
assert(drawer.includes("DEFAULT_RULE_DETAIL_DRAWER_SIZE = 'clamp(720px, 52vw, 960px)'"), 'Default rule details must remain narrower than complex editors');
assert(drawer.includes('headerClassName={style.drawerHeader}'), 'Rule detail drawer must own its Fluent header surface');
assert(drawer.includes('bodyClassName={style.drawerBody}'), 'Rule detail drawer must own its Fluent body surface');
assert(action.includes('createPortal(action, actionHost)'), 'Governance actions must render in the shared drawer header');

assert(!drawerStyle.includes('.t-drawer__'), 'Rule detail drawer must not depend on legacy TDesign drawer classes');
assert(!drawerStyle.includes('.t-tabs__'), 'Rule detail drawer must not depend on legacy TDesign tab classes');
assert(drawerStyle.includes("[role='tablist']") && drawerStyle.includes('.fluent-tab-content'), 'Rule detail tabs must use Fluent-owned layout boundaries');
assert(drawerStyle.includes("[class*='_sectionCard_']"), 'Rule detail drawer must normalize legacy editor surfaces');
assert(publish.includes("import EditorDrawer from 'components/EditorDrawer';")
  && /<EditorDrawer\b[^>]*\bbodyClassName=\{style\.drawerBody\}/.test(publish)
  && /footer=\{\s*<div className=\{style\.footerBar\}>/.test(publish), 'Publish form must provide its body class and footer to the shared editor drawer');
assert(editorDrawer.includes("bodyClassName={`${style.body} ${bodyClassName || ''}`}")
  && editorDrawer.includes('footerClassName={style.footer}')
  && editorDrawer.includes('footer={footer}'), 'Shared editor drawer must apply the publish body class and a stable footer class');
assert(!publishStyle.includes('.t-drawer__'), 'Publish drawer must not depend on legacy TDesign drawer classes');
assert(!laneStyle.includes('.t-tabs') && laneStyle.includes('.fluent-tab-content'), 'Lane editor tabs must use Fluent-owned layout boundaries');
const boundedEditorHeight = 'height: calc(100vh - 158px)';
assert(declarations(laneStyle, '.editorBody').includes(boundedEditorHeight)
  && declarations(laneStyle, '.formPane').includes('overflow: auto'), 'Lane editor must retain its bounded, scrollable form pane');

const routeOwnsScroll = ['.editorBody', '.routeEditorShell', '.formPane'].some((selector) =>
  declarations(routeStyle, selector).some((declaration) => /^overflow(?:-y)?:\s*(?:auto|scroll|hidden|clip)$/.test(declaration)));
if (routeOwnsScroll) {
  assert(declarations(routeStyle, '.editorBody').includes(boundedEditorHeight)
    && declarations(routeStyle, '.formPane').includes('overflow: auto'), 'Route editor with local scrolling must retain its bounded, scrollable form pane');
} else {
  const routeTable = read('src/pages/Governance/Router/CustomRoute.tsx');
  const ruleTabs = read('src/pages/Governance/RuleRelease/RuleTabs.tsx');
  const tabsStyle = drawerStyle.match(/^\.tabs \{[\s\S]*?^\}/m)?.[0] ?? '';
  const tabContent = declarations(tabsStyle, '> :global(.fluent-tab-content)');
  assert(/<RuleDetailDrawer\b[\s\S]*?<RuleTabs\b[\s\S]*?<CustomRouteEditor\b[\s\S]*?<\/RuleDetailDrawer>/.test(routeTable)
    && ruleTabs.includes('<Tabs className={style.tabs}')
    && ruleTabs.includes('<div className={style.viewPane}>{props.view}</div>')
    && fluent.includes('className="fluent-tab-content"')
    && /<div className=\{style\.body\}>\s*\{children\}/.test(drawer)
    && declarations(drawerStyle, '.body').includes('height: 100%')
    && declarations(tabsStyle, '.tabs').includes('height: 100%')
    && declarations(tabsStyle, '.tabs').includes('display: flex')
    && declarations(tabsStyle, '.tabs').includes('flex-direction: column')
    && tabContent.includes('flex: 1 1 auto')
    && tabContent.includes('min-height: 0')
    && tabContent.includes('overflow: auto'), 'Route editor without local scrolling must use the bounded, scrollable rule tabs');
}
assert(securityStyle.includes('.ruleWorkspace') && securityStyle.includes('min-width: 0'), 'Direct-page security editors must use a fluid page boundary instead of a drawer-only fixed height');
assert(rateLimitTable.includes('size={WIDE_RULE_DETAIL_DRAWER_SIZE}'), 'Rate-limit details must use the same wide drawer in direct and workbench entrypoints');
assert(circuitBreakerEditor.includes("op === 'create' || viewRule?.editable !== false"), 'Circuit-breaker actions must remain available unless the API explicitly denies editing');

console.log('Fluent governance drawer layout contracts verified');
