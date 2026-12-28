import { describe, expect, it } from 'vitest'
import { filterOptions, moveActive, type ComboOption } from './combobox'

const options: ComboOption[] = [
  { value: '', label: '— not linked —' },
  { value: '1', label: 'alice@example.com (admin)' },
  { value: '2', label: 'bob@example.com (member)', hint: 'Bob Tan' },
  { value: '3', label: 'Carol@Example.com (member)' },
]

describe('filterOptions', () => {
  it('returns every option for an empty search', () => {
    expect(filterOptions(options, '')).toEqual(options)
    expect(filterOptions(options, '   ')).toEqual(options)
  })

  it('matches any part of the label, whatever the case', () => {
    expect(filterOptions(options, 'CAROL').map((o) => o.value)).toEqual(['3'])
    expect(filterOptions(options, 'member').map((o) => o.value)).toEqual(['2', '3'])
  })

  it('matches the hint too', () => {
    expect(filterOptions(options, 'tan').map((o) => o.value)).toEqual(['2'])
  })

  it('needs every word, in any order', () => {
    expect(filterOptions(options, 'member bob').map((o) => o.value)).toEqual(['2'])
    expect(filterOptions(options, 'admin bob')).toEqual([])
  })
})

describe('moveActive', () => {
  it('steps through the list and wraps at both ends', () => {
    expect(moveActive(0, 1, 3)).toBe(1)
    expect(moveActive(2, 1, 3)).toBe(0)
    expect(moveActive(0, -1, 3)).toBe(2)
  })

  it('stays put in an empty list', () => {
    expect(moveActive(0, 1, 0)).toBe(0)
  })
})
