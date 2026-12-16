<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Box } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { ModelItem } from '@/types'
import { MODALITIES, MODEL_STATUSES } from '@/utils/format'
import { isValidSlug } from '@/utils/validation'
import InlineError from '@/components/InlineError.vue'

const props = defineProps<{
  modelValue: boolean
  model: ModelItem | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const form = reactive({
  slug: '',
  name: '',
  vendor: '',
  modality: 'image',
  description: '',
  display_order: 0,
  status: 'active',
})
const saving = ref(false)
const touched = ref(false)
const formError = ref<{ code?: string; message: string } | null>(null)

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
const isEdit = computed(() => !!props.model)

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const m = props.model
    form.slug = m?.slug ?? ''
    form.name = m?.name ?? ''
    form.vendor = m?.vendor ?? ''
    form.modality = m?.modality ?? 'image'
    form.description = m?.description ?? ''
    form.display_order = Number(m?.display_order ?? 0)
    form.status = m?.status ?? 'active'
    touched.value = false
    formError.value = null
  },
)

const errors = computed<Record<string, string>>(() => {
  const e: Record<string, string> = {}
  if (!form.slug.trim()) e.slug = 'Slug is required.'
  else if (!isValidSlug(form.slug.trim())) {
    e.slug = 'Use lowercase letters, digits and hyphens; must start with a letter or digit (e.g. "google-imagen").'
  }
  if (!form.name.trim()) e.name = 'Name is required.'
  if (!form.vendor.trim()) e.vendor = 'Vendor is required.'
  if (!(MODALITIES as readonly string[]).includes(form.modality)) e.modality = 'Select a modality.'
  if (!Number.isInteger(Number(form.display_order))) e.display_order = 'Display order must be a whole number.'
  if (!(MODEL_STATUSES as readonly string[]).includes(form.status)) e.status = 'Select a status.'
  return e
})

function fieldError(key: string): string {
  return touched.value ? (errors.value[key] ?? '') : ''
}

async function submit(): Promise<void> {
  touched.value = true
  formError.value = null
  if (Object.keys(errors.value).length > 0) {
    formError.value = { message: 'Please fix the highlighted fields before saving.' }
    return
  }
  const payload = {
    slug: form.slug.trim(),
    name: form.name.trim(),
    vendor: form.vendor.trim(),
    modality: form.modality,
    description: form.description.trim(),
    display_order: Number(form.display_order),
    status: form.status,
  }
  saving.value = true
  try {
    if (props.model) {
      await adminApi.updateModel(props.model.id, payload)
      ElMessage.success(`Model "${payload.name}" updated.`)
    } else {
      await adminApi.createModel(payload)
      ElMessage.success(`Model "${payload.name}" created.`)
    }
    emit('saved')
    visible.value = false
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save the model.'),
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    width="640px"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    append-to-body
    class="app-dialog"
  >
    <template #header>
      <div class="dialog-title">
        <div class="dialog-title__icon"><el-icon><Box /></el-icon></div>
        <div>
          <div class="dialog-title__text">{{ isEdit ? 'Edit model' : 'Add model' }}</div>
          <div class="dialog-title__sub">
            {{
              isEdit
                ? 'Update catalog metadata. Versions, pricing and bindings are managed on the model card.'
                : 'Create a catalog entry. Add versions afterwards to define parameters, pricing and bindings.'
            }}
          </div>
        </div>
      </div>
    </template>

    <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
      <div class="form-grid">
        <el-form-item label="Name" :error="fieldError('name')" required>
          <el-input v-model="form.name" placeholder="e.g. Google Imagen" :disabled="saving" maxlength="120" />
        </el-form-item>
        <el-form-item label="Slug" :error="fieldError('slug')" required>
          <el-input v-model="form.slug" placeholder="e.g. google-imagen" :disabled="saving" class="mono-input" maxlength="80" />
          <div class="form-hint">Lowercase letters, digits and hyphens. Public identifier used by the API.</div>
        </el-form-item>
      </div>

      <div class="form-grid form-grid--3">
        <el-form-item label="Vendor" :error="fieldError('vendor')" required>
          <el-input v-model="form.vendor" placeholder="e.g. Google" :disabled="saving" maxlength="80" />
        </el-form-item>
        <el-form-item label="Modality" :error="fieldError('modality')" required>
          <el-select v-model="form.modality" class="w-full" :disabled="saving">
            <el-option label="Image" value="image" />
            <el-option label="Video" value="video" />
          </el-select>
        </el-form-item>
        <el-form-item label="Display order" :error="fieldError('display_order')">
          <el-input-number
            v-model="form.display_order"
            class="w-full"
            :step="1"
            step-strictly
            controls-position="right"
            :disabled="saving"
          />
          <div class="form-hint">Lower numbers appear first.</div>
        </el-form-item>
      </div>

      <div class="form-grid">
        <el-form-item label="Status" :error="fieldError('status')" required>
          <el-select v-model="form.status" class="w-full" :disabled="saving">
            <el-option label="Active — listed publicly" value="active" />
            <el-option label="Archived — hidden from catalog" value="archived" />
          </el-select>
        </el-form-item>
        <el-form-item label="Description">
          <el-input v-model="form.description" placeholder="Short description shown in the model catalog" :disabled="saving" maxlength="300" />
        </el-form-item>
      </div>

      <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />
    </el-form>

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="saving" @click="visible = false">Cancel</el-button>
        <el-button type="primary" :loading="saving" @click="submit">
          {{ isEdit ? 'Save changes' : 'Create model' }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>
