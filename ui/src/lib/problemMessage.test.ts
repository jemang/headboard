import { describe, expect, it } from 'vitest'
import { problemMessage } from './api'

// QA finding 5: the toast said only "validation failed"
describe('problemMessage', () => {
  it('adds the field and rule from Huma validation errors', () => {
    expect(
      problemMessage({
        title: 'Unprocessable Entity',
        detail: 'validation failed',
        errors: [{ message: 'expected string to match pattern ^[A-Za-z0-9][A-Za-z0-9._-]*$', location: 'body.name' }],
      }),
    ).toBe('The name is not accepted (it does not have the required form).')
  })

  // Retest item 22: "validation failed: name: expected length <= 63" in a toast
  it('says in plain words what is wrong, with the value huma echoes back', () => {
    expect(
      problemMessage({ detail: 'validation failed', errors: [{ message: 'expected length <= 63', location: 'body.name', value: 'x'.repeat(70) }] }),
    ).toBe('The name is not accepted (too long: 70 characters, at most 63).')
    expect(problemMessage({ detail: 'validation failed', errors: [{ message: 'expected length <= 63', location: 'body.name' }] })).toBe(
      'The name is not accepted (too long: at most 63 characters).',
    )
    expect(problemMessage({ detail: 'validation failed', errors: [{ message: 'expected string to match pattern ^[a-z]+$', location: 'body.name', value: 'pve 1' }] })).toBe(
      'The name is not accepted (spaces are not allowed).',
    )
  })

  // Retest: a Headscale 500 read "could not list pre-auth keys. Not accepted (…)"
  it('does not call an upstream failure "not accepted"', () => {
    expect(
      problemMessage({ detail: 'could not list pre-auth keys', errors: [{ message: 'headscale GET /api/v1/preauthkey: 500' }] }),
    ).toBe('Could not list pre-auth keys (headscale GET /api/v1/preauthkey: 500).')
  })

  // Retest 3 item 34: lower-case server texts read like log lines
  it('turns a plain detail into a sentence', () => {
    expect(problemMessage({ detail: 'an agent with that name already exists' })).toBe('An agent with that name already exists.')
    expect(problemMessage({ detail: 'registration not found' })).toBe('Registration not found.')
    expect(problemMessage({ title: 'Bad Gateway' })).toBe('Bad Gateway.')
    expect(problemMessage({ detail: 'That registration is no longer pending. Check the ID, or the device may already be approved.' })).toBe(
      'That registration is no longer pending. Check the ID, or the device may already be approved.',
    )
    expect(problemMessage(undefined)).toBeUndefined()
  })

  it('leaves a first word that is a value alone', () => {
    expect(problemMessage({ detail: 'tag:prod has no owner' })).toBe('tag:prod has no owner.')
    expect(problemMessage({ detail: 'alice@example.com is already linked' })).toBe('alice@example.com is already linked.')
  })
})
