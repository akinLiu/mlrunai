// Pure validation helpers shared by admin dialogs. Everything here is unit-tested.
import type { ParamField } from '@/types'
import { parseUsdToMicros } from './money'

/** `code` and `slug` must match ^[a-z0-9][a-z0-9-]*$ (docs/04 section 7). */
// Contract pattern is `^[a-z0-9][a-z0-9-]*$`; we additionally reject a trailing hyphen in the UI.
export const SLUG_PATTERN = /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/

export function isValidCode(value: string): boolean {
  return SLUG_PATTERN.test(value)
}

export function isValidSlug(value: string): boolean {
  return SLUG_PATTERN.test(value)
}

export function isValidBaseUrl(value: string): boolean {
  try {
    const url = new URL(value.trim())
    return url.protocol === 'http:' || url.protocol === 'https:'
  } catch {
    return false
  }
}

export function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export type JsonResult<T> = { ok: true; value: T } | { ok: false; error: string }

export function parseJson(text: string, label = 'JSON'): JsonResult<unknown> {
  const trimmed = text.trim()
  if (!trimmed) return { ok: false, error: `${label} is required.` }
  try {
    return { ok: true, value: JSON.parse(trimmed) }
  } catch (e) {
    return { ok: false, error: `${label} is not valid JSON: ${(e as Error).message}` }
  }
}

/** Parse a JSON object textarea. Empty text counts as `{}` when `allowEmpty` is set. */
export function parseJsonObject(
  text: string,
  label = 'JSON',
  options: { allowEmpty?: boolean } = {},
): JsonResult<Record<string, unknown>> {
  if (options.allowEmpty && !text.trim()) return { ok: true, value: {} }
  const parsed = parseJson(text, label)
  if (!parsed.ok) return parsed
  if (!isPlainObject(parsed.value)) {
    return { ok: false, error: `${label} must be a JSON object, e.g. {"submit_path":"/v1/videos/generations"}.` }
  }
  return { ok: true, value: parsed.value }
}

export function validateJsonObjectText(text: string, label = 'JSON', allowEmpty = true): string | null {
  const res = parseJsonObject(text, label, { allowEmpty })
  return res.ok ? null : res.error
}

export const PARAM_TYPES = ['select', 'number', 'boolean', 'text'] as const

/**
 * Validate the `param_schema` value per docs/04:
 * array of `{key,label,type∈select|number|boolean|text,required?,default?,options?,min?,max?}`,
 * unique keys, select must have non-empty options. Returns an error string or null when valid.
 */
export function validateParamSchemaValue(value: unknown): string | null {
  if (!Array.isArray(value)) {
    return 'Parameter schema must be a JSON array, e.g. [{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024"]}].'
  }
  const seen = new Set<string>()
  for (let i = 0; i < value.length; i++) {
    const item = value[i]
    const at = `Item ${i + 1}`
    if (!isPlainObject(item)) return `${at}: must be a JSON object.`

    const key = item.key
    if (typeof key !== 'string' || !key.trim()) return `${at}: "key" is required and must be a non-empty string.`
    if (seen.has(key)) return `${at}: duplicate key "${key}".`
    seen.add(key)

    if (typeof item.label !== 'string' || !item.label.trim()) return `${at} (${key}): "label" is required.`

    const type = item.type
    if (typeof type !== 'string' || !(PARAM_TYPES as readonly string[]).includes(type)) {
      return `${at} (${key}): "type" must be one of select, number, boolean, text.`
    }

    if (item.required !== undefined && typeof item.required !== 'boolean') {
      return `${at} (${key}): "required" must be a boolean.`
    }

    if (item.options !== undefined) {
      if (!Array.isArray(item.options)) return `${at} (${key}): "options" must be an array of strings.`
      if (!item.options.every((o) => typeof o === 'string')) {
        return `${at} (${key}): "options" must contain only strings.`
      }
      if (item.options.some((o) => (o as string).trim() === '')) {
        return `${at} (${key}): "options" must not contain empty values.`
      }
    }
    if (type === 'select' && (!Array.isArray(item.options) || item.options.length === 0)) {
      return `${at} (${key}): select fields require a non-empty "options" array.`
    }

    for (const bound of ['min', 'max'] as const) {
      if (item[bound] !== undefined && (typeof item[bound] !== 'number' || !Number.isFinite(item[bound] as number))) {
        return `${at} (${key}): "${bound}" must be a number.`
      }
    }
    if (typeof item.min === 'number' && typeof item.max === 'number' && item.min > item.max) {
      return `${at} (${key}): "min" cannot be greater than "max".`
    }

    if (item.default !== undefined) {
      const d = item.default
      const primitive = typeof d === 'string' || typeof d === 'boolean' || (typeof d === 'number' && Number.isFinite(d))
      if (!primitive) return `${at} (${key}): "default" must be a string, number or boolean.`
      if (type === 'boolean' && typeof d !== 'boolean') {
        return `${at} (${key}): "default" must be true or false for boolean fields.`
      }
      if (
        type === 'number' &&
        typeof d !== 'number' &&
        !(typeof d === 'string' && d.trim() !== '' && Number.isFinite(Number(d)))
      ) {
        return `${at} (${key}): "default" must be a number for number fields.`
      }
      if (
        type === 'select' &&
        Array.isArray(item.options) &&
        !item.options.map((o) => String(o)).includes(String(d))
      ) {
        return `${at} (${key}): "default" must match one of the options.`
      }
    }
  }
  return null
}

export function parseParamSchema(text: string): JsonResult<ParamField[]> {
  const parsed = parseJson(text, 'Parameter schema')
  if (!parsed.ok) return parsed
  const error = validateParamSchemaValue(parsed.value)
  if (error) return { ok: false, error }
  return { ok: true, value: parsed.value as ParamField[] }
}

export function validateParamSchemaText(text: string): string | null {
  const res = parseParamSchema(text)
  return res.ok ? null : res.error
}

export function validateCapabilitiesText(text: string): string | null {
  return validateJsonObjectText(text, 'Capabilities', true)
}

export function validateExtraConfigText(text: string): string | null {
  return validateJsonObjectText(text, 'Extra config', true)
}

export interface PriceRuleDraft {
  param_key: string
  param_value: string
  price_usd: string
}

export interface PriceRulePayload {
  param_key: string
  param_value: string
  price_micros: number
}

/** Validate editable price-rule rows and convert USD inputs into integer micros. */
export function validatePriceRuleDrafts(
  rows: PriceRuleDraft[],
): { ok: true; rules: PriceRulePayload[] } | { ok: false; error: string } {
  const rules: PriceRulePayload[] = []
  const seen = new Set<string>()
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i]
    const at = `Rule ${i + 1}`
    const key = row.param_key.trim()
    const value = row.param_value.trim()
    if (!key) return { ok: false, error: `${at}: parameter key is required.` }
    if (!value) return { ok: false, error: `${at}: parameter value is required.` }
    const dedupeKey = `${key}\u0000${value}`
    if (seen.has(dedupeKey)) return { ok: false, error: `${at}: duplicate rule for ${key} = ${value}.` }
    seen.add(dedupeKey)
    const price = parseUsdToMicros(row.price_usd, { allowNegative: false, allowZero: true })
    if (!price.ok) return { ok: false, error: `${at}: ${price.error}` }
    rules.push({ param_key: key, param_value: value, price_micros: price.micros })
  }
  return { ok: true, rules }
}

export const IDEMPOTENCY_KEY_PATTERN =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i

/** Generate a UUID v4 idempotency key (uses crypto.randomUUID when available). */
export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  const bytes = new Uint8Array(16)
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256)
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

export function isUuidLike(value: string): boolean {
  return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value.trim())
}
