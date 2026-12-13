import { describe, expect, it } from 'vitest'
import type { Account, TailnetUser } from './api'
import { linkSuggestion } from './linkSuggestion'

const account = (over: Partial<Account>): Account => ({ id: 1, role: 'member', admission: 'active', email: 'alice@example.com', displayName: 'Alice', createdAt: '', ...over }) as Account
const user = (over: Partial<TailnetUser>): TailnetUser => ({ id: 1, name: 'alice', devices: 0, ...over })

describe('linkSuggestion', () => {
  it('prefers the same e-mail, then the e-mail local part as a name', () => {
    expect(linkSuggestion(account({}), [user({ id: 2, name: 'al', email: 'alice@example.com' }), user({ id: 3 })])?.id).toBe(2)
    expect(linkSuggestion(account({}), [user({ id: 3 })])?.id).toBe(3)
  })

  it('suggests nothing when linked, ambiguous or already taken', () => {
    expect(linkSuggestion(account({ headscaleUserId: 3 }), [user({ id: 3 })])).toBeNull()
    expect(linkSuggestion(account({}), [user({ id: 3, linkedAccountId: 9 })])).toBeNull()
    expect(linkSuggestion(account({}), [user({ id: 2, email: 'alice@example.com' }), user({ id: 3, email: 'alice@example.com' })])).toBeNull()
  })
})
