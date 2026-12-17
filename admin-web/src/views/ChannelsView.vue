<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh, Share } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import type { ChannelPayload } from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { Channel, Supplier } from '@/types'
import { PROTOCOL_LABELS, formatDate, protocolLabel, protocolType } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import InlineError from '@/components/InlineError.vue'

interface ErrInfo {
  code?: string
  message: string
}

const suppliers = ref<Supplier[]>([])
const channels = ref<Channel[]>([])
const filterSupplierId = ref('')
const loading = ref(false)
const error = ref<ErrInfo | null>(null)
const actionError = ref<ErrInfo | null>(null)
const deletingId = ref<string | null>(null)
const switchingId = ref<string | null>(null)

const dialogOpen = ref(false)
const dialogMode = ref<'create' | 'edit'>('create')
const editingId = ref<string | null>(null)
const editingSupplierLabel = ref('')
const saving = ref(false)
const formTouched = ref(false)
const formError = ref<ErrInfo | null>(null)

const form = reactive({
  supplier_id: '',
  name: '',
  priority: 0,
  timeout_seconds: 120,
  max_concurrency: 8,
  enabled: true,
})

const isEdit = computed(() => dialogMode.value === 'edit')
const dialogTitle = computed(() => (isEdit.value ? 'Edit channel' : 'Add channel'))

const formErrors = computed<Record<string, string>>(() => {
  const errors: Record<string, string> = {}
  if (!isEdit.value && !form.supplier_id) errors.supplier_id = 'Select a supplier.'
  if (!form.name.trim()) errors.name = 'Name is required.'
  if (!Number.isInteger(Number(form.priority))) errors.priority = 'Priority must be a whole number.'
  if (!Number.isInteger(Number(form.timeout_seconds)) || Number(form.timeout_seconds) < 1) {
    errors.timeout_seconds = 'Timeout must be a whole number of at least 1 second.'
  }
  if (!Number.isInteger(Number(form.max_concurrency)) || Number(form.max_concurrency) < 1) {
    errors.max_concurrency = 'Max concurrency must be a whole number of at least 1.'
  }
  return errors
})

const formValid = computed(() => Object.keys(formErrors.value).length === 0)

function shownError(key: string): string {
  return formTouched.value ? (formErrors.value[key] ?? '') : ''
}

function supplierOptionLabel(s: Supplier): string {
  const proto = PROTOCOL_LABELS[s.protocol] ?? s.protocol
  return `${s.name} (${proto})${s.status === 'disabled' ? ' — disabled' : ''}`
}

let channelSeq = 0

async function loadChannels(silent = false): Promise<void> {
  const seq = ++channelSeq
  if (!silent) loading.value = true
  error.value = null
  try {
    const res = await adminApi.listChannels(filterSupplierId.value || undefined)
    if (seq !== channelSeq) return
    channels.value = Array.isArray(res?.items) ? res.items : []
  } catch (e) {
    if (seq !== channelSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load channels.'),
    }
  } finally {
    if (seq === channelSeq) loading.value = false
  }
}

async function loadAll(): Promise<void> {
  const seq = ++channelSeq
  loading.value = true
  error.value = null
  try {
    const [supplierRes, channelRes] = await Promise.all([
      adminApi.listSuppliers(),
      adminApi.listChannels(filterSupplierId.value || undefined),
    ])
    if (seq !== channelSeq) return
    suppliers.value = Array.isArray(supplierRes?.items) ? supplierRes.items : []
    channels.value = Array.isArray(channelRes?.items) ? channelRes.items : []
  } catch (e) {
    if (seq !== channelSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load channels.'),
    }
  } finally {
    if (seq === channelSeq) loading.value = false
  }
}

onMounted(loadAll)

function openCreate(): void {
  dialogMode.value = 'create'
  editingId.value = null
  editingSupplierLabel.value = ''
  form.supplier_id = filterSupplierId.value || ''
  form.name = ''
  form.priority = 0
  form.timeout_seconds = 120
  form.max_concurrency = 8
  form.enabled = true
  formTouched.value = false
  formError.value = null
  dialogOpen.value = true
}

function openEdit(channel: Channel): void {
  dialogMode.value = 'edit'
  editingId.value = channel.id
  editingSupplierLabel.value = `${channel.supplier_name} (${protocolLabel(channel.supplier_protocol)})`
  form.supplier_id = channel.supplier_id
  form.name = channel.name
  form.priority = Number(channel.priority ?? 0)
  form.timeout_seconds = Number(channel.timeout_seconds ?? 120)
  form.max_concurrency = Number(channel.max_concurrency ?? 8)
  form.enabled = !!channel.enabled
  formTouched.value = false
  formError.value = null
  dialogOpen.value = true
}

async function submit(): Promise<void> {
  formTouched.value = true
  formError.value = null
  if (!formValid.value) {
    formError.value = { message: 'Please fix the highlighted fields before saving.' }
    return
  }
  saving.value = true
  try {
    if (dialogMode.value === 'create') {
      const payload: ChannelPayload = {
        supplier_id: form.supplier_id,
        name: form.name.trim(),
        priority: Number(form.priority),
        timeout_seconds: Number(form.timeout_seconds),
        max_concurrency: Number(form.max_concurrency),
        enabled: form.enabled,
      }
      await adminApi.createChannel(payload)
      ElMessage.success(`Channel "${payload.name}" created.`)
    } else if (editingId.value) {
      // supplier_id is immutable after creation (PATCH only accepts name/priority/timeout/max_concurrency/enabled).
      const payload: ChannelPayload = {
        name: form.name.trim(),
        priority: Number(form.priority),
        timeout_seconds: Number(form.timeout_seconds),
        max_concurrency: Number(form.max_concurrency),
        enabled: form.enabled,
      }
      await adminApi.updateChannel(editingId.value, payload)
      ElMessage.success(`Channel "${payload.name}" updated.`)
    }
    dialogOpen.value = false
    if (suppliers.value.length === 0) await loadAll()
    else await loadChannels(true)
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save the channel.'),
    }
  } finally {
    saving.value = false
  }
}

async function onSwitchChange(channel: Channel, value: string | number | boolean): Promise<void> {
  const next = Boolean(value)
  if (switchingId.value) return
  switchingId.value = channel.id
  actionError.value = null
  try {
    await adminApi.updateChannel(channel.id, { enabled: next })
    channel.enabled = next
    ElMessage.success(`Channel "${channel.name}" ${next ? 'enabled' : 'disabled'}.`)
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, `Could not ${next ? 'enable' : 'disable'} channel "${channel.name}".`),
    }
    ElMessage.error(errorMessage(e))
  } finally {
    switchingId.value = null
  }
}

async function remove(channel: Channel): Promise<void> {
  actionError.value = null
  const bindings = Number(channel.bindings_count ?? 0)
  try {
    await ElMessageBox.confirm(
      bindings > 0
        ? `Delete channel "${channel.name}"? It is referenced by ${bindings} model binding(s); the API will refuse with CHANNEL_IN_USE until those bindings are removed.`
        : `Delete channel "${channel.name}" (${channel.supplier_name})? This cannot be undone.`,
      'Delete channel',
      { confirmButtonText: 'Delete', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  deletingId.value = channel.id
  try {
    await adminApi.deleteChannel(channel.id)
    ElMessage.success(`Channel "${channel.name}" deleted.`)
    await loadChannels(true)
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, `Could not delete channel "${channel.name}".`),
    }
    ElMessage.error(errorMessage(e))
  } finally {
    deletingId.value = null
  }
}

const filterActive = computed(() => !!filterSupplierId.value)
</script>

<template>
  <div class="page">
    <PageHeader
      title="Channels"
      subtitle="Routing endpoints under each supplier. Bindings connect model versions to channels."
    >
      <template #badge>
        <span v-if="channels.length > 0" class="count-badge">{{ channels.length }} shown</span>
      </template>
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="loadAll">Refresh</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">Add channel</el-button>
      </template>
    </PageHeader>

    <div class="card filter-card">
      <div class="toolbar">
        <span class="toolbar__label">Supplier</span>
        <el-select
          v-model="filterSupplierId"
          placeholder="All suppliers"
          clearable
          class="toolbar__select toolbar__select--wide"
          @change="loadChannels()"
        >
          <el-option v-for="s in suppliers" :key="s.id" :label="supplierOptionLabel(s)" :value="s.id" />
        </el-select>
        <el-button v-if="filterActive" @click="filterSupplierId = ''; loadChannels()">Clear filter</el-button>
        <span class="toolbar__spacer" />
        <span class="toolbar__hint">Channel priority breaks ties between bindings. Equal priorities allow weighted traffic sharing.</span>
      </div>
    </div>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load channels"
      @retry="loadAll"
    />
    <ErrorBanner
      v-if="actionError"
      :message="actionError.message"
      :code="actionError.code"
      :show-retry="false"
      title="Action failed"
    />

    <div class="card table-card">
      <div v-if="loading && channels.length === 0" class="table-state">
        <LoadingState label="Loading channels…" />
      </div>
      <EmptyState
        v-else-if="channels.length === 0 && !error"
        icon="Share"
        :title="filterActive ? 'No channels for this supplier' : 'No channels yet'"
        :description="
          filterActive
            ? 'Clear the supplier filter or add a channel for the selected supplier.'
            : 'Channels belong to a supplier and define priority, timeout and concurrency.'
        "
        compact
      >
        <el-button v-if="filterActive" @click="filterSupplierId = ''; loadChannels()">Clear filter</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">Add channel</el-button>
      </EmptyState>
      <el-table v-else-if="channels.length > 0" v-loading="loading" :data="channels" class="data-table">
        <el-table-column label="Supplier" min-width="210">
          <template #default="{ row }">
            <div class="cell-stack">
              <span class="cell-strong">{{ row.supplier_name || '—' }}</span>
              <StatusTag :label="protocolLabel(row.supplier_protocol)" :type="protocolType(row.supplier_protocol)" />
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Channel" min-width="170">
          <template #default="{ row }">
            <span class="cell-strong">{{ row.name }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Priority" width="86" align="right">
          <template #default="{ row }">
            <span class="mono">{{ row.priority }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Timeout" width="96" align="right">
          <template #default="{ row }">
            <span class="mono">{{ row.timeout_seconds }}s</span>
          </template>
        </el-table-column>
        <el-table-column label="Max concurrency" width="132" align="right">
          <template #default="{ row }">
            <span class="mono">{{ row.max_concurrency }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Enabled" width="96">
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled"
              inline-prompt
              active-text="On"
              inactive-text="Off"
              :loading="switchingId === row.id"
              :disabled="switchingId === row.id"
              @change="(val: string | number | boolean) => onSwitchChange(row, val)"
            />
          </template>
        </el-table-column>
        <el-table-column label="Bindings" width="92" align="right">
          <template #default="{ row }">
            <span class="mono" :class="Number(row.bindings_count ?? 0) === 0 ? 'muted' : ''">{{ Number(row.bindings_count ?? 0) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Updated" width="164">
          <template #default="{ row }">
            <span class="nowrap">{{ formatDate(row.updated_at || row.created_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="Actions" width="140" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button link type="primary" size="small" @click="openEdit(row)">Edit</el-button>
              <el-button
                link
                type="danger"
                size="small"
                :loading="deletingId === row.id"
                :disabled="deletingId === row.id"
                @click="remove(row)"
              >
                Delete
              </el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog
      v-model="dialogOpen"
      width="620px"
      align-center
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      append-to-body
      class="app-dialog"
    >
      <template #header>
        <div class="dialog-title">
          <div class="dialog-title__icon"><el-icon><Share /></el-icon></div>
          <div>
            <div class="dialog-title__text">{{ dialogTitle }}</div>
            <div class="dialog-title__sub">
              {{
                isEdit
                  ? 'Update routing parameters. The owning supplier cannot be changed after creation.'
                  : 'A channel routes requests to one supplier. Add bindings on a model version to use it.'
              }}
            </div>
          </div>
        </div>
      </template>

      <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
        <el-form-item label="Supplier" :error="shownError('supplier_id')" required>
          <template v-if="isEdit">
            <el-input :model-value="editingSupplierLabel" disabled />
            <div class="form-hint">The supplier is fixed for an existing channel.</div>
          </template>
          <template v-else>
            <el-select v-model="form.supplier_id" class="w-full" placeholder="Select a supplier" :disabled="saving" filterable>
              <el-option v-for="s in suppliers" :key="s.id" :label="supplierOptionLabel(s)" :value="s.id" />
            </el-select>
            <div v-if="suppliers.length === 0" class="form-hint form-hint--warn">
              No suppliers exist yet — create a supplier first on the Suppliers page.
            </div>
            <div v-else class="form-hint">Supplier status and protocol are shown next to each option.</div>
          </template>
        </el-form-item>

        <el-form-item label="Channel name" :error="shownError('name')" required>
          <el-input v-model="form.name" placeholder="e.g. primary-video" :disabled="saving" maxlength="100" />
          <div class="form-hint">Must be unique within the selected supplier.</div>
        </el-form-item>

        <div class="form-grid form-grid--3">
          <el-form-item label="Priority" :error="shownError('priority')">
            <el-input-number
              v-model="form.priority"
              class="w-full"
              :step="1"
              step-strictly
              controls-position="right"
              :disabled="saving"
            />
            <div class="form-hint">Applies across versions. Use the same priority to share traffic.</div>
          </el-form-item>
          <el-form-item label="Timeout (seconds)" :error="shownError('timeout_seconds')">
            <el-input-number
              v-model="form.timeout_seconds"
              class="w-full"
              :min="1"
              :max="3600"
              :step="1"
              step-strictly
              controls-position="right"
              :disabled="saving"
            />
          </el-form-item>
          <el-form-item label="Max concurrency" :error="shownError('max_concurrency')">
            <el-input-number
              v-model="form.max_concurrency"
              class="w-full"
              :min="1"
              :max="1000"
              :step="1"
              step-strictly
              controls-position="right"
              :disabled="saving"
            />
          </el-form-item>
        </div>

        <el-form-item label="Enabled">
          <div class="switch-row">
            <el-switch v-model="form.enabled" :disabled="saving" />
            <span class="switch-row__text">{{ form.enabled ? 'Enabled — eligible for routing' : 'Disabled — skipped when routing tasks' }}</span>
          </div>
          <div class="form-hint">Disabled channels are skipped when routing tasks, even if a binding points to them.</div>
        </el-form-item>

        <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />
      </el-form>

      <template #footer>
        <div class="dialog-footer">
          <el-button :disabled="saving" @click="dialogOpen = false">Cancel</el-button>
          <el-button type="primary" :loading="saving" :disabled="!isEdit && suppliers.length === 0" @click="submit">
            {{ isEdit ? 'Save changes' : 'Create channel' }}
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>
