import { describe, expect, it, vi } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { forgetDevice } from './forgetDevice'

describe('forgetDevice', () => {
  it('drops the removed device queries and reloads only the list (#87)', () => {
    const qc = new QueryClient()
    qc.setQueryData(['device', 6], { id: 6 })
    qc.setQueryData(['device-rules', 6], { rules: [] })
    qc.setQueryData(['device', 7], { id: 7 })
    qc.setQueryData(['devices'], { devices: [] })
    const invalidate = vi.spyOn(qc, 'invalidateQueries')

    forgetDevice(qc, 6)

    expect(qc.getQueryState(['device', 6])).toBeUndefined()
    expect(qc.getQueryState(['device-rules', 6])).toBeUndefined()
    expect(qc.getQueryData(['device', 7])).toEqual({ id: 7 })
    expect(invalidate).toHaveBeenCalledTimes(1)
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['devices'] })
  })
})
