<template>
  <header class="page-header">
    <div class="ph-left">
      <router-link v-if="backTo" :to="backTo" class="ph-back">
        <ArrowLeft :size="14" />
        <span>{{ backLabel }}</span>
      </router-link>
      <div v-if="eyebrow" class="ph-eyebrow">{{ eyebrow }}</div>
      <h1 class="ph-title">{{ title }}</h1>
      <p v-if="subtitle" class="ph-subtitle">{{ subtitle }}</p>
    </div>
    <div v-if="$slots.actions || $slots.default" class="ph-actions">
      <slot name="actions" />
      <slot />
    </div>
  </header>
</template>

<script setup lang="ts">
import { ArrowLeft } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    eyebrow?: string
    backTo?: string
    backLabel?: string
  }>(),
  { backLabel: 'Back' },
)
</script>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 20px;
  flex-wrap: wrap;
  margin-bottom: 30px;
  padding-bottom: 22px;
  border-bottom: 1px solid var(--border-1);
}
.ph-left {
  min-width: 0;
}
.ph-back {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--font-mono);
  font-size: 11px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-3);
  margin-bottom: 14px;
  transition: color 0.15s ease;
}
.ph-back:hover {
  color: var(--text-1);
}
.ph-eyebrow {
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 500;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--accent);
  margin-bottom: 10px;
}
.ph-eyebrow::before {
  content: '';
  display: inline-block;
  width: 18px;
  height: 1px;
  background: var(--accent);
  vertical-align: middle;
  margin-right: 9px;
}
.ph-title {
  font-family: var(--font-display);
  font-size: clamp(32px, 3.6vw, 44px);
  font-weight: 400;
  letter-spacing: -0.012em;
  line-height: 1.02;
  color: var(--ivory);
}
.ph-subtitle {
  margin-top: 10px;
  color: var(--text-3);
  font-size: 14px;
  max-width: 620px;
  line-height: 1.55;
}
.ph-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
@media (max-width: 640px) {
  .page-header { gap: 14px; margin-bottom: 18px; padding-bottom: 16px; }
  .ph-actions { gap: 7px; }
  .ph-actions :deep(.el-button) { padding-inline: 10px; min-height: 36px; font-size: 13px; }
  .ph-subtitle { margin-top: 6px; }
}
</style>
