import { describe, expect, it } from 'vitest'
import { IOS_HINT_KEY, createInstall, isIosSafari, isStandalone } from './install'

const CHROME_MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36'
const SAFARI_IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
const SAFARI_IPAD = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15'
const CHROME_IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/140.0 Mobile/15E148 Safari/604.1'

function fakeWindow(opts: { ua?: string; standalone?: boolean; touch?: number; stored?: Record<string, string> } = {}) {
  const handlers: Record<string, ((e: Event) => void)[]> = {}
  const store: Record<string, string> = { ...opts.stored }
  const win = {
    addEventListener: (type: string, l: (e: Event) => void) => (handlers[type] ??= []).push(l),
    matchMedia: () => ({ matches: opts.standalone ?? false }),
    navigator: { userAgent: opts.ua ?? CHROME_MAC, maxTouchPoints: opts.touch ?? 0 },
    localStorage: { getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => void (store[k] = v) },
  }
  const fire = (type: string, e: Event) => handlers[type]?.forEach((l) => l(e))

  return { win, fire, store }
}

function promptEvent(outcome: 'accepted' | 'dismissed') {
  let prevented = false
  let prompted = 0
  const e = Object.assign(new Event('beforeinstallprompt'), {
    prompt: async () => void prompted++,
    userChoice: Promise.resolve({ outcome }),
  })
  e.preventDefault = () => void (prevented = true)

  return { e, prevented: () => prevented, prompted: () => prompted }
}

describe('install detection', () => {
  it('tells Safari on iOS from other browsers', () => {
    expect(isIosSafari(SAFARI_IPHONE)).toBe(true)
    expect(isIosSafari(SAFARI_IPAD, 5)).toBe(true)
    expect(isIosSafari(SAFARI_IPAD, 0)).toBe(false) // a real Mac
    expect(isIosSafari(CHROME_IPHONE)).toBe(false)
    expect(isIosSafari(CHROME_MAC)).toBe(false)
  })

  it('knows when it runs as the installed app', () => {
    expect(isStandalone({ matchMedia: () => ({ matches: true }), navigator: { userAgent: '' } })).toBe(true)
    expect(isStandalone({ matchMedia: () => ({ matches: false }), navigator: { userAgent: '', standalone: true } })).toBe(true)
    expect(isStandalone({ matchMedia: () => ({ matches: false }), navigator: { userAgent: '' } })).toBe(false)
  })
})

describe('createInstall', () => {
  it('keeps the browser prompt for the Install item and uses it once', async () => {
    const { win, fire } = fakeWindow()
    const install = createInstall(win)
    expect(install.get().canInstall).toBe(false)

    const p = promptEvent('accepted')
    let changes = 0
    install.subscribe(() => changes++)
    fire('beforeinstallprompt', p.e)
    expect(p.prevented()).toBe(true)
    expect(install.get().canInstall).toBe(true)
    expect(changes).toBe(1)

    expect(await install.promptInstall()).toBe(true)
    expect(p.prompted()).toBe(1)
    expect(install.get().canInstall).toBe(false)
    expect(await install.promptInstall()).toBe(false)
  })

  it('reports a dismissed prompt and clears on appinstalled', async () => {
    const { win, fire } = fakeWindow()
    const install = createInstall(win)
    fire('beforeinstallprompt', promptEvent('dismissed').e)
    expect(await install.promptInstall()).toBe(false)

    fire('beforeinstallprompt', promptEvent('accepted').e)
    fire('appinstalled', new Event('appinstalled'))
    expect(install.get()).toEqual({ canInstall: false, installed: true, iosHint: false })
  })

  it('shows the iOS hint until it is dismissed, and remembers that', () => {
    const { win, store } = fakeWindow({ ua: SAFARI_IPHONE })
    const install = createInstall(win)
    expect(install.get().iosHint).toBe(true)
    install.dismissIosHint()
    expect(install.get().iosHint).toBe(false)
    expect(store[IOS_HINT_KEY]).toBe('1')

    expect(createInstall(fakeWindow({ ua: SAFARI_IPHONE, stored: { [IOS_HINT_KEY]: '1' } }).win).get().iosHint).toBe(false)
  })

  it('offers nothing in the installed app', () => {
    const state = createInstall(fakeWindow({ ua: SAFARI_IPHONE, standalone: true }).win).get()
    expect(state).toEqual({ canInstall: false, installed: true, iosHint: false })
  })
})
