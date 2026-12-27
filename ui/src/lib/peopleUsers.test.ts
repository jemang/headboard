import { describe, expect, it } from 'vitest'
import type { Account, TailnetUser } from './api'
import { listUsers } from './peopleUsers'

const users: TailnetUser[] = [
  { id: 1, name: 'pve1', devices: 0 },
  { id: 2, name: 'carol', devices: 2, email: 'carol@example.com' },
  { id: 3, name: 'bob', devices: 1, displayName: 'Robert' },
  { id: 4, name: 'alice', devices: 2 },
  { id: 5, name: 'app-1', devices: 0 },
]
const accounts = [{ id: 10, headscaleUserId: 2 }, { id: 11 }] as Account[]
const names = (list: TailnetUser[]) => list.map((u) => u.name)

describe('listUsers', () => {
  it('puts the users owning the most devices first, names in order within a count', () => {
    expect(names(listUsers(users, accounts, '', 'all'))).toEqual(['alice', 'carol', 'bob', 'app-1', 'pve1'])
  })

  it('searches name, display name and e-mail, any case', () => {
    expect(names(listUsers(users, accounts, 'ROBERT', 'all'))).toEqual(['bob'])
    expect(names(listUsers(users, accounts, 'example.com', 'all'))).toEqual(['carol'])
    expect(names(listUsers(users, accounts, ' pve ', 'all'))).toEqual(['pve1'])
    expect(listUsers(users, accounts, 'nobody', 'all')).toEqual([])
  })

  it('filters by owning devices and by having no linked account', () => {
    expect(names(listUsers(users, accounts, '', 'devices'))).toEqual(['alice', 'carol', 'bob'])
    expect(names(listUsers(users, accounts, '', 'none'))).toEqual(['app-1', 'pve1'])
    // carol is the only one an account is linked to
    expect(names(listUsers(users, accounts, '', 'unlinked'))).toEqual(['alice', 'bob', 'app-1', 'pve1'])
    expect(names(listUsers(users, accounts, 'a', 'devices'))).toEqual(['alice', 'carol'])
  })

  it('does not reorder the list it was given', () => {
    const before = names(users)
    listUsers(users, accounts, '', 'all')
    expect(names(users)).toEqual(before)
  })
})
