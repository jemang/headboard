import type { Account, TailnetUser } from './api'

export interface UserLink {
  /** The Headboard account that signs in as this user, if any. */
  account?: Account
  /** Short label for the list column. */
  label: string
  ok: boolean
}

/**
 * Who signs in as a Headscale user. A link made in Headboard is the truth
 * when there is one; Headscale's own OIDC identity (providerId) is only how
 * a link can happen by itself on first sign-in, and a link made by hand never
 * sets it, so it must not decide the "linked" wording.
 */
export function userLink(user: TailnetUser, accounts: Account[]): UserLink {
  const account = accounts.find((a) => a.headscaleUserId === user.id)
    ?? (user.linkedAccountId === undefined ? undefined : accounts.find((a) => a.id === user.linkedAccountId))

  if (account) return { account, label: `linked to ${account.email}`, ok: true }
  if (user.providerId) return { label: 'links on first sign-in', ok: true }

  return { label: 'not linked — no OIDC identity, link by hand', ok: false }
}

/**
 * An unlinked user is only worth amber when it owns devices: a CLI-made user
 * with nothing on it waits on nobody, so it stays grey (Absent Is Grey).
 */
export function linkNeedsAttention(link: UserLink, devices: number): boolean {
  return !link.ok && devices > 0
}
