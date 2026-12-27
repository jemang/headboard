import type { Account, ApiKey, AppNotification, Device } from './api'
import { apiKeyLifetime, type ApiKeyLifetime } from './apiKeyControls'
import { EXPIRING_DAYS, expiresSoon, isOfflineServer } from './board'

/**
 * The admin dashboard: one page that says what needs a person and how the
 * tailnet is doing, from data the app already loads. Nothing here is fetched
 * or kept on its own; every number links to the page that has the detail.
 */

const DAY = 24 * 60 * 60 * 1000

export { EXPIRING_DAYS }
/** Rows in each short list before "See all". */
export const SHORT_LIST = 5
export const RECENT_ACTIVITY = 8
export const RECENT_NOTIFICATIONS = 5

/** Roles that see the whole tailnet get the dashboard: owner, admin, network admin and auditor. Members do not. */
export function hasDashboard(capabilities: string[]): boolean {
  return capabilities.includes('view:all')
}

/** Where a signed-in account lands: the dashboard when it has one, else its devices. */
export function landingPath(capabilities: string[]): string {
  return hasDashboard(capabilities) ? '/dashboard' : '/devices'
}

export interface DashboardCards {
  devices: boolean
  people: boolean
  apiKey: boolean
  email: boolean
  activity: boolean
  notifications: boolean
}

/**
 * Which cards a role sees. Each one maps to the capability its API route
 * checks, so a card that is hidden never fires a call that would answer 403.
 */
export function dashboardCards(capabilities: string[]): DashboardCards {
  const can = (c: string) => capabilities.includes(c)

  return {
    devices: can('view:all'),
    people: can('manage:users'),
    apiKey: can('manage:keys'),
    email: can('manage:keys'),
    activity: can('view:audit'),
    notifications: can('manage:keys'),
  }
}

export interface DeviceStats {
  total: number
  online: number
  offline: number
  /** Devices marked important that are offline. Same set as the board's "Important offline" filter. */
  offlineServers: Device[]
  /** Keys that expire within EXPIRING_DAYS and have not expired yet. Same set as the board's "Expiring soon" filter. */
  expiring: Device[]
}

const HOUR = 60 * 60 * 1000

/**
 * "expires in 2 days", worded by the same rules as the server's notification
 * titles (internal/alerts duration): whole days from 48 hours, whole hours
 * from 2 hours, else minutes. One calculation, so a device reads the same in
 * the list and in its notification.
 */
export function expiresIn(iso: string, now: number): string {
  const ms = Date.parse(iso) - now
  const plural = (n: number, unit: string) => `${n} ${unit}${n === 1 ? '' : 's'}`
  const span = ms >= 48 * HOUR ? plural(Math.floor(ms / DAY), 'day')
    : ms >= 2 * HOUR ? plural(Math.floor(ms / HOUR), 'hour')
    : plural(Math.max(Math.floor(ms / 60000), 1), 'minute')

  return `expires in ${span}`
}

export function deviceStats(devices: Device[], now: number): DeviceStats {
  const online = devices.filter((d) => d.online).length
  const seen = (d: Device) => (d.lastSeen ? Date.parse(d.lastSeen) : 0)

  const offlineServers = devices
    .filter(isOfflineServer)
    // most recently offline first: a fresh outage matters more than a server
    // that has been off for weeks
    .sort((a, b) => seen(b) - seen(a) || a.name.localeCompare(b.name))

  const expiring = devices
    .filter((d) => expiresSoon(d, now))
    .sort((a, b) => Date.parse(a.expiry ?? '') - Date.parse(b.expiry ?? '') || a.name.localeCompare(b.name))

  return { total: devices.length, online, offline: devices.length - online, offlineServers, expiring }
}

export function peopleStats(accounts: Account[]): { total: number; pending: number } {
  return { total: accounts.length, pending: accounts.filter((a) => a.admission === 'pending').length }
}

/**
 * Headscale users, counted apart from accounts: an account signs in to
 * Headboard, a user owns devices, and a tailnet usually has more users than
 * accounts. One tile for both read as a wrong total.
 */
export function userStats(users: { devices: number }[]): { total: number; withDevices: number } {
  return { total: users.length, withDevices: users.filter((u) => u.devices > 0).length }
}

/**
 * Time left on the key Headboard itself uses (the protected one). Null when
 * Headscale lists no such key, e.g. a key minted outside Headboard.
 */
export function headboardKey(keys: ApiKey[], now: number): ApiKeyLifetime | null {
  const own = keys.find((k) => k.protected)

  return own ? apiKeyLifetime(own.expiration, now) : null
}

/** Open notifications only, newest first, at most RECENT_NOTIFICATIONS. */
export function openNotifications(list: AppNotification[]): AppNotification[] {
  return list.filter((n) => !n.resolvedAt).slice(0, RECENT_NOTIFICATIONS)
}

export type Tone = 'ok' | 'warn' | 'danger' | undefined

/** The tile tone for a count that should be zero. */
export function countTone(n: number, bad: 'warn' | 'danger' = 'warn'): Tone {
  return n > 0 ? bad : undefined
}

/** The line under the "Important offline" count; with none marked it says how to mark one. */
export function offlineServersNote(count: number | undefined, marked?: number): string {
  if (marked === 0) return 'none marked important'

  return count === 0 ? 'all marked devices are online' : count === 1 ? 'marked device offline' : 'marked devices offline'
}
