import type { PreAuthKey } from './api'

export type PreAuthKeyState = 'active' | 'used' | 'expired'

/**
 * Whether a key can still enrol a device. Expired keys cannot, and neither can
 * a single-use key that was already used: Headscale refuses it with "authkey
 * already used". A reusable key stays active after use. An unreadable expiry
 * counts as active, the safe side for a risk count. The server's
 * revoke-active and the pre-auth alerts use the same rule.
 */
export function preAuthKeyState(key: PreAuthKey, now = new Date()): PreAuthKeyState {
  if (key.expiry) {
    const expiry = Date.parse(key.expiry)
    if (Number.isFinite(expiry) && expiry <= now.getTime()) return 'expired'
  }
  if (key.used && !key.reusable) return 'used'

  return 'active'
}

export function preAuthHardening(keys: PreAuthKey[], now = new Date()) {
  const active = keys.filter((key) => preAuthKeyState(key, now) === 'active')
  return { active, compliant: active.length === 0 }
}

/**
 * The Keys page subtitle, from the real key list: Headboard never creates
 * pre-auth keys, but keys made with the Headscale CLI can still exist.
 */
export function preAuthSummary(admin: boolean, loaded: boolean, active: number): string {
  const base = 'Every device requires explicit approval.'
  if (!admin || !loaded) return base
  if (active === 0) return `${base} Headboard does not create pre-auth keys, and none can enrol a device.`

  return `Headboard does not create pre-auth keys, but ${active} made elsewhere can still enrol a device without approval. Revoke ${active === 1 ? 'it' : 'them'} below.`
}
