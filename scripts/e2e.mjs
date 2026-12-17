#!/usr/bin/env node
// End-to-end acceptance for MLRun AI: boots fake upstream + both Go APIs on a
// clean E2E database and exercises the main user/admin/worker/Open API flows.
//
// Usage (from repo root):  node scripts/e2e.mjs
// Requires: Docker (postgres service), Go 1.24, Node 22.
// Logs are written to /tmp/mlrunai-e2e/. Exit code 0 = all checks passed.

import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const LOG_DIR = '/tmp/mlrunai-e2e';
const DB_NAME = 'mlrunai_e2e';
const USER_PORT = 18080;
const ADMIN_PORT = 18081;
const E2E_DIR = fs.mkdtempSync('/tmp/mlrunai-e2e-storage-');
fs.mkdirSync(LOG_DIR, { recursive: true });

let passed = 0;
const failures = [];
function check(cond, name, extra) {
  if (cond) {
    passed++;
    console.log(`PASS ${name}`);
  } else {
    failures.push(name);
    console.log(`FAIL ${name}${extra !== undefined ? ': ' + (typeof extra === 'string' ? extra : JSON.stringify(extra)) : ''}`);
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// --- fake upstream provider ------------------------------------------------
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64'
);
const VIDEO = Buffer.concat([Buffer.from([0, 0, 0, 0x18, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6f, 0x6d]), Buffer.alloc(64, 7)]);

const fakeState = { videos: new Map(), videoSeq: 0, pollCalls: new Map() };
const fake = http.createServer((req, res) => {
  const chunks = [];
  req.on('data', (c) => chunks.push(c));
  req.on('end', () => {
    const url = new URL(req.url, 'http://localhost');
    const bodyText = Buffer.concat(chunks).toString('utf8');
    let body = {};
    try { body = bodyText ? JSON.parse(bodyText) : {}; } catch {}
    if (url.pathname === '/images/generations') {
      const prompt = String(body.prompt || '');
      if (prompt.includes('TRIGGER_UNCERTAIN')) {
        req.socket.destroy();
        return;
      }
      if (prompt.includes('TRIGGER_REJECT')) {
        res.writeHead(400, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ error: { message: 'content rejected by fake provider', type: 'invalid_request_error' } }));
        return;
      }
      const n = Math.max(1, Math.min(4, Number(body.n) || 1));
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ data: Array.from({ length: n }, () => ({ b64_json: PNG.toString('base64') })) }));
      return;
    }
    if (url.pathname === '/v1/videos/generations' && req.method === 'POST') {
      const id = 'vid_' + ++fakeState.videoSeq;
      fakeState.videos.set(id, { prompt: body.prompt || '', polls: 0 });
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ id }));
      return;
    }
    if (url.pathname.startsWith('/v1/videos/') && req.method === 'GET') {
      const id = url.pathname.split('/').pop();
      const v = fakeState.videos.get(id);
      if (!v) {
        res.writeHead(404, { 'content-type': 'application/json' });
        res.end(JSON.stringify({ error: { message: 'not found' } }));
        return;
      }
      v.polls++;
      res.writeHead(200, { 'content-type': 'application/json' });
      if (v.polls < 2) {
        res.end(JSON.stringify({ status: 'processing' }));
      } else {
        res.end(JSON.stringify({ status: 'succeeded', video_url: `http://127.0.0.1:${fake.address().port}/media/out.mp4` }));
      }
      return;
    }
    if (url.pathname === '/media/out.mp4') {
      res.writeHead(200, { 'content-type': 'video/mp4' });
      res.end(VIDEO);
      return;
    }
    res.writeHead(404, { 'content-type': 'application/json' });
    res.end(JSON.stringify({ error: { message: 'unknown fake route ' + url.pathname } }));
  });
});

await new Promise((resolve) => fake.listen(0, '127.0.0.1', resolve));
const FAKE_PORT = fake.address().port;
const FAKE_URL = `http://127.0.0.1:${FAKE_PORT}`;

function sh(cmd, args, opts = {}) {
  return spawnSync(cmd, args, { cwd: ROOT, encoding: 'utf8', ...opts });
}

// --- database ---------------------------------------------------------------
function prepareDB() {
  const exists = sh('docker', ['compose', 'exec', '-T', 'postgres', 'psql', '-U', 'mlrunai', '-d', 'mlrunai', '-tAc',
    `SELECT 1 FROM pg_database WHERE datname='${DB_NAME}'`]);
  if (!exists.stdout.includes('1')) {
    const c = sh('docker', ['compose', 'exec', '-T', 'postgres', 'createdb', '-U', 'mlrunai', DB_NAME]);
    if (c.status !== 0) throw new Error('createdb failed: ' + c.stderr);
  }
  const reset = sh('docker', ['compose', 'exec', '-T', 'postgres', 'psql', '-U', 'mlrunai', '-d', DB_NAME, '-v', 'ON_ERROR_STOP=1', '-c',
    'DROP SCHEMA public CASCADE; CREATE SCHEMA public;']);
  if (reset.status !== 0) throw new Error('schema reset failed: ' + reset.stderr);
  for (const f of ['migrations/001_init.sql', 'migrations/002_seed.sql', 'migrations/003_binding_weight.sql']) {
    const sql = fs.readFileSync(path.join(ROOT, f), 'utf8');
    const r = spawnSync('docker', ['compose', 'exec', '-T', 'postgres', 'psql', '-U', 'mlrunai', '-d', DB_NAME, '-v', 'ON_ERROR_STOP=1', '-q'], {
      cwd: ROOT, input: sql, encoding: 'utf8',
    });
    if (r.status !== 0) throw new Error(`apply ${f} failed: ` + r.stderr);
  }
}

// --- build & boot -----------------------------------------------------------
function build(service) {
  const r = spawnSync('go', ['build', '-o', `/tmp/mlrunai-e2e-${service}`, './cmd/server'], {
    cwd: path.join(ROOT, service), encoding: 'utf8',
  });
  if (r.status !== 0) throw new Error(`build ${service} failed: ` + r.stderr);
}

const children = [];
function boot(name, bin, env) {
  const log = fs.openSync(path.join(LOG_DIR, `${name}.log`), 'w');
  const child = spawn(bin, [], { env: { ...process.env, ...env }, stdio: ['ignore', log, log] });
  children.push(child);
  return child;
}
function shutdown() {
  for (const c of children) { try { c.kill('SIGTERM'); } catch {} }
  try { fake.close(); } catch {}
  try { fs.rmSync(E2E_DIR, { recursive: true, force: true }); } catch {}
}
process.on('exit', shutdown);

async function waitHealth(url, timeoutMs = 20000) {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    try {
      const r = await fetch(url + '/health');
      if (r.ok) return;
    } catch {}
    await sleep(150);
  }
  throw new Error('service did not become healthy: ' + url);
}

// --- HTTP helpers -----------------------------------------------------------
async function api(base, method, p, { token, bearer, body, headers = {}, raw } = {}) {
  const h = { ...headers };
  if (token) h.Authorization = `Bearer ${token}`;
  if (bearer) h.Authorization = `Bearer ${bearer}`;
  let payload;
  if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    h['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  const res = await fetch(base + p, { method, headers: h, body: payload });
  if (raw) return res;
  const text = await res.text();
  let json;
  try { json = text ? JSON.parse(text) : null; } catch { json = { raw: text }; }
  return { status: res.status, body: json };
}
const UB = `http://127.0.0.1:${USER_PORT}`;
const AB = `http://127.0.0.1:${ADMIN_PORT}`;
const ADMIN_EMAIL = 'admin-e2e@mlrunai.local';
const ADMIN_PASSWORD = 'Admin12345!';
const SECRETS = {
  CONFIG_ENCRYPTION_KEY: 'e2e-config-encryption-key',
  INTERNAL_API_TOKEN: 'e2e-internal-token',
  USER_JWT_SECRET: 'e2e-user-jwt-secret',
  ADMIN_JWT_SECRET: 'e2e-admin-jwt-secret',
  ASSET_SIGNING_SECRET: 'e2e-asset-signing-secret',
};
async function pollTask(base, p, token) {
  const deadline = Date.now() + 15000;
  let last;
  while (Date.now() < deadline) {
    const r = await api(base, 'GET', p, { token });
    last = r.body?.data;
    if (last && ['succeeded', 'failed', 'canceled', 'verifying'].includes(last.status)) return last;
    await sleep(200);
  }
  return last;
}

try {
  prepareDB();
  build('user-api');
  build('admin-api');

  const userEnv = {
    APP_ENV: 'development',
    DATABASE_URL: `postgres://mlrunai:mlrunai@localhost:5432/${DB_NAME}?sslmode=disable`,
    USER_API_PORT: String(USER_PORT),
    PUBLIC_BASE_URL: UB,
    FRONTEND_BASE_URL: 'http://localhost:5173',
    WORKER_ENABLED: 'true',
    WORKER_POLL_MS: '150',
    TASK_POLL_INTERVAL_SECONDS: '1',
    TASK_MAX_POLL_ATTEMPTS: '20',
    STORAGE_DRIVER: 'local',
    LOCAL_STORAGE_DIR: E2E_DIR,
    RESEND_API_KEY: '',
    ADMIN_EMAIL,
    ADMIN_PASSWORD,
    API_KEY_RATE_LIMIT_PER_MINUTE: '120',
    AUTH_RATE_LIMIT_PER_MINUTE: '1000',
    ...SECRETS,
  };
  const adminEnv = {
    APP_ENV: 'development',
    DATABASE_URL: userEnv.DATABASE_URL,
    ADMIN_API_PORT: String(ADMIN_PORT),
    USER_API_INTERNAL_URL: UB,
    FRONTEND_BASE_URL: 'http://localhost:5174',
    CONFIG_ENCRYPTION_KEY: SECRETS.CONFIG_ENCRYPTION_KEY,
    INTERNAL_API_TOKEN: SECRETS.INTERNAL_API_TOKEN,
    ADMIN_JWT_SECRET: SECRETS.ADMIN_JWT_SECRET,
  };
  boot('user-api', '/tmp/mlrunai-e2e-user-api', userEnv);
  boot('admin-api', '/tmp/mlrunai-e2e-admin-api', adminEnv);
  await waitHealth(UB);
  await waitHealth(AB);

  // 1. admin login + catalog
  let r = await api(AB, 'POST', '/api/admin/auth/login', { body: { email: ADMIN_EMAIL, password: ADMIN_PASSWORD } });
  check(r.status === 200 && r.body?.data?.token, 'admin login (bootstrap super_admin)', r);
  const adminToken = r.body.data.token;
  r = await api(AB, 'GET', '/api/admin/me', { token: adminToken });
  check(r.status === 200 && r.body?.data?.role === 'super_admin', 'admin me returns super_admin', r);

  r = await api(AB, 'GET', '/api/admin/models', { token: adminToken });
  const models = r.body?.data?.items || [];
  const findVert = (slug, version) => {
    const m = models.find((x) => x.slug === slug);
    return { model: m, version: m?.versions?.find((v) => v.version === version) };
  };
  const gpt = findVert('openai-gpt-image', 'gpt-image-1');
  const happy = findVert('happywan-video', 'happywan-v1');
  const imagen = findVert('google-imagen', 'imagen-4');
  check(models.length === 6 && gpt.version && happy.version && imagen.version, 'catalog has 6 seeded models with versions');

  // 2. suppliers / channels / bindings
  r = await api(AB, 'POST', '/api/admin/suppliers', {
    token: adminToken,
    body: { name: 'Fake OpenAI', code: 'fake-openai', protocol: 'openai_images', base_url: FAKE_URL, api_key: 'sk-fake-openai-key-1234', extra_config: {} },
  });
  check(r.status === 201 && r.body?.data?.id, 'create openai_images supplier', r);
  const supOpenAI = r.body.data.id;
  check(!JSON.stringify(r.body).includes('sk-fake-openai-key-1234') && r.body.data.api_key_masked, 'supplier API key masked in response');

  r = await api(AB, 'POST', '/api/admin/suppliers', {
    token: adminToken,
    body: { name: 'Fake Happywan', code: 'fake-happywan', protocol: 'happywan', base_url: FAKE_URL, api_key: 'sk-fake-happy-key-5678', extra_config: { submit_path: '/v1/videos/generations', poll_path: '/v1/videos/{id}' } },
  });
  check(r.status === 201, 'create happywan supplier', r);
  const supHappy = r.body.data.id;

  r = await api(AB, 'POST', '/api/admin/channels', { token: adminToken, body: { supplier_id: supOpenAI, name: 'openai-ch', priority: 10 } });
  check(r.status === 201 && r.body?.data?.id, 'create openai channel', r);
  const chOpenAI = r.body.data.id;
  r = await api(AB, 'POST', '/api/admin/channels', { token: adminToken, body: { supplier_id: supHappy, name: 'happy-ch', priority: 10 } });
  check(r.status === 201 && r.body?.data?.id, 'create happywan channel', r);
  const chHappy = r.body.data.id;

  for (const [versionId, channelId, upstream, name] of [
    [gpt.version.id, chOpenAI, 'gpt-image-1', 'gpt binding'],
    [imagen.version.id, chOpenAI, 'imagen-4', 'imagen binding'],
    [happy.version.id, chHappy, 'happywan-v1', 'happy binding'],
  ]) {
    r = await api(AB, 'POST', `/api/admin/versions/${versionId}/bindings`, {
      token: adminToken, body: { channel_id: channelId, upstream_model_id: upstream, priority: 1, enabled: true },
    });
    check(r.status === 201, `create binding ${name}`, r);
  }

  // 3. register / verify / login user
  const aliceEmail = 'alice-e2e@example.com';
  r = await api(UB, 'POST', '/api/auth/register', { body: { email: aliceEmail, password: 'Passw0rd123', name: 'Alice E2E' } });
  check(r.status === 201 && r.body?.data?.verification_required === true, 'register alice', r);
  const devCode = r.body?.data?.dev_verification_code;
  check(typeof devCode === 'string' && devCode.length === 6, 'dev verification code returned in development');
  const aliceId = r.body.data.user.id;
  r = await api(UB, 'POST', '/api/auth/login', { body: { email: aliceEmail, password: 'Passw0rd123' } });
  check(r.status === 403 && r.body?.error?.code === 'EMAIL_NOT_VERIFIED', 'login before verification rejected', r);
  r = await api(UB, 'POST', '/api/auth/verify-email', { body: { email: aliceEmail, code: devCode } });
  check(r.status === 200, 'verify email', r);
  r = await api(UB, 'POST', '/api/auth/login', { body: { email: aliceEmail, password: 'Passw0rd123' } });
  check(r.status === 200 && r.body?.data?.token, 'login alice after verification', r);
  const aliceToken = r.body.data.token;

  // 4. public/web catalog availability
  r = await api(UB, 'GET', '/api/web/models', { token: aliceToken });
  const webModels = r.body?.data?.items || [];
  const avail = (slug, version) => webModels.find((m) => m.slug === slug)?.versions?.find((v) => v.version === version)?.available;
  check(avail('openai-gpt-image', 'gpt-image-1') === true && avail('happywan-video', 'happywan-v1') === true && avail('openai-dalle', 'dall-e-3') === false,
    'web catalog availability reflects bindings', webModels.map((m) => [m.slug, m.versions.map((v) => [v.version, v.available])]));
  r = await api(UB, 'GET', '/api/public/config');
  check(r.status === 200 && r.body?.data?.platform_name === 'MLRun AI', 'public config', r);

  // 5. wallet before credits = 0; admin grant + idempotency
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.status === 200 && r.body?.data?.available_micros === 0, 'initial wallet is zero', r);
  const grantKey = 'e2e-grant-' + Date.now();
  r = await api(AB, 'POST', `/api/admin/users/${aliceId}/credits`, {
    token: adminToken, body: { amount_micros: 2000000, kind: 'grant', note: 'E2E welcome grant', idempotency_key: grantKey },
  });
  check([200, 201].includes(r.status) && r.body?.data?.wallet?.available_micros === 2000000, 'admin grants 2.00 USD credits', r);
  r = await api(AB, 'POST', `/api/admin/users/${aliceId}/credits`, {
    token: adminToken, body: { amount_micros: 2000000, kind: 'grant', note: 'E2E welcome grant', idempotency_key: grantKey },
  });
  check(r.status === 200, 'credit grant is idempotent (200 on replay)', r);
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.body?.data?.available_micros === 2000000, 'wallet still 2.00 USD after idempotent replay', r);

  // 6. project + asset upload + signed download
  r = await api(UB, 'GET', '/api/web/projects', { token: aliceToken });
  const defaultProj = (r.body?.data?.items || []).find((p) => p.is_default);
  check(!!defaultProj, 'default project exists');
  r = await api(UB, 'POST', '/api/web/projects', { token: aliceToken, body: { name: 'E2E Project', description: 'acceptance' } });
  check(r.status === 201 && r.body?.data?.id, 'create project', r);
  const projId = r.body.data.id;

  const fd = new FormData();
  fd.append('file', new Blob([PNG], { type: 'image/png' }), 'input.png');
  fd.append('project_id', projId);
  r = await api(UB, 'POST', '/api/web/assets', { token: aliceToken, body: fd });
  check(r.status === 201 && r.body?.data?.kind === 'image' && r.body?.data?.content_url, 'upload asset (multipart)', r);
  const asset = r.body.data;
  let dl = await api(UB, 'GET', asset.content_url.replace(UB, ''), { raw: true });
  check(dl.status === 200 && Buffer.from(await dl.arrayBuffer()).equals(PNG), 'signed asset download returns original bytes');

  // 7. sync image task with price rules (gpt-image-1: quality=high +20000, count=2 +40000)
  r = await api(UB, 'POST', '/api/web/tasks', {
    token: aliceToken,
    body: {
      project_id: projId, model_version_id: gpt.version.id, prompt: 'a watercolor fox reading a book',
      params: { size: '1024x1024', quality: 'high', count: '2' },
      idempotency_key: 'e2e-sync-' + Date.now(),
    },
  });
  check(r.status === 201 && r.body?.data?.price_micros === 100000 && r.body?.data?.status === 'queued', 'create image task priced with rules (100000)', r);
  const syncTaskId = r.body.data.id;
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.body?.data?.available_micros === 1900000 && r.body?.data?.frozen_micros === 100000, 'credits frozen on submit', r);
  let task = await pollTask(UB, `/api/web/tasks/${syncTaskId}`, aliceToken);
  check(task?.status === 'succeeded' && task?.settled_micros === 100000 && task?.outputs?.length === 2, 'worker completes sync image task with 2 outputs', task);
  if (task?.outputs?.length) {
    const outRes = await api(UB, 'GET', task.outputs[0].url.replace(UB, ''), { raw: true });
    const outBuf = Buffer.from(await outRes.arrayBuffer());
    check(outRes.status === 200 && outBuf.length === PNG.length && outBuf[0] === 0x89, 'generated output downloadable via signed url');
  }
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.body?.data?.available_micros === 1900000 && r.body?.data?.frozen_micros === 0, 'task settlement releases frozen credits', r);
  r = await api(UB, 'GET', '/api/web/assets?project_id=' + projId, { token: aliceToken });
  check((r.body?.data?.items || []).some((a) => a.source === 'generated'), 'generated assets stored in project', r.body?.data);

  // 8. idempotency
  const idemKey = 'e2e-idem-' + Date.now();
  const idemBody = { project_id: projId, model_version_id: imagen.version.id, prompt: 'idempotent cat', params: { size: '1024x1024', count: '1' }, idempotency_key: idemKey };
  r = await api(UB, 'POST', '/api/web/tasks', { token: aliceToken, body: idemBody });
  check(r.status === 201 && r.body?.data?.id, 'create idempotent task', r);
  const idemTaskId = r.body.data.id;
  r = await api(UB, 'POST', '/api/web/tasks', { token: aliceToken, body: idemBody });
  check(r.status === 200 && r.body?.data?.id === idemTaskId, 'same idempotency key replays original task', r);
  r = await api(UB, 'POST', '/api/web/tasks', { token: aliceToken, body: { ...idemBody, prompt: 'different prompt' } });
  check(r.status === 409 && r.body?.error?.code === 'IDEMPOTENCY_CONFLICT', 'idempotency key with different payload conflicts', r);
  task = await pollTask(UB, `/api/web/tasks/${idemTaskId}`, aliceToken);
  check(task?.status === 'succeeded', 'idempotent task succeeded', task);

  // 9. provider rejection -> failed + refund
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  const beforeReject = r.body.data.available_micros;
  r = await api(UB, 'POST', '/api/web/tasks', { token: aliceToken, body: { project_id: projId, model_version_id: gpt.version.id, prompt: 'TRIGGER_REJECT please fail', params: { size: '1024x1024', quality: 'standard', count: '1' } } });
  check(r.status === 201, 'create task that provider rejects', r);
  task = await pollTask(UB, `/api/web/tasks/${r.body.data.id}`, aliceToken);
  check(task?.status === 'failed' && task?.error_code, 'provider rejection marks task failed', task);
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.body.data.available_micros === beforeReject && r.body.data.frozen_micros === 0, 'rejected task is refunded', r.body.data);

  // 10. provider uncertain -> verifying -> admin refund resolve
  r = await api(UB, 'POST', '/api/web/tasks', { token: aliceToken, body: { project_id: projId, model_version_id: gpt.version.id, prompt: 'TRIGGER_UNCERTAIN now', params: { size: '1024x1024', quality: 'standard', count: '1' } } });
  check(r.status === 201, 'create task with uncertain provider outcome', r);
  const verifyTaskId = r.body.data.id;
  task = await pollTask(UB, `/api/web/tasks/${verifyTaskId}`, aliceToken);
  check(task?.status === 'verifying' && task?.error_code === 'UPSTREAM_RESULT_UNKNOWN', 'uncertain outcome moves task to verifying', task);
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(r.body.data.frozen_micros === 40000, 'verifying task keeps credits frozen', r.body.data);
  r = await api(AB, 'POST', `/api/admin/tasks/${verifyTaskId}/resolve`, { token: adminToken, body: { action: 'refund', note: 'E2E refund' } });
  check(r.status === 200 && r.body?.data?.status === 'failed', 'admin resolves verifying task with refund', r);
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  const afterResolve = r.body.data;
  check(afterResolve.frozen_micros === 0, 'resolve refund releases frozen credits', afterResolve);

  // 11. async video task
  r = await api(UB, 'POST', '/api/web/tasks', {
    token: aliceToken, body: { project_id: projId, model_version_id: happy.version.id, prompt: 'a cat surfing at sunset', params: { aspect_ratio: '16:9', duration: '5', resolution: '720p' } },
  });
  check(r.status === 201 && r.body?.data?.price_micros === 500000, 'create async video task (500000)', r);
  const videoTaskId = r.body.data.id;
  task = await pollTask(UB, `/api/web/tasks/${videoTaskId}`, aliceToken);
  check(task?.status === 'succeeded' && task?.settled_micros === 500000 && task?.outputs?.[0]?.kind === 'video', 'worker polls async video task to success', task);
  if (task?.outputs?.[0]?.url) {
    const vres = await api(UB, 'GET', task.outputs[0].url.replace(UB, ''), { raw: true });
    check(vres.status === 200 && Buffer.from(await vres.arrayBuffer()).equals(VIDEO), 'video output downloadable');
  }
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  const walletAfterVideo = r.body.data;
  check(walletAfterVideo.available_micros === afterResolve.available_micros - 500000 && walletAfterVideo.frozen_micros === 0, 'video settlement debits wallet', walletAfterVideo);

  // 12. API keys + Open API
  r = await api(UB, 'POST', '/api/web/api-keys', {
    token: aliceToken, body: { name: 'E2E video key', allowed_model_ids: [happy.version.id], spend_limit_micros: 600000 },
  });
  check(r.status === 201 && String(r.body?.data?.secret || '').startsWith('sk_live_'), 'create API key with one-time secret', r);
  const keySecret = r.body.data.secret;
  const keyId = r.body.data.api_key.id;
  r = await api(UB, 'GET', '/api/web/api-keys', { token: aliceToken });
  check(!JSON.stringify(r.body).includes(keySecret), 'API key secret not returned again in list');

  r = await api(UB, 'GET', '/open/v1/models', { bearer: keySecret });
  const openModels = r.body?.data?.items || [];
  check(openModels.length === 1 && openModels[0].slug === 'happywan-video', 'open catalog filtered by key allowed_model_ids', openModels.map((m) => m.slug));
  r = await api(UB, 'POST', '/open/v1/tasks', { bearer: keySecret, body: { model_version_id: gpt.version.id, prompt: 'forbidden model' } });
  check(r.status === 403 && r.body?.error?.code === 'MODEL_NOT_ALLOWED', 'open API rejects model outside whitelist', r);

  const openIdem = 'e2e-open-' + Date.now();
  r = await api(UB, 'POST', '/open/v1/tasks', { bearer: keySecret, headers: { 'Idempotency-Key': openIdem }, body: { model_version_id: happy.version.id, prompt: 'open api video' } });
  check(r.status === 201 && r.body?.data?.source === 'api' && r.body?.data?.price_micros === 500000, 'open API creates task using shared wallet', r);
  const openTaskId = r.body.data.id;
  r = await api(UB, 'POST', '/open/v1/tasks', { bearer: keySecret, headers: { 'Idempotency-Key': openIdem }, body: { model_version_id: happy.version.id, prompt: 'open api video' } });
  check(r.status === 200 && r.body?.data?.id === openTaskId, 'open API Idempotency-Key header replay', r);
  r = await api(UB, 'POST', '/open/v1/tasks', { bearer: keySecret, body: { model_version_id: happy.version.id, prompt: 'exceeds spend limit' } });
  check(r.status === 402 && r.body?.error?.code === 'SPEND_LIMIT_EXCEEDED', 'open API spend limit enforced', r);
  task = await pollTask(UB, `/open/v1/tasks/${openTaskId}`, keySecret);
  check(task?.status === 'succeeded', 'open API task succeeds via worker', task);
  r = await api(UB, 'GET', '/open/v1/wallet', { bearer: keySecret });
  check(r.status === 200 && r.body?.data?.currency === 'USD', 'open API wallet endpoint', r);
  r = await api(UB, 'GET', '/open/v1/usage', { bearer: keySecret });
  check(r.status === 200 && (r.body?.data?.items || []).length > 0, 'open API usage ledger', r);

  // 13. ledger sums match wallet
  r = await api(UB, 'GET', '/api/web/wallet/ledger?page=1&page_size=100', { token: aliceToken });
  const entries = r.body?.data?.items || [];
  const sumAvail = entries.reduce((s, e) => s + e.available_delta_micros, 0);
  const sumFrozen = entries.reduce((s, e) => s + e.frozen_delta_micros, 0);
  r = await api(UB, 'GET', '/api/web/wallet', { token: aliceToken });
  check(sumAvail === r.body.data.available_micros && sumFrozen === r.body.data.frozen_micros, 'ledger sums equal wallet balances', { sumAvail, sumFrozen, wallet: r.body.data });

  // 14. cross-user isolation + admin moderation
  const bobEmail = 'bob-e2e@example.com';
  r = await api(UB, 'POST', '/api/auth/register', { body: { email: bobEmail, password: 'Passw0rd123', name: 'Bob' } });
  const bobCode = r.body?.data?.dev_verification_code;
  await api(UB, 'POST', '/api/auth/verify-email', { body: { email: bobEmail, code: bobCode } });
  r = await api(UB, 'POST', '/api/auth/login', { body: { email: bobEmail, password: 'Passw0rd123' } });
  const bobToken = r.body.data.token;
  r = await api(UB, 'GET', `/api/web/tasks/${syncTaskId}`, { token: bobToken });
  check(r.status === 404, 'cross-user task access denied (404)', r);
  r = await api(UB, 'GET', `/api/web/projects/${projId}`, { token: bobToken });
  check(r.status === 404, 'cross-user project access denied (404)', r);

  r = await api(AB, 'PATCH', `/api/admin/users/${aliceId}/status`, { token: adminToken, body: { status: 'disabled' } });
  check(r.status === 200, 'admin disables alice', r);
  r = await api(UB, 'GET', '/api/web/me', { token: aliceToken });
  check(r.status === 401 || r.status === 403, 'disabled user JWT rejected', r);
  r = await api(UB, 'POST', '/api/auth/login', { body: { email: aliceEmail, password: 'Passw0rd123' } });
  check(r.status === 403 && r.body?.error?.code === 'ACCOUNT_DISABLED', 'disabled user cannot login', r);
  r = await api(AB, 'PATCH', `/api/admin/users/${aliceId}/status`, { token: adminToken, body: { status: 'active' } });
  check(r.status === 200, 'admin re-enables alice', r);

  // 15. admin read endpoints / settings / audit
  r = await api(AB, 'GET', '/api/admin/dashboard', { token: adminToken });
  const dash = r.body?.data;
  check(r.status === 200 && dash && dash.users_total >= 2 && dash.tasks_total === 6 && dash.tasks_succeeded === 4 && dash.tasks_failed === 2 && dash.settled_micros === 1140000, 'admin dashboard aggregates', dash && { total: dash.tasks_total, ok: dash.tasks_succeeded, failed: dash.tasks_failed, settled: dash.settled_micros });
  r = await api(AB, 'GET', '/api/admin/tasks?q=' + encodeURIComponent(aliceEmail), { token: adminToken });
  check(r.status === 200 && (r.body?.data?.items || []).every((t) => t.user_email === aliceEmail), 'admin task search by user email', r.body?.data?.total);
  r = await api(AB, 'GET', `/api/admin/tasks/${verifyTaskId}`, { token: adminToken });
  check(r.status === 200 && Array.isArray(r.body?.data?.events) && r.body.data.events.length > 0 && r.body?.data?.supplier_name, 'admin task detail with events and supplier', r);
  r = await api(AB, 'GET', '/api/admin/ledger?page=1&page_size=100', { token: adminToken });
  check(r.status === 200 && (r.body?.data?.items || []).length >= 8, 'admin ledger lists entries', r.body?.data?.total);
  r = await api(AB, 'GET', '/api/admin/audit-logs?page=1&page_size=100', { token: adminToken });
  const actions = (r.body?.data?.items || []).map((a) => a.action);
  check(['supplier.create', 'channel.create', 'binding.create', 'user.credits', 'task.resolve', 'user.status'].every((a) => actions.includes(a)), 'audit logs captured admin mutations', actions);
  r = await api(AB, 'PATCH', '/api/admin/settings', { token: adminToken, body: { platform_name: 'MLRun AI E2E', announcement: 'E2E announcement' } });
  check(r.status === 200, 'admin updates settings', r);
  r = await api(UB, 'GET', '/api/public/config');
  check(r.body?.data?.platform_name === 'MLRun AI E2E' && r.body?.data?.announcement === 'E2E announcement', 'public config reflects updated settings', r.body?.data);
  r = await api(AB, 'PATCH', '/api/admin/settings', { token: adminToken, body: { unknown_key: 1 } });
  check(r.status === 400, 'unknown setting rejected', r);
  r = await api(AB, 'GET', '/api/admin/users', { token: adminToken });
  check(r.status === 200 && (r.body?.data?.items || []).length >= 2, 'admin users list', r.body?.data?.total);
  r = await api(AB, 'GET', `/api/admin/users/${aliceId}`, { token: adminToken });
  check(r.status === 200 && r.body?.data?.wallet && r.body?.data?.api_keys?.length === 1, 'admin user detail', r.body?.data && { keys: r.body.data.api_keys?.length });

  // 16. revoke API key
  r = await api(UB, 'DELETE', `/api/web/api-keys/${keyId}`, { token: aliceToken });
  check(r.status === 200 && r.body?.data?.api_key?.status === 'revoked', 'revoke API key', r);
  r = await api(UB, 'GET', '/open/v1/models', { bearer: keySecret });
  check(r.status === 401 && r.body?.error?.code === 'INVALID_API_KEY', 'revoked API key rejected', r);

} catch (err) {
  failures.push('unexpected error: ' + (err?.stack || err));
  console.log('FAIL unexpected error: ' + (err?.message || err));
}

console.log(`\nSUMMARY: ${passed} passed, ${failures.length} failed`);
if (failures.length) {
  console.log('FAILED CHECKS: ' + failures.join(' | '));
}
console.log('Server logs: ' + LOG_DIR);
shutdown();
process.exit(failures.length ? 1 : 0);
