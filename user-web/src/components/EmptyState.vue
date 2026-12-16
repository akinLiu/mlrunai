<template>
  <div class="empty-state" :class="{ compact }">
    <div class="es-icon">
      <component :is="resolvedIcon" :size="22" />
    </div>
    <h3 class="es-title display">{{ title }}</h3>
    <p v-if="description" class="es-desc">{{ description }}</p>
    <div v-if="$slots.default || actionText" class="es-actions">
      <slot>
        <el-button v-if="actionText" type="primary" @click="$emit('action')">{{ actionText }}</el-button>
      </slot>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import {
  Box,
  TriangleAlert,
  Filter,
  Sparkles,
  Image as ImageIcon,
  Clapperboard,
  ListChecks,
  FolderOpen,
  Images,
  KeyRound,
  Wallet,
  FileText,
} from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    icon?: string
    title: string
    description?: string
    actionText?: string
    compact?: boolean
  }>(),
  { icon: 'Box', compact: false },
)
defineEmits<{ (e: 'action'): void }>()

const ICONS: Record<string, Component> = {
  Box,
  WarningFilled: TriangleAlert,
  Filter,
  MagicStick: Sparkles,
  Picture: ImageIcon,
  VideoCamera: Clapperboard,
  Tickets: ListChecks,
  FolderOpened: FolderOpen,
  Collection: Images,
  Key: KeyRound,
  Wallet,
  Document: FileText,
}

const resolvedIcon = computed(() => ICONS[props.icon] || Box)
</script>

<style scoped>
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 60px 24px;
  border: 1px dashed var(--border-2);
  border-radius: var(--radius-md);
  background: transparent;
}
.empty-state.compact {
  padding: 32px 20px;
  border: none;
  background: transparent;
}
.es-icon {
  width: 48px;
  height: 48px;
  border-radius: 2px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--bg-2);
  border: 1px solid var(--border-2);
  margin-bottom: 18px;
}
.es-title {
  font-size: 26px;
  font-weight: 400;
  color: var(--ivory);
}
.es-desc {
  margin-top: 8px;
  max-width: 420px;
  color: var(--text-3);
  font-size: 14px;
  line-height: 1.6;
}
.es-actions {
  margin-top: 22px;
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  justify-content: center;
}
</style>
