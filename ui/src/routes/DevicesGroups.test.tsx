import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterContext } from '../lib/routerContext'
import { Devices } from './Devices'
import type { Device, Me } from '../lib/api'

// The server render has no window, so useMediaQuery would always report a
// phone; `wide` switches the mock to the desktop table.
const media = vi.hoisted(() => ({ wide: false }))
vi.mock('../lib/useMediaQuery', async (orig) => ({
  ...(await orig<typeof import('../lib/useMediaQuery')>()),
  useMediaQuery: () => media.wide,
}))

afterEach(() => {
  media.wide = false
})

const owner = {
  local: true,
  user: { id: 1, role: 'owner', admission: 'active', email: 'owner@example.com', displayName: 'Owner', createdAt: '2026-01-01T00:00:00Z' },
  capabilities: ['view:all'],
  linked: true,
  admission: 'active',
  needsPin: false,
  pinSet: true,
  reauthFresh: false,
} as unknown as Me

const member = {
  ...owner,
  user: { ...owner.user, id: 4, role: 'member', email: 'jane@example.com' },
  capabilities: ['view:self'],
} as unknown as Me

const d = (over: Partial<Device>): Device => ({
  id: 1, name: 'a', hostname: 'a', ips: ['100.64.0.1'], online: false, expired: false, ephemeral: false, exitNode: false, mine: false, ...over,
})

const devices = [
  d({ id: 1, name: 'web-1', online: true, ips: ['100.64.0.11'] }),
  d({ id: 2, name: 'alice-laptop', online: false, lastSeen: '2026-10-12T09:00:00Z', mine: true }),
  d({ id: 3, name: 'bob-desktop', online: false, lastSeen: '2026-10-12T11:00:00Z' }),
  d({ id: 4, name: 'api-1', online: true, mine: true }),
]

function render(me: Me, rows: Device[], filter?: string, params: Record<string, string> = {}) {
  const qc = new QueryClient()
  qc.setQueryData(['devices'], { devices: rows, revision: 1 })
  // A member's "Devices I can access" comes from each owned device's rules.
  const peers = [
    { id: 11, givenName: 'nas-home', ips: ['100.64.0.21'], online: true },
    { id: 12, givenName: 'printer', ips: ['100.64.0.22'], online: false },
    { id: 13, givenName: 'build-box', ips: ['100.64.0.23'], online: true },
  ]
  for (const x of rows.filter((r) => r.mine)) qc.setQueryData(['device-rules', x.id], { inbound: [], outbound: [], peers })
  const search = new URLSearchParams({ ...(filter ? { filter } : {}), ...params })

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterContext value={{ path: '/devices', search, hash: '', navigate: () => {} }}>
        <Devices me={me} needs={[]} />
      </RouterContext>
    </QueryClientProvider>,
  )
}

const order = (html: string, names: string[]) => names.map((n) => html.indexOf(`Open ${n}`))
const ascending = (xs: number[]) => xs.every((x, i) => x >= 0 && (i === 0 || x > xs[i - 1]))

describe('Devices board grouping', () => {
  it('shows Online (N) before Offline (N) on a phone, offline most recently seen first', () => {
    const html = render(owner, devices)
    expect(html).toMatch(/Online<\/span><span[^>]*>\(2\)/)
    expect(html).toMatch(/Offline<\/span><span[^>]*>\(2\)/)
    expect(html.indexOf('aria-label="Online devices"')).toBeLessThan(html.indexOf('aria-label="Offline devices"'))
    expect(ascending(order(html, ['api-1', 'web-1', 'bob-desktop', 'alice-laptop']))).toBe(true)
  })

  it('puts both groups in one table on desktop, rows still open the drawer', () => {
    media.wide = true
    const html = render(owner, devices)
    expect(html.match(/<table/g)).toHaveLength(1)
    expect(html.match(/scope="rowgroup"/g)).toHaveLength(2)
    expect(html).toContain('role="button"')
    expect(ascending(order(html, ['api-1', 'web-1', 'bob-desktop', 'alice-laptop']))).toBe(true)
  })

  it('hides the group a deep-linked filter empties', () => {
    const html = render(owner, devices, 'online')
    expect(html).toContain('aria-label="Online devices"')
    expect(html).not.toContain('aria-label="Offline devices"')
    expect(html).not.toContain('Open bob-desktop')
  })

  it('shows the Offline subtitle with one offline device too (#85)', () => {
    const html = render(owner, devices.filter((x) => x.online || x.id === 2))
    expect(html).toMatch(/Offline<\/span><span[^>]*>\(1\)<\/span><span[^>]*>most recently seen first/)
  })

  it('says so in one line when nothing is offline and nothing narrows the board', () => {
    const html = render(owner, devices.filter((x) => x.online))
    expect(html).toContain('Nothing is offline.')
  })

  it('gives a member the same split under My devices', () => {
    const html = render(member, devices)
    const mine = html.slice(html.indexOf('My devices'), html.indexOf('Devices I can access'))
    expect(mine).toContain('<h3')
    expect(mine).toContain('aria-label="Online devices"')
    expect(mine).toContain('aria-label="Offline devices"')
    expect(ascending(order(mine, ['api-1', 'alice-laptop']))).toBe(true)
    expect(mine).not.toContain('Open web-1')
  })

  it('splits a member\'s "Devices I can access" into Online and Offline too (D6)', () => {
    const html = render(member, devices)
    const access = html.slice(html.indexOf('Devices I can access'))
    expect(access).toContain('aria-label="Online devices I can access"')
    expect(access).toContain('aria-label="Offline devices I can access"')
    const at = (n: string) => access.indexOf(n)
    expect(at('build-box')).toBeLessThan(at('nas-home'))
    expect(at('nas-home')).toBeLessThan(at('printer'))
  })

  it('splits it in the desktop table as well (D6)', () => {
    media.wide = true
    const html = render(member, devices)
    const access = html.slice(html.indexOf('Devices I can access'))
    expect(access.match(/scope="rowgroup"/g)).toHaveLength(2)
  })
})

describe('Devices board search and sort links (D1, D3)', () => {
  it('fills the search box from ?q= and narrows the board', () => {
    const html = render(owner, devices, undefined, { q: 'bob' })
    expect(html).toContain('value="bob"')
    expect(html).toContain('Open bob-desktop')
    expect(html).not.toContain('Open web-1')
  })

  it('takes the sort from ?sort= and offers a one-click reset', () => {
    const html = render(owner, devices, undefined, { sort: 'name' })
    expect(html).toContain('Reset sort')
    expect(ascending(order(html, ['api-1', 'web-1', 'alice-laptop', 'bob-desktop']))).toBe(true)
  })

  it('shows no reset button on the default sort', () => {
    expect(render(owner, devices)).not.toContain('Reset sort')
  })

  it('marks rows and group headers so focus can follow a moved row (#86)', () => {
    media.wide = true
    const html = render(owner, devices)
    expect(html).toContain('data-row-key="3"')
    expect(html.match(/data-group-header/g)).toHaveLength(2)
    expect(html).toContain('<tbody data-group="online">')
    expect(html).toContain('<tbody data-group="offline">')
  })
})
