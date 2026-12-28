import { describe, expect, it } from 'vitest'
import type { Account, TailnetUser } from './api'
import { listPeople, listUsers, usersWithoutAccount } from './peopleUsers'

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

describe('listPeople', () => {
  const account = (id: number, email: string, extra: Partial<Account> = {}): Account =>
    ({ id, email, displayName: email, role: 'member', admission: 'active', ...extra }) as Account
  const user = (id: number, name: string, devices: number): TailnetUser => ({ id, name, devices })

  const accounts = [
    account(1, 'owner@example.com', { displayName: 'Owner', role: 'owner' }),
    account(2, 'dina@example.com', { displayName: 'Dina Lee', username: 'dina', headscaleUserId: 20 }),
    account(3, 'al@example.com', { displayName: 'Al', username: 'al', headscaleUserId: 30 }),
    account(4, 'gone@example.com', { headscaleUserId: 99 }),
  ]
  const users = [user(20, 'dina', 1), user(30, 'al', 4), user(40, 'service', 2)]

  it('puts each account with its Headscale user, most devices first, then by name', () => {
    const got = listPeople(accounts, users, '', 'all')

    expect(got.map((p) => p.account.email)).toEqual(['al@example.com', 'dina@example.com', 'gone@example.com', 'owner@example.com'])
    expect(got[0].user?.name).toBe('al')
    // No Headscale user, or one that no longer exists: a person all the same.
    expect(got[2].user).toBeNull()
    expect(got[3].user).toBeNull()
  })

  it('finds a person by name, e-mail, username or the name of their Headscale user', () => {
    expect(listPeople(accounts, users, 'LEE', 'all').map((p) => p.account.id)).toEqual([2])
    expect(listPeople(accounts, users, 'owner@', 'all').map((p) => p.account.id)).toEqual([1])
    expect(listPeople(accounts, users, 'dina', 'all').map((p) => p.account.id)).toEqual([2])
    expect(listPeople(accounts, users, 'nobody', 'all')).toEqual([])
  })

  it('filters by whether the person owns devices', () => {
    expect(listPeople(accounts, users, '', 'devices').map((p) => p.account.id)).toEqual([3, 2])
    expect(listPeople(accounts, users, '', 'none').map((p) => p.account.id)).toEqual([4, 1])
  })
})

describe('usersWithoutAccount', () => {
  it('keeps only the Headscale users no account is linked to', () => {
    const accounts = [{ id: 1, email: 'a@example.com', headscaleUserId: 20 }] as Account[]
    const users: TailnetUser[] = [
      { id: 20, name: 'dina', devices: 1 },
      { id: 40, name: 'service', devices: 0 },
      { id: 50, name: 'ops', devices: 3 },
    ]

    expect(usersWithoutAccount(accounts, users).map((u) => u.name)).toEqual(['ops', 'service'])
  })
})
