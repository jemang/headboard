import { versionNotice } from './versionNotice'
import type { Account, ApiKey, Device, Health, PreAuthKey, SshAccess } from './api'
import { apiKeyLifetime } from './apiKeyControls'
import { clientVersionIssue } from './clientVersion'
import { isOfflineServer } from './board'
import { preAuthHardening } from './preAuthHardening'

export type NeedKind = 'headscale' | 'apikey' | 'account' | 'route' | 'expired' | 'ssh' | 'client' | 'server' | 'preauth'

export interface NeedItem {
  id: string
  kind: NeedKind
  label: string
  detail: string
  to?: string
}

/**
 * A Headscale connection notice (down, reconnecting, answering with errors):
 * a status to know about, not a task. A rejected API key is a task (replace
 * it), so it is not one of these.
 */
export function isConnectionNotice(item: NeedItem): boolean {
  return item.id === 'headscale:down' || item.id === 'headscale:stale' || item.id === 'headscale:error'
}

export interface NeedsInput {
  capabilities: string[]
  health?: Health
  healthUnavailable?: boolean
  devices?: Device[]
  accounts?: Account[]
  ssh?: SshAccess
  apiKeys?: ApiKey[]
  preAuthKeys?: PreAuthKey[]
  /** the time the expiry math uses; Date.now() when left out */
  now?: number
}

/**
 * Everything waiting on a person, computed only from data the role may
 * already read. A missing input contributes nothing, so a query that is
 * still loading or failed never reads as "nothing to do" for its kind.
 */
export function deriveNeeds({ capabilities, health, healthUnavailable, devices, accounts, ssh, apiKeys, preAuthKeys, now = Date.now() }: NeedsInput): NeedItem[] {
  const can = (c: string) => capabilities.includes(c)
  const items: NeedItem[] = []

  if (!healthUnavailable && health && health.headscaleState !== 'connected' && health.headscaleReason === 'unauthorized') {
    items.push({
      id: 'headscale:key-rejected',
      kind: 'headscale',
      label: "Headscale rejected Headboard's API key",
      detail: 'It expired or was revoked, so nothing syncs until it is replaced. Mint a new key, set it as HEADSCALE_API_KEY and restart Headboard.',
      to: '/keys#apikeys',
    })
  } else if (!healthUnavailable && health && health.headscaleState !== 'connected' && health.headscaleReason === 'error') {
    items.push({ id: 'headscale:error', kind: 'headscale', label: 'Headscale is answering with errors', detail: "It is reachable but its API fails; data is from the last successful sync. Headboard's log has the error." })
  } else if (healthUnavailable || health?.headscaleState === 'unavailable') {
    items.push({ id: 'headscale:down', kind: 'headscale', label: 'Headscale unavailable', detail: 'Device and policy data may be out of date.' })
  } else if (health?.headscaleState === 'stale') {
    items.push({ id: 'headscale:stale', kind: 'headscale', label: 'Headscale reconnecting', detail: 'Showing the last successful sync.' })
  }
  const version = health ? versionNotice(health) : null
  if (version) items.push({ id: 'headscale:version', kind: 'headscale', label: version.label, detail: version.detail })

  // The key Headboard itself uses: once it expires every poll fails, so warn ahead (admins only)
  if (can('manage:keys')) {
    for (const k of apiKeys ?? []) {
      if (!k.protected) continue
      const life = apiKeyLifetime(k.expiration, now)
      if (life.state === 'ok' || life.state === 'none') continue
      items.push({
        id: `apikey:${k.prefix}`,
        kind: 'apikey',
        label: life.state === 'expired' ? "Headboard's Headscale API key expired" : `Headboard's Headscale API key: ${life.label}`,
        detail: 'Mint a new API key, set it in Headboard\'s configuration and restart; then revoke the old one.',
        to: '/keys#apikeys',
      })
    }
  }

  if (can('manage:users')) {
    for (const a of accounts ?? []) {
      if (a.admission !== 'pending') continue
      items.push({ id: `account:${a.id}`, kind: 'account', label: `${a.email} wants access`, detail: 'Approve or reject the account.', to: `/people?account=${a.id}` })
    }
  }

  for (const d of devices ?? []) {
    const waiting = (d.advertisedRoutes ?? []).filter((r) => !(d.approvedRoutes ?? []).includes(r))
    if (can('manage:devices') && waiting.length > 0) {
      items.push({
        id: `route:${d.id}`,
        kind: 'route',
        label: `${d.name} advertises ${waiting.length === 1 ? 'a route' : `${waiting.length} routes`}`,
        detail: waiting.join(', '),
        to: `/devices?device=${d.id}&section=routing`,
      })
    }
    if (can('view:all') && d.expired) {
      items.push({ id: `expired:${d.id}`, kind: 'expired', label: `${d.name} key expired`, detail: 'The device must re-authenticate.', to: `/devices?device=${d.id}` })
    }
  }

  // A device marked important is meant to stay up; an offline one is an
  // outage someone should look at. Anything unmarked going offline is a
  // status, not a task (Jemang, 2026-12-27).
  if (can('view:all')) {
    const down = (devices ?? []).filter(isOfflineServer)
    if (down.length > 0) {
      items.push({
        id: 'server:offline',
        kind: 'server',
        label: down.length === 1 ? `${down[0].name} is offline` : `${down.length} important devices are offline`,
        detail: down.length === 1 ? 'It is marked important and stopped answering Headscale.' : `${down.slice(0, 3).map((d) => d.name).join(', ')}${down.length > 3 ? ` and ${down.length - 3} more` : ''}.`,
        to: '/devices?filter=servers-offline',
      })
    }
  }

  // Each active pre-auth key can enrol a device without anyone approving it.
  if (can('manage:keys') && preAuthKeys) {
    const { active } = preAuthHardening(preAuthKeys, new Date(now))
    if (active.length > 0) {
      items.push({
        id: 'preauth:active',
        kind: 'preauth',
        label: `${active.length} pre-auth key${active.length === 1 ? ' can' : 's can'} enrol a device without approval`,
        detail: 'Revoke them on the Keys page; devices join through Enrol a device instead.',
        to: '/keys#preauth',
      })
    }
  }

  // One line per kind of version trouble, not one per device: the fix
  // (upgrade Headscale, or the old clients) is the same for all of them.
  if (can('view:all')) {
    const byKind = new Map<string, { label: string; detail: string; names: string[] }>()
    for (const d of devices ?? []) {
      const issue = clientVersionIssue(d.clientVersion, health?.headscaleServerVersion)
      if (!issue) continue
      const group = byKind.get(issue.kind) ?? { label: '', detail: issue.detail, names: [] }
      group.names.push(d.name)
      byKind.set(issue.kind, group)
    }
    const peers = byKind.get('peers')
    if (peers) {
      const n = peers.names.length
      items.push({
        id: 'client:peers',
        kind: 'client',
        label: `${n} device${n === 1 ? ' runs' : 's run'} Tailscale 1.106+ on Headscale ${health?.headscaleServerVersion}`,
        detail: `${peers.detail} ${listNames(peers.names)}`,
        to: '/devices?sort=version',
      })
    }
    const old = byKind.get('old')
    if (old) {
      const n = old.names.length
      items.push({
        id: 'client:old',
        kind: 'client',
        label: `${n} device${n === 1 ? ' runs' : 's run'} Tailscale older than 1.80 and cannot connect`,
        detail: `${old.detail} ${listNames(old.names)}`,
        to: '/devices?sort=version',
      })
    }
  }

  if (can('manage:ssh')) {
    for (const s of ssh?.servers ?? []) {
      if (s.binding?.state !== 'suspended') continue
      items.push({ id: `ssh:${s.name}`, kind: 'ssh', label: `${s.name} is suspended`, detail: 'Re-approve the binding or unbind it.', to: `/ssh?server=${encodeURIComponent(s.name)}` })
    }
  }

  return items
}

/** "Affected: a, b, c and 4 more." */
function listNames(names: string[]): string {
  const shown = names.slice(0, 3).join(', ')
  return `Affected: ${shown}${names.length > 3 ? ` and ${names.length - 3} more` : ''}.`
}
