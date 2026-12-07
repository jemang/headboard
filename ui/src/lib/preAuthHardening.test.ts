import { describe, expect, it } from 'vitest'
import { preAuthHardening, preAuthKeyState, preAuthSummary } from './preAuthHardening'

const now = new Date('2026-08-01T00:00:00Z')
const key = (over: object) => ({ id: 'k', reusable: false, ephemeral: false, used: false, ...over })

describe('preAuthHardening', () => {
  it('requires hardening while a key that can still enrol remains', () => {
    expect(preAuthHardening([key({ id: 'no-expiry' })], now)).toMatchObject({ compliant: false })
    expect(preAuthHardening([key({ id: 'expired', expiry: '2026-07-31T00:00:00Z' })], now)).toMatchObject({ compliant: true })
    expect(preAuthHardening([key({ id: 'unknown-expiry', expiry: 'not-a-date' })], now)).toMatchObject({ compliant: false })
  })

  it('does not count a used single-use key, which Headscale refuses', () => {
    const keys = [key({ id: 'used', used: true }), key({ id: 'fresh', expiry: '2027-01-06T00:00:00Z' })]
    expect(preAuthHardening(keys, now).active.map((k) => k.id)).toEqual(['fresh'])
    expect(preAuthHardening([key({ id: 'used', used: true })], now)).toMatchObject({ compliant: true })
  })

  it('still counts a reusable key after it was used', () => {
    expect(preAuthHardening([key({ id: 'r', used: true, reusable: true })], now)).toMatchObject({ compliant: false })
  })
})

describe('preAuthKeyState', () => {
  it('reads expired first, then used single-use, else active', () => {
    expect(preAuthKeyState(key({ used: true, expiry: '2026-07-31T00:00:00Z' }), now)).toBe('expired')
    expect(preAuthKeyState(key({ used: true }), now)).toBe('used')
    expect(preAuthKeyState(key({ used: true, reusable: true }), now)).toBe('active')
    expect(preAuthKeyState(key({}), now)).toBe('active')
  })
})

describe('preAuthSummary', () => {
  it('follows the real key list instead of claiming keys are disabled', () => {
    expect(preAuthSummary(true, true, 0)).toBe('Every device requires explicit approval. Headboard does not create pre-auth keys, and none can enrol a device.')
    expect(preAuthSummary(true, true, 1)).toContain('1 made elsewhere can still enrol a device without approval. Revoke it below.')
    expect(preAuthSummary(true, true, 2)).toContain('Revoke them below.')
    expect(preAuthSummary(false, false, 0)).toBe('Every device requires explicit approval.')
    expect(preAuthSummary(true, false, 0)).toBe('Every device requires explicit approval.')
    for (const n of [0, 1]) expect(preAuthSummary(true, true, n)).not.toContain('disabled')
  })
})
