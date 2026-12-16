<template>
  <div class="param-fields">
    <div v-if="!fields.length" class="pf-empty">This model has no configurable parameters.</div>
    <div v-for="f in fields" :key="f.key" class="pf-field" :class="{ 'has-error': errors[f.key] }">
      <label class="pf-label" :for="`pf-${f.key}`">
        {{ f.label || f.key }}
        <span v-if="f.required" class="pf-req">*</span>

      </label>

      <div v-if="f.type === 'select' && f.options?.length && f.options.length <= 4"
        class="choices" role="group" :aria-label="f.label || f.key">
        <button v-for="(opt, i) in f.options" :key="opt" type="button"
          :id="i === 0 ? 'pf-' + f.key : undefined"
          :aria-pressed="valueOf(f.key) === opt" @click="onChange(f.key, opt)">
          <span v-if="shape(opt)" aria-hidden="true" :style="shape(opt)" />
          {{ opt }}
        </button>
      </div>
      <el-select
        v-else-if="f.type === 'select'"
        :id="`pf-${f.key}`"
        :model-value="valueOf(f.key)"
        :placeholder="`Select ${f.label || f.key}`"
        class="pf-control"
        @update:model-value="(v: unknown) => onChange(f.key, v)"
      >
        <el-option v-for="opt in f.options || []" :key="opt" :label="opt" :value="opt" />
      </el-select>

      <el-input-number
        v-else-if="f.type === 'number'"
        :id="`pf-${f.key}`"
        :model-value="numberValue(f.key)"
        :min="f.min"
        :max="f.max"
        :step="stepFor(f)"
        controls-position="right"
        class="pf-control pf-number"
        @update:model-value="(v: number | undefined) => onChange(f.key, v ?? 0)"
      />

      <div v-else-if="f.type === 'boolean'" class="pf-switch-row">
        <el-switch
          :id="`pf-${f.key}`"
          :model-value="Boolean(valueOf(f.key))"
          @update:model-value="(v: string | number | boolean) => onChange(f.key, Boolean(v))"
        />
        <span class="pf-switch-text">{{ Boolean(valueOf(f.key)) ? 'Enabled' : 'Disabled' }}</span>
      </div>

      <el-input
        v-else
        :id="`pf-${f.key}`"
        :model-value="String(valueOf(f.key) ?? '')"
        :placeholder="`Enter ${(f.label || f.key).toLowerCase()}`"
        class="pf-control"
        @update:model-value="(v: string) => onChange(f.key, v)"
      />

      <div v-if="f.min !== undefined || f.max !== undefined" class="pf-hint">
        <template v-if="f.min !== undefined">Min {{ f.min }}</template>
        <template v-if="f.min !== undefined && f.max !== undefined"> · </template>
        <template v-if="f.max !== undefined">Max {{ f.max }}</template>
      </div>
      <div v-if="errors[f.key]" class="pf-error">{{ errors[f.key] }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ParamField } from '@/types'
import { validateParams } from '@/utils/money'

const props = defineProps<{
  schema: ParamField[] | null | undefined
  modelValue: Record<string, unknown>
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: Record<string, unknown>): void
}>()

const fields = computed<ParamField[]>(() => props.schema || [])
const errors = ref<Record<string, string>>({})

function shape(option: string) {
  const match = /^(\d+)[:x](\d+)$/.exec(option)
  if (!match) return
  const ratio = Number(match[1]) / Number(match[2])
  if (!Number.isFinite(ratio) || ratio <= 0) return
  return { width: Math.min(16, 16 * ratio) + 'px', height: Math.min(16, 16 / ratio) + 'px' }
}

function valueOf(key: string): unknown {
  const v = props.modelValue?.[key]
  if (v !== undefined && v !== null) return v
  const f = fields.value.find((x) => x.key === key)
  if (!f) return ''
  if (f.default !== undefined && f.default !== null) return f.default
  if (f.type === 'boolean') return false
  if (f.type === 'select' && f.options && f.options.length) return f.options[0]
  return ''
}

function numberValue(key: string): number | undefined {
  const v = valueOf(key)
  if (v === '' || v === null || v === undefined) return undefined
  const n = Number(v)
  return Number.isFinite(n) ? n : undefined
}

function stepFor(f: ParamField): number {
  if (typeof f.default === 'number' && !Number.isInteger(f.default)) return 0.1
  return 1
}

function onChange(key: string, val: unknown) {
  const next = { ...(props.modelValue || {}), [key]: val }
  emit('update:modelValue', next)
  // live re-validate only fields that already show an error
  if (errors.value[key]) {
    const all = validateParams(fields.value, next)
    const copy = { ...errors.value }
    if (all[key]) copy[key] = all[key]
    else delete copy[key]
    errors.value = copy
  }
}

function validate(): boolean {
  errors.value = validateParams(fields.value, props.modelValue || {})
  return Object.keys(errors.value).length === 0
}

function clearErrors() {
  errors.value = {}
}

watch(
  () => props.schema,
  () => {
    errors.value = {}
  },
)

defineExpose({ validate, clearErrors })
</script>

<style scoped>
.param-fields {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
  gap: 16px;
}
.pf-empty {
  grid-column: 1 / -1;
  color: var(--text-3);
  font-size: 13.5px;
  padding: 10px 0;
}
.pf-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
  min-width: 0;
}
.pf-label {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-2);
}
.pf-req {
  color: var(--coral);
}
.pf-field:has(.choices) { grid-column: 1 / -1; }
.choices { display: flex; gap: 8px; flex-wrap: wrap; }
.choices button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-width: 74px;
  min-height: 40px;
  padding: 7px 14px;
  font: 500 13px var(--font-sans);
  overflow-wrap: anywhere;
  color: var(--text-2);
  cursor: pointer;
  border-radius: var(--radius-sm);
  background: var(--well);
  border: 1px solid var(--border-2);
}
.choices span { border: 1px solid currentColor; border-radius: 2px; }
.choices button:hover { border-color: var(--text-3); }
.choices button[aria-pressed=true] {
  border-color: var(--accent);
  background: #e6a23c14;
  color: var(--accent-hi);
}
.pf-control {
  width: 100%;
}
.pf-number {
  width: 100%;
}
.pf-number :deep(.el-input__inner) {
  text-align: left;
}
.pf-switch-row {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 34px;
}
.pf-switch-text {
  font-size: 13px;
  color: var(--text-3);
}
.pf-hint {
  font-size: 11.5px;
  color: var(--text-4);
}
.pf-error {
  font-size: 12px;
  color: var(--red);
}
.pf-field.has-error .pf-control :deep(.el-input__wrapper),
.pf-field.has-error .pf-control :deep(.el-select__wrapper) {
  box-shadow: 0 0 0 1px var(--red) inset !important;
}
</style>
