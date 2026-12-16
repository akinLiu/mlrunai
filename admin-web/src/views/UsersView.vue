<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, RefreshLeft, Search } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { UserListRow, UserRole, UserStatus } from '@/types'
import { formatUsd } from '@/utils/money'
import { USER_ROLES, USER_STATUSES, accountStatusType, formatDate, roleLabel, roleType, titleCase } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CreditsDialog from '@/components/CreditsDialog.vue'

const auth = useAuthStore()
const router = useRouter()

const filters = reactive<{ q: string; status: '' | UserStatus; role: '' | UserRole }>({
  q: '',
  status: '',
  role: '',
})
const page = ref(1)
const pageSize = ref(20)
const rows = ref<UserListRow[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)
const actionError = ref<{ code?: string; message: string } | null>(null)
const busyId = ref<string | null>(null)

const creditsOpen = ref(false)
const creditsTarget = ref<UserListRow | null>(null)

let requestSeq = 0

async function load(): Promise<void> {
  const seq = ++requestSeq
  loading.value = true
  error.value = null
  try {
    const res = await adminApi.listUsers({
      page: page.value,
      page_size: pageSize.value,
      q: filters.q.trim(),
      status: filters.status || undefined,
      role: filters.role || undefined,
    })
    if (seq !== requestSeq) return
    rows.value = Array.isArray(res?.items) ? res.items : []
    total.value = Number(res?.total ?? 0)
    // If the current page is now beyond the last page (e.g. after a filter change), step back.
    const lastPage = Math.max(1, Math.ceil(total.value / pageSize.value))
    if (rows.value.length === 0 && total.value > 0 && page.value > lastPage) {
      page.value = lastPage
      void load()
    }
  } catch (e) {
    if (seq !== requestSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load users.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function search(): void {
  actionError.value = null
  page.value = 1
  void load()
}

function resetFilters(): void {
  filters.q = ''
  filters.status = ''
  filters.role = ''
  actionError.value = null
  page.value = 1
  void load()
}

function handleSizeChange(size: number): void {
  pageSize.value = size
  page.value = 1
  void load()
}

onMounted(load)

function disableReason(row: UserListRow): string {
  if (row.role === 'super_admin') return 'Super admin accounts cannot be disabled'
  if (row.id === auth.user?.id) return 'You cannot disable your own account'
  return ''
}

async function toggleStatus(row: UserListRow): Promise<void> {
  const next: UserStatus = row.status === 'active' ? 'disabled' : 'active'
  const verb = next === 'disabled' ? 'Disable' : 'Enable'
  actionError.value = null
  try {
    await ElMessageBox.confirm(
      next === 'disabled'
        ? `Disable ${row.email}? The user will no longer be able to sign in or use existing sessions and API keys.`
        : `Enable ${row.email}? The user will regain access to the platform.`,
      `${verb} account`,
      {
        confirmButtonText: verb,
        cancelButtonText: 'Cancel',
        type: next === 'disabled' ? 'warning' : 'info',
      },
    )
  } catch {
    return
  }
  busyId.value = row.id
  try {
    await adminApi.updateUserStatus(row.id, next)
    ElMessage.success(`${row.email} was ${next === 'disabled' ? 'disabled' : 'enabled'}.`)
    await load()
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, `Could not ${verb.toLowerCase()} ${row.email}.`),
    }
    ElMessage.error(errorMessage(e, `Could not ${verb.toLowerCase()} ${row.email}.`))
  } finally {
    busyId.value = null
  }
}

function openCredits(row: UserListRow): void {
  creditsTarget.value = row
  creditsOpen.value = true
}

async function onCreditsUpdated(): Promise<void> {
  await load()
}

function viewUser(row: UserListRow): void {
  void router.push(`/users/${row.id}`)
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Users"
      subtitle="Search platform accounts, manage status and adjust USD balances."
    >
      <template #badge>
        <span v-if="total > 0" class="count-badge">{{ total.toLocaleString('en-US') }} total</span>
      </template>
    </PageHeader>

    <div class="card filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.q"
          placeholder="Search email or name"
          clearable
          class="toolbar__search"
          :prefix-icon="Search"
          @keyup.enter="search"
          @clear="search"
        />
        <el-select v-model="filters.status" placeholder="All statuses" clearable class="toolbar__select" @change="search">
          <el-option v-for="s in USER_STATUSES" :key="s" :label="titleCase(s)" :value="s" />
        </el-select>
        <el-select v-model="filters.role" placeholder="All roles" clearable class="toolbar__select" @change="search">
          <el-option v-for="r in USER_ROLES" :key="r" :label="roleLabel(r)" :value="r" />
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
      title="Could not load users"
      @retry="load"
    />
    <ErrorBanner
      v-if="actionError"
      :message="actionError.message"
      :code="actionError.code"
      :show-retry="false"
      title="Action failed"
    />

    <div class="card table-card">
      <div v-if="loading && rows.length === 0" class="table-state">
        <LoadingState label="Loading users…" />
      </div>
      <EmptyState
        v-else-if="rows.length === 0 && !error"
        icon="User"
        title="No users found"
        :description="
          filters.q || filters.status || filters.role
            ? 'Try adjusting your search or filters.'
            : 'Registered accounts will appear here.'
        "
        compact
      >
        <el-button v-if="filters.q || filters.status || filters.role" @click="resetFilters">Clear filters</el-button>
      </EmptyState>
      <template v-else-if="rows.length > 0">
        <el-table v-loading="loading" :data="rows" class="data-table" row-class-name="row-clickable" @row-click="viewUser">
          <el-table-column label="Email" min-width="220">
            <template #default="{ row }">
              <span class="table-link" :title="row.email">{{ row.email }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Name" min-width="140">
            <template #default="{ row }">
              <span class="cell-ellipsis" :title="row.name">{{ row.name || '—' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Role" width="120">
            <template #default="{ row }">
              <StatusTag :label="roleLabel(row.role)" :type="roleType(row.role)" />
            </template>
          </el-table-column>
          <el-table-column label="Status" width="108">
            <template #default="{ row }">
              <StatusTag :label="titleCase(row.status)" :type="accountStatusType(row.status)" dot />
            </template>
          </el-table-column>
          <el-table-column label="Available" width="120" align="right">
            <template #default="{ row }">
              <span class="mono strong">{{ formatUsd(row.available_micros) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Frozen" width="110" align="right">
            <template #default="{ row }">
              <span class="mono muted">{{ formatUsd(row.frozen_micros) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Tasks" width="84" align="right">
            <template #default="{ row }">
              <span class="mono">{{ Number(row.tasks_count ?? 0).toLocaleString('en-US') }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Created" width="164">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Actions" width="232" fixed="right">
            <template #default="{ row }">
              <div class="row-actions" @click.stop>
                <el-button link type="primary" size="small" @click="viewUser(row)">View</el-button>
                <el-tooltip :disabled="!disableReason(row)" :content="disableReason(row)" placement="top">
                  <span class="btn-wrap">
                    <el-button
                      link
                      size="small"
                      :type="row.status === 'active' ? 'danger' : 'success'"
                      :disabled="!!disableReason(row) || busyId === row.id"
                      :loading="busyId === row.id"
                      @click="toggleStatus(row)"
                    >
                      {{ row.status === 'active' ? 'Disable' : 'Enable' }}
                    </el-button>
                  </span>
                </el-tooltip>
                <el-button link type="primary" size="small" @click="openCredits(row)">Adjust credits</el-button>
              </div>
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

    <CreditsDialog
      v-model="creditsOpen"
      :user-id="creditsTarget?.id ?? ''"
      :user-email="creditsTarget?.email ?? ''"
      :available-micros="creditsTarget?.available_micros ?? null"
      @updated="onCreditsUpdated"
    />
  </div>
</template>
