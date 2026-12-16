<template>
  <div class="page task-page">
    <!-- Loading -->
    <template v-if="loading && !task">
      <div class="skeleton" style="height: 22px; width: 150px" />
      <div class="skeleton" style="height: 40px; width: 50%; margin-top: 16px" />
      <div class="skeleton" style="height: 110px; width: 100%; margin-top: 24px; border-radius: 18px" />
      <div class="detail-grid" style="margin-top: 20px">
        <div class="skeleton" style="height: 320px; border-radius: 18px" />
        <div class="skeleton" style="height: 320px; border-radius: 18px" />
      </div>
    </template>

    <!-- Load error -->
    <EmptyState v-else-if="loadError && !task" icon="WarningFilled" title="We couldn't load this task" :description="loadError">
      <el-button @click="fetchTask()">Retry</el-button>
      <router-link to="/app/tasks"><el-button type="primary">Back to tasks</el-button></router-link>
    </EmptyState>

    <template v-else-if="task">
      <PageHeader
        :title="`Task #${shortId(task.id, 8)}`"
        :subtitle="task.prompt"
        back-to="/app/tasks"
        back-label="All tasks"
        :eyebrow="task.modality === 'video' ? 'Video generation' : 'Image generation'"
      >
        <template #actions>
          <span v-if="polling" class="live-pill"><span class="live-dot" />Live · polling every 2s</span>
          <el-button :icon="Refresh" :loading="refreshing" @click="fetchTask(true)">Refresh</el-button>
          <el-button :icon="RefreshRight" @click="reuseSettings">Reuse settings</el-button>
          <el-button v-if="cancelable" type="danger" plain :icon="CircleClose" :loading="canceling" @click="cancelTask">
            Cancel task
          </el-button>
        </template>
      </PageHeader>

      <!-- Status hero -->
      <section class="status-hero panel" :class="'st-' + task.status">
        <div class="sh-main">
          <div class="sh-badge-row">
            <span class="sh-spinner" v-if="inFlight" />
            <el-icon v-else-if="task.status === 'succeeded'" class="sh-ic ok" :size="22"><CircleCheckFilled /></el-icon>
            <el-icon v-else-if="task.status === 'verifying'" class="sh-ic warn" :size="22"><WarningFilled /></el-icon>
            <el-icon v-else-if="task.status === 'failed'" class="sh-ic bad" :size="22"><CircleCloseFilled /></el-icon>
            <el-icon v-else class="sh-ic muted" :size="22"><RemoveFilled /></el-icon>
            <StatusTag :status="task.status" size="large" />
            <span v-if="inFlight && task.status !== 'verifying'" class="sh-live-note">Updating automatically…</span>
          </div>
          <h2 class="sh-title">{{ meta.label }}</h2>
          <p class="sh-explain">{{ explanation }}</p>

          <!-- Progress steps -->
          <div class="steps-track" v-if="task.status !== 'failed' && task.status !== 'canceled'">
            <div v-for="(s, i) in progressSteps" :key="s.key" class="pstep" :class="{ done: s.done, current: s.current }">
              <span class="pstep-dot">
                <el-icon v-if="s.done && !s.current" :size="11"><Check /></el-icon>
                <span v-else-if="s.current" class="pstep-pulse" />
              </span>
              <span class="pstep-label">{{ s.label }}</span>
              <span v-if="i < progressSteps.length - 1" class="pstep-line" :class="{ done: s.done && !s.current }" />
            </div>
          </div>
        </div>

        <div class="sh-side">
          <div class="sh-price">
            <div class="shp-label">Price</div>
            <div class="shp-value">{{ formatUsd(task.price_micros) }}</div>
            <div v-if="task.settled_micros > 0" class="shp-sub">Settled {{ formatUsd(task.settled_micros) }}</div>
            <div v-else-if="inFlight" class="shp-sub">On hold until completion</div>
          </div>
        </div>
      </section>

      <!-- Error / verifying callouts -->
      <el-alert v-if="task.status === 'verifying'" type="warning" show-icon :closable="false" class="mt-16">
        <template #title>Result is being verified with the provider</template>
        <template #default>
          The provider didn't return a definitive response. Our team will verify the outcome — your credits stay on
          hold in the meantime and are refunded if the generation did not succeed. No action is needed from you.
        </template>
      </el-alert>
      <el-alert v-else-if="task.status === 'failed'" type="error" show-icon :closable="false" class="mt-16">
        <template #title>
          Generation failed<template v-if="task.error_code"> · {{ task.error_code }}</template>
        </template>
        <template #default>
          {{ task.error_message || 'The provider rejected or could not complete this task.' }}
          Any frozen credits for this task are refunded automatically.
        </template>
      </el-alert>
      <el-alert v-else-if="task.status === 'canceled'" type="info" show-icon :closable="false" class="mt-16">
        <template #title>Task canceled</template>
        <template #default>This task was canceled before execution and its credits were returned to your wallet.</template>
      </el-alert>

      <div class="detail-grid">
        <!-- Left: result, prompt, params -->
        <div class="detail-left">
          <!-- Result -->
          <section class="panel result-panel">
            <div class="panel-head">
              <div>
                <h3>Result</h3>
                <p class="muted">
                  <template v-if="outputs.length">{{ outputs.length }} output{{ outputs.length === 1 ? '' : 's' }} generated</template>
                  <template v-else-if="inFlight">Your result will appear here as soon as it's ready.</template>
                  <template v-else>No outputs were produced.</template>
                </p>
              </div>
            </div>

            <!-- In-flight placeholder -->
            <div v-if="inFlight && !outputs.length" class="result-waiting">
              <div class="wait-orb" :class="task.modality === 'video' ? 'violet' : 'coral'">
                <el-icon :size="30"><component :is="task.modality === 'video' ? 'VideoCamera' : 'Picture'" /></el-icon>
              </div>
              <div class="wait-title">
                {{ task.status === 'verifying' ? 'Waiting for provider verification' : task.status === 'storing' ? 'Saving your result…' : 'Generating your ' + task.modality + '…' }}
              </div>
              <div class="wait-sub">
                {{ task.status === 'queued' || task.status === 'pending'
                  ? 'The task is in the queue and will start as soon as a worker picks it up.'
                  : task.modality === 'video'
                    ? 'Video rendering runs asynchronously and can take a few minutes. This page refreshes automatically every 2 seconds.'
                    : 'This page refreshes automatically every 2 seconds.' }}
              </div>
              <div class="wait-bar"><span /></div>
            </div>

            <!-- Outputs -->
            <div v-else-if="outputs.length" class="outputs">
              <template v-if="task.modality === 'video'">
                <div v-for="(o, i) in outputs" :key="o.asset_id || i" class="video-output">
                  <video :src="o.url" controls playsinline preload="metadata" class="video-player" />
                  <div class="out-bar">
                    <div class="out-info">
                      <span class="out-name">{{ o.filename || `output-${i + 1}.mp4` }}</span>
                      <span class="out-type">{{ o.content_type }}</span>
                    </div>
                    <div class="out-actions">
                      <el-button size="small" :icon="View" @click="openUrl(o.url)">Open</el-button>
                      <el-button size="small" type="primary" :icon="Download" @click="downloadUrl(o.url, o.filename)">Download</el-button>
                    </div>
                  </div>
                </div>
              </template>
              <template v-else>
                <div class="image-outputs">
                  <div v-for="(o, i) in outputs" :key="o.asset_id || i" class="img-output">
                    <button type="button" class="img-wrap" :title="'Open ' + (o.filename || 'image')" @click="openUrl(o.url)">
                      <img :src="o.url" :alt="o.filename || `Output ${i + 1}`" loading="lazy" />
                      <span class="img-open"><el-icon :size="18"><ZoomIn /></el-icon></span>
                    </button>
                    <div class="out-bar">
                      <div class="out-info">
                        <span class="out-name">{{ o.filename || `output-${i + 1}.png` }}</span>
                        <span class="out-type">{{ o.content_type }}</span>
                      </div>
                      <div class="out-actions">
                        <router-link v-if="o.asset_id" :to="{ path: '/app/create/video', query: { reference: o.asset_id, project_id: task.project_id || undefined } }">
                          <el-button size="small">Use in video</el-button>
                        </router-link>
                        <el-button size="small" :icon="View" @click="openUrl(o.url)">Open</el-button>
                        <el-button size="small" type="primary" :icon="Download" @click="downloadUrl(o.url, o.filename)">Download</el-button>
                      </div>
                    </div>
                  </div>
                </div>
              </template>
            </div>

            <!-- No outputs, terminal -->
            <EmptyState
              v-else
              compact
              :icon="task.status === 'failed' ? 'CircleClose' : 'Box'"
              :title="task.status === 'failed' ? 'No result for this task' : 'No outputs'"
              :description="
                task.status === 'failed'
                  ? 'Nothing was generated. You can reuse these settings to try again, or pick a different model.'
                  : 'This task finished without producing any output files.'
              "
            >
              <el-button type="primary" :icon="RefreshRight" @click="reuseSettings">Reuse settings</el-button>
            </EmptyState>
          </section>

          <!-- Prompt -->
          <section class="panel prompt-panel">
            <div class="panel-head">
              <div>
                <h3>Prompt</h3>
              </div>
              <el-button size="small" text :icon="CopyDocument" @click="copyPrompt">Copy</el-button>
            </div>
            <p class="prompt-text">{{ task.prompt }}</p>
          </section>

          <!-- Parameters -->
          <section class="panel params-panel">
            <div class="panel-head">
              <div>
                <h3>Parameters</h3>
                <p class="muted">Values used for this generation.</p>
              </div>
            </div>
            <div v-if="paramEntries.length" class="param-grid">
              <div v-for="[k, v] in paramEntries" :key="k" class="param-item">
                <span class="pi-key">{{ k }}</span>
                <span class="pi-val">{{ formatParam(v) }}</span>
              </div>
            </div>
            <div v-else class="muted px-20 pb-20">No parameters were sent — model defaults were used.</div>
          </section>
        </div>

        <!-- Right: details -->
        <aside class="detail-right">
          <section class="panel meta-panel">
            <div class="panel-head">
              <div>
                <h3>Details</h3>
              </div>
            </div>
            <dl class="meta-list">
              <div class="meta-row">
                <dt>Model</dt>
                <dd>
                  <span class="meta-strong">{{ task.model_name || task.model_slug }}</span>
                  <span class="meta-sub">{{ task.model_version_label || task.model_version }}</span>
                </dd>
              </div>
              <div class="meta-row">
                <dt>Modality</dt>
                <dd><span class="mod-badge" :class="task.modality === 'video' ? 'video' : 'image'">{{ task.modality }}</span></dd>
              </div>
              <div class="meta-row">
                <dt>Project</dt>
                <dd>
                  <router-link v-if="task.project_id" :to="`/app/projects/${task.project_id}`" class="meta-link">
                    <el-icon><Folder /></el-icon> {{ projectName || 'Open project' }}
                  </router-link>
                  <span v-else class="muted">No project</span>
                </dd>
              </div>
              <div class="meta-row">
                <dt>Source</dt>
                <dd class="meta-cap">{{ task.source || 'web' }}</dd>
              </div>
              <div class="meta-row">
                <dt>Price</dt>
                <dd class="meta-strong mono-num">{{ formatUsd(task.price_micros) }} <span class="meta-sub-inline">{{ task.currency || 'USD' }}</span></dd>
              </div>
              <div class="meta-row">
                <dt>Settled</dt>
                <dd class="mono-num">{{ formatUsd(task.settled_micros) }}</dd>
              </div>
              <div class="meta-row">
                <dt>Task ID</dt>
                <dd class="meta-id mono">{{ task.id }}</dd>
              </div>
              <div class="meta-row">
                <dt>Created</dt>
                <dd>{{ formatDate(task.created_at) }}</dd>
              </div>
              <div class="meta-row">
                <dt>Started</dt>
                <dd>{{ formatDate(task.started_at) }}</dd>
              </div>
              <div class="meta-row">
                <dt>Finished</dt>
                <dd>{{ formatDate(task.finished_at) }}</dd>
              </div>
              <div class="meta-row">
                <dt>Duration</dt>
                <dd>{{ duration }}</dd>
              </div>
            </dl>

            <div v-if="task.error_code || task.error_message" class="error-block">
              <div class="eb-title"><el-icon><WarningFilled /></el-icon> Error</div>
              <div v-if="task.error_code" class="eb-code">{{ task.error_code }}</div>
              <div v-if="task.error_message" class="eb-msg">{{ task.error_message }}</div>
            </div>
          </section>

          <!-- Inputs -->
          <section class="panel inputs-panel">
            <div class="panel-head">
              <div>
                <h3>Input assets</h3>
                <p class="muted">{{ inputIds.length ? `${inputIds.length} reference${inputIds.length === 1 ? '' : 's'}` : 'No input assets' }}</p>
              </div>
            </div>
            <div v-if="inputIds.length" class="inputs-list">
              <a
                v-for="id in inputIds"
                :key="id"
                :href="inputAssetMap[id]?.content_url || undefined"
                :target="inputAssetMap[id]?.content_url ? '_blank' : undefined"
                rel="noopener"
                class="input-item"
                :class="{ disabled: !inputAssetMap[id]?.content_url }"
              >
                <span class="in-thumb">
                  <img v-if="inputAssetMap[id]?.content_url && inputAssetMap[id]?.kind === 'image'" :src="inputAssetMap[id]!.content_url" :alt="inputAssetMap[id]!.filename" />
                  <video v-else-if="inputAssetMap[id]?.content_url && inputAssetMap[id]?.kind === 'video'" :src="inputAssetMap[id]!.content_url" muted preload="metadata" />
                  <el-icon v-else><Picture /></el-icon>
                </span>
                <span class="in-info">
                  <span class="in-name">{{ inputAssetMap[id]?.filename || `Asset #${shortId(id, 8)}` }}</span>
                  <span class="in-meta">{{ inputAssetMap[id]?.kind || 'asset' }} · {{ inputAssetMap[id] ? formatBytes(inputAssetMap[id]!.size_bytes) : id }}</span>
                </span>
                <el-icon v-if="inputAssetMap[id]?.content_url" class="in-open"><TopRight /></el-icon>
              </a>
            </div>
            <div v-else class="muted px-20 pb-20">This generation used text only.</div>
          </section>
        </aside>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, RefreshRight, CircleClose, Download, View, CopyDocument } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import StatusTag from '@/components/StatusTag.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { Asset, Task } from '@/types'
import {
  formatBytes,
  formatDate,
  formatDuration,
  formatUsd,
  isCancelable,
  isInFlight,
  isTerminal,
  shortId,
  statusMeta,
} from '@/utils/money'


const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const taskId = computed(() => String(route.params.id || ''))
const task = ref<Task | null>(null)
const loading = ref(false)
const refreshing = ref(false)
const loadError = ref('')
const canceling = ref(false)
const polling = ref(false)
const projectName = ref('')
const inputAssetMap = reactive<Record<string, Asset>>({})

let pollTimer: ReturnType<typeof setInterval> | null = null
let lastStatus = ''

const meta = computed(() => statusMeta(task.value?.status))
const inFlight = computed(() => isInFlight(task.value?.status))
const cancelable = computed(() => isCancelable(task.value?.status))
const outputs = computed(() => task.value?.outputs || [])
const inputIds = computed(() => task.value?.input_asset_ids || [])

const explanation = computed(() => {
  const t = task.value
  if (!t) return ''
  if (t.status === 'verifying') {
    return 'Result is being verified with the provider. Credits remain on hold until verification completes.'
  }
  return meta.value.explanation
})

const duration = computed(() => {
  const t = task.value
  if (!t) return '—'
  if (t.started_at && t.finished_at) return formatDuration(t.started_at, t.finished_at)
  if (t.started_at && inFlight.value) {
    const s = Math.max(0, Math.round((Date.now() - new Date(t.started_at).getTime()) / 1000))
    return `${s}s and counting`
  }
  return '—'
})

interface ProgressStep {
  key: string
  label: string
  done: boolean
  current: boolean
}
const progressSteps = computed<ProgressStep[]>(() => {
  const s = task.value?.status || ''
  const order = ['created', 'queued', 'running', 'storing', 'done']
  const idxMap: Record<string, number> = {
    pending: 1,
    queued: 1,
    running: 2,
    storing: 3,
    succeeded: 4,
    verifying: 2,
  }
  const labels: Record<string, string> = {
    created: 'Created',
    queued: 'Queued',
    running: task.value?.modality === 'video' ? 'Rendering' : 'Generating',
    storing: 'Saving',
    done: 'Completed',
  }
  const cur = idxMap[s] ?? 0
  const allDone = s === 'succeeded'
  return order.map((key, i) => ({
    key,
    label: labels[key],
    done: allDone || i < cur,
    current: !allDone && i === cur,
  }))
})

const paramEntries = computed<[string, unknown][]>(() => {
  const p = task.value?.params
  if (!p || typeof p !== 'object') return []
  return Object.entries(p)
})

function formatParam(v: unknown): string {
  if (typeof v === 'boolean') return v ? 'true' : 'false'
  if (v === null || v === undefined) return '—'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  polling.value = false
}

function startPolling() {
  if (pollTimer) return
  polling.value = true
  pollTimer = setInterval(() => {
    if (document.hidden) return
    fetchTask(true)
  }, 2000)
}

function syncPolling() {
  if (task.value && isInFlight(task.value.status)) startPolling()
  else stopPolling()
}

let requestId = 0
async function fetchTask(manual = false) {
  if (!taskId.value || (manual && refreshing.value)) return
  const current = ++requestId
  if (manual) refreshing.value = true
  else if (!task.value) loading.value = true
  if (!manual) loadError.value = ''
  try {
    const t = await webApi.task(taskId.value)
    if (current !== requestId) return
    const prev = lastStatus
    task.value = t
    lastStatus = t.status
    loadError.value = ''
    if (manual && isTerminal(t.status)) {
      // no toast needed for silent polls, but give feedback on manual refresh errors only
    }
    if (prev && prev !== t.status && isTerminal(t.status)) {
      if (t.status === 'succeeded') ElMessage.success('Generation completed')
      else if (t.status === 'failed') ElMessage.error('Generation failed — any held credits were refunded')
      else if (t.status === 'canceled') ElMessage.info('Task canceled')
      auth.refreshWallet()
    }
    syncPolling()
    if (t.project_id && !projectName.value) loadProjectName(t.project_id)
    if (t.input_asset_ids?.length) loadInputAssets(t.input_asset_ids)
  } catch (e) {
    if (current !== requestId) return
    if (!task.value) {
      loadError.value = errorMessage(e)
    } else if (manual) {
      ElMessage.error(errorMessage(e))
    }
  } finally {
    if (current === requestId) {
      loading.value = false
      refreshing.value = false
    }
  }
}

async function loadProjectName(pid: string) {
  try {
    const p = await webApi.project(pid)
    projectName.value = p.name
  } catch {
    /* non-fatal */
  }
}

async function loadInputAssets(ids: string[]) {
  for (const id of ids) {
    if (inputAssetMap[id]) continue
    try {
      inputAssetMap[id] = await webApi.asset(id)
    } catch {
      /* leave placeholder */
    }
  }
}

async function cancelTask() {
  if (!task.value || canceling.value) return
  try {
    await ElMessageBox.confirm(
      'Cancel this task? It will be removed from the queue and its held credits returned to your wallet.',
      'Cancel task',
      { confirmButtonText: 'Cancel task', cancelButtonText: 'Keep it', type: 'warning' },
    )
  } catch {
    return
  }
  canceling.value = true
  try {
    const updated = await webApi.cancelTask(task.value.id)
    task.value = updated
    lastStatus = updated.status
    ElMessage.success('Task canceled — credits refunded')
    auth.refreshWallet()
    syncPolling()
  } catch (e) {
    ElMessage.error(errorMessage(e))
    // State may have moved on (e.g. TASK_NOT_CANCELABLE) — refresh the task.
    fetchTask(true)
  } finally {
    canceling.value = false
  }
}

function reuseSettings() {
  if (!task.value) return
  const t = task.value
  const mode = t.modality === 'video' ? 'video' : 'image'
  auth.studioDrafts[mode] = {
    model_version_id: t.model_version_id,
    project_id: t.project_id,
    prompt: t.prompt,
    params: t.params || {},
    reference: t.input_asset_ids?.[0],
  }
  router.push('/app/create/' + mode)
}

function openUrl(url: string) {
  if (!url) return
  window.open(url, '_blank', 'noopener')
}

function downloadUrl(url: string, filename?: string) {
  if (!url) return
  const link = document.createElement('a')
  link.href = url
  link.target = '_blank'
  link.rel = 'noopener'
  if (filename) link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
}

async function copyPrompt() {
  if (!task.value) return
  try {
    await navigator.clipboard.writeText(task.value.prompt)
    ElMessage.success('Prompt copied')
  } catch {
    ElMessage.info('Copy is not available in this browser')
  }
}

watch(
  taskId,
  (id, old) => {
    if (id && id !== old) {
      stopPolling()
      task.value = null
      lastStatus = ''
      projectName.value = ''
      for (const k of Object.keys(inputAssetMap)) delete inputAssetMap[k]
      fetchTask()
    }
  },
)

onMounted(() => fetchTask())
onBeforeUnmount(() => {
  requestId++
  stopPolling()
})
</script>

<style scoped>
.task-page {
  max-width: 1320px;
}
.mt-16 {
  margin-top: 16px;
}
.live-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 6px 12px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.08);
  border: 1px solid rgba(157, 194, 163, 0.26);
  white-space: nowrap;
}
.live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--green);
  animation: livePulse 1.6s infinite;
}
@keyframes livePulse {
  0% {
    box-shadow: 0 0 0 0 rgba(157, 194, 163, 0.55);
  }
  70% {
    box-shadow: 0 0 0 6px rgba(157, 194, 163, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(157, 194, 163, 0);
  }
}

/* Status hero */
.status-hero {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 20px;
  padding: 24px 26px;
  position: relative;
  overflow: hidden;
}
.status-hero::before {
  content: '';
  position: absolute;
  inset: 0 0 auto 0;
  height: 3px;
  background: var(--grad-accent);
  opacity: 0.6;
}
.status-hero.st-succeeded::before {
  background: linear-gradient(90deg, #9dc2a3, #93ac9c);
  opacity: 0.9;
}
.status-hero.st-failed::before {
  background: linear-gradient(90deg, #dd7c68, #fb923c);
  opacity: 0.9;
}
.status-hero.st-verifying::before {
  background: linear-gradient(90deg, #e3b264, #f2bd6d);
  opacity: 0.9;
}
.sh-main {
  flex: 1;
  min-width: 0;
}
.sh-badge-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.sh-ic.ok {
  color: var(--green);
}
.sh-ic.warn {
  color: var(--amber);
}
.sh-ic.bad {
  color: var(--red);
}
.sh-ic.muted {
  color: var(--text-3);
}
.sh-spinner {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 2.5px solid rgba(227, 178, 100, 0.25);
  border-top-color: var(--amber);
  animation: spin 0.8s linear infinite;
}
.sh-live-note {
  font-size: 12px;
  color: var(--text-3);
}
.sh-title {
  margin-top: 14px;
  font-size: 26px;
  font-weight: 720;
  letter-spacing: -0.025em;
}
.sh-explain {
  margin-top: 6px;
  font-size: 14px;
  color: var(--text-2);
  max-width: 640px;
  line-height: 1.6;
}
.steps-track {
  display: flex;
  align-items: center;
  margin-top: 22px;
  flex-wrap: wrap;
  gap: 0;
}
.pstep {
  display: flex;
  align-items: center;
  gap: 8px;
  position: relative;
}
.pstep-dot {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: 2px solid var(--border-strong);
  display: grid;
  place-items: center;
  color: #fff;
  background: var(--bg-2);
  flex-shrink: 0;
}
.pstep.done .pstep-dot {
  background: linear-gradient(135deg, #e6a23c, #93ac9c);
  border-color: transparent;
}
.pstep.current .pstep-dot {
  border-color: var(--amber);
  background: rgba(227, 178, 100, 0.12);
}
.pstep-pulse {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--amber);
  animation: pulseGlow 1.2s ease-in-out infinite;
}
.pstep-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-3);
  white-space: nowrap;
}
.pstep.done .pstep-label {
  color: var(--text-2);
}
.pstep.current .pstep-label {
  color: var(--amber);
}
.pstep-line {
  width: 34px;
  height: 2px;
  background: var(--border-2);
  margin: 0 10px;
  border-radius: 2px;
}
.pstep-line.done {
  background: linear-gradient(90deg, #e6a23c, #93ac9c);
}
.sh-side {
  flex-shrink: 0;
  display: flex;
  align-items: center;
}
.sh-price {
  padding: 14px 20px;
  border-radius: 16px;
  background: rgba(0, 0, 0, 0.26);
  border: 1px solid var(--border-2);
  text-align: right;
  min-width: 170px;
}
.shp-label {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--text-3);
}
.shp-value {
  font-size: 26px;
  font-weight: 760;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
  margin-top: 2px;
}
.shp-sub {
  font-size: 11.5px;
  color: var(--text-3);
  margin-top: 2px;
}

/* Grid */
.detail-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 350px;
  gap: 20px;
  margin-top: 20px;
  align-items: start;
}
.detail-left,
.detail-right {
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-width: 0;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 20px 22px 12px;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 680;
}
.panel-head p {
  margin-top: 3px;
  font-size: 13px;
}
.px-20 {
  padding-left: 20px;
  padding-right: 20px;
}
.pb-20 {
  padding-bottom: 20px;
}

/* Result */
.result-panel {
  overflow: hidden;
}
.result-waiting {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  padding: 44px 24px 48px;
}
.wait-orb {
  width: 76px;
  height: 76px;
  border-radius: 24px;
  display: grid;
  place-items: center;
  color: #fff;
  margin-bottom: 18px;
  animation: orbFloat 3s ease-in-out infinite;
}
.wait-orb.coral {
  background: linear-gradient(135deg, #e6a23c, #f2bd6d);
  box-shadow: 0 18px 40px -14px rgba(230, 162, 60, 0.8);
}
.wait-orb.violet {
  background: linear-gradient(135deg, #93ac9c, #93ac9c);
  box-shadow: 0 18px 40px -14px rgba(147, 172, 156, 0.8);
}
@keyframes orbFloat {
  0%, 100% {
    transform: translateY(0);
  }
  50% {
    transform: translateY(-7px);
  }
}
.wait-title {
  font-size: 18px;
  font-weight: 680;
  color: var(--text-1);
}
.wait-sub {
  margin-top: 8px;
  max-width: 440px;
  font-size: 13.5px;
  color: var(--text-3);
  line-height: 1.6;
}
.wait-bar {
  margin-top: 22px;
  width: 220px;
  height: 4px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.08);
  overflow: hidden;
  position: relative;
}
.wait-bar span {
  position: absolute;
  top: 0;
  left: 0;
  height: 100%;
  width: 40%;
  border-radius: 4px;
  background: var(--grad-accent);
  animation: indeterminate 1.5s ease-in-out infinite;
}
@keyframes indeterminate {
  0% {
    left: -40%;
  }
  100% {
    left: 100%;
  }
}
.outputs {
  padding: 4px 22px 24px;
}
.image-outputs {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 16px;
}
.img-output,
.video-output {
  border-radius: 16px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.028);
  border: 1px solid var(--border-1);
}
.img-wrap {
  position: relative;
  display: block;
  width: 100%;
  padding: 0;
  border: none;
  background: #05060a;
  cursor: zoom-in;
  overflow: hidden;
}
.img-wrap img {
  display: block;
  width: 100%;
  max-height: 560px;
  object-fit: contain;
}
.img-open {
  position: absolute;
  right: 10px;
  bottom: 10px;
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: rgba(8, 10, 16, 0.7);
  border: 1px solid rgba(255, 255, 255, 0.2);
  color: #fff;
  opacity: 0;
  transition: opacity 0.15s ease;
  backdrop-filter: blur(6px);
}
.img-wrap:hover .img-open {
  opacity: 1;
}
.video-player {
  display: block;
  width: 100%;
  max-height: 520px;
  background: #05060a;
  border-radius: 0;
}
.out-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 14px;
  flex-wrap: wrap;
}
.out-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.out-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 180px;
}
.out-type {
  font-size: 11px;
  color: var(--text-3);
}
.out-actions {
  flex-wrap: wrap;
  display: flex;
  gap: 6px;
}
.out-actions .el-button {
  margin-left: 0;
}

/* Prompt & params */
.prompt-text {
  padding: 0 22px 22px;
  font-size: 14.5px;
  line-height: 1.7;
  color: var(--text-1);
  white-space: pre-wrap;
  word-break: break-word;
}
.param-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
  gap: 10px;
  padding: 2px 22px 22px;
}
.param-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border-radius: 10px;
  background: rgba(0, 0, 0, 0.22);
  border: 1px solid var(--border-1);
  min-width: 0;
}
.pi-key {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-3);
}
.pi-val {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
  word-break: break-word;
}

/* Meta */
.meta-list {
  margin: 0;
  padding: 0 22px 8px;
}
.meta-row {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  padding: 9px 0;
  border-bottom: 1px dashed var(--border-1);
  font-size: 13.5px;
}
.meta-row:last-child {
  border-bottom: none;
}
.meta-row dt {
  color: var(--text-3);
  flex-shrink: 0;
}
.meta-row dd {
  margin: 0;
  text-align: right;
  color: var(--text-1);
  min-width: 0;
  word-break: break-word;
}
.meta-strong {
  font-weight: 620;
}
.meta-sub {
  display: block;
  font-size: 12px;
  color: var(--text-3);
}
.meta-sub-inline {
  font-size: 11px;
  color: var(--text-3);
  font-weight: 500;
}
.meta-cap {
  text-transform: capitalize;
}
.meta-id {
  font-size: 11px;
  color: var(--text-2);
  word-break: break-all;
  max-width: 190px;
}
.meta-link {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-weight: 600;
}
.mono-num {
  font-variant-numeric: tabular-nums;
}
.error-block {
  margin: 10px 22px 20px;
  padding: 12px 14px;
  border-radius: 12px;
  background: rgba(221, 124, 104, 0.07);
  border: 1px solid rgba(221, 124, 104, 0.28);
}
.eb-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 700;
  color: #fca5a5;
  text-transform: uppercase;
  letter-spacing: 0.08em;
}
.eb-code {
  margin-top: 6px;
  font-family: var(--font-mono);
  font-size: 12px;
  color: #fecaca;
}
.eb-msg {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text-2);
  word-break: break-word;
}
.mod-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 9px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 650;
  text-transform: capitalize;
}
.mod-badge.image {
  color: #f2bd6d;
  background: rgba(230, 162, 60, 0.1);
  border: 1px solid rgba(230, 162, 60, 0.25);
}
.mod-badge.video {
  color: #c4b5fd;
  background: rgba(147, 172, 156, 0.12);
  border: 1px solid rgba(147, 172, 156, 0.3);
}

/* Inputs */
.inputs-list {
  padding: 0 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.input-item {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 8px 10px;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.03);
  border: 1px solid var(--border-1);
  color: var(--text-1);
  transition: border-color 0.15s ease, background 0.15s ease;
}
.input-item:hover {
  border-color: var(--border-strong);
  background: rgba(255, 255, 255, 0.055);
  color: var(--text-1);
}
.input-item.disabled {
  pointer-events: none;
  opacity: 0.75;
}
.in-thumb {
  width: 44px;
  height: 44px;
  border-radius: 9px;
  overflow: hidden;
  background: #07090e;
  display: grid;
  place-items: center;
  color: var(--text-3);
  flex-shrink: 0;
}
.in-thumb img,
.in-thumb video {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.in-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}
.in-name {
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.in-meta {
  font-size: 11.5px;
  color: var(--text-3);
  text-transform: capitalize;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.in-open {
  color: var(--text-3);
  flex-shrink: 0;
}

@media (max-width: 1040px) {
  .detail-grid {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 720px) {
  .status-hero {
    flex-direction: column;
    padding: 20px 18px;
  }
  .sh-side {
    width: 100%;
  }
  .sh-price {
    width: 100%;
    text-align: left;
  }
  .pstep-line {
    width: 16px;
    margin: 0 5px;
  }
  .image-outputs {
    grid-template-columns: 1fr;
  }
}
</style>
