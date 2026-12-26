import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';

const chart = fileURLToPath(new URL('../../../../deploy/charts/pole', import.meta.url));
const context = 'orbstack';
const pod = 'pole-control-plane-0';
const random = bytes => randomBytes(bytes).toString('hex');

function kubectl(...args) {
  return execFileSync('kubectl', ['--context', context, ...args], { encoding: 'utf8', timeout: 180_000 }).trim();
}

function runningImage(namespace) {
  const status = JSON.parse(kubectl('-n', namespace, 'get', 'pod', pod, '-o', 'json'));
  const container = status.status.containerStatuses.find(item => item.name === 'control-plane');
  assert.ok(container?.ready && container.imageID, `${namespace} 的控制面未就绪`);
  const image = status.spec.containers.find(item => item.name === 'control-plane').image;
  const digest = container.imageID.match(/sha256:[a-f0-9]{64}$/)?.[0];
  assert.ok(digest, '无法识别运行镜像摘要');
  return { image, digest };
}

function install(namespace, image) {
  const tag = image.match(/^pole-control-plane:([\w.-]+)$/)?.[1];
  assert.ok(tag, '需要 OrbStack 本地 pole-control-plane 镜像');
  const values = {
    deploymentMode: 'full',
    global: { clusterName: namespace, environment: 'test' },
    image: { repository: 'pole-control-plane', tag, pullPolicy: 'Never' },
    secrets: {
      create: true, authSalt: random(16), consoleJwtSecret: random(32),
      mysqlRootPassword: random(20), mysqlPassword: random(20),
    },
    controlPlane: { persistence: { size: '2Gi' } },
    mysql: { enabled: true, persistence: { size: '5Gi' } },
    greptimedb: { persistence: { size: '5Gi' } },
  };
  execFileSync('helm', [
    'install', 'pole', chart, '--kube-context', context, '-n', namespace,
    '--values', '-', '--wait', '--timeout', '5m',
  ], { input: JSON.stringify(values), timeout: 360_000, stdio: ['pipe', 'ignore', 'inherit'] });
}

async function forward(namespace, run) {
  const proc = spawn('kubectl', [
    '--context', context, '-n', namespace, 'port-forward', '--address', '127.0.0.1', `pod/${pod}`, ':8080',
  ], { stdio: ['ignore', 'pipe', 'inherit'] });
  const lines = createInterface({ input: proc.stdout });
  const timeout = setTimeout(() => proc.kill(), 15_000);
  try {
    for await (const line of lines) {
      const port = line.match(/^Forwarding from 127\.0\.0\.1:(\d+) -> 8080$/)?.[1];
      if (!port) continue;
      clearTimeout(timeout);
      return await run(`http://127.0.0.1:${port}`);
    }
    throw new Error('临时 Console 端口转发失败');
  } finally {
    clearTimeout(timeout);
    lines.close();
    proc.kill();
  }
}

function remove(namespace, uid) {
  const current = kubectl('get', 'namespace', namespace, '-o', 'jsonpath={.metadata.uid}', '--ignore-not-found');
  if (!current) return;
  assert.equal(current, uid, `命名空间 ${namespace} 的 UID 已变化，停止删除`);
  let volumes;
  try {
    const names = kubectl('-n', namespace, 'get', 'pvc', '-o', 'jsonpath={.items[*].spec.volumeName}');
    volumes = names.split(/\s+/).filter(Boolean);
  } finally {
    kubectl('delete', 'namespace', namespace, '--wait', '--timeout=150s');
  }
  for (const volume of volumes) {
    kubectl('wait', '--for=delete', `pv/${volume}`, '--timeout=90s');
  }
  console.log(`已回收 ${namespace} 和 ${volumes.length} 个存储卷`);
}

export async function withIsolatedConsole(run) {
  const source = runningImage('pole-ui-review');
  const namespace = `pole-editor-e2e-${random(6)}`;
  const uid = kubectl('create', 'namespace', namespace, '-o', 'jsonpath={.metadata.uid}');
  assert.ok(uid);
  console.log(`临时环境 ${namespace} 使用 ${source.image}，${source.digest}`);
  let cleaned = false;
  const cleanup = () => {
    if (cleaned) return;
    cleaned = true;
    try {
      remove(namespace, uid);
    } catch (error) {
      console.error(`无法确认 ${namespace} 已完整回收`);
      throw error;
    }
  };
  const interrupt = () => {
    cleanup();
    process.exit(1);
  };
  process.on('SIGINT', interrupt);
  process.on('SIGTERM', interrupt);
  try {
    install(namespace, source.image);
    assert.deepEqual(runningImage(namespace), source, '临时环境和主环境的运行镜像不一致');
    await forward(namespace, run);
  } finally {
    cleanup();
    process.off('SIGINT', interrupt);
    process.off('SIGTERM', interrupt);
  }
}
