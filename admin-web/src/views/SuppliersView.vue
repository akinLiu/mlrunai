<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { OfficeBuilding, Plus, Refresh } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import type { SupplierPayload } from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { Supplier } from '@/types'
import { ASYNC_PROTOCOLS, PROTOCOLS, formatDate, protocolLabel, protocolType, supplierStatusType, titleCase } from '@/utils/format'
import { isValidBaseUrl, isValidCode, parseJsonObject } from '@/utils/validation'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import JsonEditor from '@/components/JsonEditor.vue'
import InlineError from '@/components/InlineError.vue'

interface ErrInfo {
  code?: string
  message: string
}

const suppliers = ref<Supplier[]>([])
const loading = ref(false)
const error = ref<ErrInfo | null>(null)
const actionError = ref<ErrInfo | null>(null)
const deletingId = ref<string | null>(null)

const dialogOpen = ref(false)
const dialogMode = ref<'create' | 'edit'>('create')
const editingId = ref<string | null>(null)
const existingKeyMasked = ref('')
const saving = ref(false)
const formTouched = ref(false)
const formError = ref<ErrInfo | null>(null)

const form = reactive({
  name: '',
  code: '',
  protocol: 'openai_images',
  base_url: '',
  api_key: '',
  extra_config: '{}',
  status: 'active',
})

const isEdit = computed(() => dialogMode.value === 'edit')
const dialogTitle = computed(() => (isEdit.value ? 'Edit supplier' : 'Add supplier'))
const isAsyncProtocol = computed(() => (ASYNC_PROTOCOLS as readonly string[]).includes(form.protocol))

const formErrors = computed<Record<string, string>>(() => {
  const errors: Record<string, string> = {}
  if (!form.name.trim()) errors.name = 'Name is required.'
  if (!form.code.trim()) errors.code = 'Code is required.'
  else if (!isValidCode(form.code.trim())) {
    errors.code = 'Use lowercase letters, digits and hyphens; must start with a letter or digit (e.g. "happywan-prod").'
  }
  if (!(PROTOCOLS as readonly string[]).includes(form.protocol)) errors.protocol = 'Select a protocol.'
  if (!form.base_url.trim()) errors.base_url = 'Base URL is required.'
  else if (!isValidBaseUrl(form.base_url.trim())) errors.base_url = 'Must be a valid http:// or https:// URL.'
  const cfg = parseJsonObject(form.extra_config, 'Extra config', { allowEmpty: true })
  if (!cfg.ok) errors.extra_config = cfg.error
  return errors
})

const formValid = computed(() => Object.keys(formErrors.value).length === 0)

const extraConfigHint = computed(() =>
  isAsyncProtocol.value
    ? 'Optional keys for async video protocols: "submit_path" (default "/v1/videos/generations") and "poll_path" (default "/v1/videos/{id}", supports the {id} placeholder). Example: {"submit_path":"/v1/videos/generations","poll_path":"/v1/videos/{id}"}'
    : 'Synchronous protocol. Optional JSON object merged into the adapter config — leave as {} unless your upstream needs it.',
)

const extraConfigValidate = (text: string): string | null => {
  const res = parseJsonObject(text, 'Extra config', { allowEmpty: true })
  return res.ok ? null : res.error
}

function shownError(key: string): string {
  return formTouched.value ? (formErrors.value[key] ?? '') : ''
}

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const res = await adminApi.listSuppliers()
    suppliers.value = Array.isArray(res?.items) ? res.items : []
  } catch (e) {
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load suppliers.'),
    }
  } finally {
    loading.value = false
  }
}

onMounted(load)

function openCreate(): void {
  dialogMode.value = 'create'
  editingId.value = null
  existingKeyMasked.value = ''
  form.name = ''
  form.code = ''
  form.protocol = 'openai_images'
  form.base_url = ''
  form.api_key = ''
  form.extra_config = '{}'
  form.status = 'active'
  formTouched.value = false
  formError.value = null
  dialogOpen.value = true
}

function openEdit(supplier: Supplier): void {
  dialogMode.value = 'edit'
  editingId.value = supplier.id
  existingKeyMasked.value = supplier.api_key_masked || ''
  form.name = supplier.name
  form.code = supplier.code
  form.protocol = supplier.protocol
  form.base_url = supplier.base_url
  form.api_key = ''
  const cfg = supplier.extra_config
  form.extra_config = cfg && typeof cfg === 'object' && Object.keys(cfg).length > 0 ? JSON.stringify(cfg, null, 2) : '{}'
  form.status = supplier.status === 'disabled' ? 'disabled' : 'active'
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
  const cfg = parseJsonObject(form.extra_config, 'Extra config', { allowEmpty: true })
  if (!cfg.ok) {
    formError.value = { message: cfg.error }
    return
  }
  const apiKey = form.api_key.trim()
  saving.value = true
  try {
    if (dialogMode.value === 'create') {
      const payload: SupplierPayload = {
        name: form.name.trim(),
        code: form.code.trim(),
        protocol: form.protocol,
        base_url: form.base_url.trim(),
        extra_config: cfg.value,
        status: form.status,
      }
      if (apiKey) payload.api_key = apiKey
      await adminApi.createSupplier(payload)
      ElMessage.success(`Supplier "${payload.name}" created.`)
    } else if (editingId.value) {
      const payload: Partial<SupplierPayload> = {
        name: form.name.trim(),
        protocol: form.protocol,
        base_url: form.base_url.trim(),
        extra_config: cfg.value,
        status: form.status,
      }
      // Blank API key on edit means "keep the existing key"; only send it when the admin typed a new one.
      if (apiKey) payload.api_key = apiKey
      await adminApi.updateSupplier(editingId.value, payload)
      ElMessage.success(`Supplier "${payload.name}" updated.`)
    }
    dialogOpen.value = false
    await load()
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save the supplier.'),
    }
  } finally {
    saving.value = false
  }
}

async function remove(supplier: Supplier): Promise<void> {
  actionError.value = null
  const hasChannels = Number(supplier.channels_count ?? 0) > 0
  try {
    await ElMessageBox.confirm(
      hasChannels
        ? `Delete supplier "${supplier.name}" (${supplier.code})? It still has ${supplier.channels_count} channel(s); the API will refuse with SUPPLIER_IN_USE until those channels are removed.`
        : `Delete supplier "${supplier.name}" (${supplier.code})? This cannot be undone.`,
      'Delete supplier',
      { confirmButtonText: 'Delete', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  deletingId.value = supplier.id
  try {
    await adminApi.deleteSupplier(supplier.id)
    ElMessage.success(`Supplier "${supplier.name}" deleted.`)
    await load()
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, `Could not delete supplier "${supplier.name}".`),
    }
    ElMessage.error(errorMessage(e, `Could not delete supplier "${supplier.name}".`))
  } finally {
    deletingId.value = null
  }
}

function keyText(supplier: Supplier): string {
  if (supplier.api_key_masked) return supplier.api_key_masked
  return supplier.has_api_key ? '••••••••' : 'Not set'
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Suppliers"
      subtitle="Upstream providers, credentials and protocol adapters."
    >
      <template #badge>
        <span v-if="suppliers.length > 0" class="count-badge">{{ suppliers.length }} supplier{{ suppliers.length === 1 ? '' : 's' }}</span>
      </template>
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">Add supplier</el-button>
      </template>
    </PageHeader>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load suppliers"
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
      <div v-if="loading && suppliers.length === 0" class="table-state">
        <LoadingState label="Loading suppliers…" />
      </div>
      <EmptyState
        v-else-if="suppliers.length === 0 && !error"
        icon="OfficeBuilding"
        title="No suppliers yet"
        description="Add an upstream supplier with its protocol and credentials, then create channels under it."
        compact
      >
        <el-button type="primary" :icon="Plus" @click="openCreate">Add supplier</el-button>
      </EmptyState>
      <el-table v-else-if="suppliers.length > 0" v-loading="loading" :data="suppliers" class="data-table">
        <el-table-column label="Supplier" min-width="190">
          <template #default="{ row }">
            <div class="cell-stack">
              <span class="cell-strong">{{ row.name }}</span>
              <code class="cell-sub mono">{{ row.code }}</code>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Protocol" width="160">
          <template #default="{ row }">
            <StatusTag :label="protocolLabel(row.protocol)" :type="protocolType(row.protocol)" />
          </template>
        </el-table-column>
        <el-table-column label="Base URL" min-width="220">
          <template #default="{ row }">
            <el-tooltip :content="row.base_url" placement="top" :show-after="300">
              <code class="mono small cell-ellipsis">{{ row.base_url }}</code>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="API key" width="170">
          <template #default="{ row }">
            <code v-if="row.api_key_masked || row.has_api_key" class="mono small">{{ keyText(row) }}</code>
            <span v-else class="muted">Not set</span>
          </template>
        </el-table-column>
        <el-table-column label="Status" width="104">
          <template #default="{ row }">
            <StatusTag :label="titleCase(row.status)" :type="supplierStatusType(row.status)" dot />
          </template>
        </el-table-column>
        <el-table-column label="Channels" width="96" align="right">
          <template #default="{ row }">
            <span class="mono">{{ Number(row.channels_count ?? 0) }}</span>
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
      width="660px"
      align-center
      :close-on-click-modal="false"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      append-to-body
      class="app-dialog"
    >
      <template #header>
        <div class="dialog-title">
          <div class="dialog-title__icon"><el-icon><OfficeBuilding /></el-icon></div>
          <div>
            <div class="dialog-title__text">{{ dialogTitle }}</div>
            <div class="dialog-title__sub">
              {{
                isEdit
                  ? 'Update connection details. Leave the API key blank to keep the existing secret.'
                  : 'Register an upstream provider. The API key is encrypted at rest and only ever shown masked.'
              }}
            </div>
          </div>
        </div>
      </template>

      <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
        <div class="form-grid">
          <el-form-item label="Name" :error="shownError('name')" required>
            <el-input v-model="form.name" placeholder="e.g. Happywan Production" :disabled="saving" maxlength="100" />
          </el-form-item>
          <el-form-item label="Code" :error="shownError('code')" required>
            <el-input
              v-model="form.code"
              placeholder="e.g. happywan-prod"
              :disabled="saving || isEdit"
              class="mono-input"
              maxlength="64"
            />
            <div class="form-hint">
              {{ isEdit ? 'The code is an immutable identifier and cannot be changed.' : 'Lowercase letters, digits and hyphens; unique identifier.' }}
            </div>
          </el-form-item>
        </div>

        <div class="form-grid">
          <el-form-item label="Protocol" :error="shownError('protocol')" required>
            <el-select v-model="form.protocol" class="w-full" :disabled="saving">
              <el-option v-for="p in PROTOCOLS" :key="p" :label="`${protocolLabel(p)} (${p})`" :value="p" />
            </el-select>
            <div class="form-hint">
              {{ isAsyncProtocol ? 'Asynchronous polling protocol — configure submit_path / poll_path below if needed.' : 'Synchronous protocol — results are returned in the submit call.' }}
            </div>
          </el-form-item>
          <el-form-item label="Status" required>
            <el-select v-model="form.status" class="w-full" :disabled="saving">
              <el-option label="Active" value="active" />
              <el-option label="Disabled" value="disabled" />
            </el-select>
            <div class="form-hint">Disabled suppliers make their channels unavailable for new tasks.</div>
          </el-form-item>
        </div>

        <el-form-item label="Base URL" :error="shownError('base_url')" required>
          <el-input v-model="form.base_url" placeholder="https://api.upstream.example/v1" :disabled="saving" class="mono-input" />
          <div class="form-hint">Must start with http:// or https://. Protocol paths are appended by the adapter.</div>
        </el-form-item>

        <el-form-item label="API key" :error="shownError('api_key')">
          <el-input
            v-model="form.api_key"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="isEdit ? 'Leave blank to keep existing' : 'Enter API key'"
            :disabled="saving"
          />
          <div class="form-hint">
            <template v-if="isEdit">
              Current key: <code class="mono">{{ existingKeyMasked || 'Not set' }}</code>. Leave blank to keep the existing key; typing a value replaces it.
            </template>
            <template v-else>
              Stored encrypted; only a masked form is returned by the API. Optional — you can add it later.
            </template>
          </div>
        </el-form-item>

        <JsonEditor
          v-model="form.extra_config"
          label="Extra config (JSON object)"
          :rows="5"
          :validate="extraConfigValidate"
          :hint="extraConfigHint"
          placeholder='{"submit_path":"/v1/videos/generations","poll_path":"/v1/videos/{id}"}'
        />

        <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />
      </el-form>

      <template #footer>
        <div class="dialog-footer">
          <el-button :disabled="saving" @click="dialogOpen = false">Cancel</el-button>
          <el-button type="primary" :loading="saving" @click="submit">
            {{ isEdit ? 'Save changes' : 'Create supplier' }}
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>
