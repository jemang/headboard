import { describe, expect, it } from 'vitest'
import { agentNameProblem } from './sshAgentName'

// QA finding 5: "qa agent!" got only a toast "validation failed"
describe('agentNameProblem', () => {
  it('accepts what the server accepts', () => {
    for (const ok of ['pve1', 'web-01', 'host.lan', 'a_b', '9lives']) expect(agentNameProblem(ok), ok).toBeNull()
    expect(agentNameProblem('')).toBeNull()
  })

  it('names the rule that is broken', () => {
    expect(agentNameProblem('qa agent!')).toBe('spaces are not allowed')
    expect(agentNameProblem('qa!')).toBe("'!' is not allowed")
    expect(agentNameProblem('-pve')).toBe('it must start with a letter or digit')
    expect(agentNameProblem('a'.repeat(64))).toBe('too long')
  })

  it('matches the server pattern', () => {
    const server = /^[A-Za-z0-9][A-Za-z0-9._-]*$/
    for (const s of ['pve1', 'qa agent!', '-x', 'a.b', 'ü', 'x y']) expect(agentNameProblem(s) === null, s).toBe(server.test(s))
  })
})
