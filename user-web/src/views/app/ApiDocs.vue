<template>
  <div class="page docs-page">
    <PageHeader
      title="API Reference"
      eyebrow="Developers"
      subtitle="Everything you need to call the MLRun AI open API — models, asset uploads, task creation, polling, wallet and errors."
    >
      <template #actions>
        <el-button :icon="CopyDocument" @click="copyCurl">Copy curl example</el-button>
        <router-link to="/app/developer"><el-button type="primary" :icon="Key">Manage API keys</el-button></router-link>
      </template>
    </PageHeader>

    <div class="docs-grid">
      <!-- TOC -->
      <nav class="toc panel" aria-label="On this page">
        <el-select class="mobile-toc" aria-label="Jump to section" :model-value="activeId" @change="go">
          <el-option v-for="s in sections" :key="s.id" :label="s.label" :value="s.id" />
        </el-select>
        <div class="toc-title">On this page</div>
        <a v-for="s in sections" :key="s.id" :href="`#${s.id}`" class="toc-link" :class="{ active: activeId === s.id }" @click.prevent="go(s.id)">
          {{ s.label }}
        </a>
      </nav>

      <!-- Content -->
      <div class="docs-content">
        <!-- Overview -->
        <section id="overview" class="doc-section panel">
          <h2>Overview</h2>
          <p>
            The open API lets you generate images and videos programmatically using the same models, pricing and wallet
            as the web studio. All endpoints are served by user-api under <code>/open/v1</code>, accept and return JSON,
            and use API key authentication.
          </p>
          <div class="kv-grid">
            <div class="kv">
              <span class="kv-label">Base URL</span>
              <code class="kv-value">{{ baseUrl }}</code>
            </div>
            <div class="kv">
              <span class="kv-label">Content type</span>
              <code class="kv-value">application/json</code>
              <span class="kv-sub">Uploads use multipart/form-data</span>
            </div>
            <div class="kv">
              <span class="kv-label">Amounts</span>
              <code class="kv-value">integer micro-USD</code>
              <span class="kv-sub">1 USD = 1,000,000 micros; fields end in _micros</span>
            </div>
            <div class="kv">
              <span class="kv-label">Timestamps</span>
              <code class="kv-value">RFC 3339 · UTC</code>
            </div>
          </div>
          <p class="p-gap">
            Successful responses wrap the payload in a <code>data</code> envelope:
          </p>
          <pre class="code-block">{
  "data": { ... }
}</pre>
          <p class="p-gap">Errors use the shape below (HTTP status matches the error):</p>
          <pre class="code-block">{
  "error": {
    "code": "INSUFFICIENT_BALANCE",
    "message": "Wallet has insufficient available balance",
    "details": { ... }
  }
}</pre>
          <p class="p-gap">Paginated endpoints return:</p>
          <pre class="code-block">{
  "data": {
    "items": [ ... ],
    "total": 100,
    "page": 1,
    "page_size": 20
  }
}</pre>
        </section>

        <!-- Authentication -->
        <section id="auth" class="doc-section panel">
          <h2>Authentication</h2>
          <p>
            Pass your API key as a bearer token in the <code>Authorization</code> header. Keys start with
            <code>sk_live_</code> and are shown only once when created in the
            <router-link to="/app/developer">Developer</router-link> page.
          </p>
          <pre class="code-block">Authorization: Bearer sk_live_your_secret_key</pre>
          <ul class="doc-list">
            <li>Each key can be restricted to an allowlist of model version IDs. Requests for other versions return <code>403 MODEL_NOT_ALLOWED</code>.</li>
            <li>An optional <code>spend_limit_micros</code> caps <em>settled + in-flight frozen + this task's price</em>; exceeding it returns <code>402 SPEND_LIMIT_EXCEEDED</code>.</li>
            <li>Keys share your wallet balance with the web studio.</li>
            <li>Revoked keys fail immediately with <code>401 INVALID_API_KEY</code>.</li>
            <li>Default rate limit: <strong>120 requests per minute per key</strong>; exceeding it returns <code>429 RATE_LIMITED</code>.</li>
          </ul>
        </section>

        <!-- Models -->
        <section id="models" class="doc-section panel">
          <h3 class="ep-title"><span class="verb get">GET</span> <code>/open/v1/models</code></h3>
          <p>Returns the model catalog filtered to the versions your key is allowed to use. Each version includes its parameter schema, base price, price rules and live availability.</p>
          <pre class="code-block">curl -s "{{ baseUrl }}/open/v1/models" \
  -H "Authorization: Bearer $MLRUN_API_KEY"</pre>
          <details class="resp">
            <summary>Example response</summary>
            <pre class="code-block">{
  "data": {
    "items": [
      {
        "id": "uuid",
        "slug": "google-imagen",
        "name": "Google Imagen",
        "vendor": "Google",
        "modality": "image",
        "description": "...",
        "display_order": 10,
        "versions": [
          {
            "id": "uuid",
            "version": "imagen-4",
            "label": "Imagen 4",
            "capabilities": {},
            "param_schema": [
              { "key": "size", "label": "Size", "type": "select", "required": true,
                "default": "1024x1024", "options": ["1024x1024", "1536x1024"] }
            ],
            "base_price_micros": 40000,
            "price_rules": [{ "param_key": "count", "param_value": "2", "price_micros": 40000 }],
            "available": true
          }
        ]
      }
    ]
  }
}</pre>
          </details>
          <p class="p-gap">
            <code>available</code> is <code>true</code> only when an enabled binding points at an enabled channel with an
            active supplier. Submitting an unavailable version returns <code>422 MODEL_UNAVAILABLE</code>.
          </p>
        </section>

        <!-- Assets -->
        <section id="assets" class="doc-section panel">
          <h3 class="ep-title"><span class="verb post">POST</span> <code>/open/v1/assets</code></h3>
          <p>Upload an input asset (reference image or video) as <code>multipart/form-data</code> with a single <code>file</code> field. Open API uploads do not require project ownership.</p>
          <pre class="code-block">curl -s -X POST "{{ baseUrl }}/open/v1/assets" \
  -H "Authorization: Bearer $MLRUN_API_KEY" \
  -F "file=@./reference.png"</pre>
          <p class="p-gap">Allowed types: <code>image/png</code>, <code>image/jpeg</code>, <code>image/webp</code>, <code>image/gif</code> (detected from content, not just extension); <code>video/mp4</code>, <code>video/webm</code>, <code>video/quicktime</code>.</p>
          <p class="p-gap">The response is an <code>Asset</code> whose <code>id</code> can be passed in <code>input_asset_ids</code>. The <code>content_url</code> is pre-signed for 24 hours. Upload limits: max file size and total storage quota are platform settings; exceeding them returns <code>413 FILE_TOO_LARGE</code>, <code>415 UNSUPPORTED_FILE_TYPE</code> or <code>403 STORAGE_QUOTA_EXCEEDED</code>.</p>
        </section>

        <!-- Create task -->
        <section id="tasks-create" class="doc-section panel">
          <h3 class="ep-title"><span class="verb post">POST</span> <code>/open/v1/tasks</code></h3>
          <p>Create a generation task. The estimated price is frozen from your wallet immediately; the task is queued and executed asynchronously.</p>
          <table class="doc-table">
            <thead>
              <tr><th>Field</th><th>Type</th><th>Description</th></tr>
            </thead>
            <tbody>
              <tr><td><code>model_version_id</code></td><td>string</td><td><strong>Required.</strong> A version <code>id</code> from <code>GET /open/v1/models</code>.</td></tr>
              <tr><td><code>prompt</code></td><td>string</td><td><strong>Required.</strong> Text prompt describing the output.</td></tr>
              <tr><td><code>params</code></td><td>object</td><td>Optional. Keys must exist in the version's <code>param_schema</code>; values are validated and defaults filled.</td></tr>
              <tr><td><code>input_asset_ids</code></td><td>string[]</td><td>Optional. Asset IDs from <code>POST /open/v1/assets</code>.</td></tr>
              <tr><td><code>project_id</code></td><td>string</td><td>Optional. Defaults to your default project.</td></tr>
              <tr><td><code>idempotency_key</code></td><td>string</td><td>Optional. Same key + same request returns the original task; same key + different request returns <code>409 IDEMPOTENCY_CONFLICT</code>.</td></tr>
            </tbody>
          </table>
          <p class="p-gap">
            Prefer the <code>Idempotency-Key</code> header — it takes precedence over the body field. The key is scoped to
            your user, the API source and the key value. Generate a new UUID per distinct submission.
          </p>
          <pre class="code-block">curl -s -X POST "{{ baseUrl }}/open/v1/tasks" \
  -H "Authorization: Bearer $MLRUN_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: 6f1c2a54-6d0e-4b1e-9d0a-2f7b8c9d1e2f" \
  -d '{
    "model_version_id": "VERSION_ID",
    "prompt": "A red fox in a snowy forest at dawn, soft light, 35mm photo",
    "params": { "size": "1024x1024" }
  }'</pre>
          <p class="p-gap">Pricing is <code>base_price_micros + Σ price_rules</code> where a rule applies when <code>String(params[param_key]) === param_value</code>. A task is billed at the price returned in its <code>price_micros</code> field. Submit errors:</p>
          <ul class="doc-list">
            <li><code>400 VALIDATION_ERROR</code> — missing or invalid fields / params.</li>
            <li><code>404 NOT_FOUND</code> — model version, input asset or project doesn't exist.</li>
            <li><code>422 MODEL_UNAVAILABLE</code> — no available supplier channel or version not published.</li>
            <li><code>402 INSUFFICIENT_BALANCE</code> / <code>402 SPEND_LIMIT_EXCEEDED</code> — wallet or key limit reached.</li>
            <li><code>409 IDEMPOTENCY_CONFLICT</code> — key reused with a different payload.</li>
            <li><code>429 CONCURRENCY_LIMIT</code> — too many in-flight tasks for your account or this key.</li>
          </ul>
        </section>

        <!-- Poll task -->
        <section id="tasks-get" class="doc-section panel">
          <h3 class="ep-title"><span class="verb get">GET</span> <code>/open/v1/tasks/:id</code></h3>
          <p>Fetch a task you own. Poll until it reaches a terminal status. Image tasks usually finish in seconds; video tasks are asynchronous and may take several minutes.</p>
          <pre class="code-block">curl -s "{{ baseUrl }}/open/v1/tasks/TASK_ID" \
  -H "Authorization: Bearer $MLRUN_API_KEY"</pre>
          <table class="doc-table">
            <thead>
              <tr><th>Status</th><th>Meaning</th></tr>
            </thead>
            <tbody>
              <tr><td><code>pending</code> / <code>queued</code></td><td>Waiting for a worker. Can be canceled.</td></tr>
              <tr><td><code>running</code></td><td>Provider is generating (or the async provider job is being polled).</td></tr>
              <tr><td><code>storing</code></td><td>Result received; being saved to asset storage.</td></tr>
              <tr><td><code>succeeded</code></td><td>Done. <code>outputs</code> contains asset links; <code>settled_micros</code> is charged.</td></tr>
              <tr><td><code>failed</code></td><td>Failed; held credits refunded. See <code>error_code</code> / <code>error_message</code>.</td></tr>
              <tr><td><code>canceled</code></td><td>Canceled before execution; credits refunded.</td></tr>
              <tr><td><code>verifying</code></td><td>Result unknown at the provider; held credits stay frozen while the team verifies. Not auto-refunded.</td></tr>
            </tbody>
          </table>
          <details class="resp">
            <summary>Example task response</summary>
            <pre class="code-block">{
  "data": {
    "id": "uuid",
    "status": "succeeded",
    "modality": "image",
    "source": "api_key",
    "project_id": "uuid",
    "model_id": "uuid",
    "model_version_id": "uuid",
    "model_slug": "google-imagen",
    "model_version": "imagen-4",
    "model_name": "Google Imagen",
    "model_version_label": "Imagen 4",
    "prompt": "A red fox in a snowy forest at dawn",
    "params": { "size": "1024x1024" },
    "input_asset_ids": [],
    "price_micros": 40000,
    "settled_micros": 40000,
    "currency": "USD",
    "error_code": null,
    "error_message": null,
    "outputs": [
      {
        "asset_id": "uuid",
        "kind": "image",
        "filename": "output-1.png",
        "content_type": "image/png",
        "url": "{{ baseUrl }}/api/files/..."
      }
    ],
    "created_at": "2026-01-01T12:00:00Z",
    "started_at": "2026-01-01T12:00:01Z",
    "finished_at": "2026-01-01T12:00:09Z"
  }
}</pre>
          </details>
        </section>

        <!-- List tasks -->
        <section id="tasks-list" class="doc-section panel">
          <h3 class="ep-title"><span class="verb get">GET</span> <code>/open/v1/tasks</code></h3>
          <p>List tasks belonging to the key's owner, newest first. Query params: <code>page</code>, <code>page_size</code>, <code>status</code> (optional).</p>
          <pre class="code-block">curl -s "{{ baseUrl }}/open/v1/tasks?page=1&page_size=20&status=succeeded" \
  -H "Authorization: Bearer $MLRUN_API_KEY"</pre>
        </section>

        <!-- Cancel -->
        <section id="tasks-cancel" class="doc-section panel">
          <h3 class="ep-title"><span class="verb post">POST</span> <code>/open/v1/tasks/:id/cancel</code></h3>
          <p>Cancel a task in <code>pending</code> or <code>queued</code> status. The held price is refunded to your available balance. Any other status returns <code>409 TASK_NOT_CANCELABLE</code>.</p>
          <pre class="code-block">curl -s -X POST "{{ baseUrl }}/open/v1/tasks/TASK_ID/cancel" \
  -H "Authorization: Bearer $MLRUN_API_KEY"</pre>
        </section>

        <!-- Wallet -->
        <section id="wallet" class="doc-section panel">
          <h3 class="ep-title"><span class="verb get">GET</span> <code>/open/v1/wallet</code></h3>
          <p>Returns the wallet shared with your web account.</p>
          <pre class="code-block">curl -s "{{ baseUrl }}/open/v1/wallet" \
  -H "Authorization: Bearer $MLRUN_API_KEY"

# => { "data": { "available_micros": 2500000, "frozen_micros": 40000, "currency": "USD" } }</pre>
          <p class="p-gap">Check available balance before submitting large batches. Credits are granted by the platform team.</p>
        </section>

        <!-- Usage -->
        <section id="usage" class="doc-section panel">
          <h3 class="ep-title"><span class="verb get">GET</span> <code>/open/v1/usage</code></h3>
          <p>Paginated ledger entries for the key's owner — grants, holds, settlements, refunds and adjustments. Query params: <code>page</code>, <code>page_size</code>.</p>
          <pre class="code-block">curl -s "{{ baseUrl }}/open/v1/usage?page=1&page_size=20" \
  -H "Authorization: Bearer $MLRUN_API_KEY"</pre>
          <p class="p-gap">Each entry has <code>type</code> (<code>grant|freeze|settle|refund|adjust</code>), <code>available_delta_micros</code>, <code>frozen_delta_micros</code>, <code>balance_after_available</code>, <code>balance_after_frozen</code>, <code>reference_type</code>, <code>reference_id</code>, <code>note</code> and <code>created_at</code>.</p>
        </section>

        <!-- Errors -->
        <section id="errors" class="doc-section panel">
          <h2>Error codes</h2>
          <table class="doc-table">
            <thead>
              <tr><th>Code</th><th>HTTP</th><th>Description</th></tr>
            </thead>
            <tbody>
              <tr><td><code>INVALID_API_KEY</code></td><td>401</td><td>Missing, malformed, revoked or unknown API key.</td></tr>
              <tr><td><code>MODEL_NOT_ALLOWED</code></td><td>403</td><td>The key's allowlist doesn't include this model version.</td></tr>
              <tr><td><code>SPEND_LIMIT_EXCEEDED</code></td><td>402</td><td>Settled + in-flight + this task would exceed the key's spend limit.</td></tr>
              <tr><td><code>RATE_LIMITED</code></td><td>429</td><td>Request rate exceeded for this key (default 120/min).</td></tr>
              <tr><td><code>INSUFFICIENT_BALANCE</code></td><td>402</td><td>Wallet available balance is lower than the task price.</td></tr>
              <tr><td><code>CONCURRENCY_LIMIT</code></td><td>429</td><td>Too many in-flight tasks for the account or key.</td></tr>
              <tr><td><code>MODEL_UNAVAILABLE</code></td><td>422</td><td>No enabled supplier channel for this version.</td></tr>
              <tr><td><code>VALIDATION_ERROR</code></td><td>400</td><td>Body, params or query failed validation.</td></tr>
              <tr><td><code>NOT_FOUND</code></td><td>404</td><td>Resource doesn't exist or isn't yours.</td></tr>
              <tr><td><code>IDEMPOTENCY_CONFLICT</code></td><td>409</td><td>Idempotency key reused with a different request.</td></tr>
              <tr><td><code>TASK_NOT_CANCELABLE</code></td><td>409</td><td>Task is no longer pending/queued.</td></tr>
              <tr><td><code>FILE_TOO_LARGE</code></td><td>413</td><td>Upload exceeds the maximum file size.</td></tr>
              <tr><td><code>UNSUPPORTED_FILE_TYPE</code></td><td>415</td><td>File content type isn't allowed.</td></tr>
              <tr><td><code>STORAGE_QUOTA_EXCEEDED</code></td><td>403</td><td>Total stored assets would exceed your storage quota.</td></tr>
            </tbody>
          </table>
        </section>

        <!-- End-to-end -->
        <section id="example" class="doc-section panel">
          <h2>End-to-end example</h2>
          <p>Submit an image task, poll until it finishes, then download the result. Every step uses the same key.</p>
          <pre class="code-block">#!/usr/bin/env bash
set -euo pipefail
API="{{ baseUrl }}"
KEY="$MLRUN_API_KEY"

# 1. Pick an available image version
VERSION_ID=$(curl -s "$API/open/v1/models" -H "Authorization: Bearer $KEY" \
  | jq -r '[.data.items[] | select(.modality=="image") | .versions[] | select(.available)][0].id')

# 2. Create the task (idempotent)
TASK_ID=$(curl -s -X POST "$API/open/v1/tasks" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $(uuidgen | tr 'A-Z' 'a-z')" \
  -d "{\"model_version_id\":\"$VERSION_ID\",\"prompt\":\"A paper lantern drifting over a calm lake at night\"}" \
  | jq -r '.data.id')

# 3. Poll every 2 seconds until terminal
while true; do
  TASK=$(curl -s "$API/open/v1/tasks/$TASK_ID" -H "Authorization: Bearer $KEY")
  STATUS=$(echo "$TASK" | jq -r '.data.status')
  echo "status: $STATUS"
  case "$STATUS" in
    succeeded) echo "$TASK" | jq -r '.data.outputs[].url'; break ;;
    failed|canceled) echo "$TASK" | jq -r '.data.error_message'; exit 1 ;;
    verifying) echo "Awaiting provider verification — check back later"; break ;;
  esac
  sleep 2
done</pre>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { CopyDocument, Key } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { apiBaseUrl } from '@/api/http'

const baseUrl = apiBaseUrl()
const activeId = ref('overview')
let observer: IntersectionObserver | null = null

const sections = [
  { id: 'overview', label: 'Overview' },
  { id: 'auth', label: 'Authentication' },
  { id: 'models', label: 'List models' },
  { id: 'assets', label: 'Upload asset' },
  { id: 'tasks-create', label: 'Create task' },
  { id: 'tasks-get', label: 'Get task' },
  { id: 'tasks-list', label: 'List tasks' },
  { id: 'tasks-cancel', label: 'Cancel task' },
  { id: 'wallet', label: 'Wallet' },
  { id: 'usage', label: 'Usage' },
  { id: 'errors', label: 'Error codes' },
  { id: 'example', label: 'End-to-end example' },
]

function go(id: string) {
  const el = document.getElementById(id)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
    activeId.value = id
  }
}

async function copyCurl() {
  const cmd = `curl -s -X POST "${baseUrl}/open/v1/tasks" \\
  -H "Authorization: Bearer $MLRUN_API_KEY" \\
  -H "Content-Type: application/json" \\
  -H "Idempotency-Key: $(uuidgen)" \\
  -d '{"model_version_id":"VERSION_ID","prompt":"A red fox in a snowy forest at dawn"}'`
  try {
    await navigator.clipboard.writeText(cmd)
    ElMessage.success('curl example copied')
  } catch {
    ElMessage.info('Copy is not available in this browser')
  }
}

onMounted(() => {
  const els = sections.map((s) => document.getElementById(s.id)).filter(Boolean) as HTMLElement[]
  if ('IntersectionObserver' in window && els.length) {
    observer = new IntersectionObserver(
      (entries) => {
        const visible = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
        if (visible[0]?.target?.id) activeId.value = visible[0].target.id
      },
      { rootMargin: '-90px 0px -65% 0px', threshold: 0 },
    )
    els.forEach((el) => observer!.observe(el))
  }
})

onBeforeUnmount(() => {
  observer?.disconnect()
  observer = null
})
</script>

<style scoped>
.docs-page {
  max-width: 1320px;
}
.docs-grid {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 22px;
  align-items: start;
}
.mobile-toc { display: none; }
.toc {
  position: sticky;
  top: calc(var(--topbar-h) + 18px);
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.toc-title {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--text-4);
  padding: 4px 10px 8px;
}
.toc-link {
  padding: 7px 10px;
  border-radius: 9px;
  font-size: 13px;
  font-weight: 550;
  color: var(--text-2);
  border-left: 2px solid transparent;
  transition: background 0.15s ease, color 0.15s ease;
}
.toc-link:hover {
  background: rgba(255, 255, 255, 0.05);
  color: #fff;
}
.toc-link.active {
  color: #fff;
  background: linear-gradient(90deg, rgba(230, 162, 60, 0.15), rgba(147, 172, 156, 0.08));
  border-left-color: var(--coral);
}
.docs-content {
  display: flex;
  flex-direction: column;
  gap: 18px;
  min-width: 0;
}
.doc-section {
  padding: 24px 26px 26px;
  scroll-margin-top: calc(var(--topbar-h) + 18px);
  min-width: 0;
}
.doc-section h2 {
  font-size: 21px;
  font-weight: 700;
  letter-spacing: -0.02em;
  margin-bottom: 12px;
}
.doc-section h3.ep-title {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 16px;
  font-weight: 650;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.ep-title code {
  font-size: 15.5px;
  color: var(--text-1);
  font-weight: 650;
}
.verb {
  font-family: var(--font-mono);
  font-size: 11.5px;
  font-weight: 800;
  letter-spacing: 0.06em;
  padding: 4px 9px;
  border-radius: 7px;
  border: 1px solid transparent;
}
.verb.get {
  color: #7dd3fc;
  background: rgba(147, 172, 156, 0.12);
  border-color: rgba(147, 172, 156, 0.3);
}
.verb.post {
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.12);
  border-color: rgba(157, 194, 163, 0.3);
}
.doc-section p {
  font-size: 14px;
  color: var(--text-2);
  line-height: 1.7;
}
.doc-section p code,
.doc-list code,
.doc-table code {
  font-size: 12.5px;
  color: #f2bd6d;
  background: rgba(230, 162, 60, 0.09);
  border: 1px solid rgba(230, 162, 60, 0.18);
  padding: 1px 6px;
  border-radius: 6px;
  white-space: nowrap;
}
.doc-section .code-block {
  margin-top: 12px;
}
.p-gap {
  margin-top: 14px !important;
}
.kv-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
  margin: 16px 0;
}
.kv {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 14px;
  border-radius: 12px;
  background: rgba(0, 0, 0, 0.22);
  border: 1px solid var(--border-1);
}
.kv-label {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-3);
}
.kv-value {
  font-size: 13px;
  color: var(--text-1);
  word-break: break-all;
}
.kv-sub {
  font-size: 11.5px;
  color: var(--text-3);
}
.doc-list {
  margin: 14px 0 0;
  padding-left: 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 13.5px;
  color: var(--text-2);
  line-height: 1.65;
}
.doc-list li::marker {
  color: var(--coral);
}
.doc-table {
  width: 100%;
  border-collapse: collapse;
  margin-top: 14px;
  font-size: 13.5px;
  display: block;
  overflow-x: auto;
}
.doc-table th {
  text-align: left;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-3);
  padding: 9px 12px;
  background: rgba(255, 255, 255, 0.03);
  border-bottom: 1px solid var(--border-2);
  white-space: nowrap;
}
.doc-table td {
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-1);
  color: var(--text-2);
  vertical-align: top;
  line-height: 1.55;
}
.doc-table td strong {
  color: var(--text-1);
}
.doc-table tr:last-child td {
  border-bottom: none;
}
.resp {
  margin-top: 12px;
  border-radius: 12px;
  border: 1px solid var(--border-1);
  background: rgba(0, 0, 0, 0.16);
  padding: 0 12px;
}
.resp summary {
  cursor: pointer;
  padding: 10px 4px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-2);
  user-select: none;
}
.resp summary:hover {
  color: #fff;
}
.resp .code-block {
  margin: 2px 0 12px;
}
@media (max-width: 960px) {
  .docs-grid {
    grid-template-columns: 1fr;
  }
  .toc {
    position: sticky;
    z-index: 5;
    background: var(--bg-1);
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
    padding: 10px;
  }
  .mobile-toc { display: block; }
  .toc-link, .toc-title {
    display: none;
  }
  .doc-section {
    scroll-margin-top: calc(var(--topbar-h) + 94px);
    padding: 20px 18px 22px;
  }
}
@media (max-width: 640px) {
  .doc-table thead { position: absolute; clip-path: inset(50%); width: 1px; height: 1px; overflow: hidden; }
  .doc-table tbody { display: block; }
  .doc-table tr { display: flex; align-items: baseline; flex-wrap: wrap; gap: 6px 10px; padding: 12px 0; border-bottom: 1px solid var(--border-1); }
  .doc-table td { border: none; padding: 0; overflow-wrap: anywhere; }
  .doc-table td:last-child { width: 100%; }
  .doc-section code { white-space: normal; overflow-wrap: anywhere; }
  .toc { top: var(--topbar-h); }
}
</style>
