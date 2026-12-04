import { describe, expect, it, vi } from 'vitest'
import { liveStream } from './liveStream'

function fakeTarget() {
  const handlers = new Map<string, Set<() => void>>()
  return {
    addEventListener: (t: string, h: () => void) => void (handlers.get(t) ?? handlers.set(t, new Set()).get(t)!).add(h),
    removeEventListener: (t: string, h: () => void) => void handlers.get(t)?.delete(h),
    fire: (t: string) => handlers.get(t)?.forEach((h) => h()),
    count: () => [...handlers.values()].reduce((n, s) => n + s.size, 0),
  }
}

describe('liveStream', () => {
  const setup = () => {
    const doc = { ...fakeTarget(), visibilityState: 'visible' as DocumentVisibilityState }
    const win = fakeTarget()
    const open = { n: 0, closed: 0 }
    const onReopen = vi.fn()
    const dispose = liveStream({
      open: () => { open.n++; return { close: () => void open.closed++ } },
      onReopen,
      doc: doc as never,
      win: win as never,
    })
    return { doc, win, open, onReopen, dispose }
  }

  // Retest item 21: cached and background pages held all six connections
  it('releases the connection when the page is cached or hidden, and reopens on return', () => {
    const t = setup()
    expect(t.open).toEqual({ n: 1, closed: 0 })

    t.win.fire('pagehide')
    expect(t.open.closed).toBe(1)
    t.win.fire('pageshow')
    expect(t.open.n).toBe(2)
    expect(t.onReopen).toHaveBeenCalledTimes(1)

    t.doc.visibilityState = 'hidden'
    t.doc.fire('visibilitychange')
    expect(t.open.closed).toBe(2)
    t.doc.visibilityState = 'visible'
    t.doc.fire('visibilitychange')
    expect(t.open.n).toBe(3)
  })

  it('never opens two streams, and cleans up fully', () => {
    const t = setup()
    t.win.fire('pageshow')
    expect(t.open.n).toBe(1)
    t.dispose()
    expect(t.open.closed).toBe(1)
    expect(t.doc.count() + t.win.count()).toBe(0)
  })
})
