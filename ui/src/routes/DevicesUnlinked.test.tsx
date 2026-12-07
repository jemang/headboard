import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterContext } from '../lib/routerContext'
import { Devices } from './Devices'
import type { Me } from '../lib/api'

const member = (linked: boolean): Me => ({
  local: true,
  user: { id: 4, role: 'member', admission: 'active', email: 'jane@example.com', displayName: 'Jane', createdAt: '2026-01-01T00:00:00Z' },
  capabilities: ['view:self'],
  linked,
  admission: 'active',
  needsPin: false,
  pinSet: false,
  reauthFresh: false,
}) as Me

function render(me: Me) {
  const qc = new QueryClient()
  qc.setQueryData(['devices'], { devices: [], revision: 1 })

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterContext value={{ path: '/devices', search: new URLSearchParams(), hash: '', navigate: () => {} }}>
        <Devices me={me} needs={[]} />
      </RouterContext>
    </QueryClientProvider>,
  )
}

// #48: the banner says an administrator has to link the account, so the empty
// state must not tell the same person to enrol a device from the Keys page.
describe('an unlinked member on Devices', () => {
  it('gets an empty state that agrees with the banner', () => {
    const html = render(member(false))
    expect(html).toContain('administrator has to link it')
    expect(html).toContain('Your devices appear here once an administrator links your account.')
    expect(html).not.toContain('Enrol one from the Keys page')
  })

  it('keeps the enrol hint once linked', () => {
    const html = render(member(true))
    expect(html).not.toContain('once an administrator links your account')
  })
})
