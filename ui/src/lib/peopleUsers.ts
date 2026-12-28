import type { Account, TailnetUser } from './api'

export type UserFilter = 'all' | 'devices' | 'none' | 'unlinked'

export const USER_FILTERS: { id: UserFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'devices', label: 'With devices' },
  { id: 'none', label: 'No devices' },
  { id: 'unlinked', label: 'Not linked' },
]

/**
 * The Headscale users to list: those matching the search (name, display name
 * or e-mail) and the filter, the ones owning the most devices first and names
 * in order within the same count. A tailnet collects users that own nothing
 * (service names, people who left); sorted this way they sink to the bottom.
 */
export function listUsers(users: TailnetUser[], accounts: Account[], query: string, filter: UserFilter): TailnetUser[] {
  const q = query.trim().toLowerCase()
  const linked = new Set(accounts.flatMap((a) => (a.headscaleUserId === undefined ? [] : [a.headscaleUserId])))

  return users
    .filter((u) => q === '' || [u.name, u.displayName ?? '', u.email ?? ''].some((v) => v.toLowerCase().includes(q)))
    .filter((u) =>
      filter === 'devices' ? u.devices > 0
        : filter === 'none' ? u.devices === 0
          : filter === 'unlinked' ? !linked.has(u.id)
            : true)
    .sort((a, b) => b.devices - a.devices || a.name.localeCompare(b.name))
}

/** One row of the People page: an account and the Headscale user it is linked to, if any. */
export interface Person {
  account: Account
  /** Null for an account with no Headscale user, or one whose user was deleted. */
  user: TailnetUser | null
}

export type PeopleFilter = 'all' | 'devices' | 'none'

export const PEOPLE_FILTERS: { id: PeopleFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'devices', label: 'With devices' },
  { id: 'none', label: 'No devices' },
]

const personName = (p: Person) => p.account.displayName || p.account.email

/**
 * The people to list: each account with its Headscale user, matching the
 * search (name, e-mail, username or the user's name) and the filter. The ones
 * owning the most devices come first, names in order within the same count.
 */
export function listPeople(accounts: Account[], users: TailnetUser[], query: string, filter: PeopleFilter): Person[] {
  const q = query.trim().toLowerCase()
  const byID = new Map(users.map((u) => [u.id, u]))
  const devices = (p: Person) => p.user?.devices ?? 0

  return accounts
    .map((account): Person => ({ account, user: (account.headscaleUserId !== undefined && byID.get(account.headscaleUserId)) || null }))
    .filter((p) =>
      q === '' ||
      [p.account.displayName, p.account.email, p.account.username ?? '', p.user?.name ?? ''].some((v) => (v ?? '').toLowerCase().includes(q)))
    .filter((p) => (filter === 'devices' ? devices(p) > 0 : filter === 'none' ? devices(p) === 0 : true))
    .sort((a, b) => devices(b) - devices(a) || personName(a).localeCompare(personName(b)))
}

/**
 * The Headscale users no account is linked to: service users, users made with
 * the Headscale command line, people who left. Most devices first.
 */
export function usersWithoutAccount(accounts: Account[], users: TailnetUser[]): TailnetUser[] {
  return listUsers(users, accounts, '', 'unlinked')
}

