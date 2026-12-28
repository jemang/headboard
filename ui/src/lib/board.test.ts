import { describe, expect, it } from 'vitest'
import type { Device } from './api'
import { boardGroups, boardRows, groupOrderNote, initialSort, rememberSort, routeChips, sortFromParam, filterFromParam as fromParam, tagSuggestions } from './board'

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

  it('filters important devices that are offline, and keys expiring within 7 days', () => {
    const now = Date.parse('2026-12-07T12:00:00Z')
    const day = 86_400_000
    const set = [
      d({ id: 1, name: 'web-1', online: true, tags: ['tag:server'], important: true }),
      d({ id: 2, name: 'db-1', important: true }),
      // tagged and offline, but nobody marked it: not reported
      d({ id: 3, name: 'laptop', tags: ['tag:db'] }),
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

  it('sorts by owner, with tagged devices (no owner) last', () => {
    expect(names(boardRows(devices, '', 'all', 'owner'))).toEqual(['alice-laptop', 'bob-desktop', 'web-1'])
  })

  it('puts the longest offline first for Longest offline, online devices last', () => {
    expect(names(boardRows(devices, '', 'all', 'lastSeen'))).toEqual(['alice-laptop', 'bob-desktop', 'web-1'])
  })

  it('does not mutate its input', () => {
    const copy = [...devices]
    boardRows(devices, '', 'all', 'owner')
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
    // never seen first, then the one seen longest ago
    expect(names(groups('lastSeen').offline)).toEqual(['carol-phone', 'alice-laptop', 'bob-desktop'])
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
    rememberSort('owner', store)
    expect(initialSort('name', store)).toBe('name')
    expect(initialSort('bogus', store)).toBe('owner')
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

// The board is always split into online and offline, so a sort only shows
// inside each group. Two options used to leave both groups exactly as Default
// had them, and the control looked broken.
describe('every sort changes the board', () => {
  const set = [
    d({ id: 1, name: 'web-1', online: true, owner: 'bob@example.com', clientVersion: '1.106.4' }),
    d({ id: 2, name: 'api-1', online: true, owner: 'alice@example.com', clientVersion: '1.80.0' }),
    d({ id: 3, name: 'zed-laptop', owner: 'alice@example.com', lastSeen: '2026-10-12T11:00:00Z', clientVersion: '1.106.4' }),
    d({ id: 4, name: 'bob-desktop', owner: 'bob@example.com', lastSeen: '2026-10-10T09:00:00Z', clientVersion: '1.90.0' }),
  ]
  const board = (sort: Parameters<typeof boardRows>[3]) => {
    const g = boardGroups(boardRows(set, '', 'all', sort), sort)

    return `${names(g.online).join(',')} | ${names(g.offline).join(',')}`
  }

  it('orders differently from Default for each option', () => {
    const base = board('default')
    expect(base).toBe('api-1,web-1 | zed-laptop,bob-desktop')
    for (const sort of ['name', 'lastSeen', 'version'] as const) expect(board(sort), sort).not.toBe(base)
    expect(board('lastSeen')).toBe('api-1,web-1 | bob-desktop,zed-laptop')
    expect(board('version')).toBe('api-1,web-1 | bob-desktop,zed-laptop')
    expect(board('owner')).toBe('api-1,web-1 | zed-laptop,bob-desktop')
  })

  it('says each group\'s order beside its title', () => {
    expect(groupOrderNote('default', true, 3)).toBeUndefined()
    expect(groupOrderNote('default', false, 3)).toBe('most recently seen first')
    expect(groupOrderNote('lastSeen', false, 3)).toBe('longest offline first')
    expect(groupOrderNote('owner', true, 3)).toBe('by owner')
    expect(groupOrderNote('version', true, 3)).toBe('oldest Tailscale first')
    expect(groupOrderNote('name', false, 0)).toBeUndefined()
  })
})

describe('routeChips', () => {
  it('shows every route while they are few', () => {
    expect(routeChips([])).toEqual({ shown: [], more: [] })
    expect(routeChips(['198.51.100.0/24', '203.0.113.0/24'])).toEqual({ shown: ['198.51.100.0/24', '203.0.113.0/24'], more: [] })
  })

  it('does not hide a single route behind a count', () => {
    const three = ['198.51.100.0/24', '203.0.113.0/24', '192.0.2.5/32']
    expect(routeChips(three)).toEqual({ shown: three, more: [] })
  })

  it('keeps a long list to two routes and the rest as a count', () => {
    const many = ['198.51.100.0/24', '192.0.2.1/32', '192.0.2.2/32', '192.0.2.3/32', '192.0.2.4/32']
    const got = routeChips(many)
    expect(got.shown).toEqual(['198.51.100.0/24', '192.0.2.1/32'])
    expect(got.more).toEqual(['192.0.2.2/32', '192.0.2.3/32', '192.0.2.4/32'])
  })
})
