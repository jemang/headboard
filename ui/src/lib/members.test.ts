import { describe, expect, it } from 'vitest'
import { headscaleOidcYaml, linkableUsers, linkedUserName, memberEmailProblem, memberUsernameProblem, profileReady, roleTone, suggestUsername } from './members'

describe('suggestUsername', () => {
  it('takes the part before the @, lowercased', () => {
    expect(suggestUsername('Alice@example.com')).toBe('alice')
  })

  it('drops what Headscale does not allow in a name', () => {
    expect(suggestUsername('Alice.Tan+x@example.com')).toBe('alice.tanx')
    expect(suggestUsername("o'brien@example.com")).toBe('obrien')
  })

  it('drops leading characters that are not letters', () => {
    expect(suggestUsername('9lives@example.com')).toBe('lives')
    expect(suggestUsername('_.ops@example.com')).toBe('ops')
  })

  it('is empty when nothing usable is left', () => {
    expect(suggestUsername('@example.com')).toBe('')
    expect(suggestUsername('123@example.com')).toBe('')
    expect(suggestUsername('')).toBe('')
  })
})

describe('memberUsernameProblem', () => {
  it('accepts a plain name and says nothing while empty', () => {
    expect(memberUsernameProblem('alice')).toBeNull()
    expect(memberUsernameProblem('')).toBeNull()
  })

  it("refuses an '@', which the server refuses too", () => {
    expect(memberUsernameProblem('alice@example.com')).toBe("A username cannot contain '@'.")
  })

  it('passes on the Headscale name rule', () => {
    expect(memberUsernameProblem('1alice')).toBe('It must start with a letter.')
    expect(memberUsernameProblem('al ice')).toBe('Spaces are not allowed.')
  })
})

describe('memberEmailProblem', () => {
  it('says nothing while empty or for a plain address', () => {
    expect(memberEmailProblem('')).toBeNull()
    expect(memberEmailProblem('alice@example.com')).toBeNull()
  })

  it('asks for a full address', () => {
    expect(memberEmailProblem('alice')).toBe('Enter an e-mail address, like alice@example.com.')
    expect(memberEmailProblem('alice@example')).toBe('Enter an e-mail address, like alice@example.com.')
    expect(memberEmailProblem('Alice <alice@example.com>')).toBe('Enter an e-mail address, like alice@example.com.')
  })
})

describe('linkableUsers', () => {
  const users = [
    { id: 1, name: 'alice', devices: 2 },
    { id: 2, name: 'bob', devices: 0, linkedAccountId: 9 },
    { id: 3, name: 'carol', devices: 1 },
  ]

  it('offers only users no account is linked to, by name', () => {
    const accounts = [{ id: 7, headscaleUserId: 3 }]

    expect(linkableUsers(users, accounts).map((u) => u.name)).toEqual(['alice'])
  })
})

describe('linkedUserName', () => {
  const users = [{ id: 1, name: 'alice' }, { id: 2, name: 'bob' }]

  it('names the linked user', () => {
    expect(linkedUserName({ headscaleUserId: 2 }, users)).toBe('bob')
  })

  it('is null for an account that is not linked', () => {
    expect(linkedUserName({}, users)).toBeNull()
  })

  it('still says something when the linked user is gone', () => {
    expect(linkedUserName({ headscaleUserId: 9 }, users)).toBe('user 9 (deleted)')
  })
})

describe('profileReady', () => {
  const before = { email: 'alice@example.com', displayName: 'Alice' }

  it('needs a change', () => {
    expect(profileReady(before, 'alice@example.com', 'Alice')).toBe(false)
    expect(profileReady(before, ' alice@example.com ', ' Alice ')).toBe(false)
    expect(profileReady(before, 'alice@example.com', 'Alice Tan')).toBe(true)
    expect(profileReady(before, 'alice.tan@example.com', 'Alice')).toBe(true)
  })

  it('needs an e-mail address', () => {
    expect(profileReady(before, '', 'Alice Tan')).toBe(false)
    expect(profileReady(before, 'not an address', 'Alice Tan')).toBe(false)
  })

  it('accepts an empty name: the server falls back to the e-mail', () => {
    expect(profileReady(before, 'alice@example.com', '')).toBe(true)
  })

  it('sees no change when the name was the e-mail and the field is left empty', () => {
    expect(profileReady({ email: 'alice@example.com', displayName: 'alice@example.com' }, 'alice@example.com', '')).toBe(false)
  })
})

describe('headscaleOidcYaml', () => {
  const yaml = headscaleOidcYaml({ issuer: 'https://headboard.example.com/manage/oidc', clientId: 'headscale' })

  it('carries the issuer and client id', () => {
    expect(yaml).toContain('issuer: https://headboard.example.com/manage/oidc')
    expect(yaml).toContain('client_id: headscale')
  })

  it('sets what the design needs', () => {
    expect(yaml).toContain('only_start_if_oidc_is_available: false')
    expect(yaml).toContain('email_verified_required: false')
    expect(yaml).toMatch(/pkce:\n {4}enabled: true/)
  })

  it('never holds a secret, only where to find it', () => {
    expect(yaml).toContain('client_secret: <the value of HEADBOARD_OIDC_PROVIDER_SECRET>')
  })
})

describe('roleTone', () => {
  it('gives each role that can change things its own tone, and leaves the others plain', () => {
    expect(roleTone('owner')).toBe('owner')
    expect(roleTone('admin')).toBe('admin')
    expect(roleTone('network-admin')).toBe('network')
    expect(roleTone('auditor')).toBe('neutral')
    expect(roleTone('member')).toBe('neutral')
    expect(new Set(['owner', 'admin', 'network-admin'].map(roleTone)).size).toBe(3)
  })
})
