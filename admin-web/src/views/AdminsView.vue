<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, RefreshLeft, Search } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { UserListRow, UserRole } from '@/types'
import {
  USER_ROLES,
  accountStatusType,
  formatDate,
  roleLabel,
  roleType,
  titleCase,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CopyId from '@/components/CopyId.vue'

interface ErrInfo {
  code?: string
  message: string
}

const auth = useAuthStore()
const router = useRouter()

const admins = ref<UserListRow[]>([])
const loadingAdmins = ref(false)
const error = ref<ErrInfo | null>(null)
const actionError = ref<ErrInfo | null>(null)
const busyId = ref<string | null>(null)
const roleDrafts = reactive<Record<string, UserRole>>({})

const searchForm = reactive<{ q: string; role: '' | UserRole }>({ q: '', role: '' })
const candidates = ref<UserListRow[]>([])
const searching = ref(false)
const searched = ref(false)
const searchError = ref<ErrInfo | null>(null)
const searchPage = ref(1)
const searchPageSize = ref(10)
const searchTotal = ref(0)

let adminsSeq = 0
let searchSeq = 0

const isSuperAdmin = computed(() => auth.isSuperAdmin)
const selfId = computed(() => auth.user?.id ?? '')

const superCount = computed(() => admins.value.filter((u) => u.role === 'super_admin').length)
const adminCount = computed(() => admins.value.filter((u) => u.role === 'admin').length)

function isRole(value: unknown): value is UserRole {
  return typeof value === 'string' && (USER_ROLES as readonly string[]).includes(value)
}

function effectiveRole(user: UserListRow): UserRole {
  return roleDrafts[user.id] ?? user.role
}

function clearDrafts(): void {
  for (const key of Object.keys(roleDrafts)) delete roleDrafts[key]
}

async function fetchRoleUsers(role: UserRole): Promise<UserListRow[]> {
  const size = 100
  const all: UserListRow[] = []
  for (let p = 1; p <= 10; p++) {
    const res = await adminApi.listUsers({ role, page: p, page_size: size })
    const items = Array.isArray(res?.items) ? res.items : []
    all.push(...items)
    const total = Number(res?.total ?? all.length)
    if (items.length < size || all.length >= total) break
  }
  return all
}

function roleRank(role: UserRole): number {
  if (role === 'super_admin') return 0
  if (role === 'admin') return 1
  return 2
}

async function loadAdmins(silent = false): Promise<void> {
  if (!isSuperAdmin.value) return
  const seq = ++adminsSeq
  if (!silent) loadingAdmins.value = true
  error.value = null
  try {
    const [adminRows, superRows] = await Promise.all([fetchRoleUsers('admin'), fetchRoleUsers('super_admin')])
    if (seq !== adminsSeq) return
    const map = new Map<string, UserListRow>()
    for (const user of [...superRows, ...adminRows]) {
      if (user && user.id) map.set(user.id, user)
    }
    admins.value = Array.from(map.values()).sort((a, b) => {
      const byRole = roleRank(a.role) - roleRank(b.role)
      if (byRole !== 0) return byRole
      return (a.email || '').localeCompare(b.email || '')
    })
    clearDrafts()
  } catch (e) {
    if (seq !== adminsSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load administrators.'),
    }
  } finally {
    if (seq === adminsSeq) loadingAdmins.value = false
  }
}

async function runSearch(silent = false): Promise<void> {
  if (!isSuperAdmin.value) return
  const seq = ++searchSeq
  if (!silent) searching.value = true
  searchError.value = null
  try {
    const res = await adminApi.listUsers({
      q: searchForm.q.trim() || undefined,
      role: searchForm.role || undefined,
      page: searchPage.value,
      page_size: searchPageSize.value,
    })
    if (seq !== searchSeq) return
    candidates.value = Array.isArray(res?.items) ? res.items : []
    searchTotal.value = Number(res?.total ?? candidates.value.length)
    searched.value = true
    const lastPage = Math.max(1, Math.ceil(searchTotal.value / searchPageSize.value))
    if (candidates.value.length === 0 && searchTotal.value > 0 && searchPage.value > lastPage) {
      searchPage.value = lastPage
      void runSearch(true)
    }
  } catch (e) {
    if (seq !== searchSeq) return
    searchError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not search users.'),
    }
  } finally {
    if (seq === searchSeq) searching.value = false
  }
}

async function refreshAll(silent = true): Promise<void> {
  await loadAdmins(silent)
  if (searched.value) await runSearch(true)
}

onMounted(() => {
  if (isSuperAdmin.value) void loadAdmins()
})

// The layout re-fetches /me when the profile previously failed, so pick up a late promotion.
watch(isSuperAdmin, (value) => {
  if (value && admins.value.length === 0 && !loadingAdmins.value) void loadAdmins()
})
watch(
  () => auth.booted,
  () => {
    if (!isSuperAdmin.value) {
      admins.value = []
      candidates.value = []
    }
  },
)

function retryAll(): void {
  void loadAdmins()
  if (searched.value) void runSearch()
}

function setRoleDraft(user: UserListRow, value: unknown): void {
  if (isRole(value)) roleDrafts[user.id] = value
}

function submitSearch(): void {
  searchPage.value = 1
  searched.value = true
  void runSearch()
}

function resetSearch(): void {
  searchForm.q = ''
  searchForm.role = ''
  searchPage.value = 1
  candidates.value = []
  searchTotal.value = 0
  searchError.value = null
  searched.value = false
}

function handleSearchSize(size: number): void {
  searchPageSize.value = size
  searchPage.value = 1
  void runSearch()
}

function confirmCopy(user: UserListRow, target: UserRole): { title: string; message: string; confirmText: string; type: 'warning' | 'info' } {
  const email = user.email || 'this user'
  const from = user.role
  if (target === 'super_admin') {
    return {
      title: 'Grant super admin access',
      message:
        `${email} will become a super admin. Super admins can manage suppliers, channels, models, users, settings and other administrators, including changing roles and credits.`,
      confirmText: 'Grant super admin',
      type: 'warning',
    }
  }
  if (target === 'admin') {
    if (from === 'super_admin') {
      return {
        title: 'Change to admin',
        message: `${email} will be demoted from super admin to admin. They will lose the ability to manage other administrators or change roles.`,
        confirmText: 'Change to admin',
        type: 'warning',
      }
    }
    return {
      title: 'Grant admin access',
      message: `${email} will become an admin and gain access to this admin console (users, catalog, tasks, ledger, audit logs and settings).`,
      confirmText: 'Grant admin',
      type: 'info',
    }
  }
  return {
    title: 'Remove admin access',
    message: `${email} will become a regular user and immediately lose access to the admin console. Any active admin session is rejected on its next request.`,
    confirmText: 'Remove admin access',
    type: 'warning',
  }
}

async function applyRole(user: UserListRow, explicitTarget?: UserRole): Promise<void> {
  if (busyId.value) return
  const target = explicitTarget ?? effectiveRole(user)
  if (target === user.role) return
  if (user.id === selfId.value) {
    ElMessage.warning('You cannot change your own role.')
    delete roleDrafts[user.id]
    return
  }
  const copy = confirmCopy(user, target)
  try {
    await ElMessageBox.confirm(copy.message, copy.title, {
      confirmButtonText: copy.confirmText,
      cancelButtonText: 'Cancel',
      type: copy.type,
    })
  } catch {
    // Cancelled — revert the select to the server-side role.
    delete roleDrafts[user.id]
    return
  }

  busyId.value = user.id
  actionError.value = null
  try {
    await adminApi.updateUserRole(user.id, target)
    delete roleDrafts[user.id]
    ElMessage.success(
      target === 'user'
        ? `${user.email || 'User'} is no longer an admin.`
        : `${user.email || 'User'} is now ${target === 'super_admin' ? 'a super admin' : 'an admin'}.`,
    )
    await refreshAll(true)
  } catch (e) {
    delete roleDrafts[user.id]
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not update this role.'),
    }
    if (isApiError(e) && e.code === 'LAST_SUPER_ADMIN') {
      actionError.value.message = `${actionError.value.message} The platform must always keep at least one super admin.`
      void loadAdmins(true)
    } else if (isApiError(e) && (e.status === 404 || e.status === 409)) {
      void loadAdmins(true)
    }
  } finally {
    busyId.value = null
  }
}

function selfNote(user: UserListRow): string {
  return user.id === selfId.value ? 'This is you — your own role cannot be changed.' : ''
}

function rowDirty(user: UserListRow): boolean {
  return effectiveRole(user) !== user.role
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Admins"
      subtitle="Review who can access this console and grant or revoke administrator roles."
      eyebrow="Accounts"
    >
      <template #badge>
        <template v-if="isSuperAdmin && admins.length > 0">
          <span class="count-badge">{{ superCount }} super admin{{ superCount === 1 ? '' : 's' }}</span>
          <span class="count-badge">{{ adminCount }} admin{{ adminCount === 1 ? '' : 's' }}</span>
        </template>
      </template>
      <template #actions>
        <el-button v-if="isSuperAdmin" :icon="Refresh" :loading="loadingAdmins" @click="retryAll">Refresh</el-button>
      </template>
    </PageHeader>

    <div v-if="!isSuperAdmin" class="card access-card">
      <EmptyState
        icon="Lock"
        title="Super admin access required"
        description="Only super admins can view the administrator list or change roles. You are signed in as a regular admin, so this page is read-only for you — contact a super admin if a role change is needed."
      >
        <el-button type="primary" @click="router.push('/users')">Go to Users</el-button>
      </EmptyState>
    </div>

    <template v-else>
      <div class="info-strip">
        <el-icon><InfoFilled /></el-icon>
        <div>
          <strong>Role rules:</strong> admins manage users, catalog, tasks, ledger, audit logs and settings. Super admins
          can additionally change roles and manage administrators. You cannot change your own role, and the platform
          must always keep at least one super admin.
        </div>
      </div>

      <ErrorBanner
        v-if="error"
        :message="error.message"
        :code="error.code"
        :retrying="loadingAdmins"
        title="Could not load administrators"
        @retry="retryAll"
      />
      <ErrorBanner
        v-if="actionError"
        :message="actionError.message"
        :code="actionError.code"
        :show-retry="false"
        title="Role change failed"
      />

      <div class="card table-card">
        <div class="card__header">
          <div>
            <div class="card__title">Current administrators</div>
            <div class="card__subtitle">Everyone who can sign in to this console</div>
          </div>
          <span v-if="admins.length > 0" class="count-badge">{{ admins.length }}</span>
        </div>

        <div v-if="loadingAdmins && admins.length === 0" class="table-state">
          <LoadingState label="Loading administrators…" />
        </div>
        <div v-else-if="!loadingAdmins && admins.length === 0 && !error" class="table-state">
          <EmptyState
            icon="UserFilled"
            title="No administrators found"
            description="No accounts currently hold the admin or super admin role. Use “Find a user” below to promote someone."
          />
        </div>
        <div v-else-if="admins.length > 0" class="table-card__table">
          <el-table v-loading="loadingAdmins" :data="admins" class="data-table" row-key="id">
            <el-table-column label="Administrator" min-width="250">
              <template #default="{ row }">
                <div class="cell-stack">
                  <span class="cell-strong cell-ellipsis" :title="row.email">
                    {{ row.email || '—' }}
                    <StatusTag v-if="row.id === selfId" label="You" type="primary" class="you-tag" />
                  </span>
                  <span class="cell-sub">
                    {{ row.name || 'No name' }} · <span class="mono">{{ row.id.slice(0, 8) }}</span>
                  </span>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="Current role" width="150">
              <template #default="{ row }">
                <StatusTag :label="roleLabel(row.role)" :type="roleType(row.role)" />
              </template>
            </el-table-column>
            <el-table-column label="Change role" min-width="280">
              <template #default="{ row }">
                <div class="role-editor">
                  <el-tooltip :content="selfNote(row)" placement="top" :disabled="!selfNote(row)">
                    <div class="role-editor__select">
                      <el-select
                        :model-value="effectiveRole(row)"
                        size="default"
                        :disabled="row.id === selfId || busyId === row.id"
                        @change="(v: unknown) => setRoleDraft(row, v)"
                      >
                        <el-option v-for="r in USER_ROLES" :key="r" :label="roleLabel(r)" :value="r" />
                      </el-select>
                    </div>
                  </el-tooltip>
                  <el-tooltip
                    :content="row.id === selfId ? 'You cannot change your own role.' : 'Select a different role first.'"
                    placement="top"
                    :disabled="rowDirty(row) && row.id !== selfId"
                  >
                    <span>
                      <el-button
                        type="primary"
                        :plain="!rowDirty(row)"
                        :disabled="!rowDirty(row) || row.id === selfId"
                        :loading="busyId === row.id"
                        @click="applyRole(row)"
                      >
                        Apply
                      </el-button>
                    </span>
                  </el-tooltip>
                </div>
                <div v-if="row.id === selfId" class="role-editor__note">{{ selfNote(row) }}</div>
              </template>
            </el-table-column>
            <el-table-column label="Status" width="120">
              <template #default="{ row }">
                <StatusTag :label="titleCase(row.status)" :type="accountStatusType(row.status)" dot />
              </template>
            </el-table-column>
            <el-table-column label="User ID" width="150">
              <template #default="{ row }">
                <CopyId :value="row.id" short :head="8" />
              </template>
            </el-table-column>
            <el-table-column label="Created" width="160">
              <template #default="{ row }">
                <span class="nowrap">{{ formatDate(row.created_at) }}</span>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>

      <div class="card">
        <div class="card__header">
          <div>
            <div class="card__title">Find a user</div>
            <div class="card__subtitle">Promote a user to admin or super admin, or demote an administrator back to a regular user</div>
          </div>
        </div>
        <div class="card__body">
          <div class="toolbar">
            <el-input
              v-model="searchForm.q"
              placeholder="Search by email or name"
              clearable
              class="toolbar__search toolbar__search--wide"
              :prefix-icon="Search"
              @keyup.enter="submitSearch"
              @clear="submitSearch"
            />
            <el-select v-model="searchForm.role" placeholder="All roles" clearable class="toolbar__select" @change="submitSearch">
              <el-option v-for="r in USER_ROLES" :key="r" :label="roleLabel(r)" :value="r" />
            </el-select>
            <el-button type="primary" :icon="Search" :loading="searching" @click="submitSearch">Search</el-button>
            <el-button :icon="RefreshLeft" :disabled="!searched && !searchForm.q && !searchForm.role" @click="resetSearch">Reset</el-button>
            <span class="toolbar__spacer" />
            <span class="toolbar__hint">Leave the search empty to browse all users by role.</span>
          </div>

          <ErrorBanner
            v-if="searchError"
            :message="searchError.message"
            :code="searchError.code"
            :retrying="searching"
            title="Search failed"
            class="admind-search-error"
            @retry="runSearch()"
          />

          <div v-if="searching && candidates.length === 0" class="table-state">
            <LoadingState label="Searching users…" />
          </div>
          <div v-else-if="!searched && !searching" class="table-state">
            <EmptyState
              icon="Search"
              title="Search for a user"
              description="Enter an email or name above, or press Search to list all users. Then pick a role and press Apply — every change asks for confirmation."
              compact
            />
          </div>
          <div v-else-if="searched && candidates.length === 0 && !searchError" class="table-state">
            <EmptyState
              icon="User"
              title="No users match"
              :description="searchForm.q || searchForm.role ? 'Try a different search term or clear the role filter.' : 'No user accounts exist yet.'"
              compact
            >
              <el-button v-if="searchForm.q || searchForm.role" :icon="RefreshLeft" @click="resetSearch">Reset search</el-button>
            </EmptyState>
          </div>
          <template v-else-if="candidates.length > 0">
            <el-table v-loading="searching" :data="candidates" class="data-table candidate-table" row-key="id">
              <el-table-column label="User" min-width="230">
                <template #default="{ row }">
                  <div class="cell-stack">
                    <span class="cell-strong cell-ellipsis" :title="row.email">
                      {{ row.email || '—' }}
                      <StatusTag v-if="row.id === selfId" label="You" type="primary" class="you-tag" />
                    </span>
                    <span class="cell-sub">
                      {{ row.name || 'No name' }} · <span class="mono">{{ row.id.slice(0, 8) }}</span>
                    </span>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="Current role" width="140">
                <template #default="{ row }">
                  <StatusTag :label="roleLabel(row.role)" :type="roleType(row.role)" />
                </template>
              </el-table-column>
              <el-table-column label="Status" width="110">
                <template #default="{ row }">
                  <StatusTag :label="titleCase(row.status)" :type="accountStatusType(row.status)" dot />
                </template>
              </el-table-column>
              <el-table-column label="New role" width="210">
                <template #default="{ row }">
                  <div class="role-editor">
                    <el-tooltip :content="selfNote(row)" placement="top" :disabled="!selfNote(row)">
                      <div class="role-editor__select">
                        <el-select
                          :model-value="effectiveRole(row)"
                          :disabled="row.id === selfId || busyId === row.id"
                          @change="(v: unknown) => setRoleDraft(row, v)"
                        >
                          <el-option v-for="r in USER_ROLES" :key="r" :label="roleLabel(r)" :value="r" />
                        </el-select>
                      </div>
                    </el-tooltip>
                    <el-button
                      type="primary"
                      :plain="!rowDirty(row)"
                      :disabled="!rowDirty(row) || row.id === selfId"
                      :loading="busyId === row.id"
                      @click="applyRole(row)"
                    >
                      Apply
                    </el-button>
                  </div>
                  <div v-if="row.id === selfId" class="role-editor__note">{{ selfNote(row) }}</div>
                </template>
              </el-table-column>
              <el-table-column label="Joined" width="150">
                <template #default="{ row }">
                  <span class="nowrap">{{ formatDate(row.created_at) }}</span>
                </template>
              </el-table-column>
            </el-table>
            <div class="table-footer">
              <span class="table-footer__info">
                Showing {{ candidates.length === 0 ? 0 : (searchPage - 1) * searchPageSize + 1 }}–{{
                  (searchPage - 1) * searchPageSize + candidates.length
                }}
                of {{ searchTotal.toLocaleString('en-US') }} users
              </span>
              <el-pagination
                v-model:current-page="searchPage"
                :page-size="searchPageSize"
                :total="searchTotal"
                :page-sizes="[10, 20, 50]"
                layout="sizes, prev, pager, next"
                background
                :hide-on-single-page="false"
                @current-change="runSearch()"
                @size-change="handleSearchSize"
              />
            </div>
          </template>
        </div>
      </div>
    </template>
  </div>
</template>
