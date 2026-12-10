import { describe, expect, it } from 'vitest'
import type { Device } from './api'
import { boardGroups, boardRows, initialSort, rememberSort, sortFromParam, filterFromParam as fromParam, tagSuggestions } from './board'

const d = (over: Partial<Device>): Device => ({
  id: 1, name: 'a', hostname: 'a', ips: ['100.64.0.1'], online: false, expired: false, ephemeral: false, exitNode: false, mine: false, ...over,
})

const devices = [
  d({ id: 1, name: 'web-1', online: true, lastSeen: '2026-10-12T10:00:00Z', tags: ['tag:prod'] }),
  d({ id: 2, name: 'alice-laptop', owner: 'alice@example.com', lastSeen: '2026-10-12T09:00:00Z' }),
  d({ id: 3, name: 'bob-desktop', expired: true, advertisedRoutes: ['10.0.0.0/24'], lastSeen: '2026-10-12T11:00:00Z' }),
]

const names = (rows: Device[]) => rows.map((r) => r.name)

describe('boardRows', () => {
  it('sorts by name by default', () => {
    expect(names(boardRows(devices, '', 'all', 'name'))).toEqual(['alice-laptop', 'bob-desktop', 'web-1'])
  })

  it('filters by chip', () => {
    expect(names(boardRows(devices, '', 'online', 'name'))).toEqual(['web-1'])
    expect(names(boardRows(devices, '', 'offline', 'name'))).toEqual(['alice-laptop', 'bob-desktop'])
    expect(names(boardRows(devices, '', 'routes', 'name'))).toEqual(['bob-desktop'])
    expect(names(boardRows(devices, '', 'expired', 'name'))).toEqual(['bob-desktop'])
    expect(names(boardRows(devices, '', 'tagged', 'name'))).toEqual(['web-1'])
  })

  it('filters offline servers (tagged and offline) and keys expiring within 7 days', () => {
    const now = Date.parse('2026-12-07T12:00:00Z')
    const day = 86_400_000
    const set = [
      d({ id: 1, name: 'web-1', online: true, tags: ['tag:server'] }),
      d({ id: 2, name: 'db-1', tags: ['tag:db'] }),
      d({ id: 3, name: 'laptop' }),
      d({ id: 4, name: 'phone', online: true, expiry: new Date(now + 2 * day).toISOString() }),
      d({ id: 5, name: 'later', online: true, expiry: new Date(now + 8 * day).toISOString() }),
      d({ id: 6, name: 'gone', expired: true, expiry: new Date(now - day).toISOString() }),
    ]
    expect(names(boardRows(set, '', 'servers-offline', 'name', now))).toEqual(['db-1'])
    expect(names(boardRows(set, '', 'expiring', 'name', now))).toEqual(['phone'])
  })

  it('searches name, owner, tag and address', () => {
    expect(names(boardRows(devices, 'ALICE', 'all', 'name'))).toEqual(['alice-laptop'])
    expect(names(boardRows(devices, 'prod', 'all', 'name'))).toEqual(['web-1'])
    expect(names(boardRows(devices, '100.64', 'all', 'name'))).toHaveLength(3)
  })

  it('sorts online first, then expired, then name, for status', () => {
    expect(names(boardRows(devices, '', 'all', 'status'))).toEqual(['web-1', 'bob-desktop', 'alice-laptop'])
  })

  it('sorts online devices as most recent for last seen', () => {
    expect(names(boardRows(devices, '', 'all', 'lastSeen'))).toEqual(['web-1', 'bob-desktop', 'alice-laptop'])
  })

  it('does not mutate its input', () => {
    const copy = [...devices]
    boardRows(devices, '', 'all', 'status')
    expect(devices).toEqual(copy)
  })
})

describe('filterFromParam', () => {
  it('starts the board on the filter a link asked for, when the role has that chip', () => {
    expect(fromParam('offline', true)).toBe('offline')
    expect(fromParam('tagged', true)).toBe('tagged')
    expect(fromParam('offline', false)).toBe('offline')
    expect(fromParam('tagged', false)).toBe('all')
    expect(fromParam('online', true)).toBe('online')
    expect(fromParam('servers-offline', true)).toBe('servers-offline')
    expect(fromParam('expiring', true)).toBe('expiring')
    expect(fromParam('expiring', false)).toBe('all')
    expect(fromParam('nope', true)).toBe('all')
    expect(fromParam(null, true)).toBe('all')
  })
})

describe('tagSuggestions', () => {
  it('offers policy tags matching the draft, leaving out chosen ones, at most eight', () => {
    expect(tagSuggestions(['tag:ci', 'tag:prod', 'tag:db'], 'P', ['tag:db'])).toEqual(['tag:prod'])
    expect(tagSuggestions(['tag:ci', 'tag:db'], '', ['tag:db'])).toEqual(['tag:ci'])
    expect(tagSuggestions(Array.from({ length: 12 }, (_, i) => `tag:t${i}`), 'tag', [])).toHaveLength(8)
  })
})

describe('boardGroups', () => {
  const set = [
    d({ id: 1, name: 'web-1', online: true }),
    d({ id: 2, name: 'api-1', online: true }),
    d({ id: 3, name: 'alice-laptop', lastSeen: '2026-10-12T09:00:00Z' }),
    d({ id: 4, name: 'bob-desktop', expired: true, lastSeen: '2026-10-12T11:00:00Z' }),
    d({ id: 5, name: 'carol-phone' }),
  ]
  const groups = (sort: Parameters<typeof boardRows>[3], filter: Parameters<typeof boardRows>[2] = 'all', query = '') =>
    boardGroups(boardRows(set, query, filter, sort), sort)

  it('splits online from offline, offline most recently seen first on Default', () => {
    const g = groups('default')
    expect(names(g.online)).toEqual(['api-1', 'web-1'])
    expect(names(g.offline)).toEqual(['bob-desktop', 'alice-laptop', 'carol-phone'])
  })

  it('applies a chosen sort inside each group', () => {
    expect(names(groups('name').offline)).toEqual(['alice-laptop', 'bob-desktop', 'carol-phone'])
    expect(names(groups('lastSeen').offline)).toEqual(['bob-desktop', 'alice-laptop', 'carol-phone'])
    expect(names(groups('status').offline)).toEqual(['bob-desktop', 'alice-laptop', 'carol-phone'])
    expect(names(groups('name').online)).toEqual(['api-1', 'web-1'])
  })

  it('keeps filters and search: a filter can empty one group', () => {
    expect(groups('default', 'online').offline).toEqual([])
    expect(groups('default', 'offline').online).toEqual([])
    const g = groups('default', 'all', 'alice')
    expect(names(g.offline)).toEqual(['alice-laptop'])
    expect(g.online).toEqual([])
  })

  it('does not reorder the rows it was given', () => {
    const rows = boardRows(set, '', 'all', 'default')
    const before = names(rows)
    boardGroups(rows, 'default')
    expect(names(rows)).toEqual(before)
  })
})

describe('the remembered sort (D1)', () => {
  const memory = () => {
    const m = new Map<string, string>()
    return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), m }
  }

  it('starts on Default, then on what this browser chose', () => {
    const store = memory()
    expect(initialSort(null, store)).toBe('default')
    rememberSort('lastSeen', store)
    expect(initialSort(null, store)).toBe('lastSeen')
  })

  it('lets ?sort= win over the saved choice, and ignores unknown values', () => {
    const store = memory()
    rememberSort('status', store)
    expect(initialSort('name', store)).toBe('name')
    expect(initialSort('bogus', store)).toBe('status')
    expect(sortFromParam('bogus')).toBeNull()
  })

  it('forgets the choice when reset to Default', () => {
    const store = memory()
    rememberSort('name', store)
    rememberSort('default', store)
    expect(store.m.size).toBe(0)
    expect(initialSort(null, store)).toBe('default')
  })

  it('works when storage throws', () => {
    const broken = { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('denied') }, removeItem: () => { throw new Error('denied') } }
    expect(initialSort(null, broken)).toBe('default')
    expect(() => rememberSort('name', broken)).not.toThrow()
  })
})
