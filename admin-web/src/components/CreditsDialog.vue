<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import * as adminApi from '@/api/admin'
import { errorMessage, isApiError } from '@/api/http'
import { formatMicrosExact, formatUsd, parseUsdToMicros } from '@/utils/money'
import { newIdempotencyKey } from '@/utils/validation'
import type { Wallet } from '@/types'
import InlineError from './InlineError.vue'

type CreditKind = 'grant' | 'adjust'

const props = defineProps<{
  modelValue: boolean
  userId: string
  userEmail: string
  availableMicros?: number | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  updated: [wallet: Wallet | null]
}>()

const form = reactive({ amount: '', kind: 'grant' as CreditKind, note: '' })
const idempotencyKey = ref('')
const submitting = ref(false)
const amountTouched = ref(false)
const noteTouched = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.amount = ''
    form.kind = 'grant'
    form.note = ''
    amountTouched.value = false
    noteTouched.value = false
    error.value = null
    // One key per dialog open: retries reuse it so the credit can never be applied twice.
    idempotencyKey.value = newIdempotencyKey()
  },
)

const parsed = computed(() =>
  parseUsdToMicros(form.amount, { allowNegative: form.kind === 'adjust', allowZero: false }),
)
const parsedMicros = computed<number | null>(() => (parsed.value.ok ? parsed.value.micros : null))
const microsText = computed(() =>
  parsedMicros.value === null ? '' : `${parsedMicros.value.toLocaleString('en-US')} micros`,
)
const amountIsEmpty = computed(() => form.amount.trim() === '')
const amountMetaError = computed(() => (!amountIsEmpty.value && !parsed.value.ok ? parsed.value.error : ''))
const amountError = computed(() => {
  if (!amountTouched.value) return ''
  if (amountIsEmpty.value) return 'Amount is required.'
  return parsed.value.ok ? '' : parsed.value.error
})
const noteError = computed(() => {
  if (!noteTouched.value) return ''
  return form.note.trim() ? '' : 'A note is required.'
})

const hasAvailable = computed(
  () => typeof props.availableMicros === 'number' && Number.isFinite(props.availableMicros),
)

const projected = computed<number | null>(() => {
  if (parsedMicros.value === null || !hasAvailable.value) return null
  const available = props.availableMicros as number
  if (form.kind === 'adjust' && available + parsedMicros.value < 0) return null
  return available + parsedMicros.value
})
const wouldGoNegative = computed(
  () => form.kind === 'adjust' && parsedMicros.value !== null && hasAvailable.value && projected.value === null,
)
const availableText = computed(() => (hasAvailable.value ? formatUsd(props.availableMicros) : '—'))
const projectedText = computed(() => (projected.value === null ? '' : formatUsd(projected.value)))

const submitLabel = computed(() => {
  if (form.kind === 'grant') return 'Grant credits'
  return parsedMicros.value !== null && parsedMicros.value < 0 ? 'Deduct credits' : 'Add credits'
})

async function submit(): Promise<void> {
  amountTouched.value = true
  noteTouched.value = true
  error.value = null
  if (amountIsEmpty.value) {
    error.value = { message: 'Enter an amount in USD.' }
    return
  }
  if (!parsed.value.ok) {
    error.value = { message: parsed.value.error }
    return
  }
  const note = form.note.trim()
  if (!note) {
    error.value = { message: 'A note is required for the audit trail.' }
    return
  }
  if (wouldGoNegative.value) {
    error.value = {
      message: 'This adjustment would make the available balance negative. Reduce the deduction first.',
    }
    return
  }
  const amountMicros = parsed.value.micros
  submitting.value = true
  try {
    const result = await adminApi.adjustUserCredits(props.userId, {
      amount_micros: amountMicros,
      kind: form.kind,
      note,
      idempotency_key: idempotencyKey.value,
    })
    const wallet = result && result.wallet ? result.wallet : null
    if (wallet) {
      ElMessage.success(`Credits updated — new available balance ${formatUsd(wallet.available_micros)}`)
    } else {
      ElMessage.success('Credits updated.')
    }
    emit('updated', wallet)
    visible.value = false
  } catch (e) {
    error.value = {
      code: isApiError(e) ? e.code : undefined,
      message: errorMessage(e, 'Could not adjust credits.'),
    }
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    width="580px"
    align-center
    :close-on-click-modal="false"
    :close-on-press-escape="!submitting"
    :show-close="!submitting"
    append-to-body
    class="app-dialog credits-dialog"
  >
    <template #header>
      <div class="dialog-title">
        <div class="dialog-title__icon"><el-icon><Coin /></el-icon></div>
        <div>
          <div class="dialog-title__text">Adjust credits</div>
          <div class="dialog-title__sub">
            Manually grant or correct this user's USD balance. Every change is written to the ledger and audit log.
          </div>
        </div>
      </div>
    </template>

    <div class="dialog-context">
      <div class="dialog-context__row">
        <span class="dialog-context__label">User</span>
        <span class="dialog-context__value mono">{{ userEmail }}</span>
      </div>
      <div class="dialog-context__row">
        <span class="dialog-context__label">Available balance</span>
        <span class="dialog-context__value mono strong">{{ availableText }}</span>
      </div>
    </div>

    <el-form label-position="top" class="dialog-form" @submit.prevent="submit">
      <el-form-item label="Operation">
        <el-radio-group v-model="form.kind" :disabled="submitting">
          <el-radio-button value="grant">Grant</el-radio-button>
          <el-radio-button value="adjust">Adjust (+ / −)</el-radio-button>
        </el-radio-group>
        <div class="form-hint">
          {{
            form.kind === 'grant'
              ? 'Grant adds credits to the available balance. The amount must be positive.'
              : 'Adjust corrects the balance. Use a negative amount to deduct — the available balance may not go below $0.00.'
          }}
        </div>
      </el-form-item>

      <el-form-item label="Amount (USD)" :error="amountError">
        <el-input
          v-model="form.amount"
          placeholder="e.g. 25.00"
          inputmode="decimal"
          :disabled="submitting"
          class="amount-input"
          @blur="amountTouched = true"
        >
          <template #prefix><span class="input-prefix">$</span></template>
        </el-input>
        <div class="amount-meta">
          <span v-if="amountIsEmpty" class="muted">
            Enter dollars; converted to integer micros (1 USD = 1,000,000 micros).
          </span>
          <span v-else-if="parsedMicros !== null" class="mono">
            = {{ microsText }} <span class="muted">({{ formatMicrosExact(parsedMicros) }})</span>
          </span>
          <span v-else class="amount-meta__error">{{ amountMetaError }}</span>
        </div>
        <div v-if="projected !== null" class="amount-preview">
          <el-icon><TrendCharts /></el-icon>
          <span>New available balance: <strong class="mono">{{ projectedText }}</strong></span>
        </div>
        <div v-else-if="wouldGoNegative" class="amount-warning">
          <el-icon><Warning /></el-icon>
          <span>This deduction exceeds the available balance of {{ availableText }}.</span>
        </div>
      </el-form-item>

      <el-form-item label="Note (required)" :error="noteError">
        <el-input
          v-model="form.note"
          type="textarea"
          :rows="2"
          maxlength="500"
          show-word-limit
          placeholder="Reason for this adjustment — stored on the ledger entry and in the audit log"
          :disabled="submitting"
          @blur="noteTouched = true"
        />
      </el-form-item>

      <div class="idem-row">
        <div class="idem-row__label">Idempotency key</div>
        <code class="idem-row__value">{{ idempotencyKey }}</code>
        <div class="form-hint">
          Generated once when this dialog opens; retries reuse the same key so the credit is never applied twice.
        </div>
      </div>

      <InlineError v-if="error" :message="error.message" :code="error.code" class="dialog-error" />
    </el-form>

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="submitting" @click="visible = false">Cancel</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">{{ submitLabel }}</el-button>
      </div>
    </template>
  </el-dialog>
</template>
