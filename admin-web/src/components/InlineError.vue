<script setup lang="ts">
defineProps<{
  message: string
  code?: string
}>()
</script>

<template>
  <div class="inline-error" role="alert">
    <el-icon class="inline-error__icon"><CircleCloseFilled /></el-icon>
    <div class="inline-error__body">
      <div class="inline-error__message">{{ message }}</div>
      <code v-if="code" class="inline-error__code">{{ code }}</code>
    </div>
  </div>
</template>
