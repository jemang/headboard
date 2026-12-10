import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { canReadPolicy, policyQuery, retryUnlessDenied } from './policyQuery'

describe('policyQuery (#93)', () => {
  it('runs only for roles that can read the policy', () => {
    expect(policyQuery(['manage:policy', 'view:all']).enabled).toBe(true)
    expect(policyQuery(['view:self']).enabled).toBe(false)
    expect(policyQuery(['view:all', 'view:audit']).enabled).toBe(false)
    expect(canReadPolicy(['manage:devices'])).toBe(false)
  })

  it('does not retry a 403 or 401, and retries anything else once', () => {
    expect(retryUnlessDenied(0, new ApiError(403, 'forbidden'))).toBe(false)
    expect(retryUnlessDenied(0, new ApiError(401, 'signed out'))).toBe(false)
    expect(retryUnlessDenied(0, new TypeError('network'))).toBe(true)
    expect(retryUnlessDenied(1, new TypeError('network'))).toBe(false)
  })
})
