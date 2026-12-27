import type { AuditDay, Device } from './api'

/**
 * The dashboard's charts, as numbers. Everything here is derived from what the
 * page already loads (the device list) or from the per-day counts the server
 * keeps, so a chart can never disagree with the list it links to.
 */

export interface Share {
  id: string
  label: string
  value: number
}

const DAY = 86_400_000

/** Devices by state: online, offline, and offline with an expired key. */
export function fleetShares(devices: Device[]): Share[] {
  const online = devices.filter((d) => d.online).length
  const expired = devices.filter((d) => !d.online && d.expired).length

  return [
    { id: 'online', label: 'Online', value: online },
    { id: 'offline', label: 'Offline', value: devices.length - online - expired },
    { id: 'expired', label: 'Key expired', value: expired },
  ]
}

/** "1.106.4-t88274021a" as "1.106": patch releases and build ids are noise in a count. */
export function versionGroup(version: string | undefined): string {
  const m = /^v?(\d+)\.(\d+)/.exec(version ?? '')

  return m ? `${m[1]}.${m[2]}` : ''
}

/** Devices per Tailscale minor version, newest version first; devices that report none come last as "Not reported". */
export function versionCounts(devices: Device[]): Share[] {
  const counts = new Map<string, number>()
  for (const d of devices) {
    const g = versionGroup(d.clientVersion)
    counts.set(g, (counts.get(g) ?? 0) + 1)
  }

  const num = (g: string) => g.split('.').map(Number)
  const known = [...counts.entries()]
    .filter(([g]) => g !== '')
    .sort(([a], [b]) => num(b)[0] - num(a)[0] || num(b)[1] - num(a)[1])
    .map(([g, value]) => ({ id: g, label: g, value }))
  const unknown = counts.get('') ?? 0

  return unknown > 0 ? [...known, { id: 'unknown', label: 'Not reported', value: unknown }] : known
}

/** How long ago each device was last seen, as five buckets from "now" to "over 30 days". */
export function lastSeenBuckets(devices: Device[], now: number): Share[] {
  const buckets = [
    { id: 'now', label: 'Online now', value: 0 },
    { id: 'day', label: 'Within a day', value: 0 },
    { id: 'week', label: '1 to 7 days', value: 0 },
    { id: 'month', label: '7 to 30 days', value: 0 },
    { id: 'older', label: 'Over 30 days', value: 0 },
  ]

  for (const d of devices) {
    // A device that never reported in is as stale as it gets.
    const age = d.online ? -1 : d.lastSeen ? now - Date.parse(d.lastSeen) : Number.POSITIVE_INFINITY
    const i = age < 0 ? 0 : age <= DAY ? 1 : age <= 7 * DAY ? 2 : age <= 30 * DAY ? 3 : 4
    buckets[i].value += 1
  }

  return buckets
}

const localDay = (t: number) => {
  const d = new Date(t)

  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** The last `days` local days, oldest first, with zeroes for the days the server left out. */
export function fillDays(counted: AuditDay[], days: number, now: number): AuditDay[] {
  const by = new Map(counted.map((d) => [d.day, d]))
  const today = new Date(now)
  const out: AuditDay[] = []

  for (let i = days - 1; i >= 0; i--) {
    // Noon, so a daylight-saving shift cannot move the date.
    const day = localDay(new Date(today.getFullYear(), today.getMonth(), today.getDate() - i, 12).getTime())
    out.push(by.get(day) ?? { day, changes: 0, signIns: 0, failedSignIns: 0 })
  }

  return out
}

/** A round axis top at or above n: 4, 5, 10, 20, 50, 100, 200… and never below 4, so a quiet chart still has a scale. */
export function niceMax(n: number): number {
  if (n <= 4) return 4
  const pow = 10 ** Math.floor(Math.log10(n))
  const lead = n / pow

  return (lead <= 1 ? 1 : lead <= 2 ? 2 : lead <= 5 ? 5 : 10) * pow
}

/** "Dec 14" for an axis tick or a tooltip, from YYYY-MM-DD. */
export function dayTick(day: string, long = false): string {
  const [y, m, d] = day.split('-').map(Number)

  return new Date(y, m - 1, d).toLocaleDateString(undefined, long ? { weekday: 'short', month: 'short', day: 'numeric' } : { month: 'short', day: 'numeric' })
}
