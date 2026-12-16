<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Check, Refresh, RefreshLeft } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { SettingItem } from '@/types'
import { formatDate } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'

interface FormState {
  registration_enabled: boolean
  max_upload_mb: number | null
  default_storage_quota_mb: number | null
  max_concurrent_tasks_per_user: number | null
  max_concurrent_tasks_per_api_key: number | null
  asset_retention_days: number | null
  platform_name: string
  announcement: string
}

type FieldKey = keyof FormState

interface NumberField {
  key: 'max_upload_mb' | 'default_storage_quota_mb' | 'max_concurrent_tasks_per_user' | 'max_concurrent_tasks_per_api_key' | 'asset_retention_days'
  label: string
  description: string
  min: number
  max?: number
  placeholder: string
}

const DEFAULTS: FormState = {
  registration_enabled: true,
  max_upload_mb: 50,
  default_storage_quota_mb: 10240,
  max_concurrent_tasks_per_user: 4,
  max_concurrent_tasks_per_api_key: 2,
  asset_retention_days: 15,
  platform_name: 'MLRun AI',
  announcement: '',
}

const NUMBER_FIELDS: NumberField[] = [
  {
    key: 'max_upload_mb',
    label: 'Max upload size',
    description: 'Largest single file a user may upload, in megabytes (1–2048).',
    min: 1,
    max: 2048,
    placeholder: '50',
  },
  {
    key: 'default_storage_quota_mb',
    label: 'Default storage quota',
    description: 'Storage granted to every new user, in megabytes (at least 1). Existing quotas are unchanged.',
    min: 1,
    placeholder: '10240',
  },
  {
    key: 'max_concurrent_tasks_per_user',
    label: 'Concurrent tasks per user',
    description: 'Maximum tasks one user can run at the same time (1–100).',
    min: 1,
    max: 100,
    placeholder: '4',
  },
  {
    key: 'max_concurrent_tasks_per_api_key',
    label: 'Concurrent tasks per API key',
    description: 'Maximum tasks a single API key can run at the same time (1–100).',
    min: 1,
    max: 100,
    placeholder: '2',
  },
  {
    key: 'asset_retention_days',
    label: 'Asset retention',
    description: 'Days generated assets are kept before cleanup (1–365).',
    min: 1,
    max: 365,
    placeholder: '15',
  },
]

const ALL_KEYS: FieldKey[] = [
  'registration_enabled',
  'max_upload_mb',
  'default_storage_quota_mb',
  'max_concurrent_tasks_per_user',
  'max_concurrent_tasks_per_api_key',
  'asset_retention_days',
  'platform_name',
  'announcement',
]

const form = reactive<FormState>({ ...DEFAULTS })
const original = ref<FormState>({ ...DEFAULTS })
const updatedAt = reactive<Partial<Record<string, string>>>({})
const extraKeys = ref<string[]>([])
const loaded = ref(false)
const loading = ref(false)
const loadError = ref<{ code?: string; message: string } | null>(null)
const loadSeq = ref(0)
const saving = ref(false)
const saveError = ref<{ code?: string; message: string } | null>(null)
const attempted = ref(false)
const loadedAt = ref<string>('')

// ---------------------------------------------------------------------------
// Coercion (the API may deliver booleans/numbers as strings)
// ---------------------------------------------------------------------------

function coerceBool(value: unknown, fallback: boolean): boolean {
  if (typeof value === 'boolean') return value
  if (typeof value === 'number') return value !== 0
  if (typeof value === 'string') {
    const s = value.trim().toLowerCase()
    if (s === 'true' || s === '1' || s === 'yes' || s === 'on') return true
    if (s === 'false' || s === '0' || s === 'no' || s === 'off') return false
  }
  return fallback
}

function coerceNumber(value: unknown, fallback: number): number | null {
  if (typeof value === 'number') return Number.isFinite(value) ? value : null
  if (typeof value === 'string' && value.trim() !== '') {
    const n = Number(value)
    return Number.isFinite(n) ? n : null
  }
  return fallback
}

function coerceString(value: unknown, fallback: string): string {
  if (typeof value === 'string') return value
  if (value === null || value === undefined) return fallback
  if (typeof value === 'object') {
    try {
      return JSON.stringify(value)
    } catch {
      return fallback
    }
  }
  return String(value)
}

function normalizeState(input: FormState): FormState {
  return {
    registration_enabled: input.registration_enabled,
    max_upload_mb: input.max_upload_mb,
    default_storage_quota_mb: input.default_storage_quota_mb,
    max_concurrent_tasks_per_user: input.max_concurrent_tasks_per_user,
    max_concurrent_tasks_per_api_key: input.max_concurrent_tasks_per_api_key,
    asset_retention_days: input.asset_retention_days,
    platform_name: input.platform_name,
    announcement: input.announcement,
  }
}

// ---------------------------------------------------------------------------
// Server sync
// ---------------------------------------------------------------------------

function stateFromItems(items: SettingItem[]): { state: FormState; extras: string[]; updated: Record<string, string> } {
  const byKey = new Map<string, SettingItem>()
  for (const item of items) {
    if (item && typeof item.key === 'string') byKey.set(item.key, item)
  }
  const state: FormState = {
    registration_enabled: coerceBool(byKey.get('registration_enabled')?.value, DEFAULTS.registration_enabled),
    max_upload_mb: coerceNumber(byKey.get('max_upload_mb')?.value, DEFAULTS.max_upload_mb as number),
    default_storage_quota_mb: coerceNumber(
      byKey.get('default_storage_quota_mb')?.value,
      DEFAULTS.default_storage_quota_mb as number,
    ),
    max_concurrent_tasks_per_user: coerceNumber(
      byKey.get('max_concurrent_tasks_per_user')?.value,
      DEFAULTS.max_concurrent_tasks_per_user as number,
    ),
    max_concurrent_tasks_per_api_key: coerceNumber(
      byKey.get('max_concurrent_tasks_per_api_key')?.value,
      DEFAULTS.max_concurrent_tasks_per_api_key as number,
    ),
    asset_retention_days: coerceNumber(byKey.get('asset_retention_days')?.value, DEFAULTS.asset_retention_days as number),
    platform_name: coerceString(byKey.get('platform_name')?.value, DEFAULTS.platform_name),
    announcement: coerceString(byKey.get('announcement')?.value, DEFAULTS.announcement),
  }
  const extras: string[] = []
  for (const key of byKey.keys()) {
    if (!(ALL_KEYS as string[]).includes(key)) extras.push(key)
  }
  const updated: Record<string, string> = {}
  for (const [key, item] of byKey) {
    if (item.updated_at) updated[key] = item.updated_at
  }
  return { state, extras, updated }
}

function applyServerItems(items: SettingItem[], fallbackPayload?: Record<string, unknown>): void {
  const { state, extras, updated } = stateFromItems(items)
  // Defensive: if the server response omitted a key we just patched, trust the value we sent.
  if (fallbackPayload) {
    for (const [key, value] of Object.entries(fallbackPayload)) {
      if (!items.some((it) => it?.key === key)) {
        ;(state as unknown as Record<string, unknown>)[key] = value
      }
    }
  }
  Object.assign(form, state)
  original.value = normalizeState(state)
  extraKeys.value = extras
  for (const k of Object.keys(updatedAt)) {
    if (!(k in updated)) delete updatedAt[k]
  }
  Object.assign(updatedAt, updated)
}

async function load(): Promise<void> {
  const seq = ++loadSeq.value
  loading.value = true
  loadError.value = null
  try {
    const res = await adminApi.getSettings()
    if (seq !== loadSeq.value) return
    const items = Array.isArray(res?.items) ? res.items : []
    applyServerItems(items)
    loaded.value = true
    loadedAt.value = new Date().toISOString()
    attempted.value = false
    saveError.value = null
  } catch (e) {
    if (seq !== loadSeq.value) return
    loadError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load platform settings.'),
    }
  } finally {
    if (seq === loadSeq.value) loading.value = false
  }
}

onMounted(() => {
  void load()
})

// ---------------------------------------------------------------------------
// Validation & dirty tracking
// ---------------------------------------------------------------------------

function payloadValue(key: FieldKey): unknown {
  if (key === 'platform_name') return form.platform_name.trim()
  return form[key]
}

function valuesEqual(a: unknown, b: unknown): boolean {
  return a === b
}

const errors = computed<Partial<Record<FieldKey, string>>>(() => {
  const out: Partial<Record<FieldKey, string>> = {}

  for (const field of NUMBER_FIELDS) {
    const value = form[field.key]
    if (value === null || value === undefined) {
      out[field.key] = 'A value is required.'
      continue
    }
    if (typeof value !== 'number' || !Number.isFinite(value) || !Number.isInteger(value)) {
      out[field.key] = 'Enter a whole number.'
      continue
    }
    if (value < field.min) {
      out[field.key] = `Must be at least ${field.min}.`
      continue
    }
    if (field.max !== undefined && value > field.max) {
      out[field.key] = `Must be at most ${field.max}.`
    }
  }

  const name = form.platform_name.trim()
  if (name.length === 0) out.platform_name = 'Platform name is required.'
  else if (name.length > 100) out.platform_name = 'Must be 100 characters or fewer.'

  if (form.announcement.length > 2000) out.announcement = 'Must be 2,000 characters or fewer.'

  return out
})

const dirtyKeys = computed<FieldKey[]>(() => {
  const orig = original.value
  return ALL_KEYS.filter((key) => {
    const current = key === 'platform_name' ? form.platform_name.trim() : form[key]
    const saved = key === 'platform_name' ? String(orig[key] ?? '').trim() : orig[key]
    return !valuesEqual(current, saved)
  })
})

const dirtySet = computed(() => new Set<FieldKey>(dirtyKeys.value))
const isDirty = computed(() => dirtyKeys.value.length > 0)

function fieldDirty(key: FieldKey): boolean {
  return dirtySet.value.has(key)
}

function fieldError(key: FieldKey): string {
  return attempted.value ? (errors.value[key] ?? '') : ''
}

function updatedLabel(key: string): string {
  const ts = updatedAt[key]
  return ts ? `Updated ${formatDate(ts)}` : ''
}

function setNumber(key: NumberField['key'], value: unknown): void {
  form[key] = typeof value === 'number' && Number.isFinite(value) ? value : null
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

function resetForm(): void {
  Object.assign(form, normalizeState(original.value))
  attempted.value = false
  saveError.value = null
}

async function save(): Promise<void> {
  if (saving.value) return
  attempted.value = true
  if (!loaded.value) return
  const keys = dirtyKeys.value
  if (keys.length === 0) return
  const invalid = keys.filter((k) => Boolean(errors.value[k]))
  if (invalid.length > 0) {
    ElMessage.warning('Fix the highlighted fields before saving.')
    return
  }
  const payload: Record<string, unknown> = {}
  for (const key of keys) payload[key] = payloadValue(key)

  saving.value = true
  saveError.value = null
  try {
    const res = await adminApi.patchSettings(payload)
    const items = Array.isArray(res?.items) ? res.items : []
    applyServerItems(items, payload)
    loadedAt.value = new Date().toISOString()
    attempted.value = false
    ElMessage.success(`Saved ${keys.length} setting${keys.length === 1 ? '' : 's'}.`)
  } catch (e) {
    saveError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save settings.'),
    }
  } finally {
    saving.value = false
  }
}

onBeforeRouteLeave(async () => {
  if (!isDirty.value || saving.value) return true
  try {
    await ElMessageBox.confirm('You have unsaved changes to platform settings. Leave without saving?', 'Unsaved changes', {
      confirmButtonText: 'Leave page',
      cancelButtonText: 'Stay',
      type: 'warning',
    })
    return true
  } catch {
    return false
  }
})
</script>

<template>
  <div class="page settings-page">
    <PageHeader
      title="Settings"
      subtitle="Platform-wide defaults served to every client. Changes apply immediately to new requests."
      eyebrow="System"
    >
      <template #badge>
        <span v-if="isDirty" class="count-badge count-badge--warn">{{ dirtyKeys.length }} unsaved</span>
      </template>
      <template #actions>
        <el-button :icon="RefreshLeft" :disabled="!isDirty || saving" @click="resetForm">Reset</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="load">Reload</el-button>
        <el-button type="primary" :icon="Check" :loading="saving" :disabled="!isDirty || !loaded" @click="save">
          Save changes
        </el-button>
      </template>
    </PageHeader>

    <ErrorBanner
      v-if="loadError"
      :message="loadError.message"
      :code="loadError.code"
      :retrying="loading"
      title="Could not load settings"
      @retry="load"
    />
    <ErrorBanner
      v-if="saveError"
      :message="saveError.message"
      :code="saveError.code"
      :show-retry="false"
      title="Could not save settings"
    />

    <div v-if="loading && !loaded" class="card">
      <LoadingState label="Loading settings…" />
    </div>

    <div v-else-if="!loaded && loadError" class="card">
      <EmptyState icon="Setting" title="Settings unavailable" :description="loadError.message">
        <el-button type="primary" :icon="Refresh" @click="load">Retry</el-button>
      </EmptyState>
    </div>

    <template v-else-if="loaded">
      <div class="info-strip">
        <el-icon><InfoFilled /></el-icon>
        <div>
          <strong>How saving works:</strong> only the fields you changed are sent to
          <code>PATCH /api/admin/settings</code>. Values are validated against the allowed range before the request is
          made; keys you do not touch keep their current values.
          <span v-if="extraKeys.length > 0">
            The server also returned {{ extraKeys.length }} additional {{ extraKeys.length === 1 ? 'key' : 'keys' }}
            (<code>{{ extraKeys.join(', ') }}</code>) that {{ extraKeys.length === 1 ? 'is' : 'are' }} managed
            elsewhere and left untouched here.
          </span>
        </div>
      </div>

      <div class="card">
        <div class="card__header">
          <div>
            <div class="card__title">Platform &amp; registration</div>
            <div class="card__subtitle">Branding shown to users and whether new accounts can sign up</div>
          </div>
        </div>
        <div class="card__body">
          <div class="setting-field" :class="{ 'is-dirty': fieldDirty('platform_name'), 'has-error': Boolean(fieldError('platform_name')) }">
            <div class="setting-field__head">
              <div>
                <div class="setting-field__label">
                  Platform name
                  <span v-if="fieldDirty('platform_name')" class="dirty-flag">Modified</span>
                </div>
                <div class="setting-field__desc">
                  Displayed in emails, API metadata and client headers. Maximum 100 characters.
                </div>
              </div>
              <div class="setting-field__updated">{{ updatedLabel('platform_name') }}</div>
            </div>
            <div class="setting-field__control">
              <el-input
                v-model="form.platform_name"
                maxlength="100"
                show-word-limit
                placeholder="MLRun AI"
                class="setting-input"
              />
            </div>
            <div v-if="fieldError('platform_name')" class="field-error">{{ fieldError('platform_name') }}</div>
          </div>

          <div class="setting-field" :class="{ 'is-dirty': fieldDirty('announcement'), 'has-error': Boolean(fieldError('announcement')) }">
            <div class="setting-field__head">
              <div>
                <div class="setting-field__label">
                  Announcement
                  <span v-if="fieldDirty('announcement')" class="dirty-flag">Modified</span>
                </div>
                <div class="setting-field__desc">
                  Banner text shown to all users on their dashboard. Leave empty to hide the banner. Maximum 2,000
                  characters.
                </div>
              </div>
              <div class="setting-field__updated">{{ updatedLabel('announcement') }}</div>
            </div>
            <div class="setting-field__control">
              <el-input
                v-model="form.announcement"
                type="textarea"
                :rows="4"
                maxlength="2000"
                show-word-limit
                resize="vertical"
                placeholder="e.g. Scheduled maintenance on Sunday 02:00–03:00 UTC."
                class="setting-input"
              />
            </div>
            <div v-if="fieldError('announcement')" class="field-error">{{ fieldError('announcement') }}</div>
          </div>

          <div class="setting-field setting-field--switch" :class="{ 'is-dirty': fieldDirty('registration_enabled') }">
            <div class="setting-field__head">
              <div>
                <div class="setting-field__label">
                  Open registration
                  <span v-if="fieldDirty('registration_enabled')" class="dirty-flag">Modified</span>
                </div>
                <div class="setting-field__desc">
                  When enabled, new users can create an account from the client apps. When disabled, only existing
                  accounts can sign in.
                </div>
              </div>
              <div class="setting-field__updated">{{ updatedLabel('registration_enabled') }}</div>
            </div>
            <div class="setting-field__control setting-field__control--inline">
              <el-switch
                v-model="form.registration_enabled"
                inline-prompt
                active-text="ON"
                inactive-text="OFF"
                aria-label="Open registration"
              />
              <span class="switch-state" :class="form.registration_enabled ? 'switch-state--on' : 'switch-state--off'">
                {{ form.registration_enabled ? 'Enabled — anyone can sign up' : 'Disabled — sign-ups are closed' }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card__header">
          <div>
            <div class="card__title">Limits &amp; storage</div>
            <div class="card__subtitle">Upload caps, concurrency limits, quotas and asset retention</div>
          </div>
        </div>
        <div class="card__body">
          <div class="setting-grid">
            <div
              v-for="field in NUMBER_FIELDS"
              :key="field.key"
              class="setting-field setting-field--compact"
              :class="{ 'is-dirty': fieldDirty(field.key), 'has-error': Boolean(fieldError(field.key)) }"
            >
              <div class="setting-field__head">
                <div>
                  <div class="setting-field__label">
                    {{ field.label }}
                    <span v-if="fieldDirty(field.key)" class="dirty-flag">Modified</span>
                  </div>
                  <div class="setting-field__desc">{{ field.description }}</div>
                </div>
              </div>
              <div class="setting-field__control">
                <el-input-number
                  :model-value="form[field.key] ?? undefined"
                  :min="field.min"
                  :max="field.max"
                  :step="1"
                  step-strictly
                  controls-position="right"
                  :placeholder="field.placeholder"
                  class="num-input"
                  @update:model-value="(v: unknown) => setNumber(field.key, v)"
                />
                <span class="field-suffix">
                  {{ field.key === 'asset_retention_days' ? 'days' : field.key.includes('concurrent') ? 'tasks' : 'MB' }}
                </span>
              </div>
              <div v-if="fieldError(field.key)" class="field-error">{{ fieldError(field.key) }}</div>
              <div v-else class="setting-field__updated setting-field__updated--inline">{{ updatedLabel(field.key) }}</div>
            </div>
          </div>
        </div>
      </div>

      <div class="settings-footer">
        <div class="settings-footer__info">
          <template v-if="isDirty">
            <span class="unsaved-dot" />
            <span>
              {{ dirtyKeys.length }} unsaved change{{ dirtyKeys.length === 1 ? '' : 's' }}:
              <code v-for="key in dirtyKeys" :key="key" class="dirty-key">{{ key }}</code>
            </span>
          </template>
          <template v-else>
            <el-icon class="ok-icon"><CircleCheckFilled /></el-icon>
            <span>
              All settings are saved.{{ loadedAt ? ` Last synced ${formatDate(loadedAt, { seconds: true })}.` : '' }}
            </span>
          </template>
        </div>
        <div class="settings-footer__actions">
          <el-button :icon="RefreshLeft" :disabled="!isDirty || saving" @click="resetForm">Reset</el-button>
          <el-button type="primary" :icon="Check" :loading="saving" :disabled="!isDirty" @click="save">
            Save changes
          </el-button>
        </div>
      </div>
    </template>
  </div>
</template>
