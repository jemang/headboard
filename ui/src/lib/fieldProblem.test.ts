import { describe, expect, it } from 'vitest'
import { ApiError } from './api'
import { describeRule, fieldProblem } from './fieldProblem'

const PATTERN = 'expected string to match pattern ^[A-Za-z0-9][A-Za-z0-9._-]*$'

describe('fieldProblem', () => {
  it('names what is wrong with the entered value', () => {
    expect(describeRule('expected length <= 63', 'x'.repeat(70))).toBe('too long: 70 characters, at most 63')
    expect(describeRule('expected length >= 1', '')).toBe('it cannot be empty')
    expect(describeRule(PATTERN, 'pve one')).toBe('spaces are not allowed')
    expect(describeRule(PATTERN, 'pve/1')).toBe("'/' is not allowed here")
    expect(describeRule(PATTERN, '-pve')).toBe("'-' is not allowed here")
  })

  // Run 2 item 19: the toast said only "validation failed"
  it('reads the field out of the server error and ignores other fields', () => {
    const err = new ApiError(422, 'validation failed: name: expected length <= 63', undefined, [{ field: 'name', message: 'expected length <= 63' }])
    expect(fieldProblem(err, 'name', 'x'.repeat(64))).toBe('too long: 64 characters, at most 63')
    expect(fieldProblem(err, 'targetRef', 'x')).toBeNull()
    expect(fieldProblem(new Error('boom'), 'name', 'x')).toBeNull()
  })
})
