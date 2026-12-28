import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SetupLinkDialog } from './MemberDialogs'
import type { Account, SetupLink } from '../lib/api'

const link = (canEmail: boolean): SetupLink => ({
  account: { id: 7, email: 'alice@example.com', displayName: 'Alice', role: 'member', admission: 'active', local: true } as unknown as Account,
  setupUrl: 'https://headboard.example.com/setup#abc123',
  expiresAt: '2026-12-31T10:00:00Z',
  canEmail,
})

const render = (l: SetupLink) =>
  renderToStaticMarkup(
    <QueryClientProvider client={new QueryClient()}>
      <SetupLinkDialog link={l} onClose={() => {}} />
    </QueryClientProvider>,
  )

describe('SetupLinkDialog', () => {
  it('always shows the link to copy', () => {
    for (const canEmail of [true, false]) {
      const html = render(link(canEmail))
      expect(html).toContain('https://headboard.example.com/setup#abc123')
      expect(html).toContain('Copy the setup link')
    }
  })

  it('offers to mail the link only when the server can send mail', () => {
    expect(render(link(true))).toContain('Send by e-mail')
    expect(render(link(false))).not.toContain('Send by e-mail')
  })

  it('does not claim the link was sent before it was', () => {
    expect(render(link(true))).not.toContain('Sent to')
  })
})
