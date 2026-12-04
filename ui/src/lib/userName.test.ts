import { describe, expect, it } from 'vitest'
import { USER_NAME_RULE, userNameProblem } from './userName'

// QA findings 2 and 3: "Bad Name!" was sent and failed with a generic error
describe('userNameProblem', () => {
  it('accepts what Headscale accepts', () => {
    for (const ok of ['ops', 'alice.smith', 'ci_bot-2', 'bob@example.com', 'Zoë']) expect(userNameProblem(ok), ok).toBeNull()
    expect(userNameProblem('')).toBeNull()
  })

  it("refuses with Headscale's reason, in one plain sentence", () => {
    expect(userNameProblem('Bad Name!')).toBe('Spaces are not allowed.')
    expect(userNameProblem('bad!')).toBe("'!' is not allowed in a user name.")
    expect(userNameProblem('x')).toBe('Too short: at least 2 characters.')
    expect(userNameProblem('1ops')).toBe('It must start with a letter.')
    expect(userNameProblem('-ops')).toBe('It must start with a letter.')
    expect(userNameProblem('a@b@c')).toBe("Only one '@' is allowed.")
  })
})

describe('user name length', () => {
  // Retest item 22: a 70-character name only failed on the server
  it('refuses more than 63 characters before anything is sent', () => {
    expect(userNameProblem('a'.repeat(63))).toBeNull()
    expect(userNameProblem('a'.repeat(70))).toBe('Too long: 70 characters, at most 63.')
    expect(USER_NAME_RULE).toContain('2 to 63 characters')
  })
})
