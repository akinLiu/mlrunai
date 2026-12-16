<template>
  <div class="page">
    <PageHeader title="Tasks" subtitle="Active tasks update automatically.">
      <template #actions>
        <span v-if="polling" class="live-pill"><span class="live-dot" />Live · refreshing every 2.5s</span>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
        <router-link to="/app/create/video"><el-button>New video</el-button></router-link>
        <router-link to="/app/create/image"><el-button type="primary" :icon="MagicStick">New image</el-button></router-link>
      </template>
    </PageHeader>

    <!-- Filters -->
    <div class="toolbar panel">
      <el-select v-model="status" class="tb-select" placeholder="All statuses" @change="applyFilters">
        <el-option label="All statuses" value="" />
        <el-option label="In-flight (any active)" value="in_flight" />
        <el-option label="Pending" value="pending" />
        <el-option label="Queued" value="queued" />
        <el-option label="Running" value="running" />
        <el-option label="Storing" value="storing" />
        <el-option label="Succeeded" value="succeeded" />
        <el-option label="Failed" value="failed" />
        <el-option label="Canceled" value="canceled" />
        <el-option label="Verifying" value="verifying" />
      </el-select>
      <el-select v-model="modality" class="tb-select" placeholder="All types" @change="applyFilters">
        <el-option label="All types" value="" />
        <el-option label="Image" value="image" />
        <el-option label="Video" value="video" />
      </el-select>
      <el-select v-model="pageSize" class="tb-select small" placeholder="Page size" @change="applyFilters">
        <el-option label="10 per page" :value="10" />
        <el-option label="20 per page" :value="20" />
        <el-option label="50 per page" :value="50" />
      </el-select>
      <button v-if="projectFilter" type="button" class="filter-chip" title="Clear project filter" @click="clearProjectFilter">
        <el-icon><Folder /></el-icon>
        Project filter: {{ shortId(projectFilter, 8) }}
        <el-icon><Close /></el-icon>
      </button>
      <el-button v-if="hasFilters" text type="primary" @click="clearFilters">Clear filters</el-button>
    </div>

    <el-alert v-if="error" type="error" show-icon :closable="false" class="mt-16">
      <template #title>
        {{ error }}
        <el-button size="small" text type="primary" class="retry-btn" @click="load()">Retry</el-button>
      </template>
    </el-alert>

    <!-- Table panel -->
    <div class="panel table-wrap mt-16">
      <div v-if="loading && !tasks.length" class="skeleton-rows">
        <div v-for="i in 6" :key="i" class="skeleton" style="height: 52px; margin-bottom: 10px" />
      </div>

      <div v-else-if="!tasks.length" class="empty-wrap">
        <EmptyState
          icon="Tickets"
          :title="hasFilters ? 'No tasks match these filters' : 'No tasks yet'"
          :description="
            hasFilters
              ? 'Try a different status or modality, or clear the filters to see everything.'
              : 'Submit a prompt in Image Studio or Video Studio and your generations will appear here with live status.'
          "
        >
          <el-button v-if="hasFilters" @click="clearFilters">Clear filters</el-button>
          <router-link to="/app/create/image"><el-button type="primary">Open Image Studio</el-button></router-link>
          <router-link to="/app/create/video"><el-button>Open Video Studio</el-button></router-link>
        </EmptyState>
      </div>

      <el-table v-else :data="tasks" style="width: 100%" row-class-name="clickable-row" @row-click="(row: Task) => openTask(row)">
        <el-table-column label="Task" min-width="280">
          <template #default="{ row }">
            <div class="t-task">
              <span class="t-task-icon" :class="row.modality === 'video' ? 'is-video' : 'is-image'">
                <el-icon><component :is="row.modality === 'video' ? 'VideoCamera' : 'Picture'" /></el-icon>
              </span>
              <div class="t-task-text">
                <span class="t-task-prompt">{{ row.prompt }}</span>
                <span class="t-task-id mono">#{{ shortId(row.id, 8) }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Modality" width="100">
          <template #default="{ row }">
            <span class="mod-badge" :class="row.modality === 'video' ? 'video' : 'image'">{{ row.modality }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Model" min-width="190">
          <template #default="{ row }">
            <div class="t-model">
              <span class="t-model-name">{{ row.model_name || row.model_slug }}</span>
              <span class="t-model-ver">{{ row.model_version_label || row.model_version }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Status" width="136">
          <template #default="{ row }"><StatusTag :status="row.status" size="small" /></template>
        </el-table-column>
        <el-table-column label="Price" width="104" align="right">
          <template #default="{ row }"><span class="t-price">{{ formatUsd(row.price_micros) }}</span></template>
        </el-table-column>
        <el-table-column label="Created" width="172">
          <template #default="{ row }"><span class="muted t-date">{{ formatDate(row.created_at) }}</span></template>
        </el-table-column>
        <el-table-column width="46" align="right">
          <template #default>
            <el-icon class="row-chevron"><ArrowRight /></el-icon>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div v-if="total > 0 && status !== 'in_flight'" class="pager">
      <span class="muted pager-info">
        Showing {{ pageStart }}–{{ pageEnd }} of {{ total }} task{{ total === 1 ? '' : 's' }}
      </span>
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        background
        layout="prev, pager, next"
        @current-change="load()"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Refresh, MagicStick, Close } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import StatusTag from '@/components/StatusTag.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import type { Task } from '@/types'
import { formatDate, formatUsd, isInFlight, shortId } from '@/utils/money'

const route = useRoute()
const router = useRouter()

const tasks = ref<Task[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const status = ref('')
const modality = ref('')
const projectFilter = ref('')
const loading = ref(false)
const error = ref('')
const polling = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const hasFilters = computed(() => status.value !== '' || modality.value !== '' || projectFilter.value !== '')

const rawInFlight = computed(() => tasks.value.some((t) => isInFlight(t.status)))

const pageStart = computed(() => (total.value === 0 ? 0 : (page.value - 1) * pageSize.value + 1))
const pageEnd = computed(() => Math.min(total.value, page.value * pageSize.value))

let requestId = 0
async function load(silent = false) {
  if (silent && loading.value) return
  const id = ++requestId
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    const apiStatus = status.value && status.value !== 'in_flight' ? status.value : undefined
    const res = await webApi.tasks({
      page: status.value === 'in_flight' ? 1 : page.value,
      page_size: status.value === 'in_flight' ? 100 : pageSize.value,
      status: apiStatus,
      modality: modality.value || undefined,
      project_id: projectFilter.value || undefined,
    })
    if (id !== requestId) return
    let items = res?.items || []
    if (status.value === 'in_flight') {
      items = items.filter((t) => isInFlight(t.status))
      total.value = items.length
    } else {
      total.value = res?.total ?? items.length
    }
    tasks.value = items
    if (silent) error.value = ''
  } catch (e) {
    if (!silent && id === requestId) error.value = errorMessage(e)
  } finally {
    if (!silent && id === requestId) loading.value = false
  }
}

function applyFilters() {
  page.value = 1
  router.replace({ query: {
    project_id: projectFilter.value || undefined,
    status: status.value || undefined,
    modality: modality.value || undefined,
  } })
  load()
}

function clearFilters() {
  status.value = ''
  modality.value = ''
  projectFilter.value = ''
  applyFilters()
}

function clearProjectFilter() {
  projectFilter.value = ''
  applyFilters()
}

function openTask(t: Task) {
  router.push(`/app/tasks/${t.id}`)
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
    load(true)
  }, 2500)
}

// Start/stop polling based on presence of in-flight tasks.
watch(
  rawInFlight,
  (has) => {
    if (has) startPolling()
    else stopPolling()
  },
  { immediate: true },
)

watch(
  () => route.query,
  (q) => {
    if (route.path !== '/app/tasks') return
    const nextProject = typeof q.project_id === 'string' ? q.project_id : ''
    const nextStatus = typeof q.status === 'string' ? q.status : ''
    const nextMode = typeof q.modality === 'string' ? q.modality : ''
    if (nextProject !== projectFilter.value || nextStatus !== status.value || nextMode !== modality.value) {
      projectFilter.value = nextProject
      status.value = nextStatus
      modality.value = nextMode
      page.value = 1
      load()
    }
  },
)

onMounted(() => {
  if (typeof route.query.project_id === 'string') projectFilter.value = route.query.project_id
  if (typeof route.query.status === 'string') status.value = route.query.status
  if (typeof route.query.modality === 'string') modality.value = route.query.modality
  load()
})

onBeforeUnmount(stopPolling)
</script>

<style scoped>
.mt-16 {
  margin-top: 16px;
}
.retry-btn {
  margin-left: 8px;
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
  box-shadow: 0 0 0 0 rgba(157, 194, 163, 0.6);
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
.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px;
  flex-wrap: wrap;
  border-radius: 16px;
}
.tb-select {
  width: 190px;
}
.tb-select.small {
  width: 150px;
}
.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 12px;
  border-radius: 999px;
  background: rgba(147, 172, 156, 0.12);
  border: 1px solid rgba(147, 172, 156, 0.35);
  color: #c4b5fd;
  font-size: 12.5px;
  font-weight: 600;
  font-family: inherit;
  cursor: pointer;
}
.filter-chip:hover {
  background: rgba(147, 172, 156, 0.2);
}
.table-wrap {
  padding: 8px 14px 10px;
  overflow-x: auto;
  border-radius: 18px;
}
.skeleton-rows {
  padding: 12px 8px;
}
.empty-wrap {
  padding: 10px 0 16px;
}
.t-task {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
  cursor: pointer;
}
.t-task-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #fff;
}
.t-task-icon.is-image {
  background: linear-gradient(135deg, rgba(230, 162, 60, 0.8), rgba(242, 189, 109, 0.7));
}
.t-task-icon.is-video {
  background: linear-gradient(135deg, rgba(147, 172, 156, 0.85), rgba(147, 172, 156, 0.7));
}
.t-task-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.t-task-prompt {
  font-size: 13.5px;
  font-weight: 550;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 380px;
}
.t-task-id {
  font-size: 11.5px;
  color: var(--text-4);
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
.t-model {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.t-model-name {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.t-model-ver {
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.t-price {
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}
.t-date {
  font-size: 12.5px;
  white-space: nowrap;
}
.row-chevron {
  color: var(--text-4);
}
.table-wrap :deep(.clickable-row) {
  cursor: pointer;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 20px;
  gap: 12px;
  flex-wrap: wrap;
}
.pager-info {
  font-size: 13px;
}
@media (max-width: 640px) {
  .toolbar { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 8px; padding: 10px; }
  .tb-search, .tb-project, .tb-select.small, .filter-chip { grid-column: 1 / -1; min-width: 0; }
  .tb-select,
  .tb-select.small {
    width: 100%;
  }
  .t-task-prompt {
    max-width: 180px;
  }
}
</style>
