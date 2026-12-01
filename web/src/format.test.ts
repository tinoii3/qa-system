import { describe, expect, it } from 'vitest'
import { formatThaiDateTime } from './format'

describe('formatThaiDateTime', () => {
  it('matches the example table', () => {
    expect(formatThaiDateTime('2026-11-20T09:19:00+07:00')).toBe('20 พ.ย. 2026 เวลา 09:19')
    expect(formatThaiDateTime('2026-11-20T09:12:00+07:00')).toBe('20 พ.ย. 2026 เวลา 09:12')
  })

  it('converts other offsets to Thai time', () => {
    expect(formatThaiDateTime('2026-11-20T02:12:00Z')).toBe('20 พ.ย. 2026 เวลา 09:12')
    expect(formatThaiDateTime('2026-11-19T20:30:00-05:00')).toBe('20 พ.ย. 2026 เวลา 08:30')
  })

  it('uses the Gregorian year, not the Buddhist year', () => {
    expect(formatThaiDateTime('2026-01-01T00:00:00+07:00')).toContain('2026')
  })
})
