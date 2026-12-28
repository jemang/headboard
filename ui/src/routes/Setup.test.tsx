import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Setup } from './Setup'
import { RouterContext } from '../lib/routerContext'

const render = (hash: string, seed?: (qc: QueryClient) => void) => {
  const qc = new QueryClient()
  seed?.(qc)

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <RouterContext value={{ path: '/setup', search: new URLSearchParams(), hash, navigate: () => {} }}>
        <Setup />
      </RouterContext>
    </QueryClientProvider>,
  )
}

describe('Setup', () => {
  it('says the link cannot be used when it carries no token', () => {
    const html = render('')

    expect(html).toContain('This link cannot be used')
    expect(html).toContain('This link has expired or was already used. Ask for a new one.')
    expect(html).not.toContain('type="password"')
  })

  it('checks the link before asking for anything', () => {
    const html = render('tok')

    expect(html).toContain('Checking the link')
    expect(html).not.toContain('type="password"')
  })

  it('asks for the password twice and names the account', () => {
    const html = render('tok', (qc) => qc.setQueryData(['setup', 'tok'], { email: 'alice@example.com', displayName: 'Alice' }))

    expect(html).toContain('alice@example.com')
    expect(html.match(/type="password"/g)).toHaveLength(2)
    expect(html.match(/autoComplete="new-password"|autocomplete="new-password"/g)).toHaveLength(2)
    expect(html).toContain('At least 12 characters')
    // Nothing typed yet, so there is nothing to send.
    expect(html).toMatch(/<button[^>]*disabled[^>]*>Set password and sign in/)
  })

  it('never puts the token on the page', () => {
    const html = render('secret-token-value', (qc) => qc.setQueryData(['setup', 'secret-token-value'], { email: 'alice@example.com', displayName: 'Alice' }))

    expect(html).not.toContain('secret-token-value')
  })
})
