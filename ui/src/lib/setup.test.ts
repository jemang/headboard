import { describe, expect, it } from 'vitest'
import { MIN_PASSWORD, setupProblem, setupToken } from './setup'

describe('setupToken', () => {
  it('reads the token after the #', () => {
    expect(setupToken('#abc_DEF-123')).toBe('abc_DEF-123')
  })

  it('is empty without one', () => {
    expect(setupToken('')).toBe('')
    expect(setupToken('#')).toBe('')
  })
})

describe('setupProblem', () => {
  it('says nothing while the form is empty', () => {
    expect(setupProblem('', '')).toBeNull()
  })

  it('asks for the minimum length', () => {
    expect(MIN_PASSWORD).toBe(12)
    expect(setupProblem('elevenchars', 'elevenchars')).toBe('Use at least 12 characters.')
  })

  it('waits for the second field before comparing', () => {
    expect(setupProblem('correct horse battery', '')).toBeNull()
  })

  it('says when the two do not match', () => {
    expect(setupProblem('correct horse battery', 'correct horse batterx')).toBe('The two passwords do not match.')
  })

  it('accepts a long matching pair', () => {
    expect(setupProblem('correct horse battery', 'correct horse battery')).toBeNull()
  })
})
