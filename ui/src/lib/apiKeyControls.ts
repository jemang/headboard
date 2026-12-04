export function expiryFromDays(days: string): string | undefined {
  const value = Number(days)

  if (!Number.isSafeInteger(value) || value <= 0) return undefined

  return `${value * 24}h`
}

export function isExpired(expiration?: string): boolean {
  if (!expiration) return false

  const time = Date.parse(expiration)

  return Number.isFinite(time) && time <= Date.now()
}

export const API_KEY_WARN_DAYS = 14
export const API_KEY_URGENT_DAYS = 3

/**
 * How close a key is to its expiration: `none` (no expiry), `ok`, `soon`
 * (under API_KEY_WARN_DAYS), `urgent` (under API_KEY_URGENT_DAYS), `expired`.
 */
export type ApiKeyLifetimeState = 'none' | 'ok' | 'soon' | 'urgent' | 'expired'

export interface ApiKeyLifetime {
  state: ApiKeyLifetimeState
  /** short phrase for the key row: "23 days left", "expires in 3 hours", "expired 5 days ago" */
  label: string
  /** milliseconds until expiry; negative once expired, undefined with no expiry */
  remainingMs?: number
}

const HOUR = 3_600_000
const DAY = 24 * HOUR

const plural = (n: number, unit: string) => `${n} ${unit}${n === 1 ? '' : 's'}`

/** Pure: `now` is passed in so the boundaries are testable. A missing or unreadable expiration means no expiry. */
export function apiKeyLifetime(expiration: string | undefined, now: number): ApiKeyLifetime {
  const time = expiration ? Date.parse(expiration) : Number.NaN
  if (!Number.isFinite(time)) return { state: 'none', label: 'no expiry' }

  const remainingMs = time - now

  if (remainingMs <= 0) {
    const ago = -remainingMs
    const label = ago >= DAY ? `expired ${plural(Math.floor(ago / DAY), 'day')} ago`
      : ago >= HOUR ? `expired ${plural(Math.floor(ago / HOUR), 'hour')} ago`
      : 'expired just now'
    return { state: 'expired', label, remainingMs }
  }

  const label = remainingMs >= DAY ? `${plural(Math.floor(remainingMs / DAY), 'day')} left`
    : remainingMs >= HOUR ? `expires in ${plural(Math.floor(remainingMs / HOUR), 'hour')}`
    : 'expires in under an hour'
  const state: ApiKeyLifetimeState = remainingMs < API_KEY_URGENT_DAYS * DAY ? 'urgent'
    : remainingMs < API_KEY_WARN_DAYS * DAY ? 'soon'
    : 'ok'

  return { state, label, remainingMs }
}

/** The key row's tone: danger when expired or under 3 days, warn under 14 days. */
export function lifetimeTone(state: ApiKeyLifetimeState): 'danger' | 'warn' | undefined {
  if (state === 'expired' || state === 'urgent') return 'danger'

  return state === 'soon' ? 'warn' : undefined
}
