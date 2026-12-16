<template>
  <svg :width="size" :height="size" viewBox="0 0 32 32" fill="none" aria-hidden="true" class="brand-mark-svg">
    <rect x="1.25" y="1.25" width="29.5" height="29.5" stroke="currentColor" stroke-opacity="0.45" stroke-width="1.5" />
    <path d="M5 27 27 5" stroke="currentColor" stroke-opacity="0.45" stroke-width="1.5" />
    <rect x="16.5" y="17.5" width="9" height="9" fill="var(--accent)" />
  </svg>
</template>

<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 28 })
</script>

<style scoped>
.brand-mark-svg {
  display: block;
  color: var(--text-1);
  flex-shrink: 0;
}
</style>
