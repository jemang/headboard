import { describe, expect, it } from 'vitest'
import type { Account, AppNotification, Device } from './api'
import { boardRows } from './board'
import { countTone, dashboardCards, expiresIn, deviceStats, hasDashboard, headboardKey, landingPath, offlineServersNote, openNotifications, userStats, peopleStats } from './dashboard'

const owner = ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'manage:users', 'manage:keys', 'view:audit', 'manage:owners', 'manage:ssh']
const admin = owner.filter((c) => c !== 'manage:owners')
const netAdmin = ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'view:audit']
const auditor = ['view:self', 'view:all', 'view:audit']
const member = ['view:self']

const NOW = Date.parse('2026-12-07T12:00:00Z')
const DAY = 86_400_000
const dev = (over: Partial<Device>): Device => ({
  id: 1, name: 'web-1', hostname: 'web-1', ips: ['100.64.0.10'], online: true, expired: false, ephemeral: false, exitNode: false, mine: false, ...over,
})

describe('who gets the dashboard', () => {
  it('lands every role that sees the whole tailnet on it, and members on their devices', () => {
    for (const caps of [owner, admin, netAdmin, auditor]) {
      expect(hasDashboard(caps)).toBe(true)
      expect(landingPath(caps)).toBe('/dashboard')
    }
    expect(hasDashboard(member)).toBe(false)
    expect(landingPath(member)).toBe('/devices')
  })

  it('shows each card only to roles whose API call would answer, never one that returns 403', () => {
    expect(dashboardCards(owner)).toEqual({ devices: true, people: true, apiKey: true, email: true, activity: true, notifications: true })
    expect(dashboardCards(admin)).toEqual(dashboardCards(owner))
    // network admin: devices and the audit log; not people, keys or notifications
    expect(dashboardCards(netAdmin)).toEqual({ devices: true, people: false, apiKey: false, email: false, activity: true, notifications: false })
    // auditor: read-only, the same reads as a network admin
    expect(dashboardCards(auditor)).toEqual({ devices: true, people: false, apiKey: false, email: false, activity: true, notifications: false })
    expect(Object.values(dashboardCards(member)).some(Boolean)).toBe(false)
  })
})

describe('deviceStats', () => {
  const devices = [
    dev({ id: 1, name: 'web-1', tags: ['tag:server'] }),
    dev({ id: 2, name: 'db-1', tags: ['tag:db'], important: true, online: false, lastSeen: new Date(NOW - 5 * DAY).toISOString() }),
    dev({ id: 3, name: 'gw', important: true, online: false, lastSeen: new Date(NOW - DAY).toISOString() }),
    dev({ id: 4, name: 'laptop', online: false }),
    dev({ id: 5, name: 'phone', expiry: new Date(NOW + 2 * DAY).toISOString() }),
    dev({ id: 6, name: 'tablet', expiry: new Date(NOW + 6 * DAY).toISOString() }),
    dev({ id: 7, name: 'later', expiry: new Date(NOW + 30 * DAY).toISOString() }),
    dev({ id: 8, name: 'gone', expired: true, expiry: new Date(NOW - DAY).toISOString() }),
  ]
  const s = deviceStats(devices, NOW)

  it('counts online and offline', () => {
    expect([s.total, s.online, s.offline]).toEqual([8, 5, 3])
  })

  it('lists offline devices marked important only, most recently offline first', () => {
    expect(s.offlineServers.map((d) => d.name)).toEqual(['gw', 'db-1'])
  })

  it('lists keys expiring within 7 days, soonest first, leaving out expired and later ones', () => {
    expect(s.expiring.map((d) => d.name)).toEqual(['phone', 'tablet'])
  })

  it('counts the same devices the board filters its tiles link to', () => {
    const ids = (rows: Device[]) => rows.map((d) => d.id).sort()
    expect(ids(boardRows(devices, '', 'servers-offline', 'name', NOW))).toEqual(ids(s.offlineServers))
    expect(ids(boardRows(devices, '', 'expiring', 'name', NOW))).toEqual(ids(s.expiring))
    expect(boardRows(devices, '', 'online', 'name', NOW)).toHaveLength(s.online)
  })
})

describe('expiresIn', () => {
  const at = (ms: number) => expiresIn(new Date(NOW + ms).toISOString(), NOW)
  const HOUR = 3_600_000

  it('words the time left by the same rules as the server notification titles', () => {
    expect(at(6 * DAY + 5 * HOUR)).toBe('expires in 6 days')
    expect(at(2 * DAY)).toBe('expires in 2 days')
    expect(at(47 * HOUR + 59 * 60_000)).toBe('expires in 47 hours')
    expect(at(2 * HOUR)).toBe('expires in 2 hours')
    expect(at(HOUR)).toBe('expires in 60 minutes')
    expect(at(1 * 60_000)).toBe('expires in 1 minute')
    expect(at(10_000)).toBe('expires in 1 minute')
  })
})

describe('the other cards', () => {
  it('counts people and pending approvals', () => {
    const a = (admission: Account['admission']) => ({ admission }) as Account
    expect(peopleStats([a('active'), a('pending'), a('pending'), a('rejected')])).toEqual({ total: 4, pending: 2 })
  })

  it('reads the time left on the key Headboard uses', () => {
    expect(headboardKey([{ id: '1', prefix: 'other' }], NOW)).toBeNull()
    expect(headboardKey([{ id: '2', prefix: 'own', protected: true, expiration: new Date(NOW + 10 * DAY).toISOString() }], NOW)).toMatchObject({ state: 'soon', label: '10 days left' })
  })

  it('keeps open notifications only, at most five', () => {
    const n = (id: number, resolved = false) => ({ id, resolvedAt: resolved ? '2026-12-07T10:00:00Z' : undefined }) as AppNotification
    expect(openNotifications([n(1), n(2, true), n(3), n(4), n(5), n(6), n(7)]).map((x) => x.id)).toEqual([1, 3, 4, 5, 6])
  })

  it('tones a count that should be zero', () => {
    expect(countTone(0)).toBeUndefined()
    expect(countTone(2)).toBe('warn')
    expect(countTone(1, 'danger')).toBe('danger')
  })
})

describe('offlineServersNote', () => {
  it('reads as a sentence for 0, 1 and many, and says when nothing is marked', () => {
    expect(offlineServersNote(0, 2)).toBe('all marked devices are online')
    expect(offlineServersNote(1, 2)).toBe('marked device offline')
    expect(offlineServersNote(3, 5)).toBe('marked devices offline')
    expect(offlineServersNote(0, 0)).toBe('none marked important')
  })
})

describe('userStats', () => {
  it('counts Headscale users apart from accounts, and how many own a device', () => {
    expect(userStats([{ devices: 2 }, { devices: 0 }, { devices: 1 }])).toEqual({ total: 3, withDevices: 2 })
    expect(userStats([])).toEqual({ total: 0, withDevices: 0 })
  })
})
