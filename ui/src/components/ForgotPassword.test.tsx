import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ForgotPassword, RESET_SENT } from './ForgotPassword'

const render = (email: string) =>
  renderToStaticMarkup(
    <QueryClientProvider client={new QueryClient()}>
      <ForgotPassword email={email} onBack={() => {}} />
    </QueryClientProvider>,
  )

describe('ForgotPassword', () => {
  it('asks for the address, starting from the one already typed', () => {
    const html = render('alice@example.com')

    expect(html).toContain('value="alice@example.com"')
    expect(html).toContain('Send reset link')
    expect(html).toContain('Back to sign in')
    // Nothing is promised before the request was sent.
    expect(html).not.toContain(RESET_SENT)
  })

  it('cannot be sent without an address', () => {
    expect(render('')).toMatch(/<button[^>]*type="submit"[^>]*disabled=""/)
  })

  it('says the same thing whether or not the address has an account', () => {
    expect(RESET_SENT).toBe('If that address has an account with a password, a link is on its way. It works for 30 minutes.')
  })
})
