// USD <-> micro-USD helpers. All API amounts are integer micro-USD (1 USD = 1,000,000 micros).

export const MICROS_PER_USD = 1_000_000

function toFiniteNumber(value: unknown): number | null {
  if (value === null || value === undefined || value === '') return null
  const n = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(n) ? n : null
}

/**
 * Format integer micro-USD for display: `$1,234.56` (cents rounded half-up, sign before `$`).
 * Returns an em dash for missing / non-numeric values.
 */
export function formatUsd(micros: number | string | null | undefined): string {
  const n = toFiniteNumber(micros)
  if (n === null) return '—'
  const rounded = Math.round(n)
  const negative = rounded < 0
  const abs = Math.abs(rounded)
  // Convert to integer cents with half-up rounding using integer math only.
  let cents = Math.floor(abs / 10_000)
  if (abs % 10_000 >= 5_000) cents += 1
  const whole = Math.floor(cents / 100)
  const frac = cents % 100
  return `${negative ? '-' : ''}$${whole.toLocaleString('en-US')}.${String(frac).padStart(2, '0')}`
}

/**
 * Signed USD formatting for ledger deltas and similar: `+$1.00`, `-$0.25`, `$0.00` for zero.
 */
export function formatSignedUsd(micros: number | string | null | undefined): string {
  const n = toFiniteNumber(micros)
  if (n === null) return '—'
  const rounded = Math.round(n)
  if (rounded === 0) return '$0.00'
  if (rounded < 0) {
    // Never render "-$0.00" for negative values that round to zero cents.
    const abs = formatUsd(Math.abs(rounded))
    return abs === '$0.00' ? '$0.00' : `-${abs}`
  }
  return `+${formatUsd(rounded)}`
}

export interface UsdParseOptions {
  /** Allow negative amounts (default false). */
  allowNegative?: boolean
  /** Allow zero (default true). */
  allowZero?: boolean
}

export type UsdParseResult = { ok: true; micros: number } | { ok: false; error: string }

/**
 * Parse a USD input (string or number) into integer micro-USD, rounding half-up to 6 decimals.
 * Accepts optional `$` prefix and thousands separators in strings.
 */
export function parseUsdToMicros(
  input: string | number | null | undefined,
  options: UsdParseOptions = {},
): UsdParseResult {
  const { allowNegative = false, allowZero = true } = options

  if (input === null || input === undefined) return { ok: false, error: 'Amount is required.' }

  let raw: string
  if (typeof input === 'number') {
    if (!Number.isFinite(input)) return { ok: false, error: 'Enter a valid USD amount (e.g. 12.50).' }
    raw = input.toString()
  } else {
    raw = input.trim().replace(/\$/g, '').replace(/,/g, '').trim()
  }

  if (raw === '') return { ok: false, error: 'Amount is required.' }
  if (!/^[+-]?(\d+(\.\d*)?|\.\d+)$/.test(raw)) {
    return { ok: false, error: 'Enter a valid USD amount (e.g. 12.50).' }
  }

  const negative = raw.startsWith('-')
  raw = raw.replace(/^[+-]/, '')

  const [wholePart, fracPart = ''] = raw.split('.')
  const wholeNum = Number(wholePart || '0')
  if (!Number.isSafeInteger(wholeNum) || wholeNum > 9_000_000_000) {
    return { ok: false, error: 'Amount is too large.' }
  }

  // Pad the fractional part to 7 digits: first 6 become micros, the 7th decides rounding.
  const fracPadded = (fracPart + '0000000').slice(0, 7)
  let micros = wholeNum * MICROS_PER_USD + Number(fracPadded.slice(0, 6))
  if (Number(fracPadded[6]) >= 5) micros += 1

  if (micros === 0 && !allowZero) return { ok: false, error: 'Amount must not be zero.' }

  if (negative && micros !== 0) {
    if (!allowNegative) return { ok: false, error: 'Amount cannot be negative.' }
    micros = -micros
  }

  return { ok: true, micros }
}

/**
 * Convert a USD input to integer micros, throwing on invalid input.
 * See {@link parseUsdToMicros} for the non-throwing variant.
 */
export function usdToMicros(input: string | number, options: UsdParseOptions = {}): number {
  const result = parseUsdToMicros(input, options)
  if (!result.ok) throw new Error(result.error)
  return result.micros
}

/** True when the value is a safe integer suitable for sending as a `*_micros` field. */
export function isMicrosInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value)
}

/**
 * Render integer micros as a plain editable USD string without trailing zeros (up to 6 decimals):
 * 40000 -> "0.04", 1250000 -> "1.25", -500000 -> "-0.5", 1 -> "0.000001".
 */
export function formatMicrosInput(micros: number | string | null | undefined): string {
  const n = toFiniteNumber(micros)
  if (n === null) return ''
  const rounded = Math.round(n)
  const negative = rounded < 0
  const abs = Math.abs(rounded)
  const whole = Math.floor(abs / MICROS_PER_USD)
  const frac = String(abs % MICROS_PER_USD)
    .padStart(6, '0')
    .replace(/0+$/, '')
  return `${negative ? '-' : ''}${whole}${frac ? `.${frac}` : ''}`
}

/** Format a micros value as a fixed 6-decimal USD string (useful for hints and debugging). */
export function formatMicrosExact(micros: number | string | null | undefined): string {
  const n = toFiniteNumber(micros)
  if (n === null) return '—'
  const rounded = Math.round(n)
  const negative = rounded < 0
  const abs = Math.abs(rounded)
  const whole = Math.floor(abs / MICROS_PER_USD)
  const frac = String(abs % MICROS_PER_USD).padStart(6, '0')
  return `${negative ? '-' : ''}$${whole.toLocaleString('en-US')}.${frac}`
}
