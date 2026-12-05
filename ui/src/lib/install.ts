/**
 * Installing Headboard as an app.
 *
 * Chrome and Edge fire beforeinstallprompt when the page is installable; the
 * event is kept so an "Install app" item can show the prompt later, on
 * request, instead of the browser's own mini bar. iOS Safari has no prompt
 * API at all, so there the item is a one-line hint, dismissed for good once
 * the person closes it.
 *
 * Nothing is shown on every page: the item lives on Account → Profile and in
 * the command palette.
 */

import { useSyncExternalStore } from 'react'

/** The part of BeforeInstallPromptEvent used here (not in the DOM typings). */
export interface InstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

export const IOS_HINT_KEY = 'headboard.iosInstallHint.dismissed'

interface InstallWindow {
  addEventListener: (type: string, listener: (e: Event) => void) => void
  matchMedia?: (query: string) => { matches: boolean }
  navigator: { userAgent: string; standalone?: boolean; maxTouchPoints?: number }
  localStorage?: Pick<Storage, 'getItem' | 'setItem'>
}

/** Running as the installed app, not in a browser tab. */
export function isStandalone(win: Pick<InstallWindow, 'matchMedia' | 'navigator'>): boolean {
  return win.matchMedia?.('(display-mode: standalone)').matches === true || win.navigator.standalone === true
}

/**
 * Safari on an iPhone or iPad, in a tab. iPadOS reports a Mac user agent, so
 * a touch screen is what tells it apart. Chrome and Firefox on iOS say CriOS
 * and FxiOS; they cannot add to the home screen from their own menus.
 */
export function isIosSafari(ua: string, maxTouchPoints = 0): boolean {
  const ios = /iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && maxTouchPoints > 1)

  return ios && /Safari\//.test(ua) && !/CriOS|FxiOS|EdgiOS/.test(ua)
}

export interface InstallState {
  /** The browser offered an install prompt; promptInstall shows it. */
  canInstall: boolean
  /** iOS Safari, not installed, and the hint not dismissed. */
  iosHint: boolean
  installed: boolean
}

/** One page's install state. createInstall is separate from the module instance so tests get a fresh one. */
export function createInstall(win: InstallWindow) {
  let deferred: InstallPromptEvent | null = null
  const listeners = new Set<() => void>()
  const standalone = isStandalone(win)
  let state: InstallState = {
    canInstall: false,
    installed: standalone,
    iosHint: !standalone && isIosSafari(win.navigator.userAgent, win.navigator.maxTouchPoints) && win.localStorage?.getItem(IOS_HINT_KEY) !== '1',
  }

  const set = (next: Partial<InstallState>) => {
    state = { ...state, ...next }
    listeners.forEach((l) => l())
  }

  win.addEventListener('beforeinstallprompt', (e) => {
    // Keep it for the Install item rather than letting the browser show its bar.
    e.preventDefault()
    deferred = e as InstallPromptEvent
    set({ canInstall: true })
  })
  win.addEventListener('appinstalled', () => {
    deferred = null
    set({ canInstall: false, installed: true, iosHint: false })
  })

  return {
    get: () => state,
    subscribe(l: () => void) {
      listeners.add(l)

      return () => listeners.delete(l)
    },
    /** Shows the browser's install prompt; resolves true when the person accepted. */
    async promptInstall(): Promise<boolean> {
      const e = deferred
      if (!e) return false
      // A prompt event can be used once.
      deferred = null
      set({ canInstall: false })
      await e.prompt()
      const choice = await e.userChoice

      return choice.outcome === 'accepted'
    },
    dismissIosHint() {
      win.localStorage?.setItem(IOS_HINT_KEY, '1')
      set({ iosHint: false })
    },
  }
}

export type Install = ReturnType<typeof createInstall>

// Created at import, from main.tsx's first import of the app: the browser may
// fire beforeinstallprompt before React has rendered anything.
const install: Install | null = typeof window === 'undefined' ? null : createInstall(window as unknown as InstallWindow)

const none: InstallState = { canInstall: false, iosHint: false, installed: false }
const subscribe = install?.subscribe ?? (() => () => {})
const snapshot = install?.get ?? (() => none)
const promptInstall = () => install?.promptInstall() ?? Promise.resolve(false)
const dismissIosHint = () => install?.dismissIosHint()

export function useInstall(): InstallState & { promptInstall: () => Promise<boolean>; dismissIosHint: () => void } {
  const state = useSyncExternalStore(subscribe, snapshot, () => none)

  return { ...state, promptInstall, dismissIosHint }
}
