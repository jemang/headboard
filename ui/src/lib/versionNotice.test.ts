import { describe, expect, it } from 'vitest'
import { versionNotice } from './versionNotice'

describe('versionNotice', () => {
  // Retest 1 item 26: "This Headscale runs , but Headboard was built against v0.29.3."
  it('never writes the sentence with an empty server version', () => {
    const n = versionNotice({ headscaleServerVersion: '', headscaleVersion: 'v0.29.3', headscaleVersionMatch: false })
    expect(n?.label).toBe('Headscale version unknown')
    expect(n?.detail).not.toContain('runs ,')
    expect(n?.detail).toContain('v0.29.3')
  })

  it('names both versions on a real mismatch, and nothing when they match', () => {
    expect(versionNotice({ headscaleServerVersion: 'v0.30.0', headscaleVersion: 'v0.29.3', headscaleVersionMatch: false })?.detail).toContain('runs v0.30.0, but Headboard was built against v0.29.3')
    expect(versionNotice({ headscaleServerVersion: 'v0.29.3', headscaleVersion: 'v0.29.3', headscaleVersionMatch: true })).toBeNull()
  })
})
