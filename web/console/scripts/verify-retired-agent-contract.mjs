import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';

const read = (path) => readFileSync(path, 'utf8');
const routes = read('src/router/index.ts');
const aiRoutes = read('src/router/modules/ai.ts');
const router = read('src/components/Router/index.tsx');
const configuration = read('src/pages/SystemConfiguration/index.tsx');
const service = read('src/services/system_configuration.ts');
const menu = read('src/layouts/components/Menu.tsx');

assert.doesNotMatch(routes, /modules\/agent|\.\.\.agent\b/);
assert.doesNotMatch(aiRoutes, /path:\s*['"]agent['"]/);
for (const path of ['a2a', 'a2a/detail', 'mcps', 'mcps/detail', 'skills']) {
  assert.ok(aiRoutes.includes(`path: '${path}'`), `保留 AI 路由 ${path}`);
}
assert.match(router, /<Navigate to="\/namespace" replace \/>/);
assert.doesNotMatch(menu, /agent-session-sidebar-host|WorkspaceModeSwitch/);
assert.doesNotMatch(configuration + service, /AgentSystem|console\.agent|AGENT_DOMAIN_PATH/);
assert.match(configuration, /componentSettings\.some\(\(setting\) => setting\.domain === activeDomain\)/);
assert.match(configuration, /getManagedSystemDomain/);
assert.match(configuration, /publishManagedSystemDraft/);
assert.match(configuration, /row\.redacted/);
assert.ok(!existsSync('src/pages/AI/Agent'));
assert.ok(!existsSync('src/services/agent.ts'));
console.log('retired agent and retained AI routes checks passed');
