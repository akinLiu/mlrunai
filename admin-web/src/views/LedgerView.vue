<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Refresh, RefreshLeft, Search, User } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { LedgerEntry, LedgerType } from '@/types'
import { formatSignedUsd, formatUsd } from '@/utils/money'
import {
  LEDGER_TYPES,
  LEDGER_TYPE_HINTS,
  formatDate,
  ledgerTypeType,
  shortId,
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

const filters = reactive<{ user_id: string; type: '' | LedgerType }>({
  user_id: '',
  type: '',
})
const page = ref(1)
const pageSize = ref(20)
const rows = ref<LedgerEntry[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)

let requestSeq = 0

const hasFilters = computed(() => filters.user_id.trim() !== '' || filters.type !== '')
const activeUserId = computed(() => filters.user_id.trim())

async function load(): Promise<void> {
  const seq = ++requestSeq
  loading.value = true
  error.value = null
  try {
    const res = await adminApi.listLedger({
      page: page.value,
      page_size: pageSize.value,
      user_id: filters.user_id.trim() || undefined,
      type: filters.type || undefined,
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
      message: errorMessage(e, 'Could not load the ledger.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function applyQuery(): void {
  const userId = typeof route.query.user_id === 'string' ? route.query.user_id : ''
  const rawType = typeof route.query.type === 'string' ? route.query.type : ''
  const type = (LEDGER_TYPES as readonly string[]).includes(rawType) ? (rawType as LedgerType) : ''
  filters.user_id = userId
  filters.type = type
}

onMounted(() => {
  applyQuery()
  void load()
})

// Support deep links like /ledger?user_id=<uuid> coming from the user detail page.
watch(
  () => route.query,
  () => {
    if (route.name !== 'ledger') return
    applyQuery()
    page.value = 1
    void load()
  },
)

function search(): void {
  page.value = 1
  void load()
}

function resetFilters(): void {
  filters.user_id = ''
  filters.type = ''
  page.value = 1
  if (route.query.user_id || route.query.type) {
    void router.replace({ path: '/ledger' })
  }
  void load()
}

function handleSizeChange(size: number): void {
  pageSize.value = size
  page.value = 1
  void load()
}

function typeHint(type: string): string {
  return LEDGER_TYPE_HINTS[type] ?? ''
}

function deltaClass(value: number): string {
  if (value > 0) return 'delta-pos'
  if (value < 0) return 'delta-neg'
  return 'muted'
}

function rowUserId(row: LedgerEntry): string {
  return row.user_id || ''
}

function rowClassName({ row }: { row: LedgerEntry }): string {
  return rowUserId(row) ? 'row-clickable' : ''
}

function openUser(row: LedgerEntry): void {
  const id = rowUserId(row)
  if (id) void router.push(`/users/${id}`)
}

function openReference(row: LedgerEntry): void {
  const refType = (row.reference_type || '').toLowerCase()
  const refId = row.reference_id || ''
  if (!refId) return
  if (refType === 'task') {
    void router.push(`/tasks/${refId}`)
  } else if (refType === 'user') {
    void router.push(`/users/${refId}`)
  }
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Ledger"
      subtitle="Every wallet movement — grants, freezes, settlements, refunds and manual adjustments."
      eyebrow="Operations"
    >
      <template #badge>
        <span v-if="total > 0" class="count-badge">{{ total.toLocaleString('en-US') }} entries</span>
      </template>
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
      </template>
    </PageHeader>

    <div class="card filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.user_id"
          placeholder="Filter by user ID (UUID)"
          clearable
          class="toolbar__search toolbar__search--wide"
          :prefix-icon="User"
          @keyup.enter="search"
          @clear="search"
        />
        <el-select v-model="filters.type" placeholder="All types" clearable class="toolbar__select" @change="search">
          <el-option v-for="t in LEDGER_TYPES" :key="t" :label="titleCase(t)" :value="t">
            <div class="option-with-hint">
              <span>{{ titleCase(t) }}</span>
              <span class="option-with-hint__hint">{{ typeHint(t) }}</span>
            </div>
          </el-option>
        </el-select>
        <el-button type="primary" :icon="Search" @click="search">Search</el-button>
        <el-button :icon="RefreshLeft" :disabled="!hasFilters" @click="resetFilters">Reset</el-button>
        <span class="toolbar__spacer" />
        <span class="toolbar__hint">Amounts are changes to the user's wallet (USD).</span>
      </div>

      <div v-if="activeUserId" class="ledger-user-hint">
        <span class="ledger-user-hint__label">Showing entries for user</span>
        <CopyId :value="activeUserId" short :head="12" />
        <router-link class="inline-link" :to="`/users/${activeUserId}`">Open user profile</router-link>
      </div>
    </div>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load the ledger"
      @retry="load()"
    />

    <div class="card table-card">
      <div v-if="loading && rows.length === 0" class="table-state">
        <LoadingState label="Loading ledger entries…" />
      </div>
      <div v-else-if="!loading && rows.length === 0 && !error" class="table-state">
        <EmptyState
          icon="Coin"
          :title="hasFilters ? 'No entries match these filters' : 'No ledger entries yet'"
          :description="
            hasFilters
              ? 'Try a different type, clear the user ID, or reset the filters.'
              : 'Wallet movements will appear here as users are granted credits and run tasks.'
          "
        >
          <el-button v-if="hasFilters" :icon="RefreshLeft" @click="resetFilters">Reset filters</el-button>
        </EmptyState>
      </div>
      <template v-else>
        <el-table v-loading="loading" :data="rows" class="data-table" :row-class-name="rowClassName" @row-click="openUser">
          <el-table-column label="Time" width="168">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="User" min-width="220">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-strong cell-ellipsis" :title="row.user_email">{{ row.user_email || '—' }}</span>
                <span v-if="rowUserId(row)" class="cell-sub mono">{{ shortId(rowUserId(row), 8) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Type" width="130">
            <template #default="{ row }">
              <el-tooltip :content="typeHint(row.type)" placement="top" :disabled="!typeHint(row.type)">
                <span class="tag-wrap"><StatusTag :label="titleCase(row.type)" :type="ledgerTypeType(row.type)" /></span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column label="Available Δ" width="128" align="right">
            <template #default="{ row }">
              <span class="mono strong" :class="deltaClass(row.available_delta_micros)">
                {{ formatSignedUsd(row.available_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Frozen Δ" width="120" align="right">
            <template #default="{ row }">
              <span class="mono" :class="deltaClass(row.frozen_delta_micros)">
                {{ formatSignedUsd(row.frozen_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Balances after" min-width="150">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-sub"><span class="meta-label">Avail</span> <span class="mono">{{ formatUsd(row.balance_after_available) }}</span></span>
                <span class="cell-sub"><span class="meta-label">Frozen</span> <span class="mono">{{ formatUsd(row.balance_after_frozen) }}</span></span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Reference" min-width="170">
            <template #default="{ row }">
              <div v-if="row.reference_id" class="ref-cell">
                <button
                  v-if="['task', 'user'].includes((row.reference_type || '').toLowerCase())"
                  type="button"
                  class="ref-cell__link"
                  :title="`Open ${row.reference_type} ${row.reference_id}`"
                  @click.stop="openReference(row)"
                >
                  {{ row.reference_type || 'ref' }} · {{ shortId(row.reference_id, 8) }}
                </button>
                <CopyId
                  v-else
                  :value="row.reference_id"
                  :display="`${row.reference_type || 'ref'} · ${shortId(row.reference_id, 8)}`"
                />
              </div>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="Note" min-width="200">
            <template #default="{ row }">
              <span v-if="row.note" class="cell-ellipsis note-cell" :title="row.note">{{ row.note }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>

        <div class="table-footer">
          <span class="table-footer__info">
            Showing {{ rows.length === 0 ? 0 : (page - 1) * pageSize + 1 }}–{{ (page - 1) * pageSize + rows.length }}
            of {{ total.toLocaleString('en-US') }}
          </span>
          <el-pagination
            v-model:current-page="page"
            :page-size="pageSize"
            :total="total"
            :page-sizes="[10, 20, 50, 100]"
            layout="sizes, prev, pager, next"
            background
            :hide-on-single-page="false"
            @current-change="load"
            @size-change="handleSizeChange"
          />
        </div>
      </template>
    </div>
  </div>
</template>
