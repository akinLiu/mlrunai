import { describe, it, expect } from 'vitest'
import {
  MICROS_PER_USD,
  formatUsd,
  formatSignedUsd,
  parseUsdToMicros,
  usdToMicros,
  isMicrosInteger,
  formatMicrosInput,
  formatMicrosExact,
} from './money'

describe('formatUsd', () => {
  it('formats whole dollar amounts with thousands separators', () => {
    expect(formatUsd(0)).toBe('$0.00')
    expect(formatUsd(1_000_000)).toBe('$1.00')
    expect(formatUsd(1_234_560_000)).toBe('$1,234.56')
    expect(formatUsd(40_000)).toBe('$0.04')
  })

  it('rounds micros to cents (half-up)', () => {
    expect(formatUsd(5_000)).toBe('$0.01')
    expect(formatUsd(4_999)).toBe('$0.00')
    expect(formatUsd(1_004_999)).toBe('$1.00')
    expect(formatUsd(1_005_000)).toBe('$1.01')
    expect(formatUsd(999_500)).toBe('$1.00')
  })

  it('places the sign before the dollar symbol', () => {
    expect(formatUsd(-1_500_000)).toBe('-$1.50')
    expect(formatUsd(-40_000)).toBe('-$0.04')
  })

  it('handles string inputs and missing values', () => {
    expect(formatUsd('2500000')).toBe('$2.50')
    expect(formatUsd(null)).toBe('—')
    expect(formatUsd(undefined)).toBe('—')
    expect(formatUsd('')).toBe('—')
    expect(formatUsd('not-a-number')).toBe('—')
  })
})

describe('formatSignedUsd', () => {
  it('adds a plus sign for positive values and minus for negative', () => {
    expect(formatSignedUsd(1_500_000)).toBe('+$1.50')
    expect(formatSignedUsd(-1_500_000)).toBe('-$1.50')
    expect(formatSignedUsd(1)).toBe('+$0.00')
  })

  it('renders zero without a sign', () => {
    expect(formatSignedUsd(0)).toBe('$0.00')
    expect(formatSignedUsd(-0)).toBe('$0.00')
  })

  it('rounds tiny values before choosing the sign', () => {
    expect(formatSignedUsd(-4_000)).toBe('$0.00')
    expect(formatSignedUsd(5_000)).toBe('+$0.01')
  })
})

describe('parseUsdToMicros / usdToMicros', () => {
  it('converts decimal USD strings to integer micros', () => {
    expect(usdToMicros('12.50')).toBe(12_500_000)
    expect(usdToMicros('0.04')).toBe(40_000)
    expect(usdToMicros('1')).toBe(1_000_000)
    expect(usdToMicros('0.000001')).toBe(1)
    expect(usdToMicros('.5')).toBe(500_000)
    expect(usdToMicros('5.')).toBe(5_000_000)
    expect(usdToMicros('1,234.56')).toBe(1_234_560_000)
    expect(usdToMicros('$25')).toBe(25_000_000)
    expect(usdToMicros('  $1,000.5  ')).toBe(1_000_500_000)
  })

  it('accepts numbers', () => {
    expect(usdToMicros(12.5)).toBe(12_500_000)
    expect(usdToMicros(0.04)).toBe(40_000)
    expect(usdToMicros(0)).toBe(0)
    expect(usdToMicros(1.000001)).toBe(1_000_001)
  })

  it('rounds half-up to 6 decimal places', () => {
    expect(usdToMicros('0.0000005')).toBe(1)
    expect(usdToMicros('0.0000004')).toBe(0)
    expect(usdToMicros('0.0000015')).toBe(2)
    expect(usdToMicros('0.1234565')).toBe(123_457)
    expect(usdToMicros('0.1234564')).toBe(123_456)
    expect(usdToMicros('1.9999999')).toBe(2_000_000)
  })

  it('rejects invalid input', () => {
    for (const bad of ['', '   ', 'abc', '1.2.3', '12a', '1e5', '--1', null, undefined, NaN, Infinity]) {
      const res = parseUsdToMicros(bad as never)
      expect(res.ok).toBe(false)
    }
  })

  it('handles negatives only when allowed', () => {
    expect(parseUsdToMicros('-5')).toEqual({ ok: false, error: 'Amount cannot be negative.' })
    expect(parseUsdToMicros('-5', { allowNegative: true })).toEqual({ ok: true, micros: -5_000_000 })
    expect(parseUsdToMicros('-0.0000004', { allowNegative: true })).toEqual({ ok: true, micros: 0 })
    expect(usdToMicros('-2.25', { allowNegative: true })).toBe(-2_250_000)
  })

  it('enforces non-zero when allowZero is false', () => {
    expect(parseUsdToMicros('0', { allowZero: false })).toEqual({ ok: false, error: 'Amount must not be zero.' })
    expect(parseUsdToMicros('0.0000004', { allowZero: false })).toEqual({
      ok: false,
      error: 'Amount must not be zero.',
    })
    expect(parseUsdToMicros('0.01', { allowZero: false })).toEqual({ ok: true, micros: 10_000 })
  })

  it('throws from usdToMicros on invalid input', () => {
    expect(() => usdToMicros('abc')).toThrow(/valid USD/)
  })

  it('rejects absurdly large amounts', () => {
    expect(parseUsdToMicros('99999999999999999999').ok).toBe(false)
  })
})

describe('formatMicrosInput', () => {
  it('renders plain USD strings without trailing zeros', () => {
    expect(formatMicrosInput(40_000)).toBe('0.04')
    expect(formatMicrosInput(1_250_000)).toBe('1.25')
    expect(formatMicrosInput(1_000_000)).toBe('1')
    expect(formatMicrosInput(0)).toBe('0')
    expect(formatMicrosInput(1)).toBe('0.000001')
    expect(formatMicrosInput(-500_000)).toBe('-0.5')
    expect(formatMicrosInput(1_234_560_000)).toBe('1234.56')
    expect(formatMicrosInput(null)).toBe('')
  })

  it('round-trips through usdToMicros', () => {
    for (const micros of [0, 1, 40_000, 123_456, 500_000, 1_234_560_000, -2_250_000]) {
      expect(usdToMicros(formatMicrosInput(micros), { allowNegative: true })).toBe(micros)
    }
  })
})

describe('micros helpers', () => {
  it('isMicrosInteger only accepts safe integers', () => {
    expect(isMicrosInteger(0)).toBe(true)
    expect(isMicrosInteger(1_000_000)).toBe(true)
    expect(isMicrosInteger(1.5)).toBe(false)
    expect(isMicrosInteger('100')).toBe(false)
    expect(isMicrosInteger(NaN)).toBe(false)
  })

  it('formatMicrosExact keeps 6 decimals', () => {
    expect(formatMicrosExact(1_234_560_000)).toBe('$1,234.560000')
    expect(formatMicrosExact(40_000)).toBe('$0.040000')
    expect(formatMicrosExact(-1)).toBe('-$0.000001')
  })

  it('MICROS_PER_USD matches the documented scale', () => {
    expect(MICROS_PER_USD).toBe(1_000_000)
  })
})
