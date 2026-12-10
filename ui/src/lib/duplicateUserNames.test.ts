import { describe, expect, it } from 'vitest'
import type { TailnetUser } from './api'
import { duplicateAdvice, duplicateUserNames, mergePairs, reassignBlocked, userOptionLabel } from './duplicateUserNames'

const user = (overrides: Partial<TailnetUser> = {}): TailnetUser => ({
  id: 1,
  name: 'user',
  devices: 0,
  ...overrides,
})

describe('duplicateUserNames', () => {
  it('flags names shared by more than one user, case-insensitively', () => {
    const users = [
      user({ id: 1, name: 'jemang' }),
      user({ id: 2, name: 'Jemang' }),
      user({ id: 3, name: 'alice' }),
    ]

    expect(duplicateUserNames(users)).toEqual(new Set(['jemang']))
  })

  it('returns an empty set when every name is unique', () => {
    const users = [user({ id: 1, name: 'alice' }), user({ id: 2, name: 'bob' })]

    expect(duplicateUserNames(users)).toEqual(new Set())
  })
})

describe('mergePairs', () => {
  it('pairs a hand-made user with the same-name user from the identity provider', () => {
    const users = [
      user({ id: 1, name: 'alice' }),
      user({ id: 2, name: 'Alice', providerId: 'oidc/abc' }),
      user({ id: 3, name: 'bob' }),
    ]

    expect(mergePairs(users).map((p) => [p.keep.id, p.remove.id])).toEqual([[2, 1]])
  })

  it('offers no merge when both, neither, or three users share the name', () => {
    expect(mergePairs([user({ id: 1, name: 'a', providerId: 'x' }), user({ id: 2, name: 'a', providerId: 'y' })])).toEqual([])
    expect(mergePairs([user({ id: 1, name: 'a' }), user({ id: 2, name: 'a' })])).toEqual([])
    expect(
      mergePairs([user({ id: 1, name: 'a' }), user({ id: 2, name: 'a', providerId: 'x' }), user({ id: 3, name: 'a' })]),
    ).toEqual([])
  })
})

describe('duplicateAdvice', () => {
  const users = [user({ id: 1, name: 'alice' }), user({ id: 2, name: 'alice', providerId: 'oidc/abc' })]

  it('tells the hand-made side to merge into the provider user', () => {
    expect(duplicateAdvice(users[0], users)).toMatch(/^Made by hand; alice from the identity provider .* Merge this user into it/)
  })

  it('tells the provider side a hand-made user can be merged into it', () => {
    expect(duplicateAdvice(users[1], users)).toMatch(/Merge it into this one/)
  })

  it('says to rename or delete when no merge is possible', () => {
    const twins = [user({ id: 1, name: 'a' }), user({ id: 2, name: 'a' })]
    expect(duplicateAdvice(twins[0], twins)).toMatch(/Rename one, or delete/)
  })

  it('says nothing for a unique name', () => {
    expect(duplicateAdvice(user(), [user()])).toBe('')
  })
})

describe('userOptionLabel', () => {
  const users = [
    user({ id: 3, name: 'dave' }),
    user({ id: 4, name: 'dave', providerId: 'oidc/dave', email: 'dave@one.example' }),
    user({ id: 5, name: 'bob' }),
  ]

  it('tells same-name users apart by origin and e-mail or id', () => {
    expect(userOptionLabel(users[0], users)).toBe('dave (hand-made, id 3)')
    expect(userOptionLabel(users[1], users)).toBe('dave (OIDC, dave@one.example)')
  })

  it('leaves a unique name alone', () => {
    expect(userOptionLabel(users[2], users)).toBe('bob')
  })
})

describe('reassignBlocked', () => {
  const users = [user({ id: 3, name: 'dave' }), user({ id: 4, name: 'dave', providerId: 'oidc/dave' }), user({ id: 5, name: 'bob' })]

  it('points to force-reauth for the provider user of a same-name pair', () => {
    expect(reassignBlocked(users[1], users)).toMatch(/2 users are named dave.*tailscale up --force-reauth/)
  })

  it('says to merge or rename for the hand-made one', () => {
    expect(reassignBlocked(users[0], users)).toMatch(/Merge or rename/)
  })

  it('allows a unique name and no choice', () => {
    expect(reassignBlocked(users[2], users)).toBe('')
    expect(reassignBlocked(undefined, users)).toBe('')
  })
})
