import { describe, expect, it } from 'vitest'
import type { Device } from './api'
import { fillDays, fleetShares, lastSeenBuckets, niceMax, versionCounts, versionGroup } from './reports'

const NOW = new Date(2026, 11, 14, 15, 0, 0).getTime()
const DAY = 86_400_000
const dev = (over: Partial<Device>): Device => ({ id: 1, name: 'd', hostname: 'd', ips: [], online: false, expired: false, ephemeral: false, exitNode: false, mine: false, ...over })
const values = (s: { label: string; value: number }[]) => Object.fromEntries(s.map((x) => [x.label, x.value]))

describe('fleetShares', () => {
  it('splits every device into exactly one of online, offline and key expired', () => {
    const s = fleetShares([dev({ online: true }), dev({ online: true, expired: true }), dev({}), dev({ expired: true })])
    // An online device with an expired flag is still online: the three add up to the total.
    expect(values(s)).toEqual({ Online: 2, Offline: 1, 'Key expired': 1 })
  })
})

describe('versionCounts', () => {
  it('groups by minor version, newest first, with unreported last', () => {
    expect(versionGroup('1.106.4-t88274021a-g0d21e28df')).toBe('1.106')
    const s = versionCounts([dev({ clientVersion: '1.80.2' }), dev({ clientVersion: '1.106.4' }), dev({ clientVersion: '1.106.1' }), dev({}), dev({ clientVersion: '1.9.0' })])
    expect(s.map((x) => `${x.label}=${x.value}`)).toEqual(['1.106=2', '1.80=1', '1.9=1', 'Not reported=1'])
  })
})

describe('lastSeenBuckets', () => {
  it('puts each device in one bucket by how long ago it was seen', () => {
    const s = lastSeenBuckets([
      dev({ online: true, lastSeen: new Date(NOW - 40 * DAY).toISOString() }), // online wins over an old lastSeen
      dev({ lastSeen: new Date(NOW - 3_600_000).toISOString() }),
      dev({ lastSeen: new Date(NOW - 3 * DAY).toISOString() }),
      dev({ lastSeen: new Date(NOW - 20 * DAY).toISOString() }),
      dev({ lastSeen: new Date(NOW - 45 * DAY).toISOString() }),
      dev({}), // never seen
    ], NOW)
    expect(s.map((x) => x.value)).toEqual([1, 1, 1, 1, 2])
  })
})

describe('fillDays', () => {
  it('returns every day of the window, oldest first, zero where nothing was counted', () => {
    const s = fillDays([{ day: '2026-12-13', changes: 2, signIns: 1, failedSignIns: 0 }], 3, NOW)
    expect(s.map((d) => d.day)).toEqual(['2026-12-12', '2026-12-13', '2026-12-14'])
    expect(s.map((d) => d.changes)).toEqual([0, 2, 0])
  })

  it('crosses a month boundary', () => {
    expect(fillDays([], 3, new Date(2026, 11, 1, 9).getTime()).map((d) => d.day)).toEqual(['2026-11-29', '2026-11-30', '2026-12-01'])
  })
})

describe('niceMax', () => {
  it('rounds up to a clean axis top and never below 4', () => {
    expect([0, 3, 5, 7, 12, 37, 100, 101].map(niceMax)).toEqual([4, 4, 5, 10, 20, 50, 100, 200])
  })
})
