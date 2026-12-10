import { describe, expect, it } from 'vitest'
import type { MergePlan, TailnetUser } from './api'
import { mergePlanLines } from './mergePlan'

const plan = (over: Partial<MergePlan> = {}): MergePlan => ({
  name: 'alice',
  keep: { id: 2, name: 'alice', email: 'alice@one.example', providerId: 'oidc/abc' },
  remove: { id: 1, name: 'alice' },
  stale: [],
  waiting: [],
  activeKeys: [],
  oldKeys: 0,
  sameEmail: false,
  peerRefresh: 'save',
  ...over,
})

const users = (removeLinked?: number, keepLinked?: number): TailnetUser[] => [
  { id: 1, name: 'alice', devices: 0, linkedAccountId: removeLinked },
  { id: 2, name: 'alice', devices: 1, providerId: 'oidc/abc', linkedAccountId: keepLinked },
]

describe('mergePlanLines', () => {
  it('names the kept and deleted user and the devices that move', () => {
    const lines = mergePlanLines(plan({ stale: [{ id: 7, name: 'laptop' }, { id: 8, name: 'phone' }] }), users())

    expect(lines[0]).toBe('Keeps alice (OIDC), alice@one.example.')
    expect(lines[1]).toMatch(/Deletes the hand-made alice .* last step/)
    expect(lines).toContain('2 devices already signed in as alice (OIDC): laptop, phone. Their old records under the hand-made user are removed.')
  })

  it('uses the singular for one device', () => {
    expect(mergePlanLines(plan({ stale: [{ id: 7, name: 'laptop' }] }), users())).toContain(
      '1 device already signed in as alice (OIDC): laptop. Its old record under the hand-made user is removed.',
    )
  })

  it('says the policy is saved again for fresh peer lists', () => {
    expect(mergePlanLines(plan(), users())).toContain('Then Headboard saves the policy again unchanged, so connected devices get fresh peer lists.')
  })

  it('promises no policy save when Headscale keeps the policy in a file', () => {
    expect(mergePlanLines(plan({ peerRefresh: 'file' }), users()).join(' ')).not.toMatch(/saves the policy/)
    expect(mergePlanLines(plan({ peerRefresh: 'none' }), users()).join(' ')).not.toMatch(/saves the policy/)
  })

  it('says there is nothing to move when the user owns no devices', () => {
    expect(mergePlanLines(plan(), users())).toContain('No devices to move: the hand-made user owns none.')
  })

  it('moves the account link, or unlinks when the kept user has its own', () => {
    expect(mergePlanLines(plan(), users(5))).toContain('Its linked Headboard account moves to alice (OIDC).')
    expect(mergePlanLines(plan(), users(5, 6))).toContain('Its Headboard account is unlinked, because alice (OIDC) already has one.')
    expect(mergePlanLines(plan(), users()).join(' ')).not.toMatch(/Headboard account/)
  })

  it('counts old pre-auth keys with correct grammar', () => {
    expect(mergePlanLines(plan({ oldKeys: 1 }), users())).toContain('1 used or expired pre-auth key is deleted with it; it cannot enrol anything.')
    expect(mergePlanLines(plan({ oldKeys: 3 }), users())).toContain('3 used or expired pre-auth keys are deleted with it; they cannot enrol anything.')
  })
})
