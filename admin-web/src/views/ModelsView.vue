<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowRight, Delete, Edit, Plus, PriceTag, Refresh } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { Binding, Channel, ModelItem, ModelVersion, ParamField } from '@/types'
import { trafficLabel, trafficShares } from '@/utils/routing'
import { formatUsd } from '@/utils/money'
import {
  modalityType,
  modelStatusType,
  protocolLabel,
  titleCase,
  versionStatusType,
} from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import ErrorBanner from '@/components/ErrorBanner.vue'
import LoadingState from '@/components/LoadingState.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import ModelDialog from '@/components/models/ModelDialog.vue'
import VersionDialog from '@/components/models/VersionDialog.vue'
import PriceRulesDialog from '@/components/models/PriceRulesDialog.vue'
import BindingDialog from '@/components/models/BindingDialog.vue'

interface ErrInfo {
  code?: string
  message: string
}

const models = ref<ModelItem[]>([])
const shares = computed(() => {
  const result = new Map<string, number>()
  for (const model of models.value) {
    for (const version of model.versions || []) {
      if (model.status !== 'active' || version.status !== 'active') continue
      for (const [id, share] of trafficShares(version.bindings || [])) result.set(id, share)
    }
  }
  return result
})
const loading = ref(false)
const error = ref<ErrInfo | null>(null)
const actionError = ref<ErrInfo | null>(null)
const collapsed = ref<Record<string, boolean>>({})

// Channels are needed by the binding dialog (and to refresh channel status for edits).
const channels = ref<Channel[]>([])
const channelsLoading = ref(false)
const channelsError = ref('')

// Model create/edit dialog
const modelDialogOpen = ref(false)
const editingModel = ref<ModelItem | null>(null)

// Version create/edit dialog
const versionDialogOpen = ref(false)
const versionDialogModel = ref<ModelItem | null>(null)
const editingVersion = ref<ModelVersion | null>(null)

// Price rules dialog
const rulesDialogOpen = ref(false)
const rulesModel = ref<ModelItem | null>(null)
const rulesVersion = ref<ModelVersion | null>(null)

// Binding dialog
const bindingDialogOpen = ref(false)
const bindingModel = ref<ModelItem | null>(null)
const bindingVersion = ref<ModelVersion | null>(null)
const editingBinding = ref<Binding | null>(null)
const deletingBindingId = ref<string | null>(null)

let loadSeq = 0

async function load(silent = false): Promise<void> {
  const seq = ++loadSeq
  if (!silent) loading.value = true
  error.value = null
  try {
    const res = await adminApi.listModels()
    if (seq !== loadSeq) return
    models.value = Array.isArray(res?.items) ? res.items : []
  } catch (e) {
    if (seq !== loadSeq) return
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not load the model catalog.'),
    }
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function refreshChannels(): Promise<void> {
  channelsLoading.value = true
  channelsError.value = ''
  try {
    const res = await adminApi.listChannels()
    channels.value = Array.isArray(res?.items) ? res.items : []
  } catch (e) {
    channels.value = []
    channelsError.value = errorMessage(e, 'Could not load channels.')
  } finally {
    channelsLoading.value = false
  }
}

onMounted(() => {
  void load()
  void refreshChannels()
})

const totalVersions = computed(() =>
  models.value.reduce((sum, m) => sum + (Array.isArray(m.versions) ? m.versions.length : 0), 0),
)

function isExpanded(modelId: string): boolean {
  return !collapsed.value[modelId]
}

function toggle(modelId: string): void {
  collapsed.value = { ...collapsed.value, [modelId]: !collapsed.value[modelId] }
}

function setAllExpanded(expanded: boolean): void {
  const next: Record<string, boolean> = {}
  for (const m of models.value) next[m.id] = !expanded
  collapsed.value = next
}

const anyExpanded = computed(() => models.value.some((m) => isExpanded(m.id)))

// --- dialog openers -------------------------------------------------------

function openCreateModel(): void {
  editingModel.value = null
  modelDialogOpen.value = true
}

function openEditModel(model: ModelItem): void {
  editingModel.value = model
  modelDialogOpen.value = true
}

function openCreateVersion(model: ModelItem): void {
  versionDialogModel.value = model
  editingVersion.value = null
  versionDialogOpen.value = true
}

function openEditVersion(model: ModelItem, version: ModelVersion): void {
  versionDialogModel.value = model
  editingVersion.value = version
  versionDialogOpen.value = true
}

function openPriceRules(model: ModelItem, version: ModelVersion): void {
  rulesModel.value = model
  rulesVersion.value = version
  rulesDialogOpen.value = true
}

function openCreateBinding(model: ModelItem, version: ModelVersion): void {
  bindingModel.value = model
  bindingVersion.value = version
  editingBinding.value = null
  bindingDialogOpen.value = true
  void refreshChannels()
}

function openEditBinding(model: ModelItem, version: ModelVersion, binding: Binding): void {
  bindingModel.value = model
  bindingVersion.value = version
  editingBinding.value = binding
  bindingDialogOpen.value = true
  void refreshChannels()
}

async function onDialogSaved(): Promise<void> {
  await load(true)
}

// --- display helpers ------------------------------------------------------

function paramTooltip(field: ParamField): string {
  const parts: string[] = []
  parts.push(`${field.label || field.key} · ${field.type}${field.required ? ' · required' : ' · optional'}`)
  if (field.default !== undefined) parts.push(`default: ${String(field.default)}`)
  if (Array.isArray(field.options) && field.options.length > 0) parts.push(`options: ${field.options.join(', ')}`)
  if (field.min !== undefined || field.max !== undefined) {
    parts.push(`range: ${field.min ?? '−∞'} … ${field.max ?? '∞'}`)
  }
  return parts.join(' | ')
}

function capabilitiesList(version: ModelVersion): string[] {
  const caps = version.capabilities
  if (!caps || typeof caps !== 'object') return []
  return Object.entries(caps)
    .filter(([, value]) => value === true || typeof value === 'string' || typeof value === 'number')
    .map(([key, value]) => (value === true ? key : `${key}=${String(value)}`))
}

/** Returns a human-readable reason when a binding cannot route traffic, otherwise null. */
function bindingIssue(binding: Binding): string | null {
  if (!binding.enabled) return 'Binding is disabled'
  if (!binding.channel_enabled) return 'Channel is disabled'
  if (binding.supplier_status !== 'active') return 'Supplier is not active'
  return null
}

async function removeBinding(version: ModelVersion, binding: Binding): Promise<void> {
  actionError.value = null
  try {
    await ElMessageBox.confirm(
      `Delete the binding from v${version.version} to channel "${binding.channel_name || binding.channel_id}" (upstream "${binding.upstream_model_id}")? Tasks for this version will stop routing through this channel; if it was the last eligible route, the version becomes unavailable.`,
      'Delete binding',
      { confirmButtonText: 'Delete binding', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  deletingBindingId.value = binding.id
  try {
    await adminApi.deleteBinding(binding.id)
    ElMessage.success('Binding deleted.')
    await load(true)
  } catch (e) {
    actionError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not delete the binding.'),
    }
    ElMessage.error(errorMessage(e, 'Could not delete the binding.'))
  } finally {
    deletingBindingId.value = null
  }
}
</script>

<template>
  <div class="page">
    <PageHeader
      title="Models"
      subtitle="Catalog of models, versions, parameter schemas, pricing rules and routing bindings."
    >
      <template #badge>
        <span v-if="models.length > 0" class="count-badge">
          {{ models.length }} model{{ models.length === 1 ? '' : 's' }} · {{ totalVersions }} version{{ totalVersions === 1 ? '' : 's' }}
        </span>
      </template>
      <template #actions>
        <el-button v-if="models.length > 0" text @click="setAllExpanded(!anyExpanded)">
          {{ anyExpanded ? 'Collapse all' : 'Expand all' }}
        </el-button>
        <el-button :icon="Refresh" :loading="loading" @click="load()">Refresh</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreateModel">Add model</el-button>
      </template>
    </PageHeader>

    <div class="info-strip">
      <el-icon><InfoFilled /></el-icon>
      <span>
        A version is <strong>available</strong> to users only when the model and version are <code>active</code> and at
        least one enabled binding points to an enabled channel under an active supplier. The highest binding priority wins, then the highest channel priority.
        Tied routes share traffic by weight. A supplier’s share is the sum of its active routes.
      </span>
    </div>

    <ErrorBanner
      v-if="error"
      :message="error.message"
      :code="error.code"
      :retrying="loading"
      title="Could not load models"
      @retry="load()"
    />
    <ErrorBanner
      v-if="actionError"
      :message="actionError.message"
      :code="actionError.code"
      :show-retry="false"
      title="Action failed"
    />

    <div v-if="loading && models.length === 0" class="card">
      <LoadingState label="Loading model catalog…" />
    </div>

    <div v-else-if="models.length === 0 && !error" class="card">
      <EmptyState
        icon="Box"
        title="No models in the catalog"
        description="Add a model, then create versions with parameter schemas, pricing rules and channel bindings."
      >
        <el-button type="primary" :icon="Plus" @click="openCreateModel">Add model</el-button>
      </EmptyState>
    </div>

    <div v-else class="model-list">
      <article v-for="model in models" :key="model.id" class="model-card">
        <div class="model-card__head">
          <button
            type="button"
            class="model-card__toggle"
            :aria-expanded="isExpanded(model.id)"
            :aria-label="isExpanded(model.id) ? 'Collapse model' : 'Expand model'"
            @click="toggle(model.id)"
          >
            <el-icon class="chev" :class="{ 'is-open': isExpanded(model.id) }"><ArrowRight /></el-icon>
          </button>

          <div class="model-card__main">
            <div class="model-card__title-row">
              <h2 class="model-card__name">{{ model.name }}</h2>
              <code class="slug-chip">{{ model.slug }}</code>
              <StatusTag :label="titleCase(model.modality)" :type="modalityType(model.modality)" />
              <StatusTag :label="titleCase(model.status)" :type="modelStatusType(model.status)" dot />
              <StatusTag
                v-if="model.status !== 'active'"
                label="Hidden from catalog"
                type="warning"
              />
            </div>
            <div class="model-card__meta">
              <span><span class="meta-label">Vendor</span> {{ model.vendor }}</span>
              <span><span class="meta-label">Order</span> {{ model.display_order }}</span>
              <span><span class="meta-label">Versions</span> {{ (model.versions || []).length }}</span>
            </div>
            <p v-if="model.description" class="model-card__desc">{{ model.description }}</p>
          </div>

          <div class="model-card__actions">
            <el-button size="small" :icon="Edit" @click="openEditModel(model)">Edit model</el-button>
            <el-button size="small" type="primary" plain :icon="Plus" @click="openCreateVersion(model)">
              Add version
            </el-button>
          </div>
        </div>

        <div v-show="isExpanded(model.id)" class="model-card__body">
          <EmptyState
            v-if="(model.versions || []).length === 0"
            icon="Files"
            title="No versions yet"
            description="Add a version to define parameters, base price, price rules and routing bindings."
            compact
          >
            <el-button type="primary" :icon="Plus" @click="openCreateVersion(model)">Add version</el-button>
          </EmptyState>

          <section
            v-for="version in model.versions || []"
            :key="version.id"
            class="version-card"
          >
            <header class="version-card__head">
              <div class="version-card__title-row">
                <span class="version-chip mono">v{{ version.version }}</span>
                <span class="version-card__label">{{ version.label }}</span>
                <StatusTag :label="titleCase(version.status)" :type="versionStatusType(version.status)" dot />
                <span class="version-card__price">
                  <span class="meta-label">Base price</span>
                  <strong class="mono">{{ formatUsd(version.base_price_micros) }}</strong>
                </span>
              </div>
              <div class="version-card__actions">
                <el-button size="small" :icon="Edit" @click="openEditVersion(model, version)">Edit version</el-button>
                <el-button size="small" :icon="PriceTag" @click="openPriceRules(model, version)">
                  Edit price rules
                </el-button>
                <el-button size="small" type="primary" plain :icon="Plus" @click="openCreateBinding(model, version)">
                  Add binding
                </el-button>
              </div>
            </header>

            <div class="version-card__grid">
              <section class="version-section">
                <div class="version-section__title">
                  Parameters
                  <span class="version-section__count">{{ (version.param_schema || []).length }}</span>
                </div>
                <div v-if="(version.param_schema || []).length > 0" class="chip-wrap">
                  <el-tooltip
                    v-for="field in version.param_schema || []"
                    :key="field.key"
                    :content="paramTooltip(field)"
                    placement="top"
                    :show-after="150"
                  >
                    <span class="param-chip" :class="{ 'is-required': field.required }">
                      <span class="param-chip__key mono">{{ field.key }}</span>
                      <span class="param-chip__type">{{ field.type }}</span>
                    </span>
                  </el-tooltip>
                </div>
                <div v-else class="section-empty">
                  No parameters — tasks for this version accept an empty params object.
                </div>
                <div v-if="capabilitiesList(version).length > 0" class="cap-list">
                  <span class="meta-label">Capabilities</span>
                  <span v-for="cap in capabilitiesList(version)" :key="cap" class="cap-chip mono">{{ cap }}</span>
                </div>
              </section>

              <section class="version-section">
                <div class="version-section__title">
                  Price rules
                  <span class="version-section__count">{{ (version.price_rules || []).length }}</span>
                </div>
                <table v-if="(version.price_rules || []).length > 0" class="mini-table">
                  <thead>
                    <tr>
                      <th>Parameter</th>
                      <th>Value</th>
                      <th class="ta-r">Adds</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(rule, idx) in version.price_rules || []"
                      :key="`${rule.param_key}-${rule.param_value}-${idx}`"
                    >
                      <td class="mono">{{ rule.param_key }}</td>
                      <td><span class="rule-value">{{ rule.param_value }}</span></td>
                      <td class="mono ta-r">{{ formatUsd(rule.price_micros) }}</td>
                    </tr>
                  </tbody>
                </table>
                <div v-else class="section-empty">No price rules — tasks are charged the base price only.</div>
              </section>

              <section class="version-section version-section--wide">
                <div class="version-section__title">
                  Bindings
                  <span class="version-section__count">{{ (version.bindings || []).length }}</span>
                </div>
                <div v-if="(version.bindings || []).length > 0" class="binding-list">
                  <div
                    v-for="binding in version.bindings || []"
                    :key="binding.id"
                    class="binding-row"
                    :class="{ 'is-inactive': !!bindingIssue(binding) }"
                  >
                    <div class="binding-row__main">
                      <div class="binding-row__title">
                        <span class="binding-channel">{{ binding.channel_name || 'Unknown channel' }}</span>
                        <span class="binding-supplier">
                          {{ binding.supplier_name || 'Unknown supplier' }} · {{ protocolLabel(binding.supplier_protocol) }}
                        </span>
                      </div>
                      <div class="binding-row__ids">
                        <span class="meta-label">Upstream model</span>
                        <code class="mono">{{ binding.upstream_model_id }}</code>
                        <span class="binding-sep">·</span>
                        <span class="meta-label">Binding priority</span>
                        <span class="mono">{{ binding.priority }}</span>
                        <span class="meta-label">Channel priority</span>
                        <span class="mono">{{ binding.channel_priority }}</span>
                        <span class="meta-label">Weight</span>
                        <strong class="mono">{{ binding.weight }}</strong>
                      </div>
                      <div class="binding-row__tags">
                        <StatusTag
                          :label="binding.enabled ? 'Binding on' : 'Binding off'"
                          :type="binding.enabled ? 'success' : 'info'"
                          dot
                        />
                        <StatusTag v-if="!binding.channel_enabled" label="Channel disabled" type="warning" dot />
                        <StatusTag
                          v-if="binding.supplier_status !== 'active'"
                          :label="`Supplier ${binding.supplier_status || 'unknown'}`"
                          type="warning"
                          dot
                        />
                        <StatusTag v-if="shares.has(binding.id)" :label="trafficLabel(shares.get(binding.id) ?? 0)"
                          :type="shares.get(binding.id) ? 'success' : 'info'" />
                        <StatusTag v-else-if="!bindingIssue(binding)" label="Model or version inactive" type="info" />
                      </div>
                    </div>
                    <div class="binding-row__actions">
                      <el-button size="small" :icon="Edit" @click="openEditBinding(model, version, binding)">
                        Edit
                      </el-button>
                      <el-button
                        size="small"
                        type="danger"
                        plain
                        :icon="Delete"
                        :loading="deletingBindingId === binding.id"
                        :disabled="deletingBindingId === binding.id"
                        @click="removeBinding(version, binding)"
                      >
                        Delete
                      </el-button>
                    </div>
                  </div>
                </div>
                <div v-else class="section-empty">
                  No bindings — this version cannot be used for tasks until an enabled binding points to an enabled
                  channel under an active supplier.
                </div>
              </section>
            </div>
          </section>
        </div>
      </article>
    </div>

    <ModelDialog v-model="modelDialogOpen" :model="editingModel" @saved="onDialogSaved" />
    <VersionDialog
      v-model="versionDialogOpen"
      :model="versionDialogModel"
      :version="editingVersion"
      @saved="onDialogSaved"
    />
    <PriceRulesDialog
      v-model="rulesDialogOpen"
      :model="rulesModel"
      :version="rulesVersion"
      @saved="onDialogSaved"
    />
    <BindingDialog
      v-model="bindingDialogOpen"
      :model="bindingModel"
      :version="bindingVersion"
      :binding="editingBinding"
      :channels="channels"
      :channels-loading="channelsLoading"
      :channels-error="channelsError"
      @saved="onDialogSaved"
      @reload-channels="refreshChannels"
    />
  </div>
</template>
