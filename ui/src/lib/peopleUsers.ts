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
