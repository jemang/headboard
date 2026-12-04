/**
 * True when the page already runs the bundle a waiting worker would install:
 * navigations go to the network, so after a deploy the old worker can serve
 * the new page, and offering "update" for it would only reload the same build.
 */
export function isRunningBuild(workerPrecache: string[], pageScripts: string[]): boolean {
  const scripts = workerPrecache.filter((p) => p.endsWith('.js'))
  if (scripts.length === 0) return false

  return scripts.every((p) => pageScripts.some((src) => new URL(src).pathname.endsWith('/' + p)))
}

/** Asks a worker which assets its build precaches. */
function workerPrecache(worker: WorkerLike): Promise<string[]> {
  return new Promise((resolve) => {
    const channel = new MessageChannel()
    const timer = setTimeout(() => resolve([]), 2000)
    channel.port1.onmessage = (e) => {
      clearTimeout(timer)
      resolve(Array.isArray(e.data?.precache) ? e.data.precache : [])
    }
    worker.postMessage({ type: 'GET_BUILD' }, [channel.port2])
  })
}

/**
 * Registers the service worker in production builds and reports a waiting
 * update. Paths are relative to <base href>, so a /manage deployment gets a
 * worker scoped to /manage/ and nothing else on the host. An installed app can
 * stay open for days without navigating, so it also checks for a new worker
 * when it comes back into view, comes back online, and every 30 minutes.
 */
export function registerServiceWorker(onUpdate: (apply: () => void) => void) {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return

  const url = new URL('sw.js', document.baseURI)
  const scope = new URL('./', document.baseURI).pathname
  const pageScripts = [...document.querySelectorAll<HTMLScriptElement>('script[src]')].map((s) => s.src)

  void navigator.serviceWorker.register(url, { scope, updateViaCache: 'none' }).then((reg) => {
    watchForUpdate(reg, {
      hasController: () => navigator.serviceWorker.controller !== null,
      precache: workerPrecache,
      pageScripts,
      onUpdate,
      onApplied: (done) => navigator.serviceWorker.addEventListener('controllerchange', done, { once: true }),
      reload: () => window.location.reload(),
    })

    const check = () => {
      if (document.visibilityState === 'visible') void reg.update().catch(() => {})
    }
    document.addEventListener('visibilitychange', check)
    window.addEventListener('online', check)
    setInterval(check, 30 * 60_000)
  })
}

/** The parts of a ServiceWorkerRegistration the update check uses. */
export interface RegistrationLike {
  waiting: WorkerLike | null
  installing: WorkerLike | null
  addEventListener(type: 'updatefound', listener: () => void): void
}

/** The parts of a ServiceWorker the update check uses. */
export interface WorkerLike {
  state: string
  addEventListener(type: 'statechange', listener: () => void): void
  postMessage(message: unknown, transfer?: Transferable[]): void
}

/**
 * Offers a waiting worker as an update, once per worker, and only when the
 * page is already controlled (the very first install is not an "update") and
 * the worker carries a different build than the page runs. Applying it tells
 * the worker to take over and reloads once it has.
 */
export function watchForUpdate(
  reg: RegistrationLike,
  deps: {
    hasController: () => boolean
    precache: (worker: WorkerLike) => Promise<string[]>
    pageScripts: string[]
    onUpdate: (apply: () => void) => void
    onApplied: (done: () => void) => void
    reload: () => void
  },
) {
  const offer = async (worker: WorkerLike) => {
    if (isRunningBuild(await deps.precache(worker), deps.pageScripts)) return

    deps.onUpdate(() => {
      deps.onApplied(deps.reload)
      worker.postMessage({ type: 'SKIP_WAITING' })
    })
  }

  const watch = (worker: WorkerLike | null) => {
    worker?.addEventListener('statechange', () => {
      if (worker.state === 'installed' && deps.hasController()) void offer(worker)
    })
  }

  if (reg.waiting && deps.hasController()) void offer(reg.waiting)
  watch(reg.installing)
  reg.addEventListener('updatefound', () => watch(reg.installing))
}
