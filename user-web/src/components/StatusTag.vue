<template>
  <el-tag :type="meta.type" :effect="effect" :size="size" class="status-tag" :class="{ 'is-live': live }" round>
    <span class="dot-track">
      <span v-if="live" class="pulse-dot" />
      <span v-else-if="showDot" class="dot" />
    </span>
    {{ meta.label }}
  </el-tag>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { isInFlight, statusMeta } from '@/utils/money'

const props = withDefaults(
  defineProps<{
    status: string | null | undefined
    size?: 'large' | 'default' | 'small'
    effect?: 'dark' | 'light' | 'plain'
    showDot?: boolean
  }>(),
  { size: 'default', effect: 'light', showDot: true },
)

const meta = computed(() => statusMeta(props.status))
const live = computed(() => isInFlight(props.status) && props.status !== 'verifying')
</script>

<style scoped>
.status-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  letter-spacing: 0.04em;
  font-weight: 500;
  text-transform: uppercase;
  font-size: 10px;
}
.status-tag :deep(.el-tag__content) {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.dot-track {
  display: inline-grid;
  place-items: center;
  width: 6px;
  height: 6px;
}
.dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.9;
}
.pulse-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
  animation: pulse 1.4s infinite;
}
@keyframes pulse {
  0% {
    box-shadow: 0 0 0 0 rgba(230, 162, 60, 0.55);
  }
  70% {
    box-shadow: 0 0 0 5px rgba(230, 162, 60, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(230, 162, 60, 0);
  }
}
</style>
