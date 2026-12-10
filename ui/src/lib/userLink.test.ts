import { describe, expect, it } from 'vitest'
import type { Account, TailnetUser } from './api'
import { linkNeedsAttention, userLink } from './userLink'

const user = (over: Partial<TailnetUser>): TailnetUser => ({ id: 7, name: 'alice', devices: 1, ...over })
const account = (over: Partial<Account>) => ({ id: 3, email: 'alice@example.com', role: 'member', admission: 'active', ...over }) as Account

describe('userLink', () => {
  it('reports a link made by hand even though Headscale has no OIDC identity for the user', () => {
    const got = userLink(user({}), [account({ headscaleUserId: 7 })])
    expect(got).toMatchObject({ ok: true, label: 'linked to alice@example.com' })
    expect(got.account?.id).toBe(3)
  })

  it('falls back to the user list\'s linked account id', () => {
    expect(userLink(user({ linkedAccountId: 3 }), [account({})]).label).toBe('linked to alice@example.com')
  })

  it('says an OIDC user links on first sign-in, and a CLI user needs a hand link', () => {
    expect(userLink(user({ providerId: 'oidc/abc' }), [])).toMatchObject({ ok: true, label: 'links on first sign-in' })
    expect(userLink(user({}), [account({ headscaleUserId: 8 })])).toMatchObject({ ok: false, label: 'not linked — no OIDC identity, link by hand' })
  })
})

describe('linkNeedsAttention (D3)', () => {
  const unlinked = { label: 'not linked', ok: false }

  it('is amber only for an unlinked user that owns devices', () => {
    expect(linkNeedsAttention(unlinked, 2)).toBe(true)
    expect(linkNeedsAttention(unlinked, 0)).toBe(false)
    expect(linkNeedsAttention({ label: 'links on first sign-in', ok: true }, 3)).toBe(false)
  })
})
