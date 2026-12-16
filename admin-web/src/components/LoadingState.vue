<script setup lang="ts">
withDefaults(defineProps<{ label?: string }>(), { label: 'Loading…' })
</script>

<template>
  <div class="loading-state" role="status" aria-live="polite">
    <el-icon class="is-loading loading-state__spin"><Loading /></el-icon>
    <span>{{ label }}</span>
  </div>
</template>
