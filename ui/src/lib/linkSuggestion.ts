import type { Account, TailnetUser } from './api'

/**
 * The Headscale user an unlinked account most likely is: the one with the same
 * e-mail, else the one named like the e-mail's local part (alice@… → alice).
 * Only a single, not-yet-linked match counts; anything ambiguous suggests
 * nothing rather than guessing.
 */
export function linkSuggestion(account: Account, users: TailnetUser[]): TailnetUser | null {
  if (account.headscaleUserId != null) return null
  const free = users.filter((u) => u.linkedAccountId == null)
  const email = account.email.trim().toLowerCase()
  if (email === '') return null

  const byEmail = free.filter((u) => u.email?.toLowerCase() === email)
  if (byEmail.length === 1) return byEmail[0]
  if (byEmail.length > 1) return null

  const local = email.split('@')[0]
  const byName = free.filter((u) => u.name.toLowerCase() === local)

  return byName.length === 1 ? byName[0] : null
}
