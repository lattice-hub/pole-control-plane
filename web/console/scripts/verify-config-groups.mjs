import assert from 'node:assert/strict';
import fs from 'node:fs';
import ts from 'typescript';

const source = fs.readFileSync('src/services/unified_config.ts', 'utf8');
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText;
const calls = [];
let repeat = false;
const module = { exports: {} };
new Function('require', 'module', 'exports', compiled)((name) => {
  assert.equal(name, 'utils/request');
  return { apiRequest: async request => {
    calls.push(request);
    if (request.action.endsWith('/groups')) {
      if (repeat) return { items: [], nextAfter: 'stuck' };
      return request.data.after ? { items: [{ name: 'z', environments: ['dev'], revision: '2' }] }
        : { items: [{ name: 'a', environments: ['dev', 'prod'], revision: '1' }], nextAfter: 'a' };
    }
    return {};
  } };
}, module, module.exports);

const api = module.exports;
assert.deepEqual((await api.listAllConfigGroups('dev')).map(group => group.name), ['a', 'z']);
assert.deepEqual(calls.slice(0, 2).map(call => call.data), [{ environment: 'dev', after: '' }, { environment: 'dev', after: 'a' }]);
await api.saveConfigGroup({ name: 'a', environments: ['dev', 'prod'], revision: '9007199254740993' }, '9007199254740993');
assert.equal(calls[2].action, '/config/v1/group-save');
assert.equal(calls[2].data.expectedRevision, '9007199254740993');
await api.deleteConfigGroup('a', '9007199254740993', 'dev');
assert.deepEqual(calls[3].data, { name: 'a', expectedRevision: '9007199254740993', environment: 'dev' });
repeat = true;
await assert.rejects(api.listAllConfigGroups('dev'), /分页游标重复/);
console.log('configuration group pagination and CAS contract passed');
