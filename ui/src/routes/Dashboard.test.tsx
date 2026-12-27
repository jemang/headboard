import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Dashboard } from './Dashboard'
import type { Account, AppNotification, AuditEntry, Device, Health, Me } from '../lib/api'
import type { NeedItem } from '../lib/needs'

const CAPS = {
  owner: ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'manage:users', 'manage:keys', 'view:audit', 'manage:owners', 'manage:ssh'],
  'network-admin': ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'view:audit'],
  auditor: ['view:self', 'view:all', 'view:audit'],
} as const

const me = (role: keyof typeof CAPS): Me =>
  ({
    local: true,
    user: { id: 1, role, admission: 'active', email: 'ops@example.com', displayName: 'Ops', createdAt: '2026-10-01T00:00:00Z' },
    capabilities: [...CAPS[role]],
    linked: true,
    needsPin: false,
    pinSet: true,
    reauthFresh: false,
  }) as unknown as Me

const health: Health = {
  status: 'ok', version: 'dev', headscaleVersion: 'v0.29.3', headscaleServerVersion: 'v0.29.3', headscaleVersionMatch: true, headscaleState: 'connected',
}
const soon = new Date(Date.now() + 2 * 86_400_000).toISOString()
const devices: Device[] = [
  { id: 1, name: 'web-1', hostname: 'web-1', ips: ['100.64.0.10'], tags: ['tag:server'], online: true, expired: false, ephemeral: false, exitNode: false, mine: false },
  { id: 2, name: 'db-1', hostname: 'db-1', ips: ['100.64.0.20'], tags: ['tag:db'], important: true, online: false, lastSeen: '2026-12-06T10:00:00Z', expired: false, ephemeral: false, exitNode: false, mine: false, owner: 'ops@example.com' },
  { id: 3, name: 'alice-laptop', hostname: 'alice-laptop', ips: ['100.64.0.1'], online: true, expiry: soon, expired: false, ephemeral: false, exitNode: false, mine: false },
]

type Seed = Partial<Record<'devices' | 'accounts' | 'users' | 'apiKeys' | 'reminder' | 'audit' | 'notes', unknown>>
function render(role: keyof typeof CAPS, seed: Seed = {}, needs: NeedItem[] = [], fail: string[] = []) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryOnMount: false } } })
  const put = (key: unknown[], data: unknown) => data !== undefined && qc.setQueryData(key, data)
  put(['devices'], seed.devices)
  put(['accounts'], seed.accounts)
  put(['tailnet-users'], seed.users)
  put(['api-keys'], seed.apiKeys)
  put(['key-reminder'], seed.reminder)
  put(['audit', 'dashboard'], seed.audit)
  put(['notifications', 'dashboard'], seed.notes)
  for (const key of fail) {
    const q = qc.getQueryCache().build(qc, { queryKey: [key] })
    q.setState({ status: 'error', error: new Error(`${key} failed`), fetchStatus: 'idle' })
  }

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <Dashboard me={me(role)} needs={needs} health={health} healthUnavailable={false} />
    </QueryClientProvider>,
  )
}

const full: Seed = {
  devices: { devices, revision: 1 },
  accounts: { accounts: [{ id: 1, admission: 'active' }, { id: 2, admission: 'pending', email: 'new@example.com' }] as Account[] },
  users: { users: [{ id: 1, name: 'alice', devices: 2 }, { id: 2, name: 'bob', devices: 0 }, { id: 3, name: 'pve1', devices: 0 }] },
  apiKeys: { keys: [{ id: '1', prefix: 'own', protected: true, expiration: new Date(Date.now() + 90 * 86_400_000).toISOString() }] },
  reminder: { enabled: true, recipients: 2 },
  audit: { entries: [{ id: 1, actorLabel: 'ops@example.com', action: 'device.rename', targetType: 'device', targetLabel: 'web-1', before: { name: 'web-0' }, after: { name: 'web-1' }, createdAt: '2026-12-07T09:00:00Z' }] as AuditEntry[], next: 0 },
  notes: {
    notifications: [
      { id: 1, kind: 'node.offline', severity: 'important', title: 'Server db-1 is offline', body: '', link: '/devices?device=2', occurrences: 1, firstSeen: '2026-12-07T09:00:00Z', lastSeen: '2026-12-07T09:00:00Z', createdAt: '2026-12-07T09:00:00Z', emailState: 'sent' },
      { id: 2, kind: 'headscale.recovered', severity: 'info', title: 'Headscale reachable again', body: '', link: '', occurrences: 1, firstSeen: '2026-12-07T08:00:00Z', lastSeen: '2026-12-07T08:00:00Z', createdAt: '2026-12-07T08:00:00Z', resolvedAt: '2026-12-07T08:10:00Z', emailState: 'none' },
    ] as AppNotification[],
  },
}

describe('Dashboard', () => {
  it('gives an owner every card, each number linking to its page', () => {
    const html = render('owner', full)
    for (const t of ['Devices online', 'Important offline', 'Keys expiring in 7 days', 'Accounts', 'Headscale users', 'Headscale', "Headboard&#x27;s API key", 'E-mail notifications', 'Recent activity', 'Open notifications']) {
      expect(html).toContain(t)
    }
    expect(html).toContain('2 of 3')
    expect(html).toContain('href="/devices?filter=online"')
    // Offline rides on the online tile as its second line, not a tile of its own.
    expect(html).toContain('1 offline')
    expect(html).toContain('href="/devices?filter=servers-offline"')
    expect(html).toContain('href="/devices?filter=expiring"')
    expect(html).not.toContain('href="/devices?filter=tagged"')
    expect(html).toContain('href="/people"')
    expect(html).toContain('1 waiting for approval')
    // Accounts and Headscale users are counted apart: 2 accounts, 3 users of whom 1 owns devices.
    expect(html).toMatch(/Accounts<[^]*?>2</)
    expect(html).toMatch(/Headscale users<[^]*?>3</)
    expect(html).toContain('1 own devices')
    expect(html).toContain('2 recipients')
    expect(html).toContain('href="/devices?device=2"') // offline server row
    // relative on the row, the exact time on hover and for screen readers (#84)
    const exact = `Last seen ${new Date('2026-12-06T10:00:00Z').toLocaleString()}`
    expect(html).toContain(`title="${exact}"`)
    expect(html).toContain(`<span class="sr-only"> (${exact})</span>`)
    expect(html).toContain('alice-laptop')
    expect(html).toMatch(/expires in (47 hours|2 days)/) // the server's wording
    expect(html).toContain('renamed device web-0 to web-1')
    expect(html).toContain('Server db-1 is offline')
    expect(html).not.toContain('Headscale reachable again') // resolved
  })

  it('shows a network admin and an auditor no people, key, e-mail or notification cards', () => {
    for (const role of ['network-admin', 'auditor'] as const) {
      const html = render(role, full)
      expect(html).toContain('Devices online')
      expect(html).toContain('Recent activity')
      for (const t of ['>Accounts<', '>Headscale users<', 'API key', 'E-mail notifications', 'Open notifications']) expect(html).not.toContain(t)
    }
  })

  it('says all is well when nothing waits, and lists what does', () => {
    expect(render('owner', full)).toContain('Nothing is waiting on you.')
    const html = render('owner', full, [{ id: 'account:2', kind: 'account', label: 'new@example.com wants access', detail: 'Approve or reject the account.', to: '/people?account=2' }])
    expect(html).not.toContain('Nothing is waiting on you.')
    expect(html).toContain('new@example.com wants access')
    expect(html).toContain('href="/people?account=2"')
  })

  it('shows a Headscale outage as a status, not as something waiting on the reader', () => {
    const down: NeedItem = { id: 'headscale:stale', kind: 'headscale', label: 'Headscale reconnecting', detail: 'Showing the last successful sync.' }
    const html = render('owner', full, [down])
    expect(html).toContain('Headscale reconnecting')
    expect(html).toContain('aria-label="Headscale status"')
    expect(html).not.toContain('Waiting on you')
    expect(html).toContain('Nothing is waiting on you.')

    // a rejected key is work to do, so it stays under Waiting on you
    const rejected: NeedItem = { id: 'headscale:key-rejected', kind: 'headscale', label: "Headscale rejected Headboard's API key", detail: 'Replace it.', to: '/keys#apikeys' }
    const both = render('owner', full, [down, rejected])
    expect(both).toContain('Waiting on you')
    expect(both.indexOf('Headscale reconnecting')).toBeLessThan(both.indexOf('Waiting on you'))
  })

  it('loads each card on its own: skeletons while waiting, an error in one card only', () => {
    const waiting = render('owner')
    expect(waiting).toContain('aria-busy="true"')
    expect(waiting).toContain('Dashboard')

    const html = render('owner', { ...full, accounts: undefined }, [], ['accounts'])
    expect(html).toContain('Could not load')
    expect(html).toContain('2 of 3') // devices still shown
  })

  it('shows empty states for lists with nothing in them', () => {
    const html = render('owner', { ...full, devices: { devices: [devices[0]], revision: 1 }, audit: { entries: [], next: 0 }, notes: { notifications: [] } })
    // devices[0] is tagged and online but not marked: nothing is watched yet.
    expect(html).toContain('No device is marked important.')
    expect(html).toContain('No device key expires this week.')
    expect(html).toContain('Nothing has been changed through Headboard yet.')
    expect(html).toContain('No open notifications.')
  })

  it('gives every section a heading and every See all link a full name', () => {
    const html = render('owner', full)
    expect(html).toContain('<h1')
    expect(html.match(/<h2/g)?.length).toBeGreaterThanOrEqual(5)
    expect(html).toContain('See all<span class="sr-only"> important devices offline</span>')
  })
})
