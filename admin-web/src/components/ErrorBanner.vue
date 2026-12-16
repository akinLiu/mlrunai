<script setup lang="ts">
withDefaults(
  defineProps<{
    message: string
    code?: string
    title?: string
    showRetry?: boolean
    retrying?: boolean
    retryLabel?: string
  }>(),
  { showRetry: true, retrying: false, retryLabel: 'Retry' },
)

defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="error-banner" role="alert">
    <el-icon class="error-banner__icon"><WarningFilled /></el-icon>
    <div class="error-banner__body">
      <div class="error-banner__title">
        <span>{{ title || 'Request failed' }}</span>
        <code v-if="code" class="error-banner__code">{{ code }}</code>
      </div>
      <div class="error-banner__msg">{{ message }}</div>
    </div>
    <el-button v-if="showRetry" size="small" :loading="retrying" @click="$emit('retry')">
      {{ retryLabel }}
    </el-button>
  </div>
</template>
