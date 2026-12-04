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
const ALIASES: Record<string, AccountTab> = { password: 'security', pin: 'security', sudo: 'security', role: 'profile' }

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
