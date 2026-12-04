import { describe, expect, it } from 'vitest'
import { connectionPresentation } from './headscaleConnection'

describe('connectionPresentation', () => {
  it.each([
    ['checking', undefined, { tone: 'checking', label: 'Checking Headscale', title: 'Checking Headscale connection' }],
    ['connected', { headscaleState: 'connected' }, { tone: 'connected', label: 'Headscale connected', title: 'Headscale is connected' }],
    ['unavailable', { headscaleState: 'unavailable' }, { tone: 'unavailable', label: 'Headscale unavailable', title: 'Headscale cannot be reached' }],
  ] as const)('shows %s state', (_, health, expected) => {
    expect(connectionPresentation(health)).toMatchObject(expected)
  })

  it('shows the last successful sync while reconnecting', () => {
    const lastSynced = '2026-08-01T00:00:00Z'

    expect(connectionPresentation({ headscaleState: 'stale', headscaleLastSynced: lastSynced })).toMatchObject({
      tone: 'stale',
      label: 'Headscale reconnecting',
      title: `Last successful sync: ${new Date(lastSynced).toLocaleString()}`,
    })
  })

  // QA finding 1: a rejected key read as "reconnecting", as if it would pass
  it('says Headscale rejected the key when the server says so', () => {
    for (const state of ['stale', 'unavailable']) {
      const p = connectionPresentation({ headscaleState: state, headscaleReason: 'unauthorized', headscaleLastSynced: '2026-08-01T00:00:00Z' })
      expect(p).toMatchObject({ tone: 'unavailable', label: 'Headscale rejected the API key', word: 'key rejected', keyRejected: true })
      expect(p.title).toContain('HEADSCALE_API_KEY')
      expect(p.title).toContain('Keys > Headscale API keys')
    }
    // an outage keeps the old wording
    expect(connectionPresentation({ headscaleState: 'stale', headscaleReason: 'unreachable' })).toMatchObject({ label: 'Headscale reconnecting' })
    // a recovered connection wins over a stale reason
    expect(connectionPresentation({ headscaleState: 'connected', headscaleReason: 'unauthorized' }).tone).toBe('connected')
  })
  // Run 2 extension of item 1: HTTP 500 read "reconnecting" like an outage
  it('names an error answer apart from an outage and a rejected key', () => {
    expect(connectionPresentation({ headscaleState: 'stale', headscaleReason: 'error' })).toMatchObject({ tone: 'unavailable', label: 'Headscale is answering with errors', word: 'Headscale error' })
    expect(connectionPresentation({ headscaleState: 'unavailable', headscaleReason: 'unreachable' })).toMatchObject({ label: 'Headscale unreachable' })
    expect(connectionPresentation({ headscaleState: 'stale', headscaleReason: 'unreachable' })).toMatchObject({ label: 'Headscale reconnecting' })
  })
})
