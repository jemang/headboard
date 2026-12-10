import type { TailnetUser } from './api'

/**
 * Headscale allows two users to share a name once one has an OIDC provider
 * identifier — most often a user made by hand (in Headboard or with the CLI)
 * and the same person signing in through the identity provider later. Flag
 * it: policy tokens like "name@" become ambiguous and Headscale refuses to
 * compile the policy while both exist.
 */
export function duplicateUserNames(users: TailnetUser[]): Set<string> {
  const counts = new Map<string, number>()

  for (const u of users) {
    const key = u.name.toLowerCase()
    counts.set(key, (counts.get(key) ?? 0) + 1)
  }

  return new Set([...counts].filter(([, count]) => count > 1).map(([name]) => name))
}

/** A same-name pair the server can merge: the hand-made user goes, the one
 *  from the identity provider stays. Mirrors usermerge.Duplicate.Pair. */
export interface MergePair {
  keep: TailnetUser
  remove: TailnetUser
}

/** Every mergeable pair, in name order. A name shared by three users, by two
 *  from the identity provider or by two hand-made ones is not a pair. */
export function mergePairs(users: TailnetUser[]): MergePair[] {
  const groups = new Map<string, TailnetUser[]>()
  for (const u of users) {
    const key = u.name.toLowerCase()
    groups.set(key, [...(groups.get(key) ?? []), u])
  }

  const pairs: MergePair[] = []
  for (const [, group] of [...groups].sort(([a], [b]) => a.localeCompare(b))) {
    if (group.length !== 2) continue
    const fromProvider = group.filter((u) => u.providerId)
    if (fromProvider.length !== 1) continue
    pairs.push({ keep: fromProvider[0], remove: group.find((u) => !u.providerId)! })
  }

  return pairs
}

/** What to do about a duplicate name, said from this user's side; empty when
 *  the name is unique. */
export function duplicateAdvice(user: TailnetUser, users: TailnetUser[]): string {
  const same = users.filter((u) => u.name.toLowerCase() === user.name.toLowerCase())
  if (same.length < 2) return ''

  const pair = mergePairs(same)[0]
  if (pair?.remove.id === user.id) {
    return `Made by hand; ${pair.keep.name} from the identity provider has the same name. Merge this user into it so policy rules naming ${user.name}@ work again.`
  }
  if (pair?.keep.id === user.id) {
    return `A hand-made user has the same name. Merge it into this one so policy rules naming ${user.name}@ work again.`
  }

  return `${same.length} users share this name, so policy rules naming ${user.name}@ fail. Rename one, or delete the one nobody uses.`
}

/** The text for a user in a select. A name shared with another user gets
 *  where it came from and its e-mail or id, so the two can be told apart. */
export function userOptionLabel(user: TailnetUser, users: TailnetUser[]): string {
  const shared = users.some((u) => u.id !== user.id && u.name.toLowerCase() === user.name.toLowerCase())
  if (!shared) return user.name

  const origin = user.providerId ? 'OIDC' : 'hand-made'
  return `${user.name} (${origin}, ${user.email || `id ${user.id}`})`
}

/** Why Reassign cannot put a device on this user, or '' when it can: while two
 *  users share the exact name, Headscale v0.29.3 registers by name and refuses
 *  a name that is not unique. */
export function reassignBlocked(user: TailnetUser | undefined, users: TailnetUser[]): string {
  if (!user) return ''
  const n = users.filter((u) => u.name === user.name).length
  if (n < 2) return ''

  const head = `Headscale registers a device by user name, and ${n} users are named ${user.name}, so Reassign cannot pick one.`
  return user.providerId
    ? `${head} Instead, on the device run tailscale up --force-reauth and sign in with the identity provider as ${user.name}; that puts it on this user. Then merge the hand-made ${user.name} on the People page.`
    : `${head} Merge or rename the users on the People page first.`
}
