import { describe, expect, it } from 'vitest'
import { countOf } from './plural'

describe('countOf', () => {
  it('uses the singular for one and the plural otherwise', () => {
    expect(countOf(1, 'target')).toBe('1 target')
    expect(countOf(0, 'target')).toBe('0 targets')
    expect(countOf(3, 'key revocation')).toBe('3 key revocations')
    expect(countOf(1, 'active pre-auth key')).toBe('1 active pre-auth key')
  })
})
