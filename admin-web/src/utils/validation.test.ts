import { describe, it, expect } from 'vitest'
import {
  isValidCode,
  isValidSlug,
  isValidBaseUrl,
  parseJsonObject,
  validateJsonObjectText,
  validateParamSchemaValue,
  parseParamSchema,
  validateCapabilitiesText,
  validatePriceRuleDrafts,
  newIdempotencyKey,
  isUuidLike,
  IDEMPOTENCY_KEY_PATTERN,
  isPlainObject,
} from './validation'

describe('code / slug validation', () => {
  it('accepts lowercase alphanumeric slugs starting with a letter or digit', () => {
    for (const ok of ['a', 'google-imagen', 'magi-2', 'x1', '0-test', 'a--b']) {
      expect(isValidCode(ok)).toBe(true)
      expect(isValidSlug(ok)).toBe(true)
    }
  })

  it('rejects invalid slugs', () => {
    for (const bad of ['', '-abc', 'Google', 'google_imagen', 'google imagen', 'abc-', 'é', 'a.b']) {
      expect(isValidCode(bad)).toBe(false)
    }
  })
})

describe('isValidBaseUrl', () => {
  it('accepts http and https URLs', () => {
    expect(isValidBaseUrl('http://localhost:9000')).toBe(true)
    expect(isValidBaseUrl('https://api.example.com/v1')).toBe(true)
  })

  it('rejects other schemes and garbage', () => {
    expect(isValidBaseUrl('ftp://example.com')).toBe(false)
    expect(isValidBaseUrl('example.com')).toBe(false)
    expect(isValidBaseUrl('javascript:alert(1)')).toBe(false)
    expect(isValidBaseUrl('')).toBe(false)
  })
})

describe('JSON object parsing', () => {
  it('parses plain objects', () => {
    expect(parseJsonObject('{"a":1}')).toEqual({ ok: true, value: { a: 1 } })
  })

  it('treats empty text as {} only when allowEmpty is set', () => {
    expect(parseJsonObject('   ', 'Extra config', { allowEmpty: true })).toEqual({ ok: true, value: {} })
    expect(parseJsonObject('   ', 'Extra config').ok).toBe(false)
  })

  it('rejects arrays, primitives and invalid JSON', () => {
    expect(validateJsonObjectText('[1,2]', 'Extra config')).toMatch(/JSON object/)
    expect(validateJsonObjectText('"hello"', 'Extra config')).toMatch(/JSON object/)
    expect(validateJsonObjectText('{bad}', 'Extra config')).toMatch(/not valid JSON/)
    expect(validateJsonObjectText('null', 'Extra config')).toMatch(/JSON object/)
    expect(validateJsonObjectText('{"submit_path":"/v1/videos/generations"}', 'Extra config')).toBeNull()
    expect(validateCapabilitiesText('')).toBeNull()
    expect(validateCapabilitiesText('{"text_to_image":true}')).toBeNull()
    expect(validateCapabilitiesText('[]')).toMatch(/JSON object/)
  })

  it('isPlainObject', () => {
    expect(isPlainObject({})).toBe(true)
    expect(isPlainObject([])).toBe(false)
    expect(isPlainObject(null)).toBe(false)
  })
})

describe('validateParamSchemaValue', () => {
  const valid = [
    {
      key: 'size',
      label: 'Size',
      type: 'select',
      required: true,
      default: '1024x1024',
      options: ['1024x1024', '1024x1792'],
    },
    { key: 'count', label: 'Count', type: 'number', default: 1, min: 1, max: 4 },
    { key: 'upscale', label: 'Upscale', type: 'boolean', default: false },
    { key: 'style', label: 'Style', type: 'text', default: '' },
  ]

  it('accepts a valid schema', () => {
    expect(validateParamSchemaValue(valid)).toBeNull()
    expect(validateParamSchemaValue([])).toBeNull()
  })

  it('rejects non-arrays', () => {
    expect(validateParamSchemaValue({})).toMatch(/must be a JSON array/)
    expect(validateParamSchemaValue('[]')).toMatch(/must be a JSON array/)
    expect(validateParamSchemaValue(null)).toMatch(/must be a JSON array/)
  })

  it('rejects missing key / duplicate keys / non-object items', () => {
    expect(validateParamSchemaValue([{ label: 'Size', type: 'text' }])).toMatch(/Item 1: "key" is required/)
    expect(
      validateParamSchemaValue([
        { key: 'size', label: 'Size', type: 'text' },
        { key: 'size', label: 'Size 2', type: 'text' },
      ]),
    ).toMatch(/Item 2: duplicate key "size"/)
    expect(validateParamSchemaValue(['nope'])).toMatch(/Item 1: must be a JSON object/)
  })

  it('rejects invalid types, labels and required flags', () => {
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'color' }])).toMatch(/"type" must be one of/)
    expect(validateParamSchemaValue([{ key: 'a', type: 'text' }])).toMatch(/"label" is required/)
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'text', required: 'yes' }])).toMatch(
      /"required" must be a boolean/,
    )
  })

  it('enforces select options', () => {
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'select' }])).toMatch(
      /select fields require a non-empty "options" array/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'select', options: [] }])).toMatch(
      /non-empty "options"/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'select', options: ['x', ''] }])).toMatch(
      /must not contain empty values/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'select', options: 'x' }])).toMatch(
      /"options" must be an array/,
    )
  })

  it('validates min/max and defaults', () => {
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'number', min: '1' }])).toMatch(
      /"min" must be a number/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'number', min: 5, max: 2 }])).toMatch(
      /"min" cannot be greater than "max"/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'boolean', default: 'true' }])).toMatch(
      /must be true or false/,
    )
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'number', default: 'abc' }])).toMatch(
      /must be a number/,
    )
    expect(
      validateParamSchemaValue([{ key: 'a', label: 'A', type: 'select', options: ['x'], default: 'y' }]),
    ).toMatch(/"default" must match one of the options/)
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'text', default: { x: 1 } }])).toMatch(
      /must be a string, number or boolean/,
    )
    // numeric string defaults are accepted for number fields
    expect(validateParamSchemaValue([{ key: 'a', label: 'A', type: 'number', default: '2' }])).toBeNull()
  })

  it('parseParamSchema reports JSON syntax errors', () => {
    const bad = parseParamSchema('[{')
    expect(bad.ok).toBe(false)
    if (!bad.ok) expect(bad.error).toMatch(/not valid JSON/)
    expect(parseParamSchema('').ok).toBe(false)
    const ok = parseParamSchema(JSON.stringify(valid))
    expect(ok.ok).toBe(true)
  })
})

describe('validatePriceRuleDrafts', () => {
  it('converts valid rows to micros', () => {
    const res = validatePriceRuleDrafts([
      { param_key: 'count', param_value: '2', price_usd: '0.04' },
      { param_key: 'quality', param_value: 'hd', price_usd: '1' },
      { param_key: 'free', param_value: 'x', price_usd: '0' },
    ])
    expect(res).toEqual({
      ok: true,
      rules: [
        { param_key: 'count', param_value: '2', price_micros: 40_000 },
        { param_key: 'quality', param_value: 'hd', price_micros: 1_000_000 },
        { param_key: 'free', param_value: 'x', price_micros: 0 },
      ],
    })
  })

  it('allows an empty rule set', () => {
    expect(validatePriceRuleDrafts([])).toEqual({ ok: true, rules: [] })
  })

  it('rejects missing key/value, duplicates, negative and invalid prices', () => {
    const errorOf = (result: ReturnType<typeof validatePriceRuleDrafts>): string =>
      result.ok ? '' : result.error

    expect(errorOf(validatePriceRuleDrafts([{ param_key: ' ', param_value: '2', price_usd: '1' }]))).toMatch(
      /Rule 1: parameter key is required/,
    )
    expect(errorOf(validatePriceRuleDrafts([{ param_key: 'count', param_value: '', price_usd: '1' }]))).toMatch(
      /Rule 1: parameter value is required/,
    )
    expect(
      errorOf(
        validatePriceRuleDrafts([
          { param_key: 'count', param_value: '2', price_usd: '1' },
          { param_key: ' count ', param_value: '2', price_usd: '2' },
        ]),
      ),
    ).toMatch(/Rule 2: duplicate rule/)
    expect(errorOf(validatePriceRuleDrafts([{ param_key: 'count', param_value: '2', price_usd: '-1' }]))).toMatch(
      /Rule 1: Amount cannot be negative/,
    )
    expect(errorOf(validatePriceRuleDrafts([{ param_key: 'count', param_value: '2', price_usd: 'abc' }]))).toMatch(
      /Rule 1: Enter a valid USD amount/,
    )
  })
})

describe('idempotency key', () => {
  it('generates UUID-shaped unique keys', () => {
    const a = newIdempotencyKey()
    const b = newIdempotencyKey()
    expect(a).not.toBe(b)
    expect(a).toMatch(IDEMPOTENCY_KEY_PATTERN)
    expect(IDEMPOTENCY_KEY_PATTERN.test(a)).toBe(true)
    expect(isUuidLike(a)).toBe(true)
    expect(isUuidLike('not-a-uuid')).toBe(false)
  })
})
