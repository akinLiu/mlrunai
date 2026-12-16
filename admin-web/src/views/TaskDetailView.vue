<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh, View } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { AdminTaskDetail, TaskEvent, TaskOutput } from '@/types'
import { formatUsd } from '@/utils/money'
import {
  formatDate,
  modalityType,
  shortId,
  taskStatusType,
  titleCase,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CopyId from '@/components/CopyId.vue'
import JsonBlock from '@/components/JsonBlock.vue'
import InlineError from '@/components/InlineError.vue'

interface ErrInfo {
  code?: string
  message: string
}

const route = useRoute()
const router = useRouter()

const task = ref<AdminTaskDetail | null>(null)
const loading = ref(false)
const error = ref<ErrInfo | null>(null)
const actionError = ref<ErrInfo | null>(null)

const resolveOpen = ref(false)
const resolveAction = ref<'refund' | 'write_off'>('refund')
const resolveNote = ref('')
const resolving = ref(false)
const resolveError = ref<ErrInfo | null>(null)
const brokenOutputs = ref<Record<string, boolean>>({})

const taskId = computed(() => String(route.params.id ?? ''))
const isVerifying = computed(() => task.value?.status === 'verifying')

let requestSeq = 0

async function load(silent = false): Promise<void> {
  const id = taskId.value
  if (!id) return
  const seq = ++requestSeq
  if (!silent) loading.value = true
  error.value = null
  try {
    const res = await adminApi.getTask(id)
    if (seq !== requestSeq) return
    task.value = res
  } catch (e) {
    if (seq !== requestSeq) return
    if (!silent) task.value = null
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load this task.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

onMounted(() => load())
watch(taskId, () => {
  task.value = null
  actionError.value = null
  brokenOutputs.value = {}
  void load()
})

const events = computed<TaskEvent[]>(() => (Array.isArray(task.value?.events) ? (task.value?.events as TaskEvent[]) : []))
const outputs = computed<TaskOutput[]>(() => (Array.isArray(task.value?.outputs) ? (task.value?.outputs as TaskOutput[]) : []))
const inputAssetIds = computed<string[]>(() => {
  const ids = task.value?.input_asset_ids
  return Array.isArray(ids) ? ids : []
})

const promptText = computed(() => (task.value?.prompt ?? '').trim())

const subtitle = computed(() => {
  const t = task.value
  if (!t) return 'Full task record, snapshots, events and outputs.'
  return `Created ${formatDate(t.created_at)} by ${t.user_email || 'unknown user'}`
})

const headerTitle = computed(() => (task.value ? `Task ${shortId(task.value.id, 10)}` : 'Task Detail'))

function timelineType(status: string): 'primary' | 'success' | 'warning' | 'danger' | 'info' {
  const t = taskStatusType(status)
  return t === 'success' || t === 'warning' || t === 'danger' || t === 'primary' ? t : 'info'
}

function modelTitle(t: AdminTaskDetail): string {
  return t.model_name || t.model_slug || '—'
}

function versionText(t: AdminTaskDetail): string {
  const label = t.model_version_label || ''
  const version = t.model_version || ''
  if (label && version) return `${label} (${version})`
  return label || version || '—'
}

function isImageOutput(o: TaskOutput): boolean {
  return o.kind === 'image' || (o.content_type || '').startsWith('image/')
}

function isVideoOutput(o: TaskOutput): boolean {
  return o.kind === 'video' || (o.content_type || '').startsWith('video/')
}

function outputKey(o: TaskOutput): string {
  return o.asset_id || o.url || o.filename
}

function markBroken(o: TaskOutput): void {
  brokenOutputs.value = { ...brokenOutputs.value, [outputKey(o)]: true }
}

function openResolve(): void {
  resolveAction.value = 'refund'
  resolveNote.value = ''
  resolveError.value = null
  resolveOpen.value = true
}

async function submitResolve(): Promise<void> {
  const t = task.value
  if (!t || resolving.value) return
  resolving.value = true
  resolveError.value = null
  try {
    await adminApi.resolveTask(t.id, resolveAction.value, resolveNote.value)
    ElMessage.success(
      resolveAction.value === 'refund'
        ? 'Task resolved — marked failed and the frozen amount was refunded.'
        : 'Task resolved — marked failed and written off (no refund).',
    )
    resolveOpen.value = false
    await load(true)
  } catch (e) {
    resolveError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not resolve the task.'),
    }
    // If the task is no longer verifying (409 INVALID_TASK_STATE), refresh so the page reflects reality.
    if (isApiError(e) && (e.status === 409 || e.code === 'INVALID_TASK_STATE')) {
      await load(true)
    }
  } finally {
    resolving.value = false
  }
}
</script>

<template>
  <div class="page">
    <PageHeader eyebrow="Tasks" :title="headerTitle" :subtitle="subtitle">
      <template #badge>
        <template v-if="task">
          <StatusTag
            :label="titleCase(task.status)"
            :type="taskStatusType(task.status)"
            :effect="task.status === 'verifying' ? 'dark' : 'light'"
            dot
          />
          <StatusTag :label="titleCase(task.modality)" :type="modalityType(task.modality)" />
        </template>
      </template>
      <template #actions>
        <el-button :icon="ArrowLeft" @click="router.push('/tasks')">Back to tasks</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
        <el-button v-if="isVerifying" type="warning" :icon="View" @click="openResolve">Resolve task</el-button>
      </template>
    </PageHeader>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load task"
      @retry="load()"
    />
    <ErrorBanner
      v-if="actionError"
      :message="actionError.message"
      :code="actionError.code"
      :show-retry="false"
      title="Action failed"
    />

    <div v-if="loading && !task" class="card">
      <LoadingState label="Loading task…" />
    </div>

    <div v-else-if="!task && error" class="card">
      <EmptyState icon="Tickets" title="Task unavailable" :description="error.message">
        <el-button type="primary" @click="router.push('/tasks')">Back to tasks</el-button>
      </EmptyState>
    </div>

    <template v-else-if="task">
      <div v-if="isVerifying" class="verifying-banner" role="status">
        <div class="verifying-banner__icon"><el-icon><WarningFilled /></el-icon></div>
        <div class="verifying-banner__body">
          <div class="verifying-banner__title">Upstream result unknown — manual resolution required</div>
          <p>
            The provider did not return a definitive result (for example a network error or timeout). The task is held
            in <code>verifying</code> and the frozen amount is <strong>not</strong> refunded automatically. Check the
            supplier for the outcome, then resolve the task:
          </p>
          <ul>
            <li><strong>Refund</strong> — mark the task failed and return the frozen price to the user's available balance.</li>
            <li><strong>Write-off</strong> — mark the task failed and keep the frozen funds (no refund).</li>
          </ul>
        </div>
        <el-button type="warning" :icon="View" @click="openResolve">Resolve task</el-button>
      </div>

      <div class="detail-grid">
        <div class="card">
          <div class="card__header">
            <div>
              <div class="card__title">Task summary</div>
              <div class="card__subtitle">Identity, status and money</div>
            </div>
            <CopyId :value="task.id" short :head="10" />
          </div>
          <div class="card__body">
            <dl class="kv-list">
              <div class="kv">
                <dt>Task ID</dt>
                <dd><CopyId :value="task.id" /></dd>
              </div>
              <div class="kv">
                <dt>Status</dt>
                <dd>
                  <StatusTag
                    :label="titleCase(task.status)"
                    :type="taskStatusType(task.status)"
                    :effect="task.status === 'verifying' ? 'dark' : 'light'"
                    dot
                  />
                </dd>
              </div>
              <div class="kv">
                <dt>User</dt>
                <dd>{{ task.user_email || '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Model</dt>
                <dd>
                  <span class="strong">{{ modelTitle(task) }}</span>
                  <span class="muted"> · {{ versionText(task) }}</span>
                </dd>
              </div>
              <div class="kv">
                <dt>Slug / version</dt>
                <dd class="mono small">{{ task.model_slug || '—' }} · {{ task.model_version || '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Modality</dt>
                <dd><StatusTag :label="titleCase(task.modality)" :type="modalityType(task.modality)" /></dd>
              </div>
              <div class="kv">
                <dt>Source</dt>
                <dd>{{ task.source ? titleCase(task.source) : '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Price</dt>
                <dd class="mono strong">{{ formatUsd(task.price_micros) }}</dd>
              </div>
              <div class="kv">
                <dt>Settled</dt>
                <dd class="mono">{{ formatUsd(task.settled_micros) }}</dd>
              </div>
              <div class="kv">
                <dt>Created</dt>
                <dd>{{ formatDate(task.created_at) }}</dd>
              </div>
              <div class="kv">
                <dt>Started</dt>
                <dd>{{ task.started_at ? formatDate(task.started_at, { seconds: true }) : '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Finished</dt>
                <dd>{{ task.finished_at ? formatDate(task.finished_at, { seconds: true }) : '—' }}</dd>
              </div>
            </dl>

            <div v-if="task.error_code || task.error_message" class="task-error" role="alert">
              <div class="task-error__title">
                <el-icon><CircleCloseFilled /></el-icon>
                <span>Task error</span>
                <code v-if="task.error_code" class="task-error__code">{{ task.error_code }}</code>
              </div>
              <div v-if="task.error_message" class="task-error__message">{{ task.error_message }}</div>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card__header">
            <div>
              <div class="card__title">Routing &amp; supplier</div>
              <div class="card__subtitle">Where this task was executed</div>
            </div>
          </div>
          <div class="card__body">
            <dl class="kv-list">
              <div class="kv">
                <dt>Supplier</dt>
                <dd>{{ task.supplier_name || '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Channel</dt>
                <dd>{{ task.channel_name || '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Upstream model</dt>
                <dd><code class="mono small">{{ task.upstream_model_id || '—' }}</code></dd>
              </div>
              <div class="kv">
                <dt>Upstream task</dt>
                <dd>
                  <code v-if="task.upstream_task_id" class="mono small">{{ task.upstream_task_id }}</code>
                  <span v-else class="muted">—</span>
                </dd>
              </div>
              <div class="kv">
                <dt>Attempts</dt>
                <dd class="mono">{{ task.attempts ?? '—' }}</dd>
              </div>
              <div class="kv">
                <dt>Project ID</dt>
                <dd>
                  <CopyId v-if="task.project_id" :value="task.project_id" short :head="12" />
                  <span v-else class="muted">—</span>
                </dd>
              </div>
              <div class="kv">
                <dt>Model ID</dt>
                <dd>
                  <CopyId v-if="task.model_id" :value="task.model_id" short :head="12" />
                  <span v-else class="muted">—</span>
                </dd>
              </div>
              <div class="kv">
                <dt>Version ID</dt>
                <dd>
                  <CopyId v-if="task.model_version_id" :value="task.model_version_id" short :head="12" />
                  <span v-else class="muted">—</span>
                </dd>
              </div>
            </dl>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card__header">
          <div>
            <div class="card__title">Prompt, parameters &amp; snapshots</div>
            <div class="card__subtitle">Immutable pricing and model configuration captured when the task was created</div>
          </div>
        </div>
        <div class="card__body">
          <div class="prompt-block">
            <div class="block-label">Prompt</div>
            <div v-if="promptText" class="prompt-text">{{ promptText }}</div>
            <div v-else class="section-empty">No prompt was provided.</div>
          </div>

          <div class="snapshot-grid">
            <div class="snapshot">
              <div class="block-label">Params</div>
              <JsonBlock :value="task.params" :max-height="240" empty-text="No params" />
            </div>
            <div class="snapshot">
              <div class="block-label">Pricing snapshot</div>
              <JsonBlock :value="task.pricing_snapshot" :max-height="240" empty-text="No pricing snapshot" />
            </div>
            <div class="snapshot">
              <div class="block-label">Model snapshot</div>
              <JsonBlock :value="task.model_snapshot" :max-height="240" empty-text="No model snapshot" />
            </div>
            <div class="snapshot">
              <div class="block-label">Input assets</div>
              <div v-if="inputAssetIds.length > 0" class="input-assets">
                <CopyId v-for="assetId in inputAssetIds" :key="assetId" :value="assetId" short :head="12" />
              </div>
              <div v-else class="section-empty">No input assets.</div>
            </div>
          </div>
        </div>
      </div>

      <div class="task-two-col">
        <div class="card">
          <div class="card__header">
            <div>
              <div class="card__title">Events</div>
              <div class="card__subtitle">Status trail recorded by the worker</div>
            </div>
            <span class="count-badge">{{ events.length }}</span>
          </div>
          <div class="card__body">
            <EmptyState
              v-if="events.length === 0"
              icon="Clock"
              title="No events recorded"
              description="Status transitions will appear here as the worker processes the task."
              compact
            />
            <el-timeline v-else class="event-timeline">
              <el-timeline-item
                v-for="(event, idx) in events"
                :key="`${event.created_at}-${idx}`"
                :type="timelineType(event.status)"
                :timestamp="formatDate(event.created_at, { seconds: true })"
                placement="top"
                :hollow="idx === events.length - 1"
              >
                <div class="event-item">
                  <StatusTag
                    :label="titleCase(event.status)"
                    :type="taskStatusType(event.status)"
                    :effect="event.status === 'verifying' ? 'dark' : 'light'"
                    dot
                  />
                  <span v-if="event.message" class="event-item__message">{{ event.message }}</span>
                  <span v-else class="event-item__message muted">No message</span>
                </div>
              </el-timeline-item>
            </el-timeline>
          </div>
        </div>

        <div class="card">
          <div class="card__header">
            <div>
              <div class="card__title">Outputs</div>
              <div class="card__subtitle">Generated assets — links are signed and expire after 24 hours</div>
            </div>
            <span class="count-badge">{{ outputs.length }}</span>
          </div>
          <div class="card__body">
            <EmptyState
              v-if="outputs.length === 0"
              icon="Picture"
              :title="task.status === 'verifying' ? 'Outputs unknown' : 'No outputs'"
              :description="
                task.status === 'verifying'
                  ? 'The upstream result could not be confirmed. Resolve the task once the supplier outcome is known.'
                  : 'Generated images or videos will appear here after the task succeeds.'
              "
              compact
            />
            <div v-else class="output-grid">
              <figure v-for="out in outputs" :key="outputKey(out)" class="output-card">
                <div class="output-card__media">
                  <template v-if="!brokenOutputs[outputKey(out)]">
                    <img
                      v-if="isImageOutput(out)"
                      :src="out.url"
                      :alt="out.filename || 'Generated image'"
                      loading="lazy"
                      @error="markBroken(out)"
                    />
                    <video
                      v-else-if="isVideoOutput(out)"
                      :src="out.url"
                      controls
                      preload="metadata"
                      @error="markBroken(out)"
                    />
                    <div v-else class="output-card__fallback">
                      <el-icon><Document /></el-icon>
                      <span>{{ out.filename || out.kind || 'File' }}</span>
                    </div>
                  </template>
                  <div v-else class="output-card__fallback output-card__fallback--broken">
                    <el-icon><WarningFilled /></el-icon>
                    <span>Preview unavailable — the signed URL may have expired.</span>
                  </div>
                </div>
                <figcaption class="output-card__meta">
                  <div class="output-card__name" :title="out.filename">{{ out.filename || 'output' }}</div>
                  <div class="output-card__sub">
                    <span>{{ out.kind || 'file' }}</span>
                    <span v-if="out.content_type"> · {{ out.content_type }}</span>
                  </div>
                  <div class="output-card__actions">
                    <a class="inline-link" :href="out.url" target="_blank" rel="noopener noreferrer">
                      <el-icon><View /></el-icon>
                      <span>Open</span>
                    </a>
                    <a class="inline-link" :href="out.url" :download="out.filename || 'output'" target="_blank" rel="noopener noreferrer">
                      <el-icon><Download /></el-icon>
                      <span>Download</span>
                    </a>
                  </div>
                  <div class="output-card__id">
                    <span class="meta-label">Asset</span>
                    <CopyId :value="out.asset_id" short :head="10" />
                  </div>
                </figcaption>
              </figure>
            </div>
          </div>
        </div>
      </div>
    </template>

    <el-dialog
      v-model="resolveOpen"
      width="620px"
      align-center
      :close-on-click-modal="false"
      :close-on-press-escape="!resolving"
      :show-close="!resolving"
      append-to-body
      class="app-dialog"
    >
      <template #header>
        <div class="dialog-title">
          <div class="dialog-title__icon dialog-title__icon--warn"><el-icon><WarningFilled /></el-icon></div>
          <div>
            <div class="dialog-title__text">Resolve verifying task</div>
            <div class="dialog-title__sub">
              {{ task ? `Task ${shortId(task.id, 10)} · ${task.user_email || 'unknown user'} · frozen ${formatUsd(task.price_micros)}` : '' }}
            </div>
          </div>
        </div>
      </template>

      <div class="dialog-context">
        <div class="dialog-context__row">
          <span class="dialog-context__label">Model</span>
          <span class="dialog-context__value">{{ task ? `${modelTitle(task)} · ${versionText(task)}` : '—' }}</span>
        </div>
        <div class="dialog-context__row">
          <span class="dialog-context__label">Price / settled</span>
          <span class="dialog-context__value mono">{{ task ? `${formatUsd(task.price_micros)} / ${formatUsd(task.settled_micros)}` : '—' }}</span>
        </div>
      </div>

      <el-form label-position="top" class="dialog-form" @submit.prevent="submitResolve">
        <el-form-item label="Resolution">
          <div class="resolve-options">
            <label class="resolve-option" :class="{ 'is-selected': resolveAction === 'refund', 'is-disabled': resolving }">
              <input v-model="resolveAction" type="radio" value="refund" :disabled="resolving" />
              <div class="resolve-option__body">
                <div class="resolve-option__title">
                  Refund
                  <StatusTag label="Returns funds" type="success" />
                </div>
                <div class="resolve-option__desc">
                  Mark the task as <code>failed</code> and return the frozen {{ task ? formatUsd(task.price_micros) : 'amount' }}
                  to the user's available balance (a <code>refund</code> ledger entry is written).
                </div>
              </div>
            </label>
            <label class="resolve-option" :class="{ 'is-selected': resolveAction === 'write_off', 'is-disabled': resolving }">
              <input v-model="resolveAction" type="radio" value="write_off" :disabled="resolving" />
              <div class="resolve-option__body">
                <div class="resolve-option__title">
                  Write-off
                  <StatusTag label="No refund" type="danger" />
                </div>
                <div class="resolve-option__desc">
                  Mark the task as <code>failed</code> and keep the frozen funds (the provider may have delivered the
                  result). No money is returned to the user.
                </div>
              </div>
            </label>
          </div>
        </el-form-item>

        <el-form-item label="Note (optional)">
          <el-input
            v-model="resolveNote"
            type="textarea"
            :rows="2"
            maxlength="500"
            show-word-limit
            placeholder="Context for the audit log, e.g. 'Confirmed with supplier: generation never started.'"
            :disabled="resolving"
          />
        </el-form-item>

        <div class="resolve-warning">
          <el-icon><InfoFilled /></el-icon>
          <span>This action is final and recorded in the audit log. It is only possible while the task is in <code>verifying</code> state.</span>
        </div>

        <InlineError v-if="resolveError" :message="resolveError.message" :code="resolveError.code" class="dialog-error" />
      </el-form>

      <template #footer>
        <div class="dialog-footer">
          <el-button :disabled="resolving" @click="resolveOpen = false">Cancel</el-button>
          <el-button
            :type="resolveAction === 'refund' ? 'primary' : 'danger'"
            :loading="resolving"
            @click="submitResolve"
          >
            {{ resolveAction === 'refund' ? 'Refund & fail task' : 'Write off & fail task' }}
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>
