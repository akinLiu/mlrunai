<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Link } from '@element-plus/icons-vue'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import type { Binding, Channel, ModelItem, ModelVersion } from '@/types'
import { protocolLabel } from '@/utils/format'
import InlineError from '@/components/InlineError.vue'

const props = defineProps<{
  modelValue: boolean
  model: ModelItem | null
  version: ModelVersion | null
  binding: Binding | null
  channels: Channel[]
  channelsLoading: boolean
  channelsError: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
  reloadChannels: []
}>()

const form = reactive({
  channel_id: '',
  upstream_model_id: '',
  priority: 0,
  weight: 100,
  enabled: true,
})
const saving = ref(false)
const touched = ref(false)
const formError = ref<{ code?: string; message: string } | null>(null)

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
const isEdit = computed(() => !!props.binding)

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const b = props.binding
    touched.value = false
    formError.value = null
    if (b) {
      form.channel_id = b.channel_id
      form.upstream_model_id = b.upstream_model_id
      form.weight = b.weight
      form.priority = Number(b.priority ?? 0)
      form.enabled = !!b.enabled
    } else {
      form.channel_id = ''
      form.upstream_model_id = ''
      form.weight = 100
      form.priority = 0
      form.enabled = true
    }
  },
)

const selectedChannel = computed<Channel | null>(
  () => props.channels.find((c) => c.id === form.channel_id) ?? null,
)

function channelLabel(channel: Channel): string {
  const parts = [`${channel.name} — ${channel.supplier_name}`, protocolLabel(channel.supplier_protocol)]
  if (!channel.enabled) parts.push('channel disabled')
  return parts.join(' · ')
}

const channelWarning = computed(() => {
  const messages: string[] = []
  if (isEdit.value && props.binding) {
    if (!props.binding.channel_enabled) messages.push('This channel is currently disabled.')
    if (props.binding.supplier_status !== 'active') {
      messages.push(`The supplier is currently ${props.binding.supplier_status || 'not active'}.`)
    }
  } else if (selectedChannel.value) {
    if (!selectedChannel.value.enabled) messages.push(`Channel "${selectedChannel.value.name}" is disabled.`)
  }
  if (messages.length > 0) {
    messages.push('Bindings only route traffic when the binding, channel and supplier are all enabled.')
  }
  return messages.join(' ')
})

const editChannelText = computed(() => {
  const b = props.binding
  if (!b) return ''
  return `${b.channel_name || 'Channel'} — ${b.supplier_name || 'Supplier'} (${protocolLabel(b.supplier_protocol)})`
})

const errors = computed<Record<string, string>>(() => {
  const e: Record<string, string> = {}
  if (!isEdit.value) {
    if (!form.channel_id) e.channel_id = 'Select a channel.'
    else if (props.channels.length > 0 && !props.channels.some((c) => c.id === form.channel_id)) {
      e.channel_id = 'Select a channel from the list.'
    }
  }
  if (!form.upstream_model_id.trim()) e.upstream_model_id = 'Upstream model ID is required.'
  if (!Number.isInteger(Number(form.priority))) e.priority = 'Priority must be a whole number.'
  if (!Number.isInteger(form.weight) || form.weight < 1 || form.weight > 10000) {
    e.weight = 'Enter a whole number from 1 to 10,000.'
  }
  return e
})

function fieldError(key: string): string {
  return touched.value ? (errors.value[key] ?? '') : ''
}

const canSubmit = computed(() => {
  if (isEdit.value) return true
  return props.channels.length > 0
})

async function submit(): Promise<void> {
  touched.value = true
  formError.value = null
  if (Object.keys(errors.value).length > 0) {
    formError.value = { message: 'Please fix the highlighted fields before saving.' }
    return
  }
  const version = props.version
  if (!version) return
  saving.value = true
  try {
    const upstream = form.upstream_model_id.trim()
    const priority = Number(form.priority)
    if (props.binding) {
      await adminApi.updateBinding(props.binding.id, {
        upstream_model_id: upstream,
        priority,
        weight: form.weight,
        enabled: form.enabled,
      })
      ElMessage.success('Binding updated.')
    } else {
      await adminApi.createBinding(version.id, {
        channel_id: form.channel_id,
        upstream_model_id: upstream,
        priority,
        weight: form.weight,
        enabled: form.enabled,
      })
      const channelName = selectedChannel.value?.name ?? 'channel'
      ElMessage.success(`Binding to "${channelName}" added on v${version.version}.`)
    }
    emit('saved')
    visible.value = false
  } catch (e) {
    formError.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not save the binding.'),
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
        <div class="dialog-title__icon"><el-icon><Link /></el-icon></div>
        <div>
          <div class="dialog-title__text">{{ isEdit ? 'Edit binding' : 'Add binding' }}</div>
          <div class="dialog-title__sub">
            {{
              model && version
                ? `${model.name} · v${version.version} (${version.label || version.version})`
                : 'Map this model version to a channel and an upstream model ID.'
            }}
          </div>
        </div>
      </div>
    </template>

    <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
      <el-form-item label="Channel" :error="fieldError('channel_id')" :required="!isEdit">
        <template v-if="isEdit">
          <el-input :model-value="editChannelText" disabled />
          <div class="form-hint">The channel is fixed for an existing binding. Delete and re-create the binding to move it.</div>
        </template>
        <template v-else>
          <el-select
            v-model="form.channel_id"
            class="w-full"
            placeholder="Select a channel"
            filterable
            :loading="channelsLoading"
            :disabled="saving || channelsLoading"
          >
            <el-option v-for="c in channels" :key="c.id" :label="channelLabel(c)" :value="c.id">
              <div class="channel-option">
                <span class="channel-option__name">{{ c.name }}</span>
                <span class="channel-option__meta">{{ c.supplier_name }} · {{ protocolLabel(c.supplier_protocol) }} · priority {{ c.priority }}</span>
              </div>
            </el-option>
          </el-select>
          <div v-if="channelsError" class="channel-state channel-state--error">
            <span>{{ channelsError }}</span>
            <el-button link type="primary" size="small" :disabled="channelsLoading" @click="emit('reloadChannels')">Retry</el-button>
          </div>
          <div v-else-if="!channelsLoading && channels.length === 0" class="channel-state channel-state--warn">
            <span>No channels available. Create a supplier and a channel first.</span>
            <RouterLink to="/channels" class="inline-link" @click="visible = false">Go to Channels</RouterLink>
          </div>
          <div v-else class="form-hint">Channels are grouped under suppliers; disabled channels are marked in the list.</div>
        </template>
      </el-form-item>

      <div v-if="channelWarning" class="binding-warning" role="note">
        <el-icon><WarningFilled /></el-icon>
        <span>{{ channelWarning }}</span>
      </div>

      <el-form-item label="Upstream model ID" :error="fieldError('upstream_model_id')" required>
        <el-input
          v-model="form.upstream_model_id"
          placeholder="e.g. imagen-4"
          :disabled="saving"
          class="mono-input"
          maxlength="160"
        />
        <div class="form-hint">
          Exact model identifier sent to the upstream provider (body <code>model</code> field, or URL path for google_gemini).
        </div>
      </el-form-item>

      <div class="form-grid">
        <el-form-item label="Priority" :error="fieldError('priority')">
          <el-input-number
            v-model="form.priority"
            class="w-full"
            :step="1"
            step-strictly
            controls-position="right"
            :disabled="saving"
          />
          <div class="form-hint">Highest binding priority wins, then highest channel priority.</div>
        </el-form-item>
        <el-form-item label="Traffic weight" :error="fieldError('weight')" required>
          <el-input-number v-model="form.weight" class="w-full" :min="1" :max="10000"
            :step="1" step-strictly controls-position="right" :disabled="saving" />
          <div class="form-hint">At equal priorities, weights of 7 and 3 split new tasks approximately 70% and 30%.</div>
        </el-form-item>
        <el-form-item label="Enabled">
          <div class="switch-row">
            <el-switch v-model="form.enabled" :disabled="saving" />
            <span class="switch-row__text">{{ form.enabled ? 'Enabled — eligible for routing' : 'Disabled — excluded from routing' }}</span>
          </div>
          <div class="form-hint">Turning this off keeps the binding but removes it from routing.</div>
        </el-form-item>
      </div>

      <InlineError v-if="formError" :message="formError.message" :code="formError.code" class="dialog-error" />
    </el-form>

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="saving" @click="visible = false">Cancel</el-button>
        <el-button type="primary" :loading="saving" :disabled="!canSubmit" @click="submit">
          {{ isEdit ? 'Save binding' : 'Add binding' }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>
