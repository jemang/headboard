import { describe, expect, it } from 'vitest'
import { isRunningBuild, watchForUpdate } from './pwa'

describe('isRunningBuild', () => {
  it('matches when the page already runs the waiting worker’s bundle', () => {
    expect(isRunningBuild(['assets/index-abc.js', 'assets/index-def.css'], ['https://hb.example.com/manage/assets/index-abc.js'])).toBe(true)
  })

  it('does not match a different bundle', () => {
    expect(isRunningBuild(['assets/index-new.js'], ['https://hb.example.com/assets/index-old.js'])).toBe(false)
  })

  it('does not match when the worker reports nothing', () => {
    expect(isRunningBuild([], ['https://hb.example.com/assets/index-abc.js'])).toBe(false)
  })
})

// Retest 3: the update bar for an open tab after a new build. The browser
// parts (register, update checks) are not unit-testable; the decision is.
describe('watchForUpdate', () => {
  class FakeWorker {
    state = 'installing'
    sent: unknown[] = []
    private listeners: (() => void)[] = []
    addEventListener(_: 'statechange', l: () => void) { this.listeners.push(l) }
    postMessage(m: unknown) { this.sent.push(m) }
    become(state: string) { this.state = state; this.listeners.forEach((l) => l()) }
  }
  class FakeReg {
    waiting: FakeWorker | null = null
    installing: FakeWorker | null = null
    private found: (() => void)[] = []
    addEventListener(_: 'updatefound', l: () => void) { this.found.push(l) }
    newBuild(w: FakeWorker) { this.installing = w; this.found.forEach((l) => l()) }
  }

  const page = ['https://hb.example.com/assets/index-old.js']
  const setup = (reg: FakeReg, controlled: boolean, build = ['assets/index-new.js']) => {
    const offers: (() => void)[] = []
    let reloaded = 0
    let applied: (() => void) | null = null
    watchForUpdate(reg, {
      hasController: () => controlled,
      precache: async () => build,
      pageScripts: page,
      onUpdate: (apply) => offers.push(apply),
      onApplied: (done) => { applied = done },
      reload: () => { reloaded++ },
    })
    return { offers, reloaded: () => reloaded, takeOver: () => applied?.() }
  }
  const flush = () => new Promise((r) => setTimeout(r, 0))

  it('offers a new build that finishes installing while the tab is open', async () => {
    const reg = new FakeReg()
    const s = setup(reg, true)
    const w = new FakeWorker()
    reg.newBuild(w)
    w.become('installed')
    await flush()
    expect(s.offers).toHaveLength(1)

    s.offers[0]()
    expect(w.sent).toEqual([{ type: 'SKIP_WAITING' }])
    expect(s.reloaded()).toBe(0) // only once the new worker has taken over
    s.takeOver()
    expect(s.reloaded()).toBe(1)
  })

  it('offers a worker that was already waiting when the tab opened', async () => {
    const reg = new FakeReg()
    reg.waiting = new FakeWorker()
    const s = setup(reg, true)
    await flush()
    expect(s.offers).toHaveLength(1)
  })

  it('says nothing on the first install, or when the page already runs that build', async () => {
    const first = new FakeReg()
    const a = setup(first, false)
    const w = new FakeWorker()
    first.newBuild(w)
    w.become('installed')

    const same = new FakeReg()
    same.waiting = new FakeWorker()
    const b = setup(same, true, ['assets/index-old.js'])
    await flush()
    expect(a.offers).toHaveLength(0)
    expect(b.offers).toHaveLength(0)
  })
})
