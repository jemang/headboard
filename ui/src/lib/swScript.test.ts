import { describe, expect, it } from 'vitest'
import sw from '../../public/sw.js?raw'

// public/sw.js cannot be imported (it runs in a worker scope), so its two
// load-bearing choices are pinned by reading it. Retest item 21: cache-first
// assets sometimes gave the page an empty bundle (blank page), and API calls
// dispatched to a cold worker hung on "Loading…".
const assetHandler = sw.slice(sw.indexOf("if (path.startsWith('assets/'))"))

describe('service worker script', () => {
  it('fetches hashed assets from the network first, the cache only as the offline fallback', () => {
    expect(assetHandler.indexOf('await fetch(request)')).toBeGreaterThan(-1)
    expect(assetHandler.indexOf('await fetch(request)')).toBeLessThan(assetHandler.indexOf('caches.match('))
    expect(assetHandler).toMatch(/catch \(err\)[\s\S]*caches\.match/)
  })

  it('routes /api and /auth past the worker where the browser supports it', () => {
    expect(sw).toContain("at('api{/*}?') }, source: 'network'")
    expect(sw).toContain("at('auth{/*}?') }, source: 'network'")
  })
})

// Retest 3 item 33: served files are public; they carry no source notes that
// name the repo's internal packages, and the HTML template no comments.
describe('served static files', () => {
  it('name no internal package paths', async () => {
    const index = (await import('../../index.html?raw')).default
    expect(sw).not.toMatch(/internal\//)
    expect(index).not.toMatch(/internal\//)
    expect(index).not.toContain('<!--')
  })
})
