<script setup lang="ts">
import type { TagType } from '@/utils/format'

withDefaults(
  defineProps<{
    label?: string
    type?: TagType
    effect?: 'light' | 'dark' | 'plain'
    size?: 'large' | 'default' | 'small'
    dot?: boolean
  }>(),
  { type: 'info', effect: 'light', size: 'small', dot: false },
)
</script>

<template>
  <el-tag :type="type" :effect="effect" :size="size" round class="status-tag">
    <span v-if="dot" class="status-tag__dot" aria-hidden="true" />
    <slot>{{ label }}</slot>
  </el-tag>
</template>
