import type { ModelVersion, ParamField } from '@/types'
import { IN_FLIGHT_STATUSES } from '@/types'

/** Format integer micro-USD as `$1,234.56`. Negative values become `-$1,234.56`. */
export function formatUsd(micros: number | null | undefined): string {
  const m = Number.isFinite(Number(micros)) ? Number(micros) : 0
  const neg = m < 0
  const abs = Math.abs(Math.round(m))
  const dollars = Math.floor(abs / 1_000_000)
  const cents = Math.round((abs % 1_000_000) / 10_000)
  // Handle rounding pushing cents to 100
  let d = dollars
  let c = cents
  if (c >= 100) {
    d += 1
    c -= 100
  }
  const dStr = d.toLocaleString('en-US')
  const cStr = String(c).padStart(2, '0')
  return `${neg ? '-' : ''}$${dStr}.${cStr}`
}

/** Convert micros to a plain USD number string for form inputs (e.g. 12345678 -> "12.34"). */
export function microsToUsdInput(micros: number | null | undefined, decimals = 2): string {
  const m = Number(micros) || 0
  return (m / 1_000_000).toFixed(decimals)
}

/** Parse a USD input string/number into integer micros. Returns null when invalid. */
export function usdToMicros(input: string | number | null | undefined): number | null {
  if (input === null || input === undefined) return null
  const s = String(input).trim().replace(/^\$/, '').replace(/,/g, '')
  if (s === '' || !/^-?\d*(\.\d*)?$/.test(s)) return null
  const v = Number(s)
  if (!Number.isFinite(v)) return null
  return Math.round(v * 1_000_000)
}

/**
 * Estimated price: base price + sum of price rules whose (param_key, String(params[param_key]))
 * matches exactly (docs/04 & docs/05).
 */
export function estimatePriceMicros(
  version: Pick<ModelVersion, 'base_price_micros' | 'price_rules'> | null | undefined,
  params: Record<string, unknown> | null | undefined,
): number {
  if (!version) return 0
  let total = Number(version.base_price_micros) || 0
  const rules = version.price_rules || []
  const p = params || {}
  for (const rule of rules) {
    if (Object.prototype.hasOwnProperty.call(p, rule.param_key) && String(p[rule.param_key]) === String(rule.param_value)) {
      total += Number(rule.price_micros) || 0
    }
  }
  return total
}

export function formatDate(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('en-US', {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function formatTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

export function formatBytes(bytes: number | null | undefined): string {
  const b = Number(bytes) || 0
  if (b < 1024) return `${b} B`
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`
  return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

export function formatDuration(startIso: string | null | undefined, endIso: string | null | undefined): string {
  if (!startIso || !endIso) return '—'
  const ms = new Date(endIso).getTime() - new Date(startIso).getTime()
  if (!Number.isFinite(ms) || ms < 0) return '—'
  if (ms < 1000) return `${ms} ms`
  const s = ms / 1000
  if (s < 60) return `${s.toFixed(1)} s`
  const m = Math.floor(s / 60)
  const rem = Math.round(s % 60)
  return `${m}m ${rem}s`
}

export function shortId(id: string | null | undefined, len = 8): string {
  if (!id) return '—'
  return id.length > len ? id.slice(0, len) : id
}

export interface StatusMeta {
  label: string
  type: 'success' | 'warning' | 'danger' | 'info' | 'primary'
  explanation: string
}

const STATUS_META: Record<string, StatusMeta> = {
  pending: {
    label: 'Pending',
    type: 'info',
    explanation: 'Task is waiting to enter the queue.',
  },
  queued: {
    label: 'Queued',
    type: 'info',
    explanation: 'Task is queued and will start as soon as a worker is free.',
  },
  running: {
    label: 'Running',
    type: 'warning',
    explanation: 'The model is generating your result.',
  },
  storing: {
    label: 'Storing',
    type: 'warning',
    explanation: 'Generation finished — the result is being saved to your assets.',
  },
  succeeded: {
    label: 'Succeeded',
    type: 'success',
    explanation: 'Generation completed successfully.',
  },
  failed: {
    label: 'Failed',
    type: 'danger',
    explanation: 'Generation failed. Any frozen credits for this task are refunded automatically.',
  },
  canceled: {
    label: 'Canceled',
    type: 'info',
    explanation: 'This task was canceled and its credits were refunded.',
  },
  verifying: {
    label: 'Verifying',
    type: 'warning',
    explanation: 'Result is being verified with the provider. Credits remain on hold until verification completes.',
  },
}

export function statusMeta(status: string | null | undefined): StatusMeta {
  return (
    STATUS_META[status || ''] || {
      label: status || 'Unknown',
      type: 'info',
      explanation: '',
    }
  )
}

export function isInFlight(status: string | null | undefined): boolean {
  return (IN_FLIGHT_STATUSES as string[]).includes(status || '')
}

export function isCancelable(status: string | null | undefined): boolean {
  return status === 'pending' || status === 'queued'
}

export function isTerminal(status: string | null | undefined): boolean {
  return status === 'succeeded' || status === 'failed' || status === 'canceled'
}

/** Field-level validation error map for a param schema + value object. Empty object means valid. */
export function validateParams(schema: ParamField[] | null | undefined, values: Record<string, unknown>): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const f of schema || []) {
    const v = values[f.key]
    const empty = v === undefined || v === null || v === ''
    if (f.required && (empty || (f.type === 'text' && typeof v === 'string' && v.trim() === ''))) {
      errors[f.key] = `${f.label || f.key} is required`
      continue
    }
    if (empty) continue
    if (f.type === 'number') {
      const n = Number(v)
      if (!Number.isFinite(n)) {
        errors[f.key] = `${f.label || f.key} must be a number`
      } else if (f.min !== undefined && f.min !== null && n < f.min) {
        errors[f.key] = `${f.label || f.key} must be at least ${f.min}`
      } else if (f.max !== undefined && f.max !== null && n > f.max) {
        errors[f.key] = `${f.label || f.key} must be at most ${f.max}`
      }
    }
    if (f.type === 'select' && Array.isArray(f.options) && f.options.length > 0 && !f.options.includes(String(v))) {
      errors[f.key] = `${f.label || f.key} has an unsupported value`
    }
  }
  return errors
}

/** Build the default values object for a param schema. */
export function defaultParams(schema: ParamField[] | null | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const f of schema || []) {
    if (f.default !== undefined && f.default !== null) {
      out[f.key] = f.type === 'number' ? Number(f.default) : f.default
    } else if (f.type === 'boolean') {
      out[f.key] = false
    } else if (f.type === 'number') {
      out[f.key] = f.min !== undefined && f.min !== null ? f.min : 0
    } else if (f.type === 'select' && f.options && f.options.length > 0) {
      out[f.key] = f.options[0]
    } else {
      out[f.key] = ''
    }
  }
  return out
}
