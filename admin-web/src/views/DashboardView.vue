<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Refresh } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { DashboardData, Task } from '@/types'
import { formatUsd } from '@/utils/money'
import {
  TASK_STATUSES,
  TASK_STATUS_HINTS,
  formatDate,
  taskStatusType,
  titleCase,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CopyId from '@/components/CopyId.vue'

interface MetricCard {
  key: string
  label: string
  value: string
  hint: string
  icon: string
  tone: 'indigo' | 'green' | 'blue' | 'red' | 'slate' | 'amber'
}

const router = useRouter()

const data = ref<DashboardData | null>(null)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)
const lastUpdated = ref<Date | null>(null)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    data.value = await adminApi.getDashboard()
    lastUpdated.value = new Date()
  } catch (e) {
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load dashboard metrics.'),
    }
  } finally {
    loading.value = false
  }
}

onMounted(load)

function num(value: unknown): string {
  const n = Number(value)
  return Number.isFinite(n) ? n.toLocaleString('en-US') : '—'
}

const metrics = computed<MetricCard[]>(() => {
  const d = data.value
  if (!d) return []
  return [
    { key: 'users', label: 'Users', value: num(d.users_total), hint: 'Registered accounts', icon: 'User', tone: 'indigo' },
    { key: 'active', label: 'Active Users', value: num(d.active_users), hint: 'Enabled accounts', icon: 'CircleCheck', tone: 'green' },
    { key: 'tasks', label: 'Total Tasks', value: num(d.tasks_total), hint: 'All time, all sources', icon: 'Tickets', tone: 'slate' },
    { key: 'inflight', label: 'In-flight', value: num(d.tasks_in_flight), hint: 'Pending, queued, running or storing', icon: 'Loading', tone: 'blue' },
    { key: 'succeeded', label: 'Succeeded', value: num(d.tasks_succeeded), hint: 'Completed and settled', icon: 'Select', tone: 'green' },
    { key: 'failed', label: 'Failed', value: num(d.tasks_failed), hint: 'Rejected, canceled or written off', icon: 'CircleClose', tone: 'red' },
  ]
})

const settledText = computed(() => (data.value ? formatUsd(data.value.settled_micros) : '—'))

const successRate = computed<number | null>(() => {
  const s = Number(data.value?.tasks_succeeded ?? 0)
  const f = Number(data.value?.tasks_failed ?? 0)
  if (!Number.isFinite(s) || !Number.isFinite(f) || s + f <= 0) return null
  return Math.round((s / (s + f)) * 100)
})

const updatedText = computed(() => {
  if (!lastUpdated.value) return ''
  return formatDate(lastUpdated.value.toISOString(), { seconds: true })
})

interface StatusRow {
  status: string
  label: string
  count: number
  pct: number
  type: ReturnType<typeof taskStatusType>
  hint: string
}

const statusRows = computed<StatusRow[]>(() => {
  const counts = new Map<string, number>()
  for (const s of TASK_STATUSES) counts.set(s, 0)
  for (const row of data.value?.tasks_by_status ?? []) {
    counts.set(row.status, (counts.get(row.status) ?? 0) + (Number(row.count) || 0))
  }
  const extras = [...counts.keys()].filter((k) => !(TASK_STATUSES as readonly string[]).includes(k))
  const keys = [...TASK_STATUSES, ...extras]
  const total = keys.reduce((sum, k) => sum + (counts.get(k) ?? 0), 0)
  return keys.map((status) => {
    const count = counts.get(status) ?? 0
    return {
      status,
      label: titleCase(status),
      count,
      pct: total > 0 ? Math.round((count / total) * 1000) / 10 : 0,
      type: taskStatusType(status),
      hint: TASK_STATUS_HINTS[status] ?? '',
    }
  })
})

const statusTotal = computed(() => statusRows.value.reduce((sum, r) => sum + r.count, 0))

const recentTasks = computed<Task[]>(() => {
  const list = data.value?.recent_tasks
  return Array.isArray(list) ? list : []
})

function openTask(task: Task): void {
  if (task.id) void router.push(`/tasks/${task.id}`)
}

function modelLabel(task: Task): string {
  return task.model_name || task.model_slug || '—'
}

function versionLabel(task: Task): string {
  return task.model_version_label || task.model_version || ''
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Dashboard"
      subtitle="Platform overview — accounts, task throughput and settled volume."
    >
      <template #actions>
        <span v-if="updatedText" class="last-updated">Updated {{ updatedText }}</span>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
      </template>
    </PageHeader>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load the dashboard"
      @retry="load"
    />

    <div v-if="loading && !data" class="card">
      <LoadingState label="Loading dashboard metrics…" />
    </div>

    <template v-else-if="data">
      <div class="dash-top">
        <div class="metric-grid">
          <div v-for="m in metrics" :key="m.key" class="metric-card" :class="`metric-card--${m.tone}`">
            <div class="metric-card__top">
              <span class="metric-card__label">{{ m.label }}</span>
              <span class="metric-card__icon">
                <el-icon><component :is="m.icon" /></el-icon>
              </span>
            </div>
            <div class="metric-card__value">{{ m.value }}</div>
            <div class="metric-card__hint">{{ m.hint }}</div>
          </div>
        </div>

        <div class="settled-card">
          <div class="settled-card__head">
            <span class="settled-card__label">Settled volume</span>
            <span class="settled-card__icon"><el-icon><Coin /></el-icon></span>
          </div>
          <div class="settled-card__value">{{ settledText }}</div>
          <div class="settled-card__caption">Total value of successfully settled tasks, in USD.</div>
          <div class="settled-card__stats">
            <div class="settled-card__stat">
              <div class="settled-card__stat-label">Succeeded</div>
              <div class="settled-card__stat-value">{{ num(data.tasks_succeeded) }}</div>
            </div>
            <div class="settled-card__stat">
              <div class="settled-card__stat-label">Failed</div>
              <div class="settled-card__stat-value">{{ num(data.tasks_failed) }}</div>
            </div>
            <div class="settled-card__stat">
              <div class="settled-card__stat-label">Success rate</div>
              <div class="settled-card__stat-value">{{ successRate === null ? '—' : `${successRate}%` }}</div>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card__header">
          <div>
            <div class="card__title">Tasks by status</div>
            <div class="card__subtitle">Distribution across all {{ statusTotal.toLocaleString('en-US') }} tasks</div>
          </div>
        </div>
        <div class="card__body">
          <div v-if="statusTotal === 0" class="status-bars status-bars--empty">
            <span class="muted">No tasks have been created yet. Status distribution will appear here.</span>
          </div>
          <div v-else class="status-bars">
            <div
              v-for="row in statusRows"
              :key="row.status"
              class="status-bar"
              :class="{ 'is-zero': row.count === 0 }"
              :title="row.hint"
            >
              <div class="status-bar__label">
                <StatusTag
                  :label="row.label"
                  :type="row.type"
                  :effect="row.status === 'verifying' ? 'dark' : 'light'"
                />
              </div>
              <div class="status-bar__track">
                <div class="status-bar__fill" :class="`bar--${row.type}`" :style="{ width: `${Math.max(row.pct, row.count > 0 ? 1.5 : 0)}%` }" />
              </div>
              <div class="status-bar__count">
                <span class="status-bar__number">{{ row.count.toLocaleString('en-US') }}</span>
                <span class="status-bar__pct">{{ row.pct }}%</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="card table-card">
        <div class="card__header">
          <div>
            <div class="card__title">Recent tasks</div>
            <div class="card__subtitle">Latest tasks across all users — click a row to open the task</div>
          </div>
          <el-button size="small" @click="router.push('/tasks')">View all tasks</el-button>
        </div>
        <EmptyState
          v-if="recentTasks.length === 0"
          icon="Tickets"
          title="No tasks yet"
          description="Tasks created by users through the website or the open API will show up here."
          compact
        />
        <el-table
          v-else
          :data="recentTasks"
          class="data-table"
          row-class-name="row-clickable"
          @row-click="openTask"
        >
          <el-table-column label="Task ID" min-width="150">
            <template #default="{ row }">
              <CopyId :value="row.id" short :head="8" />
            </template>
          </el-table-column>
          <el-table-column label="User" min-width="190">
            <template #default="{ row }">
              <span class="cell-ellipsis" :title="row.user_email">{{ row.user_email || '—' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Model" min-width="190">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-strong">{{ modelLabel(row) }}</span>
                <span v-if="versionLabel(row)" class="cell-sub mono">{{ versionLabel(row) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Status" width="130">
            <template #default="{ row }">
              <StatusTag
                :label="titleCase(row.status)"
                :type="taskStatusType(row.status)"
                :effect="row.status === 'verifying' ? 'dark' : 'light'"
                dot
              />
            </template>
          </el-table-column>
          <el-table-column label="Price" width="110" align="right">
            <template #default="{ row }">
              <span class="mono">{{ formatUsd(row.price_micros) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Created" width="170">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </template>

    <div v-else-if="!error" class="card">
      <EmptyState icon="DataBoard" title="No dashboard data" description="The admin API returned an empty response.">
        <el-button type="primary" @click="load">Reload</el-button>
      </EmptyState>
    </div>
  </div>
</template>
