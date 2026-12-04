import { describe, expect, it } from 'vitest'
import { apiKeyLifetime, expiryFromDays, isExpired, lifetimeTone } from './apiKeyControls'

describe('expiryFromDays', () => {
  it('converts whole days into the duration accepted by Headscale', () => {
    expect(expiryFromDays('90')).toBe('2160h')
  })

  it('rejects zero, negative, decimal, and non-numeric lifetimes', () => {
    expect(expiryFromDays('0')).toBeUndefined()
    expect(expiryFromDays('-1')).toBeUndefined()
    expect(expiryFromDays('1.5')).toBeUndefined()
    expect(expiryFromDays('week')).toBeUndefined()
  })
})

describe('isExpired', () => {
  it('only marks a key expired when its timestamp is in the past', () => {
    expect(isExpired('2000-01-01T00:00:00Z')).toBe(true)
    expect(isExpired('2999-01-01T00:00:00Z')).toBe(false)
    expect(isExpired()).toBe(false)
  })
})

describe('apiKeyLifetime', () => {
  const now = Date.parse('2026-12-01T12:00:00Z')
  const at = (ms: number) => new Date(now + ms).toISOString()
  const H = 3_600_000
  const D = 24 * H

  it('treats a missing or unreadable expiration as no expiry', () => {
    expect(apiKeyLifetime(undefined, now)).toEqual({ state: 'none', label: 'no expiry' })
    expect(apiKeyLifetime('', now)).toEqual({ state: 'none', label: 'no expiry' })
    expect(apiKeyLifetime('soon', now)).toEqual({ state: 'none', label: 'no expiry' })
  })

  it('counts whole days left, ok from 14 days', () => {
    expect(apiKeyLifetime(at(23 * D + 5 * H), now)).toMatchObject({ state: 'ok', label: '23 days left' })
    expect(apiKeyLifetime(at(14 * D), now)).toMatchObject({ state: 'ok', label: '14 days left' })
  })

  it('warns under 14 days and is urgent under 3 days', () => {
    expect(apiKeyLifetime(at(14 * D - 1), now)).toMatchObject({ state: 'soon', label: '13 days left' })
    expect(apiKeyLifetime(at(3 * D), now)).toMatchObject({ state: 'soon', label: '3 days left' })
    expect(apiKeyLifetime(at(3 * D - 1), now)).toMatchObject({ state: 'urgent', label: '2 days left' })
    expect(apiKeyLifetime(at(D), now)).toMatchObject({ state: 'urgent', label: '1 day left' })
  })

  it('colours the key row danger under 3 days and once expired, warn under 14 days', () => {
    expect(lifetimeTone(apiKeyLifetime(at(3 * D - 1), now).state)).toBe('danger')
    expect(lifetimeTone(apiKeyLifetime(at(-1), now).state)).toBe('danger')
    expect(lifetimeTone(apiKeyLifetime(at(3 * D), now).state)).toBe('warn')
    expect(lifetimeTone(apiKeyLifetime(at(30 * D), now).state)).toBeUndefined()
    expect(lifetimeTone(apiKeyLifetime(undefined, now).state)).toBeUndefined()
  })

  it('switches to hours under a day', () => {
    expect(apiKeyLifetime(at(D - 1), now)).toMatchObject({ state: 'urgent', label: 'expires in 23 hours' })
    expect(apiKeyLifetime(at(H), now)).toMatchObject({ label: 'expires in 1 hour' })
    expect(apiKeyLifetime(at(H - 1), now)).toMatchObject({ label: 'expires in under an hour' })
  })

  it('is expired at the exact moment and after', () => {
    expect(apiKeyLifetime(at(0), now)).toMatchObject({ state: 'expired', label: 'expired just now' })
    expect(apiKeyLifetime(at(-3 * H), now)).toMatchObject({ state: 'expired', label: 'expired 3 hours ago' })
    expect(apiKeyLifetime(at(-5 * D - H), now)).toMatchObject({ state: 'expired', label: 'expired 5 days ago' })
    expect(apiKeyLifetime(at(-D), now)).toMatchObject({ label: 'expired 1 day ago' })
  })
})
