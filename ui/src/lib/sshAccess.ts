import { ApiError, type SshAccess, type SshAgent, type SshServer } from './api'
import { withBase } from './basePath'
import { serverRegistrationCommand, shellArg } from './serverRegistrationCommand'

/** Chip labels for Headscale users. Names can collide (Headscale's own OIDC
 *  registration creates duplicates), so a shared name gets its id appended. */
export function userTokens(users: { id: number; name: string }[]) {
  const counts = new Map<string, number>()
  for (const u of users) counts.set(u.name.toLowerCase(), (counts.get(u.name.toLowerCase()) ?? 0) + 1)

  const byToken = new Map<string, number>()
  for (const u of users) {
    byToken.set((counts.get(u.name.toLowerCase()) ?? 0) > 1 ? `${u.name}#${u.id}` : u.name, u.id)
  }

  return byToken
}

export function tokenFor(byToken: Map<string, number>, id: number) {
  for (const [token, value] of byToken) if (value === id) return token

  return `#${id}`
}

/** Chip labels back to user ids. A "#9" chip is a user Headscale no longer
 *  has; it is kept, not dropped, so editing a row never removes someone the
 *  admin did not remove. */
export function idsFromTokens(byToken: Map<string, number>, tokens: string[]): number[] {
  const ids: number[] = []
  for (const t of tokens) {
    const id = byToken.get(t) ?? (/^#(\d+)$/.test(t) ? Number(t.slice(1)) : undefined)
    if (id !== undefined) ids.push(id)
  }

  return ids
}

export function headboardUrl() {
  return new URL(withBase('/'), window.location.origin).href.replace(/\/+$/, '')
}

export function sshAgentInstallCommand(url: string) {
  const base = url.replace(/\/+$/, '')

  // A fresh mktemp file rather than a fixed /tmp name, which another local user
  // could create first and swap before root runs it.
  return [
    'f=$(mktemp)',
    `curl -fsSL --proto '=https' ${shellArg(`${base}/api/ssh/agent/install.sh`)} -o "$f"`,
    `sh "$f" ${shellArg(base)}`,
  ].join(' && ')
}

/** One paste on the host: the token rides in the environment rather than argv.
 *  Debian's /root/.bashrc sets no HISTCONTROL, so a leading space alone is not
 *  enough; unsetting HISTFILE stops this shell writing any history on exit.
 *  The space still helps where ignorespace is set. */
export function sshAgentOneLiner(url: string, token: string) {
  const base = url.replace(/\/+$/, '')

  return ` unset HISTFILE; f=$(mktemp) && curl -fsSL --proto '=https' ${shellArg(`${base}/api/ssh/agent/install.sh`)} -o "$f" && HEADBOARD_AGENT_TOKEN=${shellArg(token)} sh "$f" ${shellArg(base)}`
}

/** Pre-auth keys are disabled, so `tailscale up` waits for an admin to approve
 *  the registration before the installer runs. */
export function sshNewMachineCommand(headscaleUrl: string, url: string) {
  return `${serverRegistrationCommand(headscaleUrl, 'standard', '')} && ${sshAgentInstallCommand(url)}`
}

type Row = SshServer['rows'][number] & { pending?: boolean }

/** A row exists on the server only while someone is assigned to it, so a unix
 *  user just added in the UI is held locally until its first person is picked. */
export function visibleRows(saved: Row[], pending: string[]): Row[] {
  const extra = pending
    .filter((u) => !saved.some((r) => r.unixUser === u))
    .map((unixUser) => ({ unixUser, users: [], warnings: [], otherKeys: 0, pending: true }))

  return [...saved, ...extra]
}

/** Why a row save did not stick, said on the row itself: a cancelled PIN
 *  prompt used to undo the pick silently, leaving "Not saved yet" and nothing
 *  to say why. */
export function rowSaveFailure(err: unknown): string {
  if (err instanceof ApiError && err.code === 'sudo_required') return 'Not saved: the sudo PIN was not entered. Pick the person again to save it.'
  const why = err instanceof Error ? err.message : String(err)

  return `Not saved: ${why}`
}

/** The installer and agent refuse anything but https, so a command built from
 *  an http address would fail on the server; the page says so up front. */
export function insecureInstallUrl(url: string) {
  return !url.startsWith('https://')
}

/** The server refuses a plain revoke while an agent still has bindings or
 *  pending clears; that refusal is what earns the Force button. */
export function revokeRefusal(err: unknown): string | null {
  return err instanceof ApiError && err.status === 409 ? err.message : null
}

const cleanupKey = 'headboard.ssh.cleanup'
let cleanupFallback: string[] = []

/** Cleanup commands from a forced revoke are the only record of which keys
 *  were left behind, so they outlive navigation until the admin dismisses them. */
export function saveCleanup(cmds: string[]) {
  cleanupFallback = cmds
  try {
    if (cmds.length === 0) sessionStorage.removeItem(cleanupKey)
    else sessionStorage.setItem(cleanupKey, JSON.stringify(cmds))
  } catch {
    // Storage can be unavailable; the in-memory copy still covers this page.
  }
}

export function loadCleanup(): string[] {
  try {
    const raw = sessionStorage.getItem(cleanupKey)
    if (raw) {
      const v: unknown = JSON.parse(raw)
      return Array.isArray(v) && v.every((c) => typeof c === 'string') ? v : []
    }
  } catch {
    // Fall through to the in-memory copy.
  }

  return cleanupFallback
}

/** The access data as it will be once a row save lands. Applied to the query
 *  cache before the request, so a second pick in the same row builds on the
 *  first instead of on the copy the server last sent. */
export function withRow(access: SshAccess, host: string, unixUser: string, ids: number[], people: { id: number; name: string; keys?: number }[]): SshAccess {
  return {
    ...access,
    servers: access.servers.map((s) => {
      if (s.name !== host) return s

      const old = s.rows.find((r) => r.unixUser === unixUser)
      const users = ids.map(
        (id) => {
          const known = old?.users.find((u) => u.id === id)
          if (known) return known
          const p = people.find((q) => q.id === id)
          // The picker only offers people with a key; showing 0 here made a
          // pick read "alice has no keys" until the server answered.
          return { id, name: p?.name ?? `#${id}`, keys: p?.keys ?? 1, missing: false }
        },
      )
      const rows = old
        ? s.rows.map((r) => (r.unixUser === unixUser ? { ...r, users } : r))
        : [...s.rows, { unixUser, users, warnings: [], otherKeys: 0 }]

      return { ...s, rows: rows.filter((r) => r.users.length > 0) }
    }),
  }
}

/**
 * The picker offers only people who hold an SSH key: assigning someone with no
 * key gives them nothing to log in with. A missing count (older server) is
 * treated as able to log in rather than hiding everyone.
 */
export function pickableTokens(tokens: Map<string, number>, users: { id: number; name?: string; keys?: number }[]): string[] {
  const withKeys = new Set(users.filter((u) => u.keys === undefined || u.keys > 0).map((u) => u.id))

  return [...tokens].filter(([, id]) => withKeys.has(id)).map(([token]) => token)
}

/** Things on a server an admin can act on here: a binding to approve or
 *  re-approve, two targets claiming its IP, rows the agent could not write, and
 *  people who cannot log in. A server no agent has reported has nothing to do
 *  yet, so it is not counted. */
export function serverIssues(s: SshServer): number {
  let n = 0
  if (s.binding ? s.binding.state !== 'active' : s.suggestions.length > 0) n++
  for (const r of s.rows) {
    n += r.warnings.length
    n += r.users.filter((u) => u.missing || u.keys === 0).length
  }

  return n
}

export type ServerFilter = 'all' | 'attention' | 'active' | 'unbound'

/** Matches name, IP, agent, CT, unix users and the people on them. */
export function serverMatches(s: SshServer, query: string, filter: ServerFilter): boolean {
  if (filter === 'attention' && serverIssues(s) === 0) return false
  if (filter === 'active' && s.binding?.state !== 'active') return false
  if (filter === 'unbound' && s.binding) return false

  const q = query.trim().toLowerCase()
  if (q === '') return true
  const hay = [
    s.name,
    s.ip,
    s.binding ? `${s.binding.agentName} ct ${s.binding.targetRef}` : '',
    ...s.rows.flatMap((r) => [r.unixUser, ...r.users.map((u) => u.name)]),
  ]

  return hay.some((v) => v.toLowerCase().includes(q))
}

/** Servers under the agent that writes their keys, by name; unbound servers last. */
export function groupByAgent(servers: SshServer[]): { agent: string | null; servers: SshServer[] }[] {
  const groups = new Map<string | null, SshServer[]>()
  for (const s of [...servers].sort((a, b) => a.name.localeCompare(b.name))) {
    const key = s.binding?.agentName ?? null
    groups.set(key, [...(groups.get(key) ?? []), s])
  }

  return [...groups.entries()]
    .sort(([a], [b]) => (a === null ? 1 : b === null ? -1 : a.localeCompare(b)))
    .map(([agent, list]) => ({ agent, servers: list }))
}

/** What a row says about keys the agent found that Headboard did not write. */
export function otherKeysNote(count: number): string | null {
  if (count <= 0) return null

  return count === 1
    ? '1 other key on the server is not managed here'
    : `${count} other keys on the server are not managed here`
}

/**
 * Why an agent that is behind cannot be updated from here, or null when it
 * can. The server refuses the same cases; this says so before the click.
 */
export function agentUpdateBlock(a: Pick<SshAgent, 'online' | 'canUpdate' | 'updateRequested'>): string | null {
  if (a.updateRequested) return 'Already asked. It updates on its next sync.'
  if (!a.online) return 'Offline. It can update only while it is connected.'
  if (!a.canUpdate) return 'Its host does not allow updates from here. Run headboard-agent update as root there.'

  return null
}
