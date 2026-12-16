<script setup lang="ts">
import { computed, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    modelValue: string
    label?: string
    hint?: string
    placeholder?: string
    rows?: number
    validate?: (text: string) => string | null
  }>(),
  { rows: 6 },
)

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const touched = ref(false)

const error = computed(() => (props.validate ? props.validate(props.modelValue) : null))
const showError = computed(() => !!error.value && (touched.value || props.modelValue.trim() !== ''))
const showValid = computed(() => !error.value && props.modelValue.trim() !== '')
</script>

<template>
  <div class="json-editor">
    <div v-if="label || showError || showValid" class="json-editor__head">
      <span v-if="label" class="json-editor__label">{{ label }}</span>
      <span v-if="showError" class="json-editor__status is-error">
        <el-icon><CircleCloseFilled /></el-icon>
        Invalid
      </span>
      <span v-else-if="showValid" class="json-editor__status is-ok">
        <el-icon><CircleCheckFilled /></el-icon>
        Valid JSON
      </span>
    </div>
    <el-input
      :model-value="modelValue"
      type="textarea"
      :rows="rows"
      :placeholder="placeholder"
      resize="vertical"
      spellcheck="false"
      autocomplete="off"
      class="mono-input"
      @update:model-value="emit('update:modelValue', $event)"
      @blur="touched = true"
    />
    <div v-if="showError" class="json-editor__error">{{ error }}</div>
    <div v-if="hint" class="form-hint">{{ hint }}</div>
  </div>
</template>
