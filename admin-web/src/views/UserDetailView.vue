<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Coin, Key, Refresh } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { ApiKey, LedgerEntry, Task, UserDetail, UserRole, UserStatus, Wallet } from '@/types'
import { formatSignedUsd, formatUsd } from '@/utils/money'
import {
  USER_ROLES,
  accountStatusType,
  apiKeyStatusType,
  formatDate,
  ledgerTypeType,
  roleLabel,
  roleType,
  taskStatusType,
  titleCase,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import CopyId from '@/components/CopyId.vue'
import CreditsDialog from '@/components/CreditsDialog.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const detail = ref<UserDetail | null>(null)
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)
const actionError = ref<{ code?: string; message: string } | null>(null)
const statusBusy = ref(false)
const roleBusy = ref(false)
const selectedRole = ref<UserRole | ''>('')
const creditsOpen = ref(false)

const userId = computed(() => String(route.params.id ?? ''))

let requestSeq = 0

async function load(silent = false): Promise<void> {
  const id = userId.value
  if (!id) return
  const seq = ++requestSeq
  if (!silent) loading.value = true
  error.value = null
  try {
    const res = await adminApi.getUser(id)
    if (seq !== requestSeq) return
    detail.value = res
    selectedRole.value = res.user.role
  } catch (e) {
    if (seq !== requestSeq) return
    if (!silent) detail.value = null
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load this user.'),
    }
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

onMounted(() => load())
watch(userId, () => {
  detail.value = null
  actionError.value = null
  selectedRole.value = ''
  void load()
})

const user = computed(() => detail.value?.user ?? null)
const wallet = computed<Wallet | null>(() => detail.value?.wallet ?? null)
const recentTasks = computed<Task[]>(() => detail.value?.recent_tasks ?? [])
const ledger = computed<LedgerEntry[]>(() => detail.value?.ledger ?? [])
const apiKeys = computed<ApiKey[]>(() => detail.value?.api_keys ?? [])

const walletTotal = computed(() => {
  if (!wallet.value) return '—'
  return formatUsd(Number(wallet.value.available_micros ?? 0) + Number(wallet.value.frozen_micros ?? 0))
})

const isSelf = computed(() => !!user.value && user.value.id === auth.user?.id)
const canChangeRole = computed(() => auth.isSuperAdmin && !!user.value && !isSelf.value)
const roleDirty = computed(
  () => !!user.value && selectedRole.value !== '' && selectedRole.value !== user.value.role,
)
const roleHint = computed(() => {
  if (!user.value) return ''
  if (!auth.isSuperAdmin) return 'Only super admins can change roles. Your role (admin) has read-only access to role settings.'
  if (isSelf.value) return 'You cannot change your own role.'
  return 'Changes take effect immediately. The API refuses to demote the last remaining super admin.'
})

const statusBlockReason = computed(() => {
  if (!user.value) return ''
  if (user.value.role === 'super_admin') return 'Super admin accounts cannot be disabled'
  if (isSelf.value) return 'You cannot disable your own account'
  return ''
})

async function applyRole(): Promise<void> {
  const current = user.value
  if (!current || !canChangeRole.value || !roleDirty.value) return
  const next = selectedRole.value as UserRole
  const consequence =
    next === 'user'
      ? 'They will immediately lose access to the admin console.'
      : next === 'super_admin'
        ? 'They will gain full super admin permissions, including role changes.'
        : 'They will gain access to the admin console.'
  try {
    await ElMessageBox.confirm(
      `Change the role of ${current.email} from ${roleLabel(current.role)} to ${roleLabel(next)}? ${consequence}`,
      'Change role',
      {
        confirmButtonText: 'Change role',
        cancelButtonText: 'Cancel',
        type: next === 'user' ? 'warning' : 'info',
      },
    )
  } catch {
    return
  }
  roleBusy.value = true
  actionError.value = null
  try {
    await adminApi.updateUserRole(current.id, next)
    ElMessage.success(`${current.email} is now ${roleLabel(next)}.`)
    await load(true)
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not change the role.'),
    }
    ElMessage.error(errorMessage(e, 'Could not change the role.'))
    selectedRole.value = current.role
  } finally {
    roleBusy.value = false
  }
}

async function toggleStatus(): Promise<void> {
  const current = user.value
  if (!current) return
  const next: UserStatus = current.status === 'active' ? 'disabled' : 'active'
  const verb = next === 'disabled' ? 'Disable' : 'Enable'
  actionError.value = null
  try {
    await ElMessageBox.confirm(
      next === 'disabled'
        ? `Disable ${current.email}? The user will no longer be able to sign in or use existing sessions and API keys.`
        : `Enable ${current.email}? The user will regain access to the platform.`,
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
  statusBusy.value = true
  try {
    await adminApi.updateUserStatus(current.id, next)
    ElMessage.success(`${current.email} was ${next === 'disabled' ? 'disabled' : 'enabled'}.`)
    await load(true)
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, `Could not ${verb.toLowerCase()} ${current.email}.`),
    }
    ElMessage.error(errorMessage(e))
  } finally {
    statusBusy.value = false
  }
}

async function onCreditsUpdated(nextWallet: Wallet | null): Promise<void> {
  if (nextWallet && detail.value) {
    detail.value = { ...detail.value, wallet: nextWallet }
  }
  await load(true)
}

function openTask(task: Task): void {
  if (task.id) void router.push(`/tasks/${task.id}`)
}

function keyPrefix(key: ApiKey): string {
  const prefix = key.prefix || ''
  if (!prefix) return '—'
  return prefix.startsWith('sk_live_') ? `${prefix}…` : `sk_live_${prefix}…`
}

function allowedModelsText(key: ApiKey): string {
  if (key.allowed_model_ids === null || key.allowed_model_ids === undefined) return 'All models'
  return `${key.allowed_model_ids.length} model${key.allowed_model_ids.length === 1 ? '' : 's'}`
}

function spendLimitText(key: ApiKey): string {
  if (key.spend_limit_micros === null || key.spend_limit_micros === undefined) return 'Unlimited'
  return formatUsd(key.spend_limit_micros)
}
</script>

<template>
  <div class="page">
    <PageHeader
      :title="user ? user.email : 'User Detail'"
      subtitle="Profile, wallet, credits and recent activity."
    >
      <template #badge>
        <template v-if="user">
          <StatusTag :label="roleLabel(user.role)" :type="roleType(user.role)" />
          <StatusTag :label="titleCase(user.status)" :type="accountStatusType(user.status)" dot />
        </template>
      </template>
      <template #actions>
        <el-button :icon="ArrowLeft" @click="router.push('/users')">Back to users</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
        <el-button
          v-if="user"
          type="primary"
          :icon="Coin"
          :disabled="!wallet"
          @click="creditsOpen = true"
        >
          Adjust credits
        </el-button>
      </template>
    </PageHeader>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load user"
      @retry="load()"
    />
    <ErrorBanner
      v-if="actionError"
      :message="actionError.message"
      :code="actionError.code"
      :show-retry="false"
      title="Action failed"
    />

    <div v-if="loading && !detail" class="card">
      <LoadingState label="Loading user…" />
    </div>

    <div v-else-if="!detail && error" class="card">
      <EmptyState icon="User" title="User unavailable" :description="error.message">
        <el-button type="primary" @click="router.push('/users')">Back to users</el-button>
      </EmptyState>
    </div>

    <template v-else-if="detail && user">
      <div class="detail-grid">
        <div class="card">
          <div class="card__header">
            <div>
              <div class="card__title">Profile</div>
              <div class="card__subtitle">Account identity and access</div>
            </div>
            <el-tooltip :disabled="!statusBlockReason" :content="statusBlockReason" placement="top">
              <span class="btn-wrap">
                <el-button
                  size="small"
                  :type="user.status === 'active' ? 'danger' : 'success'"
                  plain
                  :disabled="!!statusBlockReason || statusBusy"
                  :loading="statusBusy"
                  @click="toggleStatus"
                >
                  {{ user.status === 'active' ? 'Disable account' : 'Enable account' }}
                </el-button>
              </span>
            </el-tooltip>
          </div>
          <div class="card__body">
            <dl class="kv-list">
              <div class="kv">
                <dt>Email</dt>
                <dd>
                  <span class="strong">{{ user.email }}</span>
                  <StatusTag
                    v-if="user.email_verified_at"
                    label="Verified"
                    type="success"
                    size="small"
                    class="kv__tag"
                  />
                  <StatusTag v-else label="Unverified" type="warning" size="small" class="kv__tag" />
                </dd>
              </div>
              <div class="kv">
                <dt>Name</dt>
                <dd>{{ user.name || '—' }}</dd>
              </div>
              <div class="kv">
                <dt>User ID</dt>
                <dd><CopyId :value="user.id" /></dd>
              </div>
              <div class="kv">
                <dt>Role</dt>
                <dd><StatusTag :label="roleLabel(user.role)" :type="roleType(user.role)" /></dd>
              </div>
              <div class="kv">
                <dt>Status</dt>
                <dd><StatusTag :label="titleCase(user.status)" :type="accountStatusType(user.status)" dot /></dd>
              </div>
              <div class="kv">
                <dt>Email verified</dt>
                <dd>{{ user.email_verified_at ? formatDate(user.email_verified_at) : 'Not verified' }}</dd>
              </div>
              <div class="kv">
                <dt>Created</dt>
                <dd>{{ formatDate(user.created_at) }}</dd>
              </div>
            </dl>

            <div class="role-panel" :class="{ 'is-locked': !canChangeRole }">
              <div class="role-panel__head">
                <div class="role-panel__title">
                  <el-icon><Key /></el-icon>
                  <span>Role &amp; permissions</span>
                </div>
                <StatusTag v-if="!auth.isSuperAdmin" label="Super admin only" type="info" />
                <StatusTag v-else-if="isSelf" label="This is you" type="info" />
              </div>
              <div class="role-panel__row">
                <el-select
                  v-model="selectedRole"
                  class="role-panel__select"
                  :disabled="!canChangeRole || roleBusy"
                  placeholder="Select role"
                >
                  <el-option v-for="r in USER_ROLES" :key="r" :label="roleLabel(r)" :value="r" />
                </el-select>
                <el-button
                  type="primary"
                  :loading="roleBusy"
                  :disabled="!canChangeRole || !roleDirty"
                  @click="applyRole"
                >
                  Update role
                </el-button>
              </div>
              <div class="form-hint">{{ roleHint }}</div>
            </div>
          </div>
        </div>

        <div class="card wallet-card">
          <div class="card__header">
            <div>
              <div class="card__title">Wallet</div>
              <div class="card__subtitle">USD balance in micro-USD precision</div>
            </div>
            <span class="currency-chip">{{ wallet?.currency || 'USD' }}</span>
          </div>
          <div class="card__body">
            <div v-if="wallet" class="wallet">
              <div class="wallet__primary">
                <div class="wallet__label">Available balance</div>
                <div class="wallet__amount">{{ formatUsd(wallet.available_micros) }}</div>
                <div class="wallet__micros mono">{{ Number(wallet.available_micros ?? 0).toLocaleString('en-US') }} micros</div>
              </div>
              <div class="wallet__stats">
                <div class="wallet__stat">
                  <div class="wallet__stat-label">Frozen</div>
                  <div class="wallet__stat-value mono">{{ formatUsd(wallet.frozen_micros) }}</div>
                </div>
                <div class="wallet__stat">
                  <div class="wallet__stat-label">Total</div>
                  <div class="wallet__stat-value mono">{{ walletTotal }}</div>
                </div>
              </div>
              <div class="wallet__actions">
                <el-button type="primary" :icon="Coin" @click="creditsOpen = true">Adjust credits</el-button>
                <el-button @click="router.push({ path: '/ledger', query: { user_id: user.id } })">
                  View ledger
                </el-button>
              </div>
            </div>
            <EmptyState v-else icon="Wallet" title="No wallet" description="This account has no wallet record." compact />
          </div>
        </div>
      </div>

      <div class="card table-card">
        <div class="card__header">
          <div>
            <div class="card__title">Recent tasks</div>
            <div class="card__subtitle">Latest tasks created by this user</div>
          </div>
          <el-button
            size="small"
            @click="router.push({ path: '/tasks', query: { q: user.email } })"
          >
            View all tasks
          </el-button>
        </div>
        <EmptyState
          v-if="recentTasks.length === 0"
          icon="Tickets"
          title="No tasks yet"
          description="This user has not created any tasks."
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
          <el-table-column label="Model" min-width="190">
            <template #default="{ row }">
              <div class="cell-stack">
                <span class="cell-strong">{{ row.model_name || row.model_slug || '—' }}</span>
                <span v-if="row.model_version_label || row.model_version" class="cell-sub mono">
                  {{ row.model_version_label || row.model_version }}
                </span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Modality" width="100">
            <template #default="{ row }">
              <StatusTag :label="titleCase(row.modality)" :type="row.modality === 'video' ? 'warning' : 'primary'" />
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

      <div class="card table-card">
        <div class="card__header">
          <div>
            <div class="card__title">Ledger</div>
            <div class="card__subtitle">Recent wallet movements for this user</div>
          </div>
          <el-button size="small" @click="router.push({ path: '/ledger', query: { user_id: user.id } })">
            Open in Ledger
          </el-button>
        </div>
        <EmptyState
          v-if="ledger.length === 0"
          icon="Coin"
          title="No ledger entries"
          description="Grants, freezes, settlements and refunds will appear here."
          compact
        />
        <el-table v-else :data="ledger" class="data-table">
          <el-table-column label="Time" width="170">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Type" width="100">
            <template #default="{ row }">
              <StatusTag :label="titleCase(row.type)" :type="ledgerTypeType(row.type)" />
            </template>
          </el-table-column>
          <el-table-column label="Available Δ" width="120" align="right">
            <template #default="{ row }">
              <span class="mono" :class="Number(row.available_delta_micros) < 0 ? 'delta-neg' : Number(row.available_delta_micros) > 0 ? 'delta-pos' : 'muted'">
                {{ formatSignedUsd(row.available_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Frozen Δ" width="110" align="right">
            <template #default="{ row }">
              <span class="mono" :class="Number(row.frozen_delta_micros) < 0 ? 'delta-neg' : Number(row.frozen_delta_micros) > 0 ? 'delta-pos' : 'muted'">
                {{ formatSignedUsd(row.frozen_delta_micros) }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="Balances after" min-width="170">
            <template #default="{ row }">
              <span class="mono small">avail {{ formatUsd(row.balance_after_available) }} · frozen {{ formatUsd(row.balance_after_frozen) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Note" min-width="180">
            <template #default="{ row }">
              <span class="cell-ellipsis" :title="row.note">{{ row.note || '—' }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div class="card table-card">
        <div class="card__header">
          <div>
            <div class="card__title">API keys</div>
            <div class="card__subtitle">Open API credentials summary (secrets are never shown after creation)</div>
          </div>
          <span class="count-badge">{{ apiKeys.length }} key{{ apiKeys.length === 1 ? '' : 's' }}</span>
        </div>
        <EmptyState
          v-if="apiKeys.length === 0"
          icon="Key"
          title="No API keys"
          description="This user has not created any open API keys."
          compact
        />
        <el-table v-else :data="apiKeys" class="data-table">
          <el-table-column label="Name" min-width="160">
            <template #default="{ row }">
              <span class="cell-strong">{{ row.name || '—' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Prefix" width="170">
            <template #default="{ row }">
              <code class="mono small">{{ keyPrefix(row) }}</code>
            </template>
          </el-table-column>
          <el-table-column label="Status" width="100">
            <template #default="{ row }">
              <StatusTag :label="titleCase(row.status)" :type="apiKeyStatusType(row.status)" dot />
            </template>
          </el-table-column>
          <el-table-column label="Allowed models" width="140">
            <template #default="{ row }">
              <span>{{ allowedModelsText(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Spend limit" width="120" align="right">
            <template #default="{ row }">
              <span class="mono">{{ spendLimitText(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Last used" width="160">
            <template #default="{ row }">
              <span class="nowrap">{{ row.last_used_at ? formatDate(row.last_used_at) : 'Never' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="Created" width="160">
            <template #default="{ row }">
              <span class="nowrap">{{ formatDate(row.created_at) }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <CreditsDialog
        v-model="creditsOpen"
        :user-id="user.id"
        :user-email="user.email"
        :available-micros="wallet?.available_micros ?? null"
        @updated="onCreditsUpdated"
      />
    </template>
  </div>
</template>
