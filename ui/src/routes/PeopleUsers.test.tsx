import { describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterContext } from '../lib/routerContext'
import { People } from './Admin'
import type { Me, TailnetUser } from '../lib/api'

// The server render reports a phone; the desktop table is the one under test.
vi.mock('../lib/useMediaQuery', async (orig) => ({
  ...(await orig<typeof import('../lib/useMediaQuery')>()),
  useMediaQuery: () => true,
}))

const me = {
  local: true,
  user: { id: 1, role: 'owner', admission: 'active', email: 'owner@example.com', displayName: 'Owner', createdAt: '2026-01-01T00:00:00Z' },
  capabilities: ['view:all', 'manage:users', 'manage:devices'],
  linked: true,
  admission: 'active',
  needsPin: false,
  pinSet: true,
  reauthFresh: false,
} as unknown as Me

function render(users: TailnetUser[]) {
  const qc = new QueryClient()
  qc.setQueryData(['tailnet-users'], { users })
  qc.setQueryData(['accounts'], { accounts: [] })
  qc.setQueryData(['devices'], { devices: [], revision: 1 })

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterContext value={{ path: '/people', search: new URLSearchParams(), hash: '', navigate: () => {} }}>
        <People me={me} />
      </RouterContext>
    </QueryClientProvider>,
  )
}

const row = (html: string, name: string) => {
  const at = html.indexOf(`>${name}<`)
  return html.slice(html.lastIndexOf('<tr', at), html.indexOf('</tr>', at))
}

describe('People > Headscale users (D3, #91, #94)', () => {
  const html = render([
    { id: 1, name: 'alice', email: 'alice@example.com', devices: 2 },
    { id: 2, name: 'empty1', devices: 0 },
  ])

  it('links a device count to the board searched for that owner', () => {
    expect(row(html, 'alice')).toContain('href="/devices?q=alice%40example.com"')
  })

  it('shows a 0 count muted and unlinked, with a grey (not amber) link status', () => {
    const empty = row(html, 'empty1')
    expect(empty).not.toContain('/devices?q=')
    expect(empty).toMatch(/<td[^>]*text-muted-foreground[^>]*>0<\/td>/)
    expect(empty).not.toContain('bg-warn')
    expect(empty).toContain('bg-muted-foreground/40')
  })

  it('reads "who own devices"', () => {
    expect(html).toContain('who own devices')
  })
})
