import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Me } from '../lib/api'
import type { PasskeyEnv } from '../lib/passkey'
import { ToastHost } from './Toast'
import { PasskeysSection } from './PasskeysSection'

const supported: PasskeyEnv = { fetch, credentials: { get: async () => null, create: async () => null } }
const unsupported: PasskeyEnv = { fetch }

function me(over: Partial<Me> = {}): Me {
  return {
    user: { id: 1, email: 'alice@example.com', displayName: 'Alice', role: 'owner' },
    capabilities: ['view:self', 'manage:devices'],
    linked: true,
    local: true,
    admission: 'active',
    needsPin: false,
    pinSet: true,
    reauthFresh: false,
    ...over,
  } as Me
}

function render(m: Me, enabled = true, env = supported, passkeys?: unknown[]) {
  const qc = new QueryClient()
  if (passkeys) qc.setQueryData(['passkeys'], { passkeys })

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <ToastHost>
        <PasskeysSection me={m} enabled={enabled} env={env} />
      </ToastHost>
    </QueryClientProvider>,
  )
}

describe('PasskeysSection', () => {
  it('is hidden when passkeys are off', () => {
    const markup = render(me(), false, supported, [])
    expect(markup).not.toContain('Passkeys')
    expect(markup).not.toContain('Add a passkey')
  })

  it('lists passkeys with the synced chip and per-row actions, never key material', () => {
    const markup = render(me(), true, supported, [
      { id: 3, name: 'Work laptop', createdAt: '2026-11-02T10:00:00Z', lastUsedAt: '2026-12-01T09:00:00Z', synced: true },
      { id: 4, name: 'Security key', createdAt: '2026-11-03T10:00:00Z', synced: false },
    ])
    expect(markup).toContain('Work laptop')
    expect(markup).toContain('synced')
    expect(markup).toContain('not used yet')
    expect(markup).toContain('Rename Work laptop')
    expect(markup).toContain('Remove Security key')
    expect(markup).toContain('Your password still works if you lose a passkey')
    expect(markup).toContain('Add a passkey')
  })

  it('asks a PIN role for nothing up front: the PIN prompt opens on its own', () => {
    expect(render(me(), true, supported, [])).not.toContain('Your password, to add')
  })

  it('asks a local member for the password', () => {
    expect(render(me({ capabilities: ['view:self'], user: { ...me().user, role: 'member' } }), true, supported, [])).toContain('Your password, to add or remove a passkey')
  })

  it('sends an identity-provider member to confirm there first', () => {
    const markup = render(me({ capabilities: ['view:self'], local: false }), true, supported, [])
    expect(markup).toContain('Confirm with your identity provider')
    expect(markup).toContain('Your identity provider still works')
    expect(markup).not.toContain('Add a passkey')
  })

  it('says so when the browser cannot create passkeys', () => {
    expect(render(me(), true, unsupported, [])).toContain('This browser cannot create passkeys')
  })
})
