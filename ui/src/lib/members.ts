import { userNameProblem } from './userName'

/**
 * A username to start from: the part of the address before the "@", cut down
 * to what Headscale allows in a user name. Empty when nothing usable is left.
 */
export function suggestUsername(email: string): string {
  const local = email.split('@')[0] ?? ''

  return local
    .toLowerCase()
    .replace(/[^\p{L}\p{Nd}._-]/gu, '')
    .replace(/^[^\p{L}]+/u, '')
}

/** Why a member's username would be refused, or null. Headscale's name rule, minus the "@" it allows. */
export function memberUsernameProblem(name: string): string | null {
  if (name.includes('@')) return "A username cannot contain '@'."

  return userNameProblem(name)
}

/** Why an address would be refused, or null. The server checks properly; this only catches the obvious. */
export function memberEmailProblem(email: string): string | null {
  if (email === '') return null

  return /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(email) ? null : 'Enter an e-mail address, like alice@example.com.'
}

/** The Headscale user an account is linked to, as the accounts table names it; null when not linked. */
export function linkedUserName(account: { headscaleUserId?: number }, users: { id: number; name: string }[]): string | null {
  if (account.headscaleUserId === undefined) return null

  return users.find((u) => u.id === account.headscaleUserId)?.name ?? `user ${account.headscaleUserId} (deleted)`
}

/** Whether an edit of a password account's e-mail and name can be saved: a real address, and something changed. */
export function profileReady(before: { email: string; displayName: string }, email: string, displayName: string): boolean {
  const e = email.trim()

  if (e === '' || memberEmailProblem(e) !== null) return false

  // No name means the e-mail stands in for it, as when a member is added.
  return e !== before.email || (displayName.trim() || e) !== before.displayName
}

/** Headscale users that no account is linked to yet: the ones a new member can take over. */
export function linkableUsers<U extends { id: number; name: string; linkedAccountId?: number }>(
  users: U[],
  accounts: { headscaleUserId?: number }[],
): U[] {
  const taken = new Set(accounts.map((a) => a.headscaleUserId).filter((id) => id !== undefined))

  return users.filter((u) => u.linkedAccountId === undefined && !taken.has(u.id)).sort((a, b) => a.name.localeCompare(b.name))
}

/**
 * The oidc block for Headscale's config.yaml. The secret is never known to the
 * browser, so the block says where to find it.
 */
export function headscaleOidcYaml(p: { issuer: string; clientId: string }): string {
  return `oidc:
  issuer: ${p.issuer}
  client_id: ${p.clientId}
  client_secret: <the value of HEADBOARD_OIDC_PROVIDER_SECRET>
  # Headscale starts even when Headboard cannot be reached. It then runs
  # without sign-in until it is restarted.
  only_start_if_oidc_is_available: false
  # Headboard does not verify e-mail addresses. Without this line Headscale
  # stores no e-mail for new users.
  email_verified_required: false
  pkce:
    enabled: true
`
}

export type RoleTone = 'owner' | 'admin' | 'network' | 'neutral'

/**
 * How a role's badge is toned. Each role that can change things has a tone of
 * its own; an auditor and a member, who cannot, stay plain.
 */
export function roleTone(role: string): RoleTone {
  return role === 'owner' ? 'owner' : role === 'admin' ? 'admin' : role === 'network-admin' ? 'network' : 'neutral'
}

