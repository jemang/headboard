import { describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterContext } from '../lib/routerContext'
import { People } from './Admin'
import type { Account, Me, TailnetUser } from '../lib/api'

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

function render(users: TailnetUser[], accounts: Account[] = []) {
  const qc = new QueryClient()
  qc.setQueryData(['tailnet-users'], { users })
  qc.setQueryData(['accounts'], { accounts })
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

const account = (id: number, email: string, extra: Partial<Account> = {}): Account =>
  ({ id, email, displayName: email, role: 'member', admission: 'active', createdAt: '2026-01-01T00:00:00Z', ...extra }) as Account

describe('People > one row per person', () => {
  const html = render(
    [
      { id: 1, name: 'alice', email: 'alice@example.com', devices: 2 },
      { id: 2, name: 'empty1', devices: 0 },
    ],
    [
      account(10, 'alice@example.com', { displayName: 'Alice Tan', username: 'alice', headscaleUserId: 1 }),
      account(11, 'bob@example.com', { displayName: 'Bob' }),
    ],
  )
  const leftovers = html.slice(html.indexOf('Headscale users without an account'))

  it('shows a linked person once, with their Headscale user and devices in the same row', () => {
    const alice = row(html, 'Alice Tan')

    expect(alice).toContain('alice@example.com')
    expect(alice).toContain('<span class="font-mono">alice</span>')
    expect(alice).toContain('href="/devices?q=alice%40example.com"')
    // Not a second time among the users that have no account.
    expect(leftovers).not.toContain('aria-label="Open alice"')
  })

  it('shows a person with no Headscale user as not linked, with no device count', () => {
    const bob = row(html, 'Bob')

    expect(bob).toContain('Not linked')
    expect(bob).not.toContain('/devices?q=')
    expect(bob).toContain('no Headscale user, so no devices')
  })

  it('lists a Headscale user that no account is linked to in the second section', () => {
    expect(leftovers).toContain('aria-label="Open empty1"')
  })

  it('shows a 0 count muted, with a grey (not amber) link status', () => {
    const empty = row(html, 'empty1')

    expect(empty).not.toContain('/devices?q=')
    expect(empty).toMatch(/<td[^>]*text-muted-foreground[^>]*>0<\/td>/)
    expect(empty).not.toContain('bg-warn')
    expect(empty).toContain('bg-muted-foreground/40')
  })

  it('says so when every Headscale user belongs to a person', () => {
    const tidy = render([{ id: 1, name: 'alice', devices: 1 }], [account(10, 'alice@example.com', { headscaleUserId: 1 })])

    expect(tidy).toContain('Every Headscale user belongs to a person above.')
  })
})
