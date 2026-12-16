<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    value: unknown
    maxHeight?: number | string
    emptyText?: string
  }>(),
  { emptyText: '—' },
)

const pretty = computed(() => {
  const v = props.value
  if (v === null || v === undefined || v === '') return ''
  if (typeof v === 'string') {
    const trimmed = v.trim()
    if (!trimmed) return ''
    try {
      return JSON.stringify(JSON.parse(trimmed), null, 2)
    } catch {
      return v
    }
  }
  try {
    return JSON.stringify(v, null, 2)
  } catch {
    return String(v)
  }
})

const style = computed(() => {
  if (!props.maxHeight) return undefined
  return { maxHeight: typeof props.maxHeight === 'number' ? `${props.maxHeight}px` : props.maxHeight }
})
</script>

<template>
  <pre v-if="pretty" class="json-block" :style="style">{{ pretty }}</pre>
  <span v-else class="muted">{{ emptyText }}</span>
</template>
