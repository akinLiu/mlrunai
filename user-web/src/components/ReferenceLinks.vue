<template>
  <div v-if="asset.kind === 'image' || asset.kind === 'video'" class="reuse">
    <span>Use as reference</span>
    <router-link v-if="asset.kind === 'image'" :to="{ path: '/app/create/image', query }">Image Studio ↗</router-link>
    <router-link :to="{ path: '/app/create/video', query }">Video Studio ↗</router-link>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Asset } from '@/types'

const props = defineProps<{ asset: Asset }>()
const query = computed(() => ({ reference: props.asset.id, project_id: props.asset.project_id || undefined }))
</script>

<style scoped>
.reuse { display: flex; gap: 12px; flex-wrap: wrap; align-items: center; font-size: 14px; }
.reuse a { color: var(--accent-hi); }
.reuse a:hover { text-decoration: underline; }
@media (max-width: 640px) {
  .reuse span { width: 100%; }
}
</style>
