import { describe, expect, it } from 'vitest'
import {
  defaultParams,
  estimatePriceMicros,
  formatBytes,
  formatUsd,
  isCancelable,
  isInFlight,
  isTerminal,
  microsToUsdInput,
  statusMeta,
  usdToMicros,
  validateParams,
} from '../src/utils/money'
import type { ModelVersion, ParamField } from '../src/types'

describe('formatUsd', () => {
  it('formats whole dollar amounts with 2 decimals', () => {
    expect(formatUsd(1_000_000)).toBe('$1.00')
    expect(formatUsd(0)).toBe('$0.00')
    expect(formatUsd(12_000_000)).toBe('$12.00')
  })

  it('adds thousands separators', () => {
    expect(formatUsd(1_234_560_000)).toBe('$1,234.56')
    expect(formatUsd(1_000_000_000_000)).toBe('$1,000,000.00')
  })

  it('formats fractional cents', () => {
    expect(formatUsd(12_345)).toBe('$0.01')
    expect(formatUsd(40_000)).toBe('$0.04')
    expect(formatUsd(2_500_000)).toBe('$2.50')
    expect(formatUsd(9_945_000)).toBe('$9.95')
  })

  it('rounds to the nearest cent and carries over', () => {
    expect(formatUsd(1_999_999)).toBe('$2.00')
    expect(formatUsd(999_999)).toBe('$1.00')
    expect(formatUsd(1_005_000)).toBe('$1.01')
    expect(formatUsd(14_995)).toBe('$0.01')
  })

  it('supports negative values', () => {
    expect(formatUsd(-40_000)).toBe('-$0.04')
    expect(formatUsd(-1_234_560_000)).toBe('-$1,234.56')
    expect(formatUsd(-1_000_000)).toBe('-$1.00')
  })

  it('handles null, undefined and non-finite input gracefully', () => {
    expect(formatUsd(null)).toBe('$0.00')
    expect(formatUsd(undefined)).toBe('$0.00')
    expect(formatUsd(Number.NaN)).toBe('$0.00')
  })
})

describe('microsToUsdInput', () => {
  it('converts micros to an input-friendly decimal string', () => {
    expect(microsToUsdInput(12_345_678)).toBe('12.35')
    expect(microsToUsdInput(5_000_000)).toBe('5.00')
    expect(microsToUsdInput(0)).toBe('0.00')
  })

  it('supports custom decimals and nullish input', () => {
    expect(microsToUsdInput(1_234_567, 4)).toBe('1.2346')
    expect(microsToUsdInput(null)).toBe('0.00')
    expect(microsToUsdInput(undefined)).toBe('0.00')
  })
})

describe('usdToMicros', () => {
  it('parses plain numbers and strings', () => {
    expect(usdToMicros('12.34')).toBe(12_340_000)
    expect(usdToMicros('1')).toBe(1_000_000)
    expect(usdToMicros('0.01')).toBe(10_000)
    expect(usdToMicros(2.5)).toBe(2_500_000)
    expect(usdToMicros(0)).toBe(0)
  })

  it('accepts currency symbols, commas and whitespace', () => {
    expect(usdToMicros(' $1,234.56 ')).toBe(1_234_560_000)
    expect(usdToMicros('1,000')).toBe(1_000_000_000)
  })

  it('rounds to the nearest micro', () => {
    expect(usdToMicros('0.0000004')).toBe(0)
    expect(usdToMicros('0.0000006')).toBe(1)
    expect(usdToMicros('0.1')).toBe(100_000)
  })

  it('returns null for invalid input', () => {
    expect(usdToMicros('')).toBeNull()
    expect(usdToMicros('   ')).toBeNull()
    expect(usdToMicros('abc')).toBeNull()
    expect(usdToMicros('12.3.4')).toBeNull()
    expect(usdToMicros('$')).toBeNull()
    expect(usdToMicros(null)).toBeNull()
    expect(usdToMicros(undefined)).toBeNull()
    expect(usdToMicros(Number.NaN)).toBeNull()
  })
})

describe('estimatePriceMicros', () => {
  const version: Pick<ModelVersion, 'base_price_micros' | 'price_rules'> = {
    base_price_micros: 40_000,
    price_rules: [
      { param_key: 'count', param_value: '2', price_micros: 40_000 },
      { param_key: 'quality', param_value: 'hd', price_micros: 20_000 },
      { param_key: 'duration', param_value: '5', price_micros: 150_000 },
      { param_key: 'duration', param_value: '10', price_micros: 300_000 },
      { param_key: 'loop', param_value: 'true', price_micros: 5_000 },
    ],
  }

  it('returns base price when there are no params or rules', () => {
    expect(estimatePriceMicros(version, {})).toBe(40_000)
    expect(estimatePriceMicros(version, null)).toBe(40_000)
    expect(estimatePriceMicros({ base_price_micros: 10_000, price_rules: null }, { a: 1 })).toBe(10_000)
  })

  it('adds every matched rule', () => {
    expect(estimatePriceMicros(version, { count: 2 })).toBe(80_000)
    expect(estimatePriceMicros(version, { quality: 'hd' })).toBe(60_000)
    expect(estimatePriceMicros(version, { count: '2', quality: 'hd' })).toBe(100_000)
    expect(estimatePriceMicros(version, { duration: 10 })).toBe(340_000)
  })

  it('matches with String() coercion on both sides', () => {
    // number 2 matches "2", string "true" matches boolean true, number 5 matches "5"
    expect(estimatePriceMicros(version, { count: 2, loop: true })).toBe(85_000)
    expect(estimatePriceMicros(version, { duration: '5' })).toBe(190_000)
    expect(estimatePriceMicros(version, { duration: 5 })).toBe(190_000)
    // param_value defined as a number in JSON also matches a numeric param
    const numericRule = {
      base_price_micros: 100,
      price_rules: [{ param_key: 'steps', param_value: 50 as unknown as string, price_micros: 25 }],
    }
    expect(estimatePriceMicros(numericRule, { steps: 50 })).toBe(125)
  })

  it('ignores unmatched, missing and non-matching params', () => {
    expect(estimatePriceMicros(version, { count: 3 })).toBe(40_000)
    expect(estimatePriceMicros(version, { quality: 'HD' })).toBe(40_000)
    expect(estimatePriceMicros(version, { duration: 1 })).toBe(40_000)
    expect(estimatePriceMicros(version, { unknown: 'hd' })).toBe(40_000)
    expect(estimatePriceMicros(version, { quality: '' })).toBe(40_000)
  })

  it('does not match inherited prototype properties', () => {
    const proto = { count: '2' }
    const params = Object.create(proto) as Record<string, unknown>
    expect(estimatePriceMicros(version, params)).toBe(40_000)
  })

  it('returns 0 for a missing version', () => {
    expect(estimatePriceMicros(null, { count: 2 })).toBe(0)
    expect(estimatePriceMicros(undefined, {})).toBe(0)
  })
})

describe('defaultParams', () => {
  const schema: ParamField[] = [
    { key: 'size', label: 'Size', type: 'select', default: '1024x1024', options: ['1024x1024', '1536x1024'] },
    { key: 'count', label: 'Count', type: 'number', default: 1, min: 1, max: 4 },
    { key: 'hd', label: 'HD', type: 'boolean', default: false },
    { key: 'seed', label: 'Seed', type: 'number', min: 10 },
    { key: 'style', label: 'Style', type: 'select', options: ['vivid', 'natural'] },
    { key: 'negative', label: 'Negative prompt', type: 'text' },
    { key: 'flag', label: 'Flag', type: 'boolean' },
  ]

  it('uses schema defaults and sensible fallbacks', () => {
    expect(defaultParams(schema)).toEqual({
      size: '1024x1024',
      count: 1,
      hd: false,
      seed: 10,
      style: 'vivid',
      negative: '',
      flag: false,
    })
  })

  it('coerces numeric defaults to numbers', () => {
    const s: ParamField[] = [{ key: 'count', label: 'Count', type: 'number', default: '2' }]
    const out = defaultParams(s)
    expect(out.count).toBe(2)
    expect(typeof out.count).toBe('number')
  })

  it('returns an empty object for null/undefined schema', () => {
    expect(defaultParams(null)).toEqual({})
    expect(defaultParams(undefined)).toEqual({})
    expect(defaultParams([])).toEqual({})
  })
})

describe('validateParams', () => {
  const schema: ParamField[] = [
    { key: 'prompt_style', label: 'Style', type: 'select', required: true, options: ['vivid', 'natural'] },
    { key: 'count', label: 'Count', type: 'number', required: true, min: 1, max: 4 },
    { key: 'steps', label: 'Steps', type: 'number', min: 10, max: 100 },
    { key: 'note', label: 'Note', type: 'text', required: true },
    { key: 'hd', label: 'HD', type: 'boolean' },
  ]

  it('accepts a fully valid params object', () => {
    expect(validateParams(schema, { prompt_style: 'vivid', count: 2, steps: 50, note: 'hello', hd: true })).toEqual({})
  })

  it('reports missing required fields', () => {
    const errors = validateParams(schema, {})
    expect(errors.prompt_style).toContain('required')
    expect(errors.count).toContain('required')
    expect(errors.note).toContain('required')
    expect(errors.steps).toBeUndefined()
    expect(errors.hd).toBeUndefined()
  })

  it('treats empty/whitespace text and empty strings as empty', () => {
    const errors = validateParams(schema, { prompt_style: 'vivid', count: 1, note: '   ' })
    expect(errors.note).toContain('required')
    const errors2 = validateParams(
      [{ key: 'title', label: 'Title', type: 'text', required: true }],
      { title: '' },
    )
    expect(errors2.title).toContain('required')
    const errors3 = validateParams(
      [{ key: 'num', label: 'Num', type: 'number', required: true }],
      { num: '' },
    )
    expect(errors3.num).toContain('required')
  })

  it('enforces number min/max and numeric validity', () => {
    const errors = validateParams(schema, { prompt_style: 'vivid', count: 0, steps: 500, note: 'ok' })
    expect(errors.count).toContain('at least 1')
    expect(errors.steps).toContain('at most 100')
    const tooHigh = validateParams(schema, { prompt_style: 'vivid', count: 5, note: 'ok' })
    expect(tooHigh.count).toContain('at most 4')
    const notNumber = validateParams(schema, { prompt_style: 'vivid', count: 'abc', note: 'ok' })
    expect(notNumber.count).toContain('must be a number')
  })

  it('accepts numeric strings for number fields within bounds', () => {
    const errors = validateParams(schema, { prompt_style: 'vivid', count: '3', steps: '50', note: 'ok' })
    expect(errors).toEqual({})
  })

  it('rejects select values outside the option list', () => {
    const errors = validateParams(schema, { prompt_style: 'anime', count: 2, note: 'ok' })
    expect(errors.prompt_style).toContain('unsupported')
  })

  it('skips optional empty fields and tolerates null schema', () => {
    const errors = validateParams(schema, { prompt_style: 'vivid', count: 2, note: 'ok', steps: undefined })
    expect(errors).toEqual({})
    expect(validateParams(null, { anything: 'goes' })).toEqual({})
  })
})

describe('status helpers', () => {
  it('returns metadata for known statuses', () => {
    expect(statusMeta('succeeded')).toMatchObject({ label: 'Succeeded', type: 'success' })
    expect(statusMeta('failed')).toMatchObject({ label: 'Failed', type: 'danger' })
    expect(statusMeta('verifying').label).toBe('Verifying')
    expect(statusMeta('verifying').explanation.toLowerCase()).toContain('verif')
    expect(statusMeta('running').type).toBe('warning')
  })

  it('falls back for unknown statuses', () => {
    const meta = statusMeta('something_new')
    expect(meta.label).toBe('something_new')
    expect(meta.type).toBe('info')
    expect(statusMeta(null).label).toBe('Unknown')
  })

  it('classifies in-flight, cancelable and terminal statuses', () => {
    for (const s of ['pending', 'queued', 'running', 'storing', 'verifying']) {
      expect(isInFlight(s)).toBe(true)
    }
    for (const s of ['succeeded', 'failed', 'canceled']) {
      expect(isInFlight(s)).toBe(false)
      expect(isTerminal(s)).toBe(true)
    }
    expect(isCancelable('pending')).toBe(true)
    expect(isCancelable('queued')).toBe(true)
    expect(isCancelable('running')).toBe(false)
    expect(isCancelable('verifying')).toBe(false)
    expect(isTerminal('running')).toBe(false)
    expect(isTerminal('verifying')).toBe(false)
  })
})

describe('formatBytes', () => {
  it('formats byte sizes', () => {
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(2048)).toBe('2.0 KB')
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB')
    expect(formatBytes(2 * 1024 * 1024 * 1024)).toBe('2.00 GB')
    expect(formatBytes(null)).toBe('0 B')
  })
})
