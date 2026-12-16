<script setup lang="ts">
defineProps<{
  title: string
  subtitle?: string
  eyebrow?: string
}>()
</script>

<template>
  <div class="page-head">
    <div class="page-head__text">
      <div v-if="eyebrow" class="page-head__eyebrow">{{ eyebrow }}</div>
      <div class="page-head__title-row">
        <h1 class="page-head__title">{{ title }}</h1>
        <slot name="badge" />
      </div>
      <p v-if="subtitle" class="page-head__subtitle">{{ subtitle }}</p>
    </div>
    <div v-if="$slots.actions" class="page-head__actions">
      <slot name="actions" />
    </div>
  </div>
</template>
