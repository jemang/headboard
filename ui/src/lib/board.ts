import type { Device } from './api'
import { compareVersions } from './clientVersion'

export type DeviceFilter = 'all' | 'online' | 'offline' | 'routes' | 'expiring' | 'expired' | 'tagged' | 'servers-offline'
export type DeviceSort = 'default' | 'name' | 'lastSeen' | 'owner' | 'version'

export const FILTERS: { id: DeviceFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'online', label: 'Online' },
  { id: 'offline', label: 'Offline' },
  { id: 'routes', label: 'Routes pending' },
  { id: 'expiring', label: 'Expiring soon' },
  { id: 'expired', label: 'Expired' },
  { id: 'tagged', label: 'Tagged' },
  { id: 'servers-offline', label: 'Important offline' },
]

const DAY = 24 * 60 * 60 * 1000

/** How far ahead a device key counts as expiring soon (the dashboard uses the same window). */
export const EXPIRING_DAYS = 7

/**
 * A device someone marked important, now offline. Only these are worth a
 * notice: a tag says what a device is, not that it must never sleep.
 */
export const isOfflineServer = (d: Device) => !d.online && d.important === true

/** A key that expires within EXPIRING_DAYS and has not expired yet. */
export function expiresSoon(d: Device, now: number): boolean {
  if (d.expired || !d.expiry) return false
  const t = Date.parse(d.expiry)

  return Number.isFinite(t) && t > now && t - now <= EXPIRING_DAYS * DAY
}

export const SORTS: { id: DeviceSort; label: string }[] = [
  // Online by name, offline by last seen: see boardGroups.
  { id: 'default', label: 'Default' },
  { id: 'name', label: 'Name' },
  // The board is always split into online and offline, so a sort orders the
  // rows inside each group. Every option must differ from Default there: a
  // "Status" sort and a newest-first "Last seen" both left the board as it
  // was, and read as a control that did nothing.
  { id: 'lastSeen', label: 'Longest offline' },
  { id: 'owner', label: 'Owner' },
  { id: 'version', label: 'Oldest Tailscale version' },
]

/**
 * The filter a link asked for with ?filter=, as the board's starting filter
 * (the dashboard's tiles link here). Anything unknown, or a filter the role's
 * chips do not offer, starts on All.
 */
export function filterFromParam(value: string | null, admin: boolean): DeviceFilter {
  const hit = FILTERS.find((f) => f.id === value)?.id
  if (!hit) return 'all'
  if (!admin && hit !== 'online' && hit !== 'offline') return 'all'

  return hit
}

const pendingRoutes = (d: Device) => (d.advertisedRoutes ?? []).some((r) => !(d.approvedRoutes ?? []).includes(r))

const keep: Record<DeviceFilter, (d: Device, now: number) => boolean> = {
  all: () => true,
  online: (d) => d.online,
  offline: (d) => !d.online,
  routes: pendingRoutes,
  expiring: expiresSoon,
  expired: (d) => d.expired,
  tagged: (d) => (d.tags ?? []).length > 0,
  'servers-offline': isOfflineServer,
}

const byName = (a: Device, b: Device) => a.name.localeCompare(b.name)
const seen = (d: Device) => (d.online ? Number.POSITIVE_INFINITY : d.lastSeen ? Date.parse(d.lastSeen) : 0)

/** Most recently seen first: the Default order of the offline group. */
const recentFirst = (a: Device, b: Device) => (seen(b) - seen(a)) || byName(a, b)

const order: Record<DeviceSort, (a: Device, b: Device) => number> = {
  default: byName,
  name: byName,
  // Stale first: never seen, then the longest offline. Infinity - Infinity is
  // NaN for two online devices; fall through to name.
  lastSeen: (a, b) => (seen(a) - seen(b)) || byName(a, b),
  // Owners A to Z, then tagged devices (which have none), each by name.
  owner: (a, b) => Number(!a.owner) - Number(!b.owner) || (a.owner ?? '').localeCompare(b.owner ?? '') || byName(a, b),
  // Oldest client first: those are the ones to upgrade.
  version: (a, b) => compareVersions(a.clientVersion, b.clientVersion) || byName(a, b),
}

/**
 * The rows the board shows. Name order only moves a row when a name or the
 * set of devices changes; Last seen and Status re-order on live updates, which
 * is why they are opt-in.
 */
export function boardRows(devices: Device[], query: string, filter: DeviceFilter, sort: DeviceSort, now = Date.now()): Device[] {
  const q = query.trim().toLowerCase()

  return devices
    .filter((d) => keep[filter](d, now))
    .filter((d) => q === ''
      || d.name.toLowerCase().includes(q)
      || (d.owner ?? '').toLowerCase().includes(q)
      || (d.tags ?? []).some((t) => t.toLowerCase().includes(q))
      || d.ips.some((ip) => ip.includes(q))
      || (d.clientVersion ?? '').startsWith(q))
    .sort(order[sort])
}

/** A ?sort= value, or null when it names no sort. */
export function sortFromParam(value: string | null): DeviceSort | null {
  return SORTS.find((o) => o.id === value)?.id ?? null
}

const SORT_KEY = 'headboard:devices-sort'

type SortStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

const storage = (): SortStorage | undefined => {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

/**
 * The board's starting sort: ?sort= when it names one (a link wins), else the
 * one this browser last chose, else Default.
 */
export function initialSort(param: string | null, store: SortStorage | undefined = storage()): DeviceSort {
  let saved: string | null = null
  try {
    saved = store?.getItem(SORT_KEY) ?? null
  } catch {
    // Storage disabled: the board still works, it just forgets.
  }

  return sortFromParam(param) ?? sortFromParam(saved) ?? 'default'
}

/** Remembers a sort for this browser; Default is stored as nothing. */
export function rememberSort(sort: DeviceSort, store: SortStorage | undefined = storage()) {
  try {
    if (sort === 'default') store?.removeItem(SORT_KEY)
    else store?.setItem(SORT_KEY, sort)
  } catch {
    // As above: not remembered, nothing else breaks.
  }
}

export type DeviceGroups = { online: Device[]; offline: Device[] }

/**
 * The board's rows split into online and offline, each keeping the chosen
 * order. On Default the offline group runs most recently seen first: the
 * machine that just dropped is the one an operator is looking for.
 */
export function boardGroups(rows: Device[], sort: DeviceSort): DeviceGroups {
  const online = rows.filter((d) => d.online)
  const offline = rows.filter((d) => !d.online)
  if (sort === 'default') offline.sort(recentFirst)

  return { online, offline }
}

/**
 * The order of one group, in words beside its title, so a chosen sort is
 * visible even when it moves few rows. Nothing for an empty group, or for the
 * online group on Default and Longest offline, where the order is by name.
 */
export function groupOrderNote(sort: DeviceSort, online: boolean, count: number): string | undefined {
  if (count === 0) return undefined
  if (sort === 'owner') return 'by owner'
  if (sort === 'version') return 'oldest Tailscale first'
  if (sort === 'name') return 'by name'
  if (online) return undefined

  return sort === 'lastSeen' ? 'longest offline first' : 'most recently seen first'
}

/** Policy tags for the tag editor: matching the draft, not already chosen, at most 8. */
export function tagSuggestions(known: string[], draft: string, chosen: string[]): string[] {
  const q = draft.trim().toLowerCase()

  return known.filter((t) => t.toLowerCase().includes(q) && !chosen.includes(t)).slice(0, 8)
}

/**
 * The routes a table row has room for. A router can advertise dozens; all of
 * them in one row push the table past the screen. Two are shown and the rest
 * are a count, except that a single leftover is shown as itself: a count would
 * take as much room and say less.
 */
export function routeChips(routes: string[], max = 2): { shown: string[]; more: string[] } {
  if (routes.length <= max + 1) return { shown: routes, more: [] }

  return { shown: routes.slice(0, max), more: routes.slice(max) }
}

