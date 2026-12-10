import { describe, expect, it } from 'vitest'
import { seenAgo } from './seenAgo'

const NOW = Date.parse('2026-10-12T12:00:00Z')
const before = (ms: number) => new Date(NOW - ms).toISOString()
const MIN = 60_000

describe('seenAgo', () => {
  it('uses minutes, then hours, then days', () => {
    expect(seenAgo(before(25 * MIN), NOW, 'en')).toBe('25 minutes ago')
    expect(seenAgo(before(3 * 60 * MIN), NOW, 'en')).toBe('3 hours ago')
    expect(seenAgo(before(47 * 60 * MIN), NOW, 'en')).toBe('47 hours ago')
    expect(seenAgo(before(7 * 24 * 60 * MIN), NOW, 'en')).toBe('7 days ago')
  })

  it('says a dash for an unreadable time', () => {
    expect(seenAgo('not a date', NOW, 'en')).toBe('—')
  })
})
