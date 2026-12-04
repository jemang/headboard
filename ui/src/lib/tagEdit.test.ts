import { describe, expect, it } from 'vitest'
import { tagIssues, tagsToSave } from './tagEdit'

// QA finding 9: "prod" vanished and tag:unknown-zz failed only after Save
describe('tagIssues', () => {
  const known = ['tag:prod', 'tag:db']

  it('explains why a bare word is refused, and suggests the tag', () => {
    expect(tagIssues(['prod'], known)).toEqual([
      { tag: 'prod', message: expect.stringContaining('Did you mean tag:prod?') as unknown as string },
    ])
    expect(tagIssues(['tag:'], known)[0].message).toContain('needs a name')
  })

  it('refuses a tag nobody owns in tagOwners', () => {
    expect(tagIssues(['tag:unknown-zz'], known)[0].message).toBe(
      'tag:unknown-zz is not declared in tagOwners, so Headscale refuses it. Declare it under Access control > Tags first.',
    )
    expect(tagIssues(['tag:prod', 'tag:db'], known)).toEqual([])
  })

  it('checks only the prefix when the policy is not loaded', () => {
    expect(tagIssues(['tag:anything'], undefined)).toEqual([])
    expect(tagIssues(['prod'], undefined)).toHaveLength(1)
  })
})

describe('tagsToSave', () => {
  it('includes what is still typed, so it is checked too', () => {
    expect(tagsToSave(['tag:db'], ' prod ')).toEqual(['tag:db', 'prod'])
    expect(tagsToSave(['tag:db'], 'tag:db')).toEqual(['tag:db'])
  })
})
