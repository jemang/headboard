import type { Me } from './api'

export type AccountTab = 'profile' | 'security' | 'notifications'

/**
 * The Account page's tabs for this account. A tab with nothing in it for the
 * role is not listed: notification settings are for owners and admins only
 * (manage:keys), the same rule as before the page had tabs.
 */
export function accountTabs(me: Pick<Me, 'capabilities'>): { id: AccountTab; label: string }[] {
  const tabs: { id: AccountTab; label: string }[] = [
    { id: 'profile', label: 'Profile' },
    { id: 'security', label: 'Security' },
  ]
  if (me.capabilities.includes('manage:keys')) tabs.push({ id: 'notifications', label: 'Notifications' })

  return tabs
}

// Anchors that pointed at sections before the page had tabs, so old links
// still land on the right tab.
const ALIASES: Record<string, AccountTab> = { password: 'security', passkeys: 'security', pin: 'security', sudo: 'security', role: 'profile' }

/**
 * Which tab a link opens: `#notifications` or `?tab=notifications`, the hash
 * first. Anything unknown, or a tab this account does not have, opens Profile.
 */
export function pickAccountTab(hash: string, search: URLSearchParams, tabs: readonly { id: AccountTab }[]): AccountTab {
  for (const raw of [hash, search.get('tab') ?? '']) {
    const want = raw.replace(/^#/, '').toLowerCase()
    const id = (ALIASES[want] ?? want) as AccountTab
    if (tabs.some((t) => t.id === id)) return id
  }

  return 'profile'
}

export type SecuritySection = 'password' | 'passkeys' | 'pin'

/**
 * The Security tab's sub-tabs for this account: Passkeys only while the
 * feature is on, Sudo PIN only for an account that has one.
 */
export function securitySections(me: Pick<Me, 'pinSet'>, passkeysEnabled: boolean): { id: SecuritySection; label: string }[] {
  const sections: { id: SecuritySection; label: string }[] = [{ id: 'password', label: 'Password' }]
  if (passkeysEnabled) sections.push({ id: 'passkeys', label: 'Passkeys' })
  if (me.pinSet) sections.push({ id: 'pin', label: 'Sudo PIN' })

  return sections
}

/** Which sub-tab a link opens (`#passkeys`, `#pin`, the older `#sudo`); the first one otherwise. */
export function pickSecuritySection(hash: string, sections: readonly { id: SecuritySection }[]): SecuritySection {
  const want = hash.replace(/^#/, '').toLowerCase()
  const id = (want === 'sudo' ? 'pin' : want) as SecuritySection

  return sections.some((x) => x.id === id) ? id : sections[0].id
}

/** How this account signs in, in words. */
export function signInMethod(me: Pick<Me, 'local'>): string {
  return me.local ? 'Password (local account)' : 'Identity provider (OIDC)'
}

/** Up to two initials for the profile badge; never empty. */
export function initials(name: string, email: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  const from = words.length > 1 ? words[0][0] + words[words.length - 1][0] : (words[0] ?? email.split('@')[0] ?? '?').slice(0, 2)

  return (from || '?').toUpperCase()
}
