import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { request } from 'playwright-core';

const type = 'VALUE_TYPE_STRING';
const environments = ['default', 'qa'];

export function definition(environment) {
  const groups = [['west', '华西'], ['east', '华东']];
  const value = host => ({ type, value: host });
  return {
    content: Buffer.from('{{{host}}}').toString('base64'),
    format: 'text',
    engine: 'pole-mustache-v1',
    parameters: [{ name: 'host', type, required: true }],
    conditionGroups: groups.map(([id, name]) => ({
      id, name, audience: { conditions: [{ key: 'region', type: 'MATCH_TYPE_EXACT', value: id }] },
    })),
    parameterBindings: [{
      name: 'host', fallback: value(`${environment}.local`),
      bindings: groups.map(([id]) => ({ id: `b${id}`, groupId: id, value: value(`${id}.${environment}.local`) })),
    }],
  };
}

async function untilVisible(read, description) {
  for (let attempt = 0; attempt < 30; attempt++) {
    const result = await read();
    if (result) return result;
    await delay(500);
  }
  throw new Error(`${description}未同步到缓存`);
}

async function verifyState(call, key, releaseId) {
  assert.ok(releaseId, '未读取到灰度版本 ID');
  for (const environment of environments) {
    const qa = environment === 'qa';
    const state = await call('/config/v1/state', {
      key: { ...key, environment }, pageSize: 20, releaseId: qa ? releaseId : '',
    });
    assert.deepEqual(state.activeReleaseIds ?? [], []);
    assert.equal(state.draft.revision, '2');
    assert.equal(state.draft.definition.parameterBindings[0].fallback.value, qa ? 'saved.qa.local' : 'default.local');
    assert.deepEqual((state.releases ?? []).map(item => item.id), qa ? [releaseId] : []);
    if (qa) {
      const release = state.selectedRelease;
      assert.equal(release.id, releaseId);
      assert.equal(release.kind, 'RELEASE_KIND_GRAY');
      assert.equal(release.audience.conditions[0].key, 'CLIENT_IP');
      assert.equal(release.audience.conditions[0].value, '10.0.0.1');
      assert.deepEqual(release.definition, state.draft.definition);
    }
  }
  console.log('独立 API 回读通过，两个环境草稿修订均为 2，仅 qa 有灰度历史，均无生效版本');
}

export async function withFixture(baseURL, run) {
  assert.match(baseURL, /^http:\/\/127\.0\.0\.1:\d+$/);
  const api = await request.newContext({ baseURL, timeout: 10_000, maxRedirects: 0 });
  const credentials = { name: 'editoradmin', password: `E2e@${randomBytes(6).toString('hex')}` };
  const group = `e2e-editor-${randomBytes(5).toString('hex')}`;
  const key = { group, name: 'hello.txt' };
  let headers = {};
  async function call(path, data) {
    const response = await api.fetch(path, { headers, method: data ? 'POST' : 'GET', data });
    const body = await response.json();
    if (path === '/auth/v1/user/login' && body.code === 400312) return null;
    assert.equal(response.status(), 200, `${path} HTTP ${response.status()}，业务码 ${body.code}`);
    assert.equal(body.code, 200000, `${path} 业务码异常`);
    return body.data;
  }
  try {
    await call('/admin/v1/mainuser/create', credentials);
    const user = await untilVisible(() => call('/auth/v1/user/login', credentials), '临时管理员');
    headers = { Authorization: user.token, 'X-Pole-User': user.user_id };
    await call('/core/v1/namespaces', [{ name: 'qa', comment: '编辑器验收', metadata: {} }]);
    await untilVisible(async () => {
      const items = await call('/core/v1/namespaces?offset=0&limit=100');
      return environments.every(env => items.some(item => item.name === env));
    }, '测试环境');
    const { revision } = await call('/config/v1/group-save', { group: { name: group, environments }, expectedRevision: '' });
    assert.ok(revision);
    const { content, format, engine, parameters } = definition('default');
    await call(`/config/v1/file-template-draft?groupRevision=${encodeURIComponent(revision)}`, {
      template: { key, definition: { content, format, engine, parameters }, environments, revision: '0' },
      expectedRevision: '0',
    });
    for (const environment of environments) {
      const saved = await call('/config/v1/draft', {
        key: { ...key, environment }, definition: definition(environment), expectedDraftRevision: '0',
      });
      assert.equal(saved.draft.revision, '1');
    }
    const releaseId = await run(credentials, group);
    await verifyState(call, key, releaseId);
  } finally {
    await api.dispose();
  }
}
