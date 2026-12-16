<script setup lang="ts">
import { computed } from 'vue'
import { ElMessage } from 'element-plus'
import { shortId } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    value: string
    display?: string
    short?: boolean
    head?: number
    copyable?: boolean
  }>(),
  { short: false, head: 8, copyable: true },
)

const text = computed(() => props.display ?? (props.short ? shortId(props.value, props.head) : props.value))

async function copy(): Promise<void> {
  const value = props.value
  if (!value) return
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(value)
    } else {
      const area = document.createElement('textarea')
      area.value = value
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(area)
      if (!ok) throw new Error('copy failed')
    }
    ElMessage.success('Copied to clipboard')
  } catch {
    ElMessage.error('Unable to copy automatically — select the text and copy manually.')
  }
}
</script>

<template>
  <span class="copy-id" :title="`${value} — click to copy`">
    <code class="copy-id__text" @click.stop="copy">{{ text }}</code>
    <button
      v-if="copyable"
      type="button"
      class="copy-id__btn"
      aria-label="Copy to clipboard"
      title="Copy to clipboard"
      @click.stop="copy"
    >
      <el-icon><CopyDocument /></el-icon>
    </button>
  </span>
</template>
