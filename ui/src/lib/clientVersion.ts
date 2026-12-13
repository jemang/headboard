/**
 * Tailscale client versions against the Headscale serving them.
 *
 * Two known breakages:
 * - Headscale before v0.29.8 sends every peer the receiving node's capability
 *   version. Tailscale 1.106+ picks per-peer features from it, so a 1.106+
 *   client cannot reach peers on older clients (headscale#3724).
 * - Headscale v0.29.x refuses clients older than v1.80 (capability version
 *   113, capver.MinSupportedCapabilityVersion). Such a device stays listed
 *   from before but cannot connect.
 */

type Triple = [number, number, number]

const FIXED_SERVER: Triple = [0, 29, 8]
const NEW_CLIENT: Triple = [1, 106, 0]
const MIN_CLIENT: Triple = [1, 80, 0]

/** "v1.106.4-t88274021a-g0d21e28df" → [1, 106, 4]; null when it is not a version. */
function parse(v: string | undefined): Triple | null {
  const m = v?.trim().match(/^v?(\d+)\.(\d+)(?:\.(\d+))?/)
  if (!m) return null
  return [Number(m[1]), Number(m[2]), Number(m[3] ?? 0)]
}

function below(a: Triple, b: Triple): boolean {
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return a[i] < b[i]
  }
  return false
}

/** The release a client reported, without its build suffix: "1.106.4-t8827…" → "1.106.4". */
export function shortVersion(v: string): string {
  const p = parse(v)
  return p ? p.join('.') : v
}

/** Orders versions oldest first; unparseable ones sort last. */
export function compareVersions(a: string | undefined, b: string | undefined): number {
  const x = parse(a)
  const y = parse(b)
  if (!x || !y) return x ? -1 : y ? 1 : 0
  return below(x, y) ? -1 : below(y, x) ? 1 : 0
}

export interface ClientVersionIssue {
  kind: 'peers' | 'old'
  tone: 'danger' | 'warn'
  /** a few words for a badge */
  label: string
  /** what is wrong and what to do */
  detail: string
}

/**
 * What is wrong with this client on this server, or null. An unknown client or
 * server version raises nothing: a guess here would send someone to upgrade
 * the wrong thing.
 */
export function clientVersionIssue(client: string | undefined, server: string | undefined): ClientVersionIssue | null {
  const c = parse(client)
  if (!c) return null
  const s = parse(server)

  if (s && below(s, FIXED_SERVER) && !below(c, NEW_CLIENT)) {
    return {
      kind: 'peers',
      tone: 'danger',
      label: 'needs Headscale 0.29.8',
      detail: `Tailscale 1.106 and newer cannot reach peers on older clients through Headscale ${server}. Upgrade Headscale to v0.29.8 or later, or keep this client below 1.106.`,
    }
  }

  if (below(c, MIN_CLIENT)) {
    return {
      kind: 'old',
      tone: 'warn',
      label: 'below 1.80',
      detail: 'Headscale refuses Tailscale clients older than v1.80, so this device cannot connect until its client is upgraded.',
    }
  }

  return null
}
