import { describe, expect, it } from 'vitest'
import { badgeCount, emailNote, filterQuery, occurrenceLabel } from './notifications'

describe('notifications helpers', () => {
  it('maps a filter chip to the query', () => {
    expect(filterQuery('all')).toEqual({})
    expect(filterQuery('all', true)).toEqual({ unread: true })
    expect(filterQuery('critical')).toEqual({ severity: 'critical' })
    expect(filterQuery('critical', true)).toEqual({ severity: 'critical', unread: true })
  })

  it('caps the badge and hides zero', () => {
    expect(badgeCount(0)).toBe('')
    expect(badgeCount(7)).toBe('7')
    expect(badgeCount(140)).toBe('99+')
  })

  it('counts merged events only when there were several', () => {
    const now = new Date('2026-12-01T15:00:00')
    expect(occurrenceLabel({ occurrences: 1, firstSeen: '2026-12-01T09:00:00' }, now)).toBe('')
    expect(occurrenceLabel({ occurrences: 4, firstSeen: '2026-12-01T09:00:00' }, now)).toMatch(/^4 times since /)
  })

  it('explains the e-mail state', () => {
    expect(emailNote({ emailState: 'none' })).toBe('')
    expect(emailNote({ emailState: 'sent' })).toBe('E-mailed')
    expect(emailNote({ emailState: 'pending', emailError: 'connection refused' })).toBe('E-mail failed, retrying: connection refused')
    expect(emailNote({ emailState: 'skipped', emailError: 'turned off in this admin’s preferences' })).toContain('Not e-mailed')
  })
})
