<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { DocumentAdd } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { ModelItem, ModelVersion } from '@/types'
import { VERSION_STATUSES } from '@/utils/format'
import { formatMicrosExact, formatMicrosInput, parseUsdToMicros } from '@/utils/money'
import {
  parseJsonObject,
  parseParamSchema,
  validateCapabilitiesText,
  validateParamSchemaText,
} from '@/utils/validation'
import {
  CAPABILITIES_HINT,
  PARAM_SCHEMA_HINT,
  defaultParamSchemaExample,
} from '@/utils/schemaExamples'
import JsonEditor from '@/components/JsonEditor.vue'
import InlineError from '@/components/InlineError.vue'

const props = defineProps<{
  modelValue: boolean
  model: ModelItem | null
  version: ModelVersion | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const form = reactive({
  version: '',
  label: '',
  capabilities: '{}',
  param_schema: '[]',
  base_price: '',
  status: 'draft',
})
const saving = ref(false)
const touched = ref(false)
const formError = ref<{ code?: string; message: string } | null>(null)

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
const isEdit = computed(() => !!props.version)
const modality = computed(() => props.model?.modality ?? 'image')
const priceParsed = computed(() =>
  parseUsdToMicros(form.base_price, { allowNegative: false, allowZero: true }),
)
const microsPreview = computed(() =>
  priceParsed.value.ok
    ? `= ${priceParsed.value.micros.toLocaleString('en-US')} micros (${formatMicrosExact(priceParsed.value.micros)})`
    : '',
)

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const v = props.version
    touched.value = false
    formError.value = null
    if (v) {
      form.version = v.version
      form.label = v.label ?? ''
      form.capabilities =
        v.capabilities && typeof v.capabilities === 'object' && Object.keys(v.capabilities).length > 0
          ? JSON.stringify(v.capabilities, null, 2)
          : '{}'
      form.param_schema = Array.isArray(v.param_schema) ? JSON.stringify(v.param_schema, null, 2) : '[]'
      form.base_price = formatMicrosInput(v.base_price_micros ?? 0) || '0'
      form.status = v.status || 'draft'
    } else {
      form.version = ''
      form.label = ''
      form.capabilities =
        modality.value === 'video' ? '{\n  "text_to_video": true\n}' : '{\n  "text_to_image": true\n}'
      form.param_schema = defaultParamSchemaExample(modality.value)
      form.base_price = modality.value === 'video' ? '0.50' : '0.04'
      form.status = 'draft'
    }
  },
)

const errors = computed<Record<string, string>>(() => {
  const e: Record<string, string> = {}
  if (!isEdit.value) {
    if (!form.version.trim()) e.version = 'Version identifier is required (e.g. imagen-4).'
    else if (/\s/.test(form.version.trim())) e.version = 'Version identifier must not contain spaces.'
  }
  if (!form.label.trim()) e.label = 'Label is required.'
  if (!(VERSION_STATUSES as readonly string[]).includes(form.status)) e.status = 'Select a status.'
  if (!priceParsed.value.ok) e.base_price = priceParsed.value.error
  const capsError = validateCapabilitiesText(form.capabilities)
  if (capsError) e.capabilities = capsError
  const schemaError = validateParamSchemaText(form.param_schema)
  if (schemaError) e.param_schema = schemaError
  return e
})

function fieldError(key: string): string {
  return touched.value ? (errors.value[key] ?? '') : ''
}

function insertExample(): void {
  form.param_schema = defaultParamSchemaExample(modality.value)
}

async function submit(): Promise<void> {
  touched.value = true
  formError.value = null
  if (Object.keys(errors.value).length > 0) {
    formError.value = { message: 'Please fix the highlighted fields before saving.' }
    return
  }
  const caps = parseJsonObject(form.capabilities, 'Capabilities', { allowEmpty: true })
  if (!caps.ok) {
    formError.value = { message: caps.error }
    return
  }
  const schema = parseParamSchema(form.param_schema)
  if (!schema.ok) {
    formError.value = { message: schema.error }
    return
  }
  const price = parseUsdToMicros(form.base_price, { allowNegative: false, allowZero: true })
  if (!price.ok) {
    formError.value = { message: price.error }
    return
  }

  saving.value = true
  try {
    const base = {
      label: form.label.trim(),
      capabilities: caps.value,
      param_schema: schema.value,
      base_price_micros: price.micros,
      status: form.status,
    }
    if (props.version) {
      await adminApi.updateVersion(props.version.id, base)
      ElMessage.success(`Version "${props.version.version}" updated.`)
    } else if (props.model) {
      const versionId = form.version.trim()
      await adminApi.createVersion(props.model.id, { version: versionId, ...base })
      ElMessage.success(`Version "${versionId}" added to ${props.model.name}.`)
    } else {
      formError.value = { message: 'No model selected for this version.' }
      return
    }
    emit('saved')
    visible.value = false
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save the version.'),
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    width="740px"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    append-to-body
    class="app-dialog"
  >
    <template #header>
      <div class="dialog-title">
        <div class="dialog-title__icon"><el-icon><DocumentAdd /></el-icon></div>
        <div>
          <div class="dialog-title__text">
            {{ isEdit ? `Edit version ${version?.version ?? ''}` : `Add version${model ? ` to ${model.name}` : ''}` }}
          </div>
          <div class="dialog-title__sub">
            Define the label, capabilities, task parameter schema and base price. Price rules and bindings are edited from the version card.
          </div>
        </div>
      </div>
    </template>

    <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
      <div class="form-grid">
        <el-form-item label="Version" :error="fieldError('version')" :required="!isEdit">
          <el-input
            v-model="form.version"
            placeholder="e.g. imagen-4"
            :disabled="saving || isEdit"
            class="mono-input"
            maxlength="80"
          />
          <div class="form-hint">
            {{ isEdit ? 'The version identifier is immutable. Only label, schema, price and status can change.' : 'Identifier sent in the API as model_version, e.g. "imagen-4". Unique within the model.' }}
          </div>
        </el-form-item>
        <el-form-item label="Label" :error="fieldError('label')" required>
          <el-input v-model="form.label" placeholder="e.g. Imagen 4" :disabled="saving" maxlength="120" />
          <div class="form-hint">Human-friendly name shown in the catalog and task views.</div>
        </el-form-item>
      </div>

      <div class="form-grid">
        <el-form-item label="Status" :error="fieldError('status')" required>
          <el-select v-model="form.status" class="w-full" :disabled="saving">
            <el-option label="Draft — hidden from catalog" value="draft" />
            <el-option label="Active — listed publicly" value="active" />
            <el-option label="Archived — hidden, kept for history" value="archived" />
          </el-select>
          <div class="form-hint">Only active versions of active models are exposed in the public catalog and usable for new tasks.</div>
        </el-form-item>
        <el-form-item label="Base price (USD)" :error="fieldError('base_price')" required>
          <el-input
            v-model="form.base_price"
            placeholder="e.g. 0.04"
            inputmode="decimal"
            :disabled="saving"
            class="amount-input"
          >
            <template #prefix><span class="input-prefix">$</span></template>
          </el-input>
          <div class="amount-meta">
            <span v-if="microsPreview" class="mono">{{ microsPreview }}</span>
            <span v-else class="muted">Charged for every task before price rules are applied.</span>
          </div>
        </el-form-item>
      </div>

      <JsonEditor
        v-model="form.capabilities"
        label="Capabilities (JSON object)"
        :rows="3"
        :validate="validateCapabilitiesText"
        :hint="CAPABILITIES_HINT"
        placeholder='{"text_to_image": true, "image_to_image": false}'
      />

      <JsonEditor
        v-model="form.param_schema"
        label="Parameter schema (JSON array)"
        :rows="11"
        :validate="validateParamSchemaText"
        :hint="PARAM_SCHEMA_HINT"
        placeholder='[{"key":"size","label":"Size","type":"select","required":true,"options":["1024x1024"]}]'
      />
      <div class="editor-tools">
        <span class="muted small">Allowed types: select, number, boolean, text.</span>
        <el-button link type="primary" size="small" :disabled="saving" @click="insertExample">
          Insert {{ modality }} example
        </el-button>
      </div>

      <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />
    </el-form>

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="saving" @click="visible = false">Cancel</el-button>
        <el-button type="primary" :loading="saving" @click="submit">
          {{ isEdit ? 'Save version' : 'Add version' }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>
