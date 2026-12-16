<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Refresh, RefreshLeft, Search } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { Modality, Task, TaskStatus } from '@/types'
import { formatUsd } from '@/utils/money'
import {
  MODALITIES,
  TASK_STATUSES,
  TASK_STATUS_HINTS,
  formatDate,
  modalityType,
  taskStatusType,
  titleCase,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CopyId from '@/components/CopyId.vue'

const route = useRoute()
const router = useRouter()

const filters = reactive<{ q: string; status: '' | TaskStatus; modality: '' | Modality }>({
  q: '',
  status: '',
  modality: '',
})
const page = ref(1)
const pageSize = ref(20)
const rows = ref<Task[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)

let requestSeq = 0

async function load(): Promise<void> {
  const seq = ++requestSeq
  loading.value = true
  error.value = null
  try {
    const res = await adminApi.listTasks({
      page: page.value,
      page_size: pageSize.value,
      status: filters.status || undefined,
      modality: filters.modality || undefined,
      q: filters.q.trim(),
    })
    if (seq !== requestSeq) return
    rows.value = Array.isArray(res?.items) ? res.items : []
    total.value = Number(res?.total ?? 0)
    const lastPage = Math.max(1, Math.ceil(total.value / pageSize.value))
    if (rows.value.length === 0 && total.value > 0 && page.value > lastPage) {
      page.value = lastPage
      void load()
    }
  } catch (e) {
    if (seq !== requestSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load tasks.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function applyQuery(): void {
  const q = typeof route.query.q === 'string' ? route.query.q : ''
  const rawStatus = typeof route.query.status === 'string' ? route.query.status : ''
  const status = (TASK_STATUSES as readonly string[]).includes(rawStatus) ? (rawStatus as TaskStatus) : ''
  filters.q = q
  filters.status = status
}

onMounted(() => {
  applyQuery()
  void load()
})

// Support links like /tasks?q=user@example.com coming from the user detail page or the sidebar.
watch(
  () => route.query,
  () => {
    if (route.name !== 'tasks') return
    applyQuery()
    filters.modality = ''
    page.value = 1
    void load()
  },
)

function search(): void {
  page.value = 1
  void load()
}

function resetFilters(): void {
  filters.q = ''
  filters.status = ''
  filters.modality = ''
  page.value = 1
  if (route.query.q || route.query.status) {
    void router.replace({ path: '/tasks' })
  }
  void load()
}

function handleSizeChange(size: number): void {
  pageSize.value = size
  page.value = 1
  void load()
}

function openTask(task: Task): void {
  if (task.id) void router.push(`/tasks/${task.id}`)
}

function modelName(task: Task): string {
  return task.model_name || task.model_slug || '—'
}

function versionLabel(task: Task): string {
  return task.model_version_label || task.model_version || ''
}

function statusHint(status: string): string {
  return TASK_STATUS_HINTS[status] ?? ''
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Tasks"
      subtitle="Monitor generation tasks across all users and sources. Click a row to inspect details."
    >
      <template #badge>
        <span v-if="total > 0" class="count-badge">{{ total.toLocaleString('en-US') }} total</span>
      </template>
    </PageHeader>

    <div class="card filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.q"
          placeholder="Task ID prefix or user email"
          clearable
          class="toolbar__search toolbar__search--wide"
          :prefix-icon="Search"
          @keyup.enter="search"
          @clear="search"
        />
        <el-select v-model="filters.status" placeholder="All statuses" clearable class="toolbar__select" @change="search">
          <el-option v-for="s in TASK_STATUSES" :key="s" :label="titleCase(s)" :value="s">
            <div class="option-with-hint">
              <span>{{ titleCase(s) }}</span>
              <span class="option-with-hint__hint">{{ statusHint(s) }}</span>
            </div>
          </el-option>
        </el-select>
        <el-select v-model="filters.modality" placeholder="All modalities" clearable class="toolbar__select" @change="search">
          <el-option v-for="m in MODALITIES" :key="m" :label="titleCase(m)" :value="m" />
        </el-select>
        <el-button type="primary" :icon="Search" @click="search">Search</el-button>
        <el-button :icon="RefreshLeft" @click="resetFilters">Reset</el-button>
        <span class="toolbar__spacer" />
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
      </div>
    </div>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load tasks"
      @retry="load"
    />

    <div class="card table-card">
      <div v-if="loading && rows.length === 0" class="table-state">
        <LoadingState label="Loading tasks…" />
      </div>
      <EmptyState
        v-else-if="rows.length === 0 && !error"
        icon="Tickets"
        title="No tasks found"
        :description="
          filters.q || filters.status || filters.modality
            ? 'No tasks match the current filters. Try broadening your search.'
            : 'Tasks created by users will appear here.'
        "
        compact
      >
        <el-button v-if="filters.q || filters.status || filters.modality" @click="resetFilters">Clear filters</el-button>
      </EmptyState>
      <template v-else-if="rows.length > 0">
        <el-table v-loading="loading" :data="rows" class="data-table" row-class-name="row-clickable" @row-click="openTask">
          <el-table-column label="Task ID" min-width="150">
            <template #default="{ row }">
              <CopyId :value="row.id" short :head="8" />
            </template>
          </el-table-column>
          <el-table-column label="User" min-width="200">
            <template #default="{ row }">
              <span class="cell-ellipsis" :title="row.user_email">{{ row.user_email || '—' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Model" min-width="200">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-strong">{{ modelName(row) }}</span>
                <span v-if="versionLabel(row)" class="cell-sub mono">{{ versionLabel(row) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Modality" width="100">
            <template #default="{ row }">
              <StatusTag :label="titleCase(row.modality)" :type="modalityType(row.modality)" />
            </template>
          </el-table-column>
          <el-table-column label="Status" width="136">
            <template #default="{ row }">
              <el-tooltip :content="statusHint(row.status)" placement="top" :show-after="300">
                <span>
                  <StatusTag
                    :label="titleCase(row.status)"
                    :type="taskStatusType(row.status)"
                    :effect="row.status === 'verifying' ? 'dark' : 'light'"
                    dot
                  />
                </span>
              </el-tooltip>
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

        <div class="table-footer">
          <span class="table-footer__info">
            Showing {{ (page - 1) * pageSize + 1 }}–{{ Math.min(page * pageSize, total) }} of
            {{ total.toLocaleString('en-US') }}
          </span>
          <el-pagination
            v-model:current-page="page"
            v-model:page-size="pageSize"
            :total="total"
            :page-sizes="[10, 20, 50, 100]"
            layout="sizes, prev, pager, next"
            background
            size="small"
            @current-change="load"
            @size-change="handleSizeChange"
          />
        </div>
      </template>
    </div>
  </div>
</template>
