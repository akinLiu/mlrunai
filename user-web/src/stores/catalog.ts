import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { publicApi, webApi } from '@/api'
import { getToken } from '@/api/http'
import type { Model, ModelVersion } from '@/types'

export interface VersionOption {
  model: Model
  version: ModelVersion
  /** key used in selects, equals version.id */
  value: string
  label: string
}

export const useCatalogStore = defineStore('catalog', () => {
  const models = ref<Model[]>([])
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref('')

  async function load(force = false) {
    if (loaded.value && !force) return models.value
    if (loading.value) return models.value
    loading.value = true
    error.value = ''
    try {
      const res = getToken() ? await webApi.models() : await publicApi.models()
      models.value = res?.items || []
      loaded.value = true
    } catch (e) {
      // If the authenticated endpoint failed for a non-auth reason, try the public one.
      try {
        const res = await publicApi.models()
        models.value = res?.items || []
        loaded.value = true
      } catch (e2) {
        error.value = (e2 as Error)?.message || 'Failed to load models'
      }
    } finally {
      loading.value = false
    }
    return models.value
  }

  function setModels(list: Model[]) {
    models.value = list
    loaded.value = true
  }

  function reset() {
    models.value = []
    loaded.value = false
    error.value = ''
  }

  const modelsByModality = computed(() => (modality: string) => models.value.filter((m) => m.modality === modality))

  const versionOptions = computed(() => (modality: string): VersionOption[] => {
    const out: VersionOption[] = []
    for (const m of models.value) {
      if (modality && m.modality !== modality) continue
      for (const v of m.versions || []) {
        out.push({
          model: m,
          version: v,
          value: v.id,
          label: `${m.name} · ${v.label || v.version}`,
        })
      }
    }
    return out
  })

  const allVersionOptions = computed(() => versionOptions.value(''))

  function findVersion(versionId: string): VersionOption | null {
    for (const m of models.value) {
      for (const v of m.versions || []) {
        if (v.id === versionId) return { model: m, version: v, value: v.id, label: `${m.name} · ${v.label || v.version}` }
      }
    }
    return null
  }

  return {
    models,
    loading,
    loaded,
    error,
    load,
    reset,
    setModels,
    modelsByModality,
    versionOptions,
    allVersionOptions,
    findVersion,
  }
})
