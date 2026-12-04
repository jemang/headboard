import { describe, expect, it } from 'vitest'
import type { Health } from './api'
import { connectionPresentation } from './headscaleConnection'
import { deriveNeeds } from './needs'

// Retest 2 (b): banner and "Waiting on you" reasons by role. The server sends
// headscaleReason to owners and admins only (internal/api/health_test.go
// TestHealthReasonOnlyForAdmins checks every role); this checks what each one
// then sees.
const base: Health = {
  status: 'ok', version: 'v', headscaleVersion: 'v0.29.3', headscaleServerVersion: 'v0.29.3', headscaleVersionMatch: true,
  headscaleState: 'stale', headscaleReason: 'unauthorized',
}

/** /api/health as the server answers each caller. */
function healthAs(role: 'admin' | 'member' | 'anonymous', h: Health): Health {
  if (role === 'admin') return h
  const rest = { ...h }
  delete rest.headscaleReason
  return rest
}

const caps = { admin: ['view:all', 'manage:keys', 'manage:users', 'manage:devices'], member: ['view:self'], anonymous: [] as string[] }

describe('Headscale reasons by role', () => {
  it('tells an admin the key was rejected, in the banner and in Waiting on you', () => {
    const h = healthAs('admin', base)
    expect(connectionPresentation(h)).toMatchObject({ word: 'key rejected', keyRejected: true })
    expect(deriveNeeds({ capabilities: caps.admin, health: h }).map((i) => i.id)).toContain('headscale:key-rejected')
  })

  for (const role of ['member', 'anonymous'] as const) {
    it(`does not tell a ${role} about the key`, () => {
      const h = healthAs(role, base)
      const banner = connectionPresentation(h)
      expect(banner.keyRejected).toBeUndefined()
      expect(`${banner.label} ${banner.title} ${banner.word}`).not.toMatch(/key|rejected/i)
      const needs = deriveNeeds({ capabilities: caps[role], health: h })
      expect(needs.map((i) => i.id)).not.toContain('headscale:key-rejected')
      expect(needs.map((i) => i.label).join(' ')).not.toMatch(/API key|rejected/i)
    })
  }

  it('shows the error reason to an admin only', () => {
    const h = { ...base, headscaleReason: 'error' as const }
    expect(connectionPresentation(healthAs('admin', h)).label).toBe('Headscale is answering with errors')
    expect(connectionPresentation(healthAs('member', h)).label).toBe('Headscale reconnecting')
  })
})
