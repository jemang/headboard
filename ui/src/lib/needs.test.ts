import { describe, expect, it } from 'vitest'
import type { Account, ApiKey, Device, Health, SshAccess } from './api'
import { deriveNeeds } from './needs'

const all = ['view:all', 'manage:devices', 'manage:users', 'manage:ssh']
const health = { status: 'ok', version: 'v', headscaleVersion: '0.29.3', headscaleServerVersion: '0.29.3', headscaleVersionMatch: true, headscaleState: 'connected' } as Health

const device = (over: Partial<Device>): Device => ({
  id: 1, name: 'web-1', hostname: 'web-1', ips: ['100.64.0.1'], online: true, expired: false, ephemeral: false,
  exitNode: false, mine: false, ...over,
})

const account = (over: Partial<Account>): Account => ({
  id: 7, role: 'member', admission: 'pending', email: 'bob@example.com', displayName: 'bob', createdAt: '2026-10-12T00:00:00Z', ...over,
} as Account)

describe('deriveNeeds', () => {
  it('is empty when nothing waits', () => {
    expect(deriveNeeds({ capabilities: all, health, devices: [device({})], accounts: [account({ admission: 'active' })] })).toEqual([])
  })

  it('lists a pending account with a hand-off link', () => {
    const [item] = deriveNeeds({ capabilities: all, health, accounts: [account({})] })
    expect(item).toMatchObject({ id: 'account:7', kind: 'account', to: '/people?account=7' })
    expect(item.label).toContain('bob@example.com')
  })

  it('drops an account once it is approved', () => {
    expect(deriveNeeds({ capabilities: all, health, accounts: [account({ admission: 'active' })] })).toEqual([])
  })

  it('lists routes advertised but not approved', () => {
    const [item] = deriveNeeds({ capabilities: all, health, devices: [device({ id: 4, advertisedRoutes: ['10.0.0.0/24', '0.0.0.0/0'], approvedRoutes: ['0.0.0.0/0'] })] })
    expect(item).toMatchObject({ id: 'route:4', kind: 'route', to: '/devices?device=4&section=routing' })
    expect(item.detail).toBe('10.0.0.0/24')
  })

  it('lists expired keys', () => {
    expect(deriveNeeds({ capabilities: all, health, devices: [device({ id: 5, expired: true })] })[0]).toMatchObject({ id: 'expired:5', to: '/devices?device=5' })
  })

  it('lists suspended SSH bindings', () => {
    const ssh = { servers: [{ name: 'web-1', ip: '192.0.2.10', binding: { state: 'suspended' } }] } as unknown as SshAccess
    expect(deriveNeeds({ capabilities: all, health, ssh })[0]).toMatchObject({ id: 'ssh:web-1', kind: 'ssh', to: '/ssh?server=web-1' })
  })

  it('reports Headscale problems first', () => {
    const items = deriveNeeds({ capabilities: all, healthUnavailable: true, accounts: [account({})] })
    expect(items.map((i) => i.kind)).toEqual(['headscale', 'account'])
  })

  it('reports a version mismatch', () => {
    const items = deriveNeeds({ capabilities: [], health: { ...health, headscaleVersionMatch: false, headscaleServerVersion: '0.30.0' } })
    expect(items[0]).toMatchObject({ kind: 'headscale', label: 'Headscale version mismatch' })
  })

  it('hides items a role cannot act on', () => {
    const items = deriveNeeds({
      capabilities: ['view:all'],
      health,
      devices: [device({ id: 4, advertisedRoutes: ['10.0.0.0/24'] })],
      accounts: [account({})],
    })
    expect(items).toEqual([])
  })

  describe("Headboard's own API key", () => {
    const now = Date.parse('2026-12-01T12:00:00Z')
    const D = 86_400_000
    const key = (days: number | undefined, over: Partial<ApiKey> = {}): ApiKey => ({
      id: '1', prefix: 'hbAbc', protected: true, expiration: days === undefined ? undefined : new Date(now + days * D).toISOString(), ...over,
    })
    const admin = [...all, 'manage:keys']

    it('warns an admin when it expires in under 14 days', () => {
      const [item] = deriveNeeds({ capabilities: admin, health, apiKeys: [key(5)], now })
      expect(item).toMatchObject({ id: 'apikey:hbAbc', kind: 'apikey', to: '/keys#apikeys', label: "Headboard's Headscale API key: 5 days left" })
    })

    it('reports it once expired', () => {
      expect(deriveNeeds({ capabilities: admin, health, apiKeys: [key(-2)], now })[0]?.label).toBe("Headboard's Headscale API key expired")
    })

    it('stays quiet at 14 days or more, with no expiry, and for other keys', () => {
      expect(deriveNeeds({ capabilities: admin, health, apiKeys: [key(14), key(undefined), key(1, { protected: false, prefix: 'other' })], now })).toEqual([])
    })

    it('is admin only', () => {
      expect(deriveNeeds({ capabilities: all, health, apiKeys: [key(1)], now })).toEqual([])
    })
  })
})

describe('a rejected API key', () => {
  it('is its own item pointing at the keys, not "reconnecting"', () => {
    const items = deriveNeeds({ capabilities: ['manage:keys'], health: { ...health, headscaleState: 'stale', headscaleReason: 'unauthorized' } })
    expect(items[0]).toMatchObject({ id: 'headscale:key-rejected', label: "Headscale rejected Headboard's API key", to: '/keys#apikeys' })
    expect(items.some((i) => i.label === 'Headscale reconnecting')).toBe(false)
  })

  it('stays the coarse state when the server gives no reason (non-admins)', () => {
    const items = deriveNeeds({ capabilities: [], health: { ...health, headscaleState: 'stale' } })
    expect(items[0]).toMatchObject({ id: 'headscale:stale', label: 'Headscale reconnecting' })
  })

  it('an error answer (HTTP 500) is not called reconnecting either', () => {
    const items = deriveNeeds({ capabilities: ['manage:keys'], health: { ...health, headscaleState: 'stale', headscaleReason: 'error' } })
    expect(items[0]).toMatchObject({ id: 'headscale:error', label: 'Headscale is answering with errors' })
  })

  it('groups devices on Tailscale 1.106+ into one item while Headscale is before 0.29.8', () => {
    const devices = [
      device({ id: 1, name: 'a', clientVersion: '1.106.4-t88274021a' }),
      device({ id: 2, name: 'b', clientVersion: '1.106.4' }),
      device({ id: 3, name: 'c', clientVersion: '1.98.0' }),
    ]
    const items = deriveNeeds({ capabilities: all, health, devices })
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({ id: 'client:peers', kind: 'client', to: '/devices?sort=version' })
    expect(items[0].label).toBe('2 devices run Tailscale 1.106+ on Headscale 0.29.3')
    expect(items[0].detail).toContain('Affected: a, b.')
  })

  it('drops the 1.106 item once Headscale is 0.29.8, and flags clients below 1.80', () => {
    const upgraded = { ...health, headscaleServerVersion: 'v0.29.8' }
    const devices = [device({ id: 1, name: 'a', clientVersion: '1.106.4' }), device({ id: 2, name: 'old', clientVersion: '1.78.0' })]
    const items = deriveNeeds({ capabilities: all, health: upgraded, devices })
    expect(items.map((i) => i.id)).toEqual(['client:old'])
  })

  it('keeps client versions from members', () => {
    expect(deriveNeeds({ capabilities: [], health, devices: [device({ clientVersion: '1.106.4' })] })).toEqual([])
  })

  it('raises offline devices marked important as one item, and nothing else that is offline', () => {
    const devices = [
      device({ id: 1, name: 'db-1', online: false, important: true }),
      device({ id: 2, name: 'alice-laptop', online: false }),
      // tagged, offline, not marked: a status, not a task
      device({ id: 3, name: 'ci-runner', online: false, tags: ['tag:ci'] }),
    ]
    const items = deriveNeeds({ capabilities: all, health, devices })
    expect(items.map((i) => i.id)).toEqual(['server:offline'])
    expect(items[0]).toMatchObject({ label: 'db-1 is offline', to: '/devices?filter=servers-offline' })
  })

  it('raises active pre-auth keys for whoever manages keys', () => {
    const keys = [
      { id: '1', reusable: true, ephemeral: false, used: true },
      { id: '2', reusable: false, ephemeral: false, used: true },
      { id: '3', reusable: false, ephemeral: false, used: false, expiry: '2000-01-01T00:00:00Z' },
    ]
    const items = deriveNeeds({ capabilities: [...all, 'manage:keys'], health, preAuthKeys: keys })
    expect(items).toEqual([expect.objectContaining({ id: 'preauth:active', label: '1 pre-auth key can enrol a device without approval', to: '/keys#preauth' })])
    expect(deriveNeeds({ capabilities: all, health, preAuthKeys: keys })).toEqual([])
  })
})
