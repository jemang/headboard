import { describe, expect, it } from 'vitest'
import { hiddenEdges, scrollCueClass } from './scrollCue'

describe('scroll cue', () => {
  it('fades only the edges that hide more of the row', () => {
    expect(hiddenEdges(0, 390, 390)).toEqual({ start: false, end: false })
    expect(hiddenEdges(0, 390, 600)).toEqual({ start: false, end: true })
    expect(hiddenEdges(100, 390, 600)).toEqual({ start: true, end: true })
    expect(hiddenEdges(210, 390, 600)).toEqual({ start: true, end: false })
  })

  it('is no mask when everything fits', () => {
    expect(scrollCueClass({ start: false, end: false })).toBe('')
    expect(scrollCueClass({ start: false, end: true })).toContain('transparent)]')
    expect(scrollCueClass({ start: true, end: true })).toContain('to_right,transparent,')
  })
})
