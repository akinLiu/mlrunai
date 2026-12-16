<template>
  <div class="page studio-page">
    <PageHeader
      :title="isVideo ? 'Video Studio' : 'Image Studio'"
      :eyebrow="isVideo ? 'Create · Video' : 'Create · Image'"
    >
      <template #actions>
        <router-link :to="isVideo ? '/app/create/image' : '/app/create/video'">
          <el-button :icon="isVideo ? Picture : VideoCamera">{{ isVideo ? 'Image Studio' : 'Video Studio' }}</el-button>
        </router-link>
        <router-link to="/app/tasks"><el-button :icon="Tickets">My tasks</el-button></router-link>
      </template>
    </PageHeader>

    <div v-if="draft && initialized && (draft.prompt || draft.reference)" class="draft-status" role="status">
      Restored your {{ props.modality }} draft · Kept until you refresh or sign out
    </div>
    <div v-if="!catalog.loading && modalityModels.length && !hasLiveModel" class="preview-note" role="status">
      <el-icon><InfoFilled /></el-icon>
      <span><strong>Preview only</strong> · No {{ modalityLabel.toLowerCase() }} models are online. You can still compare settings and prices.</span>
      <el-button text :icon="Refresh" @click="reloadCatalog">Recheck</el-button>
    </div>
    <div class="studio-grid">
      <!-- ============ Main form ============ -->
      <div class="studio-main">
        <!-- Step 1: Prompt -->
        <section class="panel step">
          <div class="step-head">
            <span class="step-num">1</span>
            <div>
              <h3>Describe your scene</h3>
              <p class="step-sub">
                {{ isVideo ? 'Describe the motion, camera and mood of your clip.' : 'Be specific about subject, style, lighting and composition.' }}
              </p>
            </div>
          </div>

          <div class="field-block">
            <div class="prompt-bar">
              <label class="f-label" for="studio-prompt">Prompt <span class="req">*</span></label>
              <button v-if="prompt" class="clear-prompt" @click="useSample('')">Clear</button>
            </div>
            <el-input
              id="studio-prompt"
              v-model="prompt"
              type="textarea"
              :rows="5"
              resize="vertical"
              maxlength="2000"
              show-word-limit
              :placeholder="promptPlaceholder"
              :class="{ 'has-error': promptError }"
              @input="promptError = false; previousPrompt = undefined"
            />
            <div v-if="promptError" class="f-error">Please describe what you want to generate.</div>
            <div class="prompt-samples">
              <button v-if="previousPrompt !== undefined" type="button" class="sample-chip undo"
                @click="prompt = previousPrompt; previousPrompt = undefined">Undo</button>
              <span class="muted samples-label">Try:</span>
              <button
                v-for="sample in samples"
                :key="sample.label"
                type="button"
                class="sample-chip"
                :title="sample.prompt"
                :aria-pressed="prompt === sample.prompt"
                @click="useSample(sample.prompt)"
              >{{ sample.label }}</button>
            </div>
          </div>
        </section>

        <!-- Step 2: Project and reference -->
        <section class="panel step">
          <div class="step-head">
            <span class="step-num">2</span>
            <div>
              <h3>Project &amp; reference</h3>
              <p class="step-sub">Choose where to save your results.</p>
            </div>
            <router-link to="/app/projects" class="step-link">Manage projects <el-icon><Right /></el-icon></router-link>
          </div>

          <el-alert v-if="projectsError" type="warning" show-icon :closable="false" class="mb-12">
            <template #title>
              {{ projectsError }} — you can still generate without a project.
              <el-button size="small" text type="primary" @click="loadProjects">Retry</el-button>
            </template>
          </el-alert>

          <el-select
            v-if="projects.length"
            v-model="projectId"
            :disabled="uploading || loadingReference"
            placeholder="Select a project"
            size="large"
            class="w-full project-select"
            :loading="loadingProjects"
          >
            <el-option v-for="p in projects" :key="p.id" :label="p.name" :value="p.id">
              <div class="proj-opt">
                <span class="proj-opt-name">{{ p.name }}</span>
                <span v-if="p.is_default" class="proj-opt-badge">Default</span>
                <span v-if="p.status === 'archived'" class="proj-opt-badge muted">Archived</span>
              </div>
            </el-option>
          </el-select>
          <div v-else-if="loadingProjects" class="skeleton" style="height: 40px; border-radius: 10px" />
          <div v-else class="no-projects">
            <span class="muted">No projects available — the task will be created without a project.</span>
            <el-button size="small" @click="loadProjects">Reload</el-button>
          </div>

          <div class="field-block reference-field" @dragover.prevent @drop.prevent="onFileDrop">
            <label class="f-label">Input asset <span class="optional">optional · single reference</span></label>
            <div v-if="loadingReference" role="status">Loading reference…</div>
            <div v-else-if="inputAsset" class="input-asset">
              <span class="ia-thumb">
                <img v-if="inputAsset.kind === 'image'" :src="inputAsset.content_url" :alt="inputAsset.filename" />
                <video v-else-if="inputAsset.kind === 'video'" :src="inputAsset.content_url" muted preload="metadata" />
                <el-icon v-else><Document /></el-icon>
              </span>
              <span class="ia-info">
                <span class="ia-name">{{ inputAsset.filename }}</span>
                <span class="ia-meta">{{ inputAsset.kind }} · {{ formatBytes(inputAsset.size_bytes) }}</span>
              </span>
              <el-button size="small" :icon="Close" @click="clearInputAsset">Remove</el-button>
            </div>
            <div v-else class="input-asset-actions">
              <el-button :icon="Upload" :loading="uploading" @click="pickFile">
                {{ uploading ? `Uploading ${uploadPct}%` : 'Upload new' }}
              </el-button>
              <el-button :icon="Collection" :disabled="!projectId || uploading" @click="openAssetPicker">Choose from project</el-button>
              <span class="drop-hint">or drop a file here</span>
              <span v-if="!projectId" class="muted small-note">Select a project to reuse its assets</span>
              <input ref="fileInput" type="file" class="hidden-input" :accept="acceptTypes" @change="onFilePicked" />
            </div>
          </div>
        </section>

        <!-- Step 3: Model version -->
        <section id="models" class="panel step">
          <div class="step-head">
            <span class="step-num">3</span>
            <div>
              <h3>Choose a model</h3>
              <p class="step-sub">
                {{ isVideo ? 'Video models' : 'Image models' }} from the live catalog. Unavailable versions can't be submitted.
              </p>
            </div>
            <el-button text size="small" :icon="Refresh" :loading="catalog.loading" @click="reloadCatalog">Refresh</el-button>
          </div>

          <div v-if="catalog.loading && !catalog.models.length" class="model-pick-skeleton">
            <div v-for="i in 2" :key="i" class="skeleton" style="height: 92px" />
          </div>

          <el-alert v-else-if="catalog.error && !catalog.models.length" type="error" show-icon :closable="false">
            <template #title>
              {{ catalog.error }}
              <el-button size="small" text type="primary" @click="reloadCatalog">Retry</el-button>
            </template>
          </el-alert>

          <el-alert
            v-else-if="!modalityModels.length"
            type="info"
            show-icon
            :closable="false"
            :title="`No ${modalityLabel.toLowerCase()} models are published yet. Check back once the platform team adds one.`"
          />

          <div v-else class="model-picker">
            <div v-for="m in modalityModels" :key="m.id" class="model-pick-group">
              <div class="mpg-head">
                <div class="mpg-title" :title="m.description">
                  <span class="mpg-name">{{ m.name }}</span>
                  <span class="mpg-vendor">{{ m.vendor }}</span>
                </div>
              </div>
              <div class="version-list">
                <button
                  v-for="v in m.versions"
                  :key="v.id"
                  type="button"
                  class="version-opt"
                  :class="{ selected: selectedVersionId === v.id, unavailable: !v.available }"
                  :aria-pressed="selectedVersionId === v.id"
                  :title="v.available ? `Select ${m.name} ${v.label || v.version}` : 'Preview settings and pricing only'"
                  @click="selectVersion(v.id)"
                >
                  <span class="vo-radio" aria-hidden="true"><span class="vo-radio-dot" /></span>
                  <span class="vo-main">
                    <span class="vo-label">{{ v.label || v.version }}</span>
                    <span class="vo-version mono">{{ v.version }}</span>
                  </span>
                  <span class="vo-right">
                    <span class="vo-price">{{ formatUsd(v.base_price_micros) }}</span>
                    <span v-if="v.available" class="vo-status ok"><span class="dot-live" />Available</span>
                    <span v-else class="vo-status off" title="No supplier channel configured">Offline</span>
                  </span>
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- Step 4: Parameters -->
        <section class="panel step">
          <div class="step-head">
            <span class="step-num">4</span>
            <div>
              <h3>Parameters</h3>
              <p class="step-sub">
                {{ selectedOption ? `Options for ${selectedOption.model.name} · ${selectedOption.version.label || selectedOption.version.version}` : 'Select a model to see its parameters.' }}
              </p>
            </div>
          </div>
          <ParamFields
            v-if="selectedOption"
            ref="paramFieldsRef"
            v-model="params"
            :schema="selectedOption.version.param_schema"
          />
          <div v-else class="muted">No model selected.</div>
        </section>
      </div>

      <!-- ============ Side summary ============ -->
      <aside class="studio-side">
        <div class="panel summary">
          <div class="sum-head">
            <h3>Summary</h3>
            <span class="sum-badge" :class="isVideo ? 'violet' : 'coral'">{{ isVideo ? 'Video' : 'Image' }}</span>
          </div>

          <div v-if="selectedOption" class="sum-model">
            <div class="sm-name">{{ selectedOption.model.name }}</div>
            <div class="sm-version">{{ selectedOption.version.label || selectedOption.version.version }}</div>
            <div class="sm-status">
              <span v-if="selectedOption.version.available" class="ok"><span class="dot-live" />Available</span>
              <span v-else class="off">Preview only · Offline</span>
            </div>
          </div>
          <div v-else class="sum-model empty">No model selected</div>

          <div v-if="selectedOption" class="price-break" aria-live="polite">
            <div class="pb-row">
              <span>Base price</span>
              <span class="mono-num">{{ formatUsd(selectedOption?.version.base_price_micros ?? 0) }}</span>
            </div>
            <div v-for="(r, i) in matchedRules" :key="i" class="pb-row surcharge">
              <span>{{ selectedOption.version.param_schema?.find(field => field.key === r.param_key)?.label || r.param_key }} · {{ r.param_value }}</span>
              <span class="mono-num">+ {{ formatUsd(r.price_micros) }}</span>
            </div>
            <div class="pb-total">
              <span>Estimated total</span>
              <span class="pb-total-value">{{ formatUsd(priceMicros) }}</span>
            </div>
            <div class="pb-note">Final price is confirmed when the task is created. Failed tasks are refunded automatically.</div>
          </div>

          <div class="wallet-box" :class="{ danger: insufficient }">
            <div class="wb-row">
              <span class="muted">Wallet available</span>
              <strong class="mono-num">{{ auth.wallet ? formatUsd(auth.wallet.available_micros) : '—' }}</strong>
            </div>
            <div v-if="auth.wallet && auth.wallet.frozen_micros > 0" class="wb-row">
              <span class="muted">On hold</span>
              <span class="mono-num">{{ formatUsd(auth.wallet.frozen_micros) }}</span>
            </div>
            <div v-if="insufficient" class="wb-warn">
              <el-icon><WarningFilled /></el-icon>
              <span>
                Insufficient balance — you need {{ formatUsd(priceMicros - (available ?? 0)) }} more. Credits are granted
                by the platform team.
              </span>
            </div>
          </div>

          <el-alert v-if="errorMsg" type="error" show-icon :closable="false" class="submit-alert">
            <template #title>{{ errorMsg }}</template>
            <template v-if="errorHint" #default>{{ errorHint }}</template>
          </el-alert>

          <el-button
            type="primary"
            size="large"
            class="submit-btn"
            :loading="submitting"
            :disabled="!canSubmit"
            @click="submit"
          >
            <el-icon v-if="!submitting" class="btn-icon"><MagicStick /></el-icon>
            {{ submitLabel }}
          </el-button>

          <div v-if="selectedOption?.version.available" class="async-note">
            <el-icon><Timer /></el-icon>
            <span>Follow progress and download your result on the task page.</span>
          </div>
          <a v-else-if="hasLiveModel" class="wallet-link" href="#models">Choose an online model ↑</a>
          <router-link to="/app/wallet" class="wallet-link">View wallet <el-icon><Right /></el-icon></router-link>
        </div>
      </aside>
    </div>

    <!-- Asset picker dialog -->
    <el-dialog v-model="pickerOpen" title="Choose an input asset" width="780px" destroy-on-close>
      <div class="picker-toolbar">
        <span v-if="!isVideo">Project images</span>
        <el-radio-group v-else v-model="pickerKind" size="small">
          <el-radio-button value="">All</el-radio-button>
          <el-radio-button value="image">Images</el-radio-button>
          <el-radio-button value="video">Videos</el-radio-button>
        </el-radio-group>
        <el-button size="small" :icon="Refresh" :loading="pickerLoading" @click="loadPickerAssets">Refresh</el-button>
      </div>

      <el-alert v-if="pickerError" type="error" show-icon :closable="false" class="mb-12">
        <template #title>{{ pickerError }} <el-button size="small" text type="primary" @click="loadPickerAssets">Retry</el-button></template>
      </el-alert>

      <div v-if="pickerLoading && !pickerAssets.length" class="picker-grid">
        <div v-for="i in 6" :key="i" class="skeleton" style="aspect-ratio: 4/3; border-radius: 12px" />
      </div>

      <EmptyState
        v-else-if="!pickerAssets.length"
        icon="Collection"
        title="No matching references in this project"
        description="Upload a file from the form to use it as a reference."
        compact
      />

      <div v-else class="picker-grid">
        <button
          v-for="a in pickerFiltered"
          :key="a.id"
          type="button"
          class="picker-item"
          :class="{ selected: pickerSelectedId === a.id }"
          @click="pickerSelectedId = a.id"
          @dblclick="confirmPicker"
        >
          <span class="pi-thumb">
            <img v-if="a.kind === 'image'" :src="a.content_url" :alt="a.filename" loading="lazy" />
            <video v-else-if="a.kind === 'video'" :src="a.content_url" muted preload="metadata" />
            <el-icon v-else :size="26"><Document /></el-icon>
            <span class="pi-check"><el-icon><Check /></el-icon></span>
          </span>
          <span class="pi-name">{{ a.filename }}</span>
          <span class="pi-meta">{{ a.kind }} · {{ formatBytes(a.size_bytes) }}</span>
        </button>
      </div>
      <EmptyState v-if="pickerAssets.length && !pickerFiltered.length" icon="Filter" title="No assets of this type" compact />

      <template #footer>
        <el-button @click="pickerOpen = false">Cancel</el-button>
        <el-button type="primary" :disabled="!pickerSelectedId" @click="confirmPicker">Use selected asset</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { orbit } from '@/utils/examples'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Picture, VideoCamera, Refresh, Tickets, Close, Upload, Collection, MagicStick, InfoFilled, Timer } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import ParamFields from '@/components/ParamFields.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { ApiError, errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { useCatalogStore } from '@/stores/catalog'
import type { Asset, Project, StudioPrefill } from '@/types'
import {
  defaultParams,
  estimatePriceMicros,
  formatBytes,
  formatUsd,
  validateParams,
} from '@/utils/money'


const props = defineProps<{
  modality: 'image' | 'video'
}>()

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const catalog = useCatalogStore()
const paramFieldsRef = ref<InstanceType<typeof ParamFields> | null>(null)

const isVideo = computed(() => props.modality === 'video')
const modalityLabel = computed(() => (isVideo.value ? 'Video' : 'Image'))

// ---------- Projects ----------
const projects = ref<Project[]>([])
const projectId = ref('')
const loadingProjects = ref(false)
const projectsError = ref('')

// ---------- Model / version ----------
const modalityModels = computed(() => catalog.models.filter((m) => m.modality === props.modality && (m.versions || []).length > 0))
const hasLiveModel = computed(() => modalityModels.value.some(m => m.versions.some(v => v.available)))
const selectedVersionId = ref('')
const selectedOption = computed(() => (selectedVersionId.value ? catalog.findVersion(selectedVersionId.value) : null))

// ---------- Prompt / params / input ----------
// Explicit links take precedence over the last in-memory session draft.
const previous = auth.studioDrafts[props.modality]
const sameProject = !route.query.project_id || previous?.project_id === route.query.project_id
const draft = !route.query.example && !route.query.version && sameProject ? previous : undefined
const prompt = ref(route.query.example === 'orbit' ? orbit[props.modality] : draft?.prompt || '')
let submitted = false
const initialized = ref(false)
const previousPrompt = ref<string>()
const promptError = ref(false)
const params = ref<Record<string, unknown>>({})
const loadingReference = ref(false)
const inputAsset = ref<Asset | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
const uploading = ref(false)
const uploadPct = ref(0)

// ---------- Submit ----------
const submitting = ref(false)
const errorMsg = ref('')
const errorHint = ref('')
let idempotencyKey = newIdemKey()

// ---------- Asset picker ----------
const pickerOpen = ref(false)
const pickerLoading = ref(false)
const pickerError = ref('')
const pickerAssets = ref<Asset[]>([])
const pickerKind = ref('')
const pickerSelectedId = ref('')

const pickerFiltered = computed(() => (pickerKind.value ? pickerAssets.value.filter((a) => a.kind === pickerKind.value) : pickerAssets.value))

const acceptTypes = computed(() =>
  isVideo.value
    ? 'image/png,image/jpeg,image/webp,image/gif,video/mp4,video/webm,video/quicktime'
    : 'image/png,image/jpeg,image/webp,image/gif',
)

const promptPlaceholder = computed(() =>
  isVideo.value
    ? 'e.g. A slow aerial shot over a misty pine forest at sunrise, camera drifting forward, cinematic, 24fps…'
    : 'e.g. A cozy reading nook by a rainy window, warm lamp light, soft film grain, 35mm photography…',
)
const samples = computed(() =>
  isVideo.value
    ? [
        { label: 'Paper boat', prompt: 'A paper boat drifting down a rain-soaked city street, neon reflections, slow dolly' },
        { label: 'Desert sky', prompt: 'Time-lapse of clouds rolling over a desert canyon at golden hour' },
        { label: 'Hummingbird', prompt: 'A hummingbird hovering near a blooming cactus, macro, shallow depth of field' },
      ]
    : [
        { label: 'Miniature city', prompt: 'Isometric miniature city at dusk, glowing windows, soft fog' },
        { label: 'Astronaut', prompt: 'Portrait of an astronaut in a sunflower field, golden hour, 85mm lens' },
        { label: 'Perfume', prompt: 'Studio product shot of a glass perfume bottle on rippling silk, dramatic light' },
      ],
)
function useSample(s: string) {
  previousPrompt.value ??= prompt.value
  prompt.value = s
  promptError.value = false
}

// ---------- Pricing / balance ----------
const priceMicros = computed(() => estimatePriceMicros(selectedOption.value?.version, params.value))
const matchedRules = computed(() => {
  const rules = selectedOption.value?.version.price_rules || []
  const p = params.value || {}
  return rules.filter((r) => Object.prototype.hasOwnProperty.call(p, r.param_key) && String(p[r.param_key]) === String(r.param_value))
})
const available = computed<number | null>(() => (auth.wallet ? auth.wallet.available_micros : null))
const insufficient = computed(() => available.value !== null && priceMicros.value > available.value)

const submitLabel = computed(() => {
  if (submitting.value) return 'Submitting…'
  if (catalog.loading) return 'Checking availability…'
  if (!selectedOption.value) return 'Choose a model'
  if (!selectedOption.value.version.available) return 'Model offline'
  if (insufficient.value) return 'Insufficient balance'
  return `Generate ${props.modality} · ${formatUsd(priceMicros.value)}`
})

const canSubmit = computed(() => {
  if (submitting.value || !initialized.value || uploading.value || loadingReference.value || catalog.loading) return false
  if (!selectedOption.value) return false
  if (!selectedOption.value.version.available) return false
  if (insufficient.value) return false
  return true
})

function newIdemKey(): string {
  try {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  } catch {
    /* fall through */
  }
  // RFC4122 v4 fallback for non-secure contexts
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0
    const v = c === 'x' ? r : (r & 0x3) | 0x8
    return v.toString(16)
  })
}

// ---------- Loading ----------
async function loadProjects() {
  loadingProjects.value = true
  projectsError.value = ''
  try {
    const res = await webApi.projects({ page: 1, page_size: 100 })
    const items = res?.items || []
    // Default project first, then active before archived, then by name
    items.sort((a, b) => {
      if (a.is_default !== b.is_default) return a.is_default ? -1 : 1
      if (a.status !== b.status) return a.status === 'archived' ? 1 : -1
      return a.name.localeCompare(b.name)
    })
    projects.value = items
    if (!projectId.value || !items.some((p) => p.id === projectId.value)) {
      const def = items.find((p) => p.is_default && p.status !== 'archived') || items.find((p) => p.status !== 'archived') || items[0]
      projectId.value = def?.id || ''
    }
  } catch (e) {
    projectsError.value = errorMessage(e)
  } finally {
    loadingProjects.value = false
  }
}

async function reloadCatalog() {
  await Promise.all([catalog.load(true), auth.refreshWallet()])
  ensureSelection()
}

function ensureSelection() {
  const options = modalityModels.value.flatMap((m) => m.versions || [])
  if (!options.length) {
    selectedVersionId.value = ''
    return
  }
  const current = options.find((v) => v.id === selectedVersionId.value)
  if (current) return
  const firstAvailable = options.find((v) => v.available)
  selectedVersionId.value = (firstAvailable || options[0]).id
}

function selectVersion(id: string) {
  const opt = catalog.findVersion(id)
  if (!opt) return
  selectedVersionId.value = id
  errorMsg.value = ''
  errorHint.value = ''
}

// Reset params to defaults whenever the version changes.
// flush: 'sync' so prefilled params applied right after a version change aren't overwritten.
watch(
  selectedVersionId,
  (id) => {
    const opt = id ? catalog.findVersion(id) : null
    params.value = defaultParams(opt?.version.param_schema || [])
    paramFieldsRef.value?.clearErrors?.()
  },
  { flush: 'sync' },
)

// Project change: drop input asset that belongs to another project.
watch(projectId, (id) => {
  if (inputAsset.value && inputAsset.value.project_id && inputAsset.value.project_id !== id) {
    inputAsset.value = null
  }
})

// ---------- Input asset ----------
function pickFile() {
  fileInput.value?.click()
}

async function onFilePicked(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  await uploadFile(file)
}

async function uploadFile(file: File) {
  if (!acceptTypes.value.split(',').includes(file.type)) {
    ElMessage.warning(isVideo.value ? 'Choose a supported image or video.' : 'Choose a PNG, JPEG, WebP or GIF image.')
    return
  }
  uploading.value = true
  uploadPct.value = 0
  try {
    const asset = await webApi.uploadAsset(file, {
      project_id: projectId.value || undefined,
      onProgress: (p) => (uploadPct.value = p),
    })
    inputAsset.value = asset
    ElMessage.success('Reference uploaded')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    uploading.value = false
    uploadPct.value = 0
  }
}

function onFileDrop(ev: DragEvent) {
  const file = ev.dataTransfer?.files?.[0]
  if (file && !uploading.value && !loadingReference.value) uploadFile(file)
}

function clearInputAsset() {
  inputAsset.value = null
}

function supportsReference(asset: Asset) {
  return asset.kind === 'image' || (isVideo.value && asset.kind === 'video')
}

async function loadPickerAssets() {
  pickerSelectedId.value = ''
  pickerLoading.value = true
  pickerError.value = ''
  try {
    const res = await webApi.assets({ project_id: projectId.value || undefined, page: 1, page_size: 60 })
    pickerAssets.value = (res?.items || []).filter(supportsReference)
  } catch (e) {
    pickerError.value = errorMessage(e)
  } finally {
    pickerLoading.value = false
  }
}

watch(pickerKind, () => { pickerSelectedId.value = '' })

function openAssetPicker() {
  if (!projectId.value) return
  pickerKind.value = ''
  pickerSelectedId.value = ''
  pickerAssets.value = []
  pickerOpen.value = true
  loadPickerAssets()
}

function confirmPicker() {
  const a = pickerAssets.value.find((x) => x.id === pickerSelectedId.value)
  if (!a) return
  inputAsset.value = a
  pickerOpen.value = false
}

// ---------- Prefill ----------
function applyPrefill(pf: StudioPrefill) {
  if (pf.project_id && projects.value.some((p) => p.id === pf.project_id)) {
    projectId.value = pf.project_id
  }
  if (pf.model_version_id) {
    const opt = catalog.findVersion(pf.model_version_id)
    if (opt && opt.model.modality === props.modality) {
      selectedVersionId.value = opt.version.id
      // watch(selectedVersionId) resets params to defaults; merge prefilled params on top.
      const merged: Record<string, unknown> = { ...defaultParams(opt.version.param_schema) }
      if (pf.params && typeof pf.params === 'object') {
        for (const [k, v] of Object.entries(pf.params)) {
          if (k in merged) merged[k] = v
        }
      }
      params.value = merged
    }
  }
}

// ---------- Submit ----------
function errorHintFor(e: ApiError): string {
  switch (e.code) {
    case 'INSUFFICIENT_BALANCE':
      return 'Your available balance is too low for this task. Credits are granted by the platform team.'
    case 'MODEL_UNAVAILABLE':
      return 'This model version has no active supplier channel right now. Try another model.'
    case 'CONCURRENCY_LIMIT':
      return 'You have too many tasks in flight. Wait for one to finish and try again.'
    case 'NOT_FOUND':
      return 'The selected project, model or input asset could not be found. Refresh and try again.'
    case 'IDEMPOTENCY_CONFLICT':
      return 'Your previous attempt used different settings. Adjust and submit again.'
    default:
      return ''
  }
}

function cleanParams(): Record<string, unknown> {
  const schema = selectedOption.value?.version.param_schema || []
  const out: Record<string, unknown> = {}
  for (const f of schema) {
    if (!(f.key in params.value)) continue
    const v = params.value[f.key]
    if (f.type === 'number') {
      const n = Number(v)
      if (Number.isFinite(n)) out[f.key] = n
    } else if (f.type === 'boolean') {
      out[f.key] = Boolean(v)
    } else {
      out[f.key] = v === undefined || v === null ? '' : String(v)
    }
  }
  return out
}

async function submit() {
  if (!canSubmit.value) return
  errorMsg.value = ''
  errorHint.value = ''

  const opt = selectedOption.value
  if (!opt) {
    errorMsg.value = 'Please choose a model version first.'
    return
  }
  if (!opt.version.available) {
    errorMsg.value = 'This model version is currently unavailable — no supplier channel configured.'
    return
  }
  if (!prompt.value.trim()) {
    document.getElementById('studio-prompt')?.focus()
    promptError.value = true
    errorMsg.value = 'Please describe what you want to generate.'
    return
  }
  const schemaErrors = validateParams(opt.version.param_schema, params.value)
  if (Object.keys(schemaErrors).length) {
    paramFieldsRef.value?.validate?.()
    errorMsg.value = 'Please fix the highlighted parameters: ' + Object.values(schemaErrors).join('; ')
    return
  }
  if (insufficient.value) {
    errorMsg.value = 'Insufficient balance for this task.'
    errorHint.value = errorHintFor(new ApiError('INSUFFICIENT_BALANCE', '', 402))
    return
  }

  submitting.value = true
  try {
    const task = await webApi.createTask({
      project_id: projectId.value || undefined,
      model_version_id: opt.version.id,
      prompt: prompt.value.trim(),
      params: cleanParams(),
      input_asset_ids: inputAsset.value ? [inputAsset.value.id] : undefined,
      idempotency_key: idempotencyKey,
    })
    idempotencyKey = newIdemKey()
    ElMessage.success(isVideo.value ? 'Video task submitted — rendering started' : 'Image task submitted')
    auth.refreshWallet()
    submitted = true
    delete auth.studioDrafts[props.modality]
    router.push(`/app/tasks/${task.id}`)
  } catch (e) {
    errorMsg.value = errorMessage(e)
    if (e instanceof ApiError) {
      errorHint.value = errorHintFor(e)
      // A definitive server response means this attempt is finished — use a fresh key next time.
      // Network/timeout errors keep the key so a retry stays idempotent.
      if (e.status > 0) idempotencyKey = newIdemKey()
    }
  } finally {
    submitting.value = false
  }
}

onBeforeUnmount(() => {
  if (!auth.token || submitted || !initialized.value) return
  auth.studioDrafts[props.modality] = {
    project_id: projectId.value,
    prompt: prompt.value,
    model_version_id: selectedVersionId.value,
    params: { ...params.value },
    reference: inputAsset.value?.id,
  }
})

onMounted(async () => {
  const qProject = typeof route.query.project_id === 'string' ? route.query.project_id : ''
  if (qProject) projectId.value = qProject
  if (draft?.project_id) projectId.value = draft.project_id

  // Fire catalog + projects loads in parallel; wallet refresh too.
  const tasks: Promise<unknown>[] = [loadProjects(), catalog.load()]
  if (auth.token && !auth.wallet) tasks.push(auth.fetchMe().catch(() => null))
  await Promise.all(tasks)

  ensureSelection()
  const qVersion = typeof route.query.version === 'string' ? route.query.version : ''
  if (qVersion) {
    const opt = catalog.findVersion(qVersion)
    if (opt && modalityModels.value.some((m) => m.id === opt.model.id)) {
      selectedVersionId.value = qVersion
    }
  }
  if (draft) applyPrefill(draft)
  const reference = route.query.reference ?? draft?.reference
  initialized.value = true
  if (typeof reference === 'string' && /^[a-zA-Z0-9_-]+$/.test(reference)) {
    loadingReference.value = true
    try {
      const asset = await webApi.asset(reference)
      if (!supportsReference(asset)) {
        ElMessage.warning('This reference is not supported in this studio.')
      } else if (asset.project_id && asset.project_id !== projectId.value) {
        ElMessage.warning('Open the original project to use this reference.')
      } else {
        inputAsset.value = asset
      }
    } catch (e) {
      ElMessage.error(errorMessage(e))
    } finally {
      loadingReference.value = false
    }
  }
})
</script>

<style scoped>
.studio-page {
  max-width: 1320px;
}
.mb-12 {
  margin-bottom: 12px;
}
.w-full {
  width: 100%;
}
.hidden-input {
  display: none;
}

.studio-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 348px;
  gap: 28px;
  align-items: start;
}
.studio-main {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.draft-status { color: var(--sage-hi); font-size: 13px; margin-bottom: 12px; }
#models { scroll-margin-top: 85px; }
.preview-note {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 16px;
  margin-bottom: 18px;
  font-size: 14px;
  color: var(--text-2);
  border: 1px solid #e6a23c40;
  border-radius: var(--radius-md);
  background: #e6a23c0b;
}
.preview-note strong, .preview-note .el-icon { color: var(--accent-hi); }
.preview-note span { flex: 1; }
.prompt-bar { display: flex; justify-content: space-between; align-items: baseline; }
.clear-prompt { cursor: pointer; border: none; background: none; color: var(--text-2); }
.clear-prompt:hover { color: var(--accent-hi); }
@media (max-width: 640px) {
  .preview-note { padding: 10px; gap: 4px; font-size: 13px; }
  .preview-note > .el-icon { display: none; }
  .picker-toolbar { flex-wrap: wrap; }
}
/* ---------- Step panels ---------- */
.step {
  padding: 24px 26px 26px;
  border-radius: var(--radius-md);
  background: var(--bg-2);
  border: 1px solid var(--border-1);
}
.step-head {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  margin-bottom: 18px;
}
.step-num {
  flex-shrink: 0;
  width: 26px;
  height: 26px;
  display: grid;
  place-items: center;
  margin-top: 1px;
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 500;
  color: var(--accent);
  border: 1px solid rgba(230, 162, 60, 0.4);
  border-radius: 2px;
  background: rgba(230, 162, 60, 0.06);
}
.step-head h3 {
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--text-1);
}
.step-sub {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text-3);
  line-height: 1.5;
}
.step-link {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  flex-shrink: 0;
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-3);
  padding-top: 4px;
}
.step-link:hover {
  color: var(--accent-hi);
}

/* ---------- Project ---------- */
.proj-opt {
  display: flex;
  align-items: center;
  gap: 8px;
}
.proj-opt-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.proj-opt-badge {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  padding: 1px 6px;
  border: 1px solid var(--border-2);
  border-radius: 2px;
  color: var(--text-3);
}
.no-projects {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  border: 1px dashed var(--border-2);
  border-radius: var(--radius-sm);
  font-size: 13px;
}

/* ---------- Model picker ---------- */
.model-pick-skeleton {
  display: grid;
  gap: 10px;
}
.model-picker {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 258px), 1fr));
  gap: 18px;
}
.mpg-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin-bottom: 8px;
  flex-wrap: wrap;
}
.mpg-title {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}
.mpg-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-1);
}
.mpg-vendor {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--text-4);
}
.version-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 8px;
}
.version-opt {
  display: flex;
  align-items: center;
  gap: 11px;
  width: 100%;
  padding: 12px 13px;
  text-align: left;
  background: var(--well);
  border: 1px solid var(--border-1);
  border-radius: var(--radius-sm);
  cursor: pointer;
  font-family: var(--font-sans);
  color: var(--text-1);
  transition: border-color 0.14s ease, background 0.14s ease;
  position: relative;
}
.version-opt:hover:not(:disabled) {
  border-color: var(--border-strong);
  background: var(--bg-2);
}
.version-opt.selected {
  border-color: var(--accent);
  background: rgba(230, 162, 60, 0.07);
}
.version-opt.selected::after {
  content: '';
  position: absolute;
  top: -1px;
  right: -1px;
  width: 0;
  height: 0;
  border-style: solid;
  border-width: 0 12px 12px 0;
  border-color: transparent var(--accent) transparent transparent;
}
.version-opt.unavailable {
  color: var(--text-2);
}
.vo-radio {
  width: 15px;
  height: 15px;
  flex-shrink: 0;
  border-radius: 50%;
  border: 1px solid var(--border-strong);
  display: grid;
  place-items: center;
  transition: border-color 0.14s ease;
}
.version-opt.selected .vo-radio {
  border-color: var(--accent);
}
.vo-radio-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: transparent;
  transition: background 0.14s ease;
}
.version-opt.selected .vo-radio-dot {
  background: var(--accent);
}
.vo-main {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  flex: 1;
}
.vo-label {
  font-size: 13.5px;
  font-weight: 550;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.vo-version {
  font-size: 10.5px;
  color: var(--text-4);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.vo-right {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 3px;
  flex-shrink: 0;
}
.vo-price {
  font-family: var(--font-mono);
  font-size: 12.5px;
  color: var(--text-1);
  font-variant-numeric: tabular-nums;
}
.vo-status {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-family: var(--font-mono);
  font-size: 9px;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  white-space: nowrap;
}
.vo-status.ok {
  color: var(--success);
}
.vo-status.off {
  color: var(--text-4);
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.dot-live {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  flex-shrink: 0;
}

/* ---------- Prompt & fields ---------- */
.reference-field {
  margin-top: 20px;
}
.f-label {
  display: flex;
  align-items: baseline;
  gap: 8px;
  margin-bottom: 8px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 500;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--text-2);
}
.req {
  color: var(--accent);
}
.optional {
  font-size: 9.5px;
  letter-spacing: 0.1em;
  color: var(--text-4);
}
.f-error {
  margin-top: 6px;
  font-size: 12.5px;
  color: var(--danger);
}
.prompt-samples {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 12px;
}
.samples-label {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}
.sample-chip {
  max-width: 100%;
  padding: 5px 10px;
  border: 1px solid var(--border-2);
  border-radius: 999px;
  background: transparent;
  color: var(--text-2);
  font-family: var(--font-sans);
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: min(100%, 260px);
  transition: border-color 0.14s ease, color 0.14s ease, background 0.14s ease;
}
.sample-chip[aria-pressed=true], .sample-chip.undo, .sample-chip:hover {
  border-color: var(--accent);
  color: var(--text-1);
  background: rgba(230, 162, 60, 0.06);
}

.input-asset {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  background: var(--well);
  border: 1px solid var(--border-2);
  border-radius: var(--radius-sm);
}
.ia-thumb {
  width: 46px;
  height: 46px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  overflow: hidden;
  border-radius: 2px;
  border: 1px solid var(--border-1);
  background: var(--bg-2);
  color: var(--text-3);
}
.ia-thumb img,
.ia-thumb video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.ia-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ia-name {
  font-size: 13.5px;
  font-weight: 550;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.ia-meta {
  font-family: var(--font-mono);
  font-size: 10.5px;
  color: var(--text-3);
}
.input-asset-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.drop-hint {
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.04em;
  color: var(--text-4);
}
.small-note {
  font-size: 12px;
}

/* ---------- Summary rail ---------- */
.studio-side {
  position: sticky;
  top: calc(var(--topbar-h) + 20px);
  min-width: 0;
}
.summary {
  padding: 22px 22px 20px;
  border-radius: var(--radius-md);
  background: var(--bg-2);
  border: 1px solid var(--border-2);
  border-top: 2px solid var(--accent);
}
.sum-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--border-1);
}
.sum-head h3 {
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 500;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--text-3);
}
.sum-badge {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  padding: 2px 7px;
  border-radius: 2px;
  border: 1px solid var(--border-2);
  color: var(--text-2);
}
.sum-badge.coral {
  color: var(--accent-hi);
  border-color: rgba(230, 162, 60, 0.4);
  background: rgba(230, 162, 60, 0.08);
}
.sum-badge.violet {
  color: var(--sage-hi);
  border-color: rgba(147, 172, 156, 0.4);
  background: rgba(147, 172, 156, 0.08);
}
.sum-model {
  padding: 16px 0 14px;
  border-bottom: 1px solid var(--border-1);
}
.sum-model.empty {
  color: var(--text-3);
  font-size: 13.5px;
}
.sm-name {
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.015em;
  color: var(--text-1);
}
.sm-version {
  margin-top: 2px;
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-3);
}
.sm-status {
  margin-top: 10px;
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.sm-status .ok {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--success);
}
.sm-status .off {
  color: var(--warning);
}

.price-break {
  padding: 14px 0;
  border-bottom: 1px solid var(--border-1);
}
.pb-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
  color: var(--text-2);
  padding: 3px 0;
}
.pb-row.surcharge {
  color: var(--text-3);
  font-size: 12px;
  font-family: var(--font-mono);
}
.mono-num {
  font-family: var(--font-mono);
  font-size: 12.5px;
  color: var(--text-1);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.pb-total {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--border-2);
  font-size: 13px;
  font-weight: 550;
  color: var(--text-1);
}
.pb-total-value {
  font-family: var(--font-mono);
  font-size: 22px;
  font-weight: 500;
  letter-spacing: -0.02em;
  color: var(--accent-hi);
  font-variant-numeric: tabular-nums;
}
.pb-note {
  margin-top: 10px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-4);
}

.wallet-box {
  margin-top: 14px;
  padding: 12px 13px;
  border: 1px solid var(--border-1);
  border-radius: var(--radius-sm);
  background: var(--well);
}
.wallet-box.danger {
  border-color: rgba(221, 124, 104, 0.4);
}
.wb-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12.5px;
}
.wb-row + .wb-row {
  margin-top: 4px;
}
.wb-row strong {
  font-weight: 500;
}
.wb-warn {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin-top: 9px;
  padding-top: 9px;
  border-top: 1px solid var(--border-1);
  font-size: 12px;
  line-height: 1.5;
  color: #ebaa9b;
}
.wb-warn svg {
  flex-shrink: 0;
  margin-top: 2px;
}

.submit-alert {
  margin-top: 14px;
}
.submit-btn {
  width: 100%;
  height: 48px;
  margin-top: 16px;
  font-size: 14.5px;
  letter-spacing: -0.005em;
}
.submit-btn :deep(.el-icon) {
  margin-right: 5px;
}
.btn-icon {
  margin-right: 4px;
}
.async-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-top: 13px;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--text-3);
}
.async-note svg {
  flex-shrink: 0;
  margin-top: 2px;
  color: var(--text-4);
}
.wallet-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-top: 12px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

/* ---------- Asset picker ---------- */
.picker-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
}
.picker-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 10px;
}
.picker-item {
  display: flex;
  flex-direction: column;
  padding: 0;
  background: var(--well);
  border: 1px solid var(--border-1);
  border-radius: var(--radius-sm);
  overflow: hidden;
  cursor: pointer;
  text-align: left;
  font-family: var(--font-sans);
  transition: border-color 0.14s ease;
}
.picker-item:hover {
  border-color: var(--border-strong);
}
.picker-item.selected {
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent);
}
.pi-thumb {
  position: relative;
  display: grid;
  place-items: center;
  aspect-ratio: 4 / 3;
  background: var(--bg-2);
  color: var(--text-3);
  overflow: hidden;
}
.pi-thumb img,
.pi-thumb video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.pi-check {
  position: absolute;
  top: 7px;
  right: 7px;
  width: 20px;
  height: 20px;
  display: grid;
  place-items: center;
  border-radius: 2px;
  background: var(--accent);
  color: var(--accent-ink);
  opacity: 0;
  transform: scale(0.8);
  transition: opacity 0.14s ease, transform 0.14s ease;
}
.picker-item.selected .pi-check {
  opacity: 1;
  transform: scale(1);
}
.pi-name {
  display: block;
  padding: 8px 9px 0;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pi-meta {
  display: block;
  padding: 1px 9px 8px;
  font-family: var(--font-mono);
  font-size: 9.5px;
  color: var(--text-4);
}

@media (max-width: 1040px) {
  .studio-grid {
    grid-template-columns: 1fr;
  }
  .studio-side {
    position: static;
  }
}
@media (max-width: 640px) {
  .step {
    padding: 18px 16px 20px;
  }
  .step-head {
    flex-wrap: wrap;
  }
  .step-head > div { flex: 1; }
  .sample-chip { min-height: 36px; }
  .step-link {
    margin-left: 0;
    width: 100%;
  }

  .version-list {
    grid-template-columns: 1fr;
  }
}
</style>
