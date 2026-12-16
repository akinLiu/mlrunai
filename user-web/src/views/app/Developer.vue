<template>
  <div class="page dev-page">
    <PageHeader title="Developer" subtitle="Manage API keys, model access and spending limits.">
      <template #actions>
        <router-link to="/app/docs/api"><el-button :icon="Document">API reference</el-button></router-link>
        <el-button type="primary" :icon="Plus" @click="openCreate">Create API key</el-button>
      </template>
    </PageHeader>

    <!-- Base URL & quickstart -->
    <div class="dev-grid">
      <section class="panel endpoint-panel">
        <div class="ep-label">API base URL</div>
        <div class="ep-url-row">
          <code class="ep-url">{{ baseUrl }}</code>
          <el-button size="small" :icon="CopyDocument" @click="copy(baseUrl, 'Base URL copied')">Copy</el-button>
        </div>
        <div class="ep-meta">
          <span class="ep-chip"><el-icon><Lock /></el-icon> Bearer API key</span>
          <span class="ep-chip"><el-icon><Timer /></el-icon> 120 requests / minute per key</span>
          <span class="ep-chip"><el-icon><Coin /></el-icon> Shared wallet balance</span>
        </div>
        <p class="ep-note">
          Authenticate open API requests with <code>Authorization: Bearer sk_live_…</code>. Keys are shown only once at
          creation — store them in a secret manager. Browser-origin calls may need CORS to be enabled on the API.
        </p>
      </section>

      <section class="panel quick-panel">
        <div class="qp-head">
          <div>
            <h3>Quickstart</h3>
            <p class="muted">List models, then submit a task with curl.</p>
          </div>
          <el-button size="small" :icon="CopyDocument" @click="copy(quickstart, 'Quickstart copied')">Copy</el-button>
        </div>
        <pre tabindex="0" class="code-block">{{ quickstart }}</pre>
      </section>
    </div>

    <!-- Keys table -->
    <section class="panel keys-panel">
      <div class="panel-head">
        <div>
          <h3>API keys</h3>
          <p class="muted">Each key can be restricted to specific model versions and capped with a USD spend limit.</p>
        </div>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
      </div>

      <el-alert v-if="error" type="error" show-icon :closable="false" class="mx-20 mb-12">
        <template #title>
          {{ error }}
          <el-button size="small" text type="primary" @click="load">Retry</el-button>
        </template>
      </el-alert>

      <div v-if="loading && !keys.length" class="px-20 pb-20">
        <div v-for="i in 3" :key="i" class="skeleton" style="height: 46px; margin-bottom: 10px" />
      </div>

      <div v-else-if="!keys.length" class="empty-wrap">
        <EmptyState
          icon="Key"
          title="No API keys yet"
          description="Create a key to start using the open API. You can restrict it to specific models and set an optional spend limit."
          compact
        >
          <el-button type="primary" :icon="Plus" @click="openCreate">Create API key</el-button>
        </EmptyState>
      </div>

      <div v-else class="table-scroll">
        <el-table :data="keys" style="width: 100%">
          <el-table-column label="Key" min-width="220">
            <template #default="{ row }">
              <div class="k-name-cell">
                <span class="k-icon" :class="{ revoked: row.status !== 'active' }"><el-icon><Key /></el-icon></span>
                <div class="k-text">
                  <span class="k-name">{{ row.name }}</span>
                  <span class="k-prefix mono">{{ row.prefix }}••••••••</span>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Status" width="110">
            <template #default="{ row }">
              <span class="k-status" :class="row.status === 'active' ? 'active' : 'revoked'">
                <span class="ks-dot" />{{ row.status === 'active' ? 'Active' : row.status === 'revoked' ? 'Revoked' : row.status }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Model access" min-width="190">
            <template #default="{ row }">
              <span v-if="!row.allowed_model_ids || !row.allowed_model_ids.length" class="k-all">All models</span>
              <span v-else class="k-models" :title="allowedLabel(row)">{{ allowedLabel(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Spend limit" width="130" align="right">
            <template #default="{ row }">
              <span v-if="row.spend_limit_micros !== null && row.spend_limit_micros !== undefined" class="mono-num k-limit">
                {{ formatUsd(row.spend_limit_micros) }}
              </span>
              <span v-else class="muted">No limit</span>
            </template>
          </el-table-column>
          <el-table-column label="Last used" width="160">
            <template #default="{ row }">
              <span class="muted small-date">{{ row.last_used_at ? formatDate(row.last_used_at) : 'Never' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Created" width="160">
            <template #default="{ row }">
              <span class="muted small-date">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Actions" width="110" align="right">
            <template #default="{ row }">
              <el-button
                v-if="row.status === 'active'"
                size="small"
                type="danger"
                plain
                :loading="revokingId === row.id"
                @click="revoke(row)"
              >
                Revoke
              </el-button>
              <span v-else class="muted revoked-at">{{ row.revoked_at ? formatDate(row.revoked_at) : 'Revoked' }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>

    <!-- Create key dialog -->
    <el-dialog v-model="createOpen" title="Create API key" width="560px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="createKey">
        <el-form-item label="Key name" required>
          <el-input v-model="form.name" placeholder="e.g. Production backend" maxlength="60" show-word-limit @keyup.enter="createKey" />
        </el-form-item>

        <el-form-item label="Model restrictions">
          <el-select
            v-model="form.allowed_model_ids"
            multiple
            filterable
            collapse-tags
            collapse-tags-tooltip
            :max-collapse-tags="3"
            placeholder="All models (no restriction)"
            class="w-full"
            :loading="catalog.loading"
          >
            <el-option v-for="o in catalog.allVersionOptions" :key="o.value" :label="o.label" :value="o.value">
              <div class="model-opt">
                <span>{{ o.label }}</span>
                <span v-if="!o.version.available" class="mo-off">Unavailable</span>
              </div>
            </el-option>
          </el-select>
          <div class="field-hint">
            Leave empty to allow every model. Select versions to restrict this key (e.g. “Google Imagen · Imagen 4”).
          </div>
        </el-form-item>

        <el-form-item label="Spend limit (USD)">
          <el-input v-model="form.spendLimit" placeholder="No limit" clearable>
            <template #prefix><span class="input-prefix">$</span></template>
            <template #suffix><span class="input-suffix">USD</span></template>
          </el-input>
          <div class="field-hint">
            Optional. Blocks new tasks once settled + in-flight charges would exceed this amount. Stored as micro-USD.
          </div>
          <div v-if="spendError" class="field-error">{{ spendError }}</div>
          <div v-else-if="spendPreview !== null" class="field-preview">= {{ formatUsd(spendPreview) }} ({{ spendPreview.toLocaleString() }} micros)</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">Cancel</el-button>
        <el-button type="primary" :loading="creating" @click="createKey">Create key</el-button>
      </template>
    </el-dialog>

    <!-- Secret shown once dialog -->
    <el-dialog v-model="secretOpen" title="API key created" width="580px" :close-on-click-modal="false" :close-on-press-escape="false" class="secret-dialog">
      <div class="secret-warn">
        <el-icon :size="20"><WarningFilled /></el-icon>
        <div>
          <strong>Copy your secret key now.</strong>
          <p>For security, this full key is shown only once and can't be retrieved again. If you lose it, revoke the key and create a new one.</p>
        </div>
      </div>
      <div class="secret-box">
        <code class="secret-value">{{ createdSecret }}</code>
        <el-button type="primary" :icon="CopyDocument" @click="copy(createdSecret, 'Secret key copied')">Copy</el-button>
      </div>
      <div v-if="createdKey" class="secret-meta">
        <span><span class="muted">Name</span> {{ createdKey.name }}</span>
        <span><span class="muted">Prefix</span> <code class="mono">{{ createdKey.prefix }}</code></span>
      </div>
      <template #footer>
        <el-button type="primary" @click="closeSecret">I've saved my key</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh, CopyDocument, Document, Key } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { apiBaseUrl, errorMessage } from '@/api/http'
import { useCatalogStore } from '@/stores/catalog'
import type { ApiKey } from '@/types'
import { formatDate, formatUsd, usdToMicros } from '@/utils/money'

const catalog = useCatalogStore()
const baseUrl = computed(() => apiBaseUrl())

const keys = ref<ApiKey[]>([])
const loading = ref(false)
const error = ref('')
const revokingId = ref('')

const createOpen = ref(false)
const creating = ref(false)
const form = reactive<{ name: string; allowed_model_ids: string[]; spendLimit: string }>({
  name: '',
  allowed_model_ids: [],
  spendLimit: '',
})

const secretOpen = ref(false)
const createdSecret = ref('')
const createdKey = ref<ApiKey | null>(null)

const quickstart = computed(
  () => `# 1. List the models available to your key
curl -s "${baseUrl.value}/open/v1/models" \\
  -H "Authorization: Bearer $MLRUN_API_KEY"

# 2. Submit a generation task (idempotent)
curl -s -X POST "${baseUrl.value}/open/v1/tasks" \\
  -H "Authorization: Bearer $MLRUN_API_KEY" \\
  -H "Content-Type: application/json" \\
  -H "Idempotency-Key: $(uuidgen)" \\
  -d '{
    "model_version_id": "<version-id-from-step-1>",
    "prompt": "A lighthouse on a cliff at dusk, cinematic",
    "params": {}
  }'

# 3. Poll the task / check your wallet
curl -s "${baseUrl.value}/open/v1/tasks/<task-id>" -H "Authorization: Bearer $MLRUN_API_KEY"
curl -s "${baseUrl.value}/open/v1/wallet" -H "Authorization: Bearer $MLRUN_API_KEY"`,
)

const spendMicros = computed<number | null>(() => {
  const raw = form.spendLimit.trim()
  if (raw === '') return null
  return usdToMicros(raw)
})
const spendError = computed(() => {
  const raw = form.spendLimit.trim()
  if (raw === '') return ''
  if (spendMicros.value === null) return 'Enter a valid USD amount, e.g. 25 or 12.50'
  if (spendMicros.value <= 0) return 'Spend limit must be greater than $0.00'
  return ''
})
const spendPreview = computed(() => (spendError.value ? null : spendMicros.value))

function allowedLabel(k: ApiKey): string {
  const ids = k.allowed_model_ids || []
  if (!ids.length) return 'All models'
  const labels = ids.map((id) => catalog.findVersion(id)?.label || `Version ${id.slice(0, 8)}`)
  if (labels.length <= 2) return labels.join(', ')
  return `${labels.slice(0, 2).join(', ')} +${labels.length - 2} more`
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await webApi.apiKeys()
    keys.value = res?.items || []
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function openCreate() {
  form.name = ''
  form.allowed_model_ids = []
  form.spendLimit = ''
  createOpen.value = true
  if (!catalog.loaded) catalog.load().catch(() => {})
}

async function createKey() {
  if (creating.value) return
  const name = form.name.trim()
  if (!name) {
    ElMessage.warning('Please give the key a name')
    return
  }
  if (spendError.value) {
    ElMessage.warning(spendError.value)
    return
  }
  creating.value = true
  try {
    const res = await webApi.createApiKey({
      name,
      allowed_model_ids: form.allowed_model_ids.length ? form.allowed_model_ids : null,
      spend_limit_micros: spendMicros.value,
    })
    createOpen.value = false
    createdSecret.value = res.secret
    createdKey.value = res.api_key
    secretOpen.value = true
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    creating.value = false
  }
}

function closeSecret() {
  secretOpen.value = false
  createdSecret.value = ''
  createdKey.value = null
}

async function revoke(k: ApiKey) {
  try {
    await ElMessageBox.confirm(
      `Revoke API key "${k.name}" (${k.prefix}…)? Requests using this key will fail immediately. This cannot be undone.`,
      'Revoke API key',
      { confirmButtonText: 'Revoke key', cancelButtonText: 'Cancel', type: 'warning', confirmButtonClass: 'el-button--danger' },
    )
  } catch {
    return
  }
  revokingId.value = k.id
  try {
    await webApi.revokeApiKey(k.id)
    ElMessage.success('API key revoked')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    revokingId.value = ''
  }
}

async function copy(text: string, okMsg: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success(okMsg)
  } catch {
    // Fallback for non-secure contexts
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
      ElMessage.success(okMsg)
    } catch {
      ElMessage.info('Copy is not available — select the text manually.')
    }
  }
}

onMounted(() => {
  load()
  if (!catalog.loaded) catalog.load().catch(() => {})
})
</script>

<style scoped>
.mx-20 {
  margin-left: 20px;
  margin-right: 20px;
}
.mb-12 {
  margin-bottom: 12px;
}
.px-20 {
  padding-left: 20px;
  padding-right: 20px;
}
.pb-20 {
  padding-bottom: 20px;
}
.w-full {
  width: 100%;
}
.dev-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
  gap: 18px;
  margin-bottom: 20px;
  align-items: stretch;
}
.endpoint-panel {
  padding: 22px;
  display: flex;
  flex-direction: column;
}
.ep-label {
  font-size: 12px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-3);
}
.ep-url-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
  flex-wrap: wrap;
}
.ep-url {
  flex: 1;
  min-width: 200px;
  padding: 10px 14px;
  border-radius: 10px;
  background: #07090e;
  border: 1px solid var(--border-2);
  color: #f2bd6d;
  font-size: 14px;
  font-weight: 600;
  overflow-x: auto;
  white-space: nowrap;
}
.ep-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 16px;
}
.ep-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 550;
  color: var(--text-2);
  padding: 5px 10px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-1);
}
.ep-note {
  margin-top: 16px;
  font-size: 13px;
  color: var(--text-3);
  line-height: 1.65;
}
.ep-note code {
  font-size: 12px;
  color: var(--coral-soft);
  background: rgba(255, 255, 255, 0.05);
  padding: 1px 5px;
  border-radius: 5px;
}
.quick-panel {
  padding: 20px 22px;
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.qp-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}
.qp-head h3 {
  font-size: 16px;
  font-weight: 680;
}
.qp-head p {
  margin-top: 2px;
  font-size: 12.5px;
}
.quick-panel .code-block {
  flex: 1;
  font-size: 11.8px;
  line-height: 1.6;
  max-height: none;
  overflow-x: auto;
}
.keys-panel {
  overflow: hidden;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  padding: 20px 22px 14px;
  flex-wrap: wrap;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 680;
}
.panel-head p {
  margin-top: 3px;
  font-size: 13px;
}
.table-scroll {
  overflow-x: auto;
  padding: 0 10px 12px;
}
.empty-wrap {
  padding: 0 20px 16px;
}
.k-name-cell {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.k-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: rgba(230, 162, 60, 0.13);
  color: #f2bd6d;
  flex-shrink: 0;
}
.k-icon.revoked {
  background: rgba(255, 255, 255, 0.05);
  color: var(--text-3);
}
.k-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.k-name {
  font-size: 14px;
  font-weight: 620;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.k-prefix {
  font-size: 11.5px;
  color: var(--text-3);
}
.k-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 650;
  text-transform: capitalize;
  border: 1px solid transparent;
}
.k-status.active {
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.1);
  border-color: rgba(157, 194, 163, 0.26);
}
.k-status.revoked {
  color: var(--text-3);
  background: rgba(255, 255, 255, 0.05);
  border-color: var(--border-2);
}
.ks-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}
.k-all {
  font-size: 12.5px;
  color: var(--text-2);
  padding: 3px 9px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.045);
  border: 1px solid var(--border-1);
}
.k-models {
  display: block;
  font-size: 12.5px;
  color: var(--text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 230px;
}
.k-limit {
  font-weight: 650;
}
.mono-num {
  font-variant-numeric: tabular-nums;
}
.small-date {
  font-size: 12.5px;
  white-space: nowrap;
}
.revoked-at {
  font-size: 11.5px;
}
.model-opt {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.mo-off {
  font-size: 10.5px;
  font-weight: 650;
  color: var(--amber);
}
.field-hint {
  margin-top: 6px;
  font-size: 12px;
  color: var(--text-3);
  line-height: 1.5;
  width: 100%;
}
.field-error {
  margin-top: 5px;
  font-size: 12px;
  color: var(--red);
  width: 100%;
}
.field-preview {
  margin-top: 5px;
  font-size: 12px;
  color: var(--text-2);
  width: 100%;
  font-variant-numeric: tabular-nums;
}
.input-prefix {
  color: var(--text-3);
  font-weight: 600;
}
.input-suffix {
  color: var(--text-4);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.06em;
}
.secret-warn {
  display: flex;
  gap: 11px;
  align-items: flex-start;
  padding: 13px 15px;
  border-radius: 12px;
  background: rgba(227, 178, 100, 0.08);
  border: 1px solid rgba(227, 178, 100, 0.3);
  color: #fde68a;
  margin-bottom: 16px;
}
.secret-warn .el-icon {
  color: var(--amber);
  margin-top: 2px;
  flex-shrink: 0;
}
.secret-warn strong {
  font-size: 14px;
  color: #fef3c7;
}
.secret-warn p {
  margin-top: 3px;
  font-size: 12.5px;
  color: #fde68a;
  opacity: 0.85;
  line-height: 1.55;
}
.secret-box {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 12px;
  background: #07090e;
  border: 1px solid var(--border-2);
  flex-wrap: wrap;
}
.secret-value {
  flex: 1;
  min-width: 200px;
  font-family: var(--font-mono);
  font-size: 13.5px;
  font-weight: 600;
  color: #6ee7b7;
  word-break: break-all;
  user-select: all;
}
.secret-meta {
  display: flex;
  gap: 22px;
  flex-wrap: wrap;
  margin-top: 14px;
  font-size: 13px;
  color: var(--text-1);
}
.secret-meta .muted {
  margin-right: 6px;
  font-size: 12px;
}
@media (max-width: 1000px) {
  .dev-grid {
    grid-template-columns: 1fr;
  }
}
</style>
