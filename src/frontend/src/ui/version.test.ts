import { describe, expect, it } from 'vitest'
import { formatAppVersion } from './version'

describe('formatAppVersion', () => {
  it('trims only a trailing patch .0 on three-part versions', () => {
    expect(formatAppVersion('1.7.0')).toBe('1.7')
    expect(formatAppVersion('2.0.0')).toBe('2.0')
    expect(formatAppVersion('1.10.0')).toBe('1.10')
  })

  it('preserves two-part versions and non-zero patch versions', () => {
    expect(formatAppVersion('2.0')).toBe('2.0')
    expect(formatAppVersion('1.5.2')).toBe('1.5.2')
    expect(formatAppVersion('  2.0  ')).toBe('2.0')
  })

  it('falls back when input is empty or non-string', () => {
    expect(formatAppVersion('')).toMatch(/^\d+\.\d+/)
    expect(formatAppVersion(null)).toMatch(/^\d+\.\d+/)
  })
})
