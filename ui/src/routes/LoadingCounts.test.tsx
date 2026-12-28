import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterContext } from '../lib/routerContext'
import { Devices } from './Devices'
import { People } from './Admin'
import type { Me } from '../lib/api'

const me: Me = {
  local: true,
  user: { id: 1, role: 'owner', admission: 'active', email: 'ops@example.com', displayName: 'Ops', createdAt: '2026-01-01T00:00:00Z' },
  capabilities: ['view:self', 'view:all', 'manage:devices', 'manage:users', 'manage:keys'],
  linked: true,
  admission: 'active',
  needsPin: false,
  pinSet: true,
  reauthFresh: false,
} as Me

// A server render never runs queries, so every list here is "no data yet":
// exactly the moment hussen could not catch on a warm cache (Retest 1, item 18).
const render = (node: React.ReactNode, path: string) =>
  renderToStaticMarkup(
    <QueryClientProvider client={new QueryClient()}>
      <RouterContext value={{ path, search: new URLSearchParams(), hash: '', navigate: () => {} }}>{node}</RouterContext>
    </QueryClientProvider>,
  )

describe('counters while their data is loading', () => {
  it('Devices shows a loading state, never "0 of N online"', () => {
    const html = render(<Devices me={me} needs={[]} />, '/devices')
    expect(html).not.toMatch(/\d+<\/strong>\s*<span[^>]*> of \d+ online/)
    expect(html).not.toContain(' online</span>')
    expect(html).toContain('Loading devices')
  })

  it('People shows skeletons, not empty-list counts', () => {
    const html = render(<People me={me} />, '/people')
    expect(html).toContain('Loading people')
    expect(html).toContain('Loading users')
    expect(html).not.toContain('No accounts yet')
    // While the lists are loading nothing is counted, and nobody is told that no user is left over.
    expect(html).not.toMatch(/\b0 (people|accounts|users|devices)\b/)
    expect(html).not.toContain('Every Headscale user belongs to a person above.')
  })
})
