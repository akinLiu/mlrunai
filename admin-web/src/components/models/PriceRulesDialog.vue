<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Delete, Plus, PriceTag } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { ModelItem, ModelVersion } from '@/types'
import { formatMicrosInput, formatUsd } from '@/utils/money'
import { validatePriceRuleDrafts, type PriceRuleDraft } from '@/utils/validation'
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

const rows = ref<PriceRuleDraft[]>([])
const saving = ref(false)
const attempted = ref(false)
const formError = ref<{ code?: string; message: string } | null>(null)

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const existing = props.version?.price_rules ?? []
    rows.value = existing.map((rule) => ({
      param_key: rule.param_key,
      param_value: rule.param_value,
      price_usd: formatMicrosInput(rule.price_micros),
    }))
    if (rows.value.length === 0) rows.value.push({ param_key: '', param_value: '', price_usd: '' })
    attempted.value = false
    formError.value = null
  },
)

const validation = computed(() => validatePriceRuleDrafts(rows.value))
const validationError = computed(() => (validation.value.ok ? '' : validation.value.error))
const hasPartialInput = computed(() =>
  rows.value.some((r) => r.param_key.trim() !== '' || r.param_value.trim() !== '' || r.price_usd.trim() !== ''),
)
const showValidationError = computed(
  () => !!validationError.value && (attempted.value || hasPartialInput.value),
)
const summaryText = computed(() => {
  if (!validation.value.ok) return ''
  const rules = validation.value.rules
  const extra = rules.reduce((sum, r) => sum + r.price_micros, 0)
  return `${rules.length} rule${rules.length === 1 ? '' : 's'} · adds up to ${formatUsd(extra)} when every rule matches`
})

function addRow(): void {
  rows.value.push({ param_key: '', param_value: '', price_usd: '' })
}

function removeRow(index: number): void {
  rows.value.splice(index, 1)
}

async function submit(): Promise<void> {
  attempted.value = true
  formError.value = null
  const result = validatePriceRuleDrafts(rows.value)
  if (!result.ok) {
    formError.value = { message: result.error }
    return
  }
  const version = props.version
  if (!version) return
  saving.value = true
  try {
    await adminApi.putPriceRules(version.id, result.rules)
    ElMessage.success(
      `Saved ${result.rules.length} price rule${result.rules.length === 1 ? '' : 's'} for v${version.version}.`,
    )
    emit('saved')
    visible.value = false
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save price rules.'),
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    width="780px"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    append-to-body
    class="app-dialog rules-dialog"
  >
    <template #header>
      <div class="dialog-title">
        <div class="dialog-title__icon"><el-icon><PriceTag /></el-icon></div>
        <div>
          <div class="dialog-title__text">Edit price rules</div>
          <div class="dialog-title__sub">
            Additional charges on top of the base price when a task parameter matches. Saving replaces the whole rule set.
          </div>
        </div>
      </div>
    </template>

    <div class="dialog-context">
      <div class="dialog-context__row">
        <span class="dialog-context__label">Model</span>
        <span class="dialog-context__value">{{ model?.name || '—' }} <span class="muted">/</span> v{{ version?.version || '—' }} · {{ version?.label || '—' }}</span>
      </div>
      <div class="dialog-context__row">
        <span class="dialog-context__label">Base price</span>
        <span class="dialog-context__value mono strong">{{ formatUsd(version?.base_price_micros ?? 0) }}</span>
      </div>
    </div>

    <div class="rules-note">
      <el-icon><InfoFilled /></el-icon>
      <span>
        Total price = base price + Σ rules where the task parameter exactly matches <code>param_key</code> and
        <code>param_value</code> (values compared as strings). Prices are entered in USD (up to 6 decimals) and stored as integer micros.
      </span>
    </div>

    <div class="rules-editor">
      <div class="rules-row rules-row--head">
        <div>Parameter key</div>
        <div>Parameter value</div>
        <div>Additional price (USD)</div>
        <div />
      </div>
      <div v-for="(row, index) in rows" :key="index" class="rules-row">
        <el-input
          v-model="row.param_key"
          placeholder="e.g. count"
          :disabled="saving"
          class="mono-input"
          :aria-label="`Rule ${index + 1} parameter key`"
        />
        <el-input
          v-model="row.param_value"
          placeholder="e.g. 2"
          :disabled="saving"
          class="mono-input"
          :aria-label="`Rule ${index + 1} parameter value`"
        />
        <el-input
          v-model="row.price_usd"
          placeholder="e.g. 0.04"
          inputmode="decimal"
          :disabled="saving"
          :aria-label="`Rule ${index + 1} additional price in USD`"
        >
          <template #prefix><span class="input-prefix">$</span></template>
        </el-input>
        <el-tooltip content="Remove rule" placement="top">
          <el-button
            :icon="Delete"
            circle
            plain
            type="danger"
            size="small"
            :disabled="saving"
            aria-label="Remove rule"
            @click="removeRow(index)"
          />
        </el-tooltip>
      </div>

      <div v-if="rows.length === 0" class="rules-empty">
        No rules — tasks will be charged the base price only. Click "Add rule" to create one.
      </div>
    </div>

    <div class="rules-foot">
      <el-button :icon="Plus" plain :disabled="saving" @click="addRow">Add rule</el-button>
      <span v-if="summaryText" class="rules-summary">{{ summaryText }}</span>
    </div>

    <div v-if="showValidationError" class="rules-error" role="alert">
      <el-icon><WarningFilled /></el-icon>
      <span>{{ validationError }}</span>
    </div>

    <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="saving" @click="visible = false">Cancel</el-button>
        <el-button type="primary" :loading="saving" @click="submit">Save price rules</el-button>
      </div>
    </template>
  </el-dialog>
</template>
