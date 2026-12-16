<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Refresh, RefreshLeft, Search } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { AuditLog } from '@/types'
import { formatDate, shortId } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import CopyId from '@/components/CopyId.vue'
import JsonBlock from '@/components/JsonBlock.vue'

const route = useRoute()
const router = useRouter()

const filters = reactive<{ action: string }>({ action: '' })
const page = ref(1)
const pageSize = ref(20)
const rows = ref<AuditLog[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)

let requestSeq = 0

const hasFilters = computed(() => filters.action.trim() !== '')

async function load(): Promise<void> {
  const seq = ++requestSeq
  loading.value = true
  error.value = null
  try {
    const res = await adminApi.listAuditLogs({
      page: page.value,
      page_size: pageSize.value,
      action: filters.action.trim() || undefined,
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
      message: errorMessage(e, 'Could not load audit logs.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function applyQuery(): void {
  filters.action = typeof route.query.action === 'string' ? route.query.action : ''
}

onMounted(() => {
  applyQuery()
  void load()
})

watch(
  () => route.query,
  () => {
    if (route.name !== 'audit-logs') return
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
  filters.action = ''
  page.value = 1
  if (route.query.action) {
    void router.replace({ path: '/audit-logs' })
  }
  void load()
}

function handleSizeChange(size: number): void {
  pageSize.value = size
  page.value = 1
  void load()
}

function hasMetadata(row: AuditLog): boolean {
  const meta = row.metadata
  if (meta === null || meta === undefined) return false
  if (typeof meta === 'string') return meta.trim() !== ''
  if (typeof meta === 'object') return Object.keys(meta as Record<string, unknown>).length > 0
  return true
}

function metadataPreview(row: AuditLog): string {
  const meta = row.metadata
  if (!meta || typeof meta !== 'object') return ''
  const text = JSON.stringify(meta)
  return text === '{}' ? '' : text
}

function actorId(row: AuditLog): string {
  return row.actor_user_id || ''
}

function actionTone(action: string): string {
  const a = action.toLowerCase()
  if (a.includes('delete') || a.includes('resolve') || a.includes('write_off') || a.includes('disable') || a.includes('revoke')) return 'is-danger'
  if (a.includes('create') || a.includes('grant') || a.includes('enable') || a.includes('login')) return 'is-positive'
  return ''
}

function openActor(row: AuditLog): void {
  const id = actorId(row)
  if (id) void router.push(`/users/${id}`)
}

function openTarget(row: AuditLog): void {
  const id = row.target_id || ''
  if (!id) return
  const type = (row.target_type || '').toLowerCase()
  if (type.includes('task')) {
    void router.push(`/tasks/${id}`)
  } else if (type.includes('user')) {
    void router.push(`/users/${id}`)
  }
}

function targetIsLinkable(row: AuditLog): boolean {
  const type = (row.target_type || '').toLowerCase()
  const id = row.target_id || ''
  if (!id) return false
  return type.includes('task') || type.includes('user')
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Audit Logs"
      subtitle="An immutable trail of every administrative action — who changed what, and when."
      eyebrow="Operations"
    >
      <template #badge>
        <span v-if="total > 0" class="count-badge">{{ total.toLocaleString('en-US') }} records</span>
      </template>
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
      </template>
    </PageHeader>

    <div class="card filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.action"
          placeholder="Filter by action, e.g. task.resolve or settings.update"
          clearable
          class="toolbar__search toolbar__search--wide"
          :prefix-icon="Search"
          @keyup.enter="search"
          @clear="search"
        />
        <el-button type="primary" :icon="Search" @click="search">Search</el-button>
        <el-button :icon="RefreshLeft" :disabled="!hasFilters" @click="resetFilters">Reset</el-button>
        <span class="toolbar__spacer" />
        <span class="toolbar__hint">Expand a row to inspect the stored metadata payload.</span>
      </div>
    </div>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load audit logs"
      @retry="load()"
    />

    <div class="card table-card">
      <div v-if="loading && rows.length === 0" class="table-state">
        <LoadingState label="Loading audit logs…" />
      </div>
      <div v-else-if="!loading && rows.length === 0 && !error" class="table-state">
        <EmptyState
          icon="Notebook"
          :title="hasFilters ? 'No audit records match this action' : 'No audit records yet'"
          :description="
            hasFilters
              ? 'Try a shorter action keyword (for example “user” or “settings”), or reset the filter.'
              : 'Administrative actions such as credit adjustments, role changes and task resolutions are recorded here.'
          "
        >
          <el-button v-if="hasFilters" :icon="RefreshLeft" @click="resetFilters">Reset filter</el-button>
        </EmptyState>
      </div>
      <template v-else>
        <el-table :data="rows" class="data-table audit-table" row-key="id">
          <el-table-column type="expand" width="44">
            <template #default="{ row }">
              <div class="audit-expand">
                <div class="audit-expand__grid">
                  <div class="audit-expand__meta">
                    <div class="block-label">Record</div>
                    <dl class="kv-list kv-list--compact">
                      <div class="kv">
                        <dt>Audit ID</dt>
                        <dd><CopyId :value="String(row.id)" /></dd>
                      </div>
                      <div class="kv">
                        <dt>Action</dt>
                        <dd><code class="mono">{{ row.action }}</code></dd>
                      </div>
                      <div class="kv">
                        <dt>Timestamp</dt>
                        <dd>{{ formatDate(row.created_at, { seconds: true }) }}</dd>
                      </div>
                      <div class="kv">
                        <dt>Actor</dt>
                        <dd>{{ row.actor_email || '—' }}</dd>
                      </div>
                      <div class="kv">
                        <dt>Actor user ID</dt>
                        <dd>
                          <CopyId v-if="actorId(row)" :value="actorId(row)" short :head="12" />
                          <span v-else class="muted">—</span>
                        </dd>
                      </div>
                      <div class="kv">
                        <dt>Target</dt>
                        <dd>{{ row.target_type || '—' }}</dd>
                      </div>
                      <div class="kv">
                        <dt>Target ID</dt>
                        <dd>
                          <CopyId v-if="row.target_id" :value="row.target_id" short :head="12" />
                          <span v-else class="muted">—</span>
                        </dd>
                      </div>
                    </dl>
                  </div>
                  <div class="audit-expand__meta">
                    <div class="block-label">Metadata</div>
                    <JsonBlock
                      v-if="hasMetadata(row)"
                      :value="row.metadata"
                      :max-height="260"
                      empty-text="No metadata recorded"
                    />
                    <div v-else class="section-empty">No metadata recorded for this action.</div>
                  </div>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Time" width="168">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Actor" min-width="220">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-strong cell-ellipsis" :title="row.actor_email">{{ row.actor_email || '—' }}</span>
                <button
                  v-if="actorId(row)"
                  type="button"
                  class="audit-actor-link mono"
                  title="Open actor profile"
                  @click.stop="openActor(row)"
                >
                  {{ shortId(actorId(row), 8) }}
                </button>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Action" min-width="230">
            <template #default="{ row }">
              <code class="action-chip" :class="actionTone(row.action)">{{ row.action }}</code>
            </template>
          </el-table-column>
          <el-table-column label="Target" min-width="220">
            <template #default="{ row }">
              <div v-if="row.target_type || row.target_id" class="cell-stack">
                <span class="target-type">{{ row.target_type || 'target' }}</span>
                <template v-if="row.target_id">
                  <button
                    v-if="targetIsLinkable(row)"
                    type="button"
                    class="audit-actor-link mono"
                    :title="`Open ${row.target_type} ${row.target_id}`"
                    @click.stop="openTarget(row)"
                  >
                    {{ shortId(row.target_id, 10) }}
                  </button>
                  <CopyId v-else :value="row.target_id" short :head="10" />
                </template>
                <span v-else class="muted">—</span>
              </div>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="Metadata" min-width="240">
            <template #default="{ row }">
              <code v-if="metadataPreview(row)" class="audit-meta-preview" :title="metadataPreview(row)">
                {{ metadataPreview(row) }}
              </code>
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
