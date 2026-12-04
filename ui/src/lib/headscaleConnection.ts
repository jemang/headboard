type HeadscaleHealth = {
  headscaleState?: string
  headscaleLastSynced?: string
  /** Why polls fail; the server sends it to signed-in admins only. */
  headscaleReason?: string
}

export type ConnectionPresentation = {
  tone: 'connected' | 'stale' | 'unavailable' | 'checking'
  label: string
  title: string
  /** One word or two for the phone header. */
  word: string
  /** Headscale rejected Headboard's API key: waiting will not fix it. */
  keyRejected?: boolean
}

/** Shown when Headscale answers 401/403: the key expired or was revoked. */
export const KEY_REJECTED_HELP =
  "Headscale rejected Headboard's API key (expired or revoked). Mint a new key, set it as HEADSCALE_API_KEY and restart Headboard; Keys > Headscale API keys shows each key's time left."

// connectionPresentation keeps the visual states explicit: unknown server
// values fail closed to unavailable instead of presenting a false green state.
export function connectionPresentation(health?: HeadscaleHealth): ConnectionPresentation {
  if (!health) {
    return { tone: 'checking', label: 'Checking Headscale', title: 'Checking Headscale connection', word: 'checking' }
  }

  if (health.headscaleState === 'connected') {
    return { tone: 'connected', label: 'Headscale connected', title: 'Headscale is connected', word: 'connected' }
  }

  // Not a blip: it stays this way until someone replaces the key
  if (health.headscaleReason === 'unauthorized') {
    const since = health.headscaleLastSynced ? ` Last successful sync: ${new Date(health.headscaleLastSynced).toLocaleString()}.` : ''

    return { tone: 'unavailable', label: 'Headscale rejected the API key', title: KEY_REJECTED_HELP + since, word: 'key rejected', keyRejected: true }
  }

  // Headscale answers, but with errors (HTTP 500 and the like): not a network
  // blip, and not the key. Only admins get the reason; others see the plain state.
  if (health.headscaleReason === 'error') {
    const since = health.headscaleLastSynced ? ` Showing the last successful sync: ${new Date(health.headscaleLastSynced).toLocaleString()}.` : ''

    return { tone: 'unavailable', label: 'Headscale is answering with errors', title: "Headscale is reachable but its API answers with an error; Headboard's log has the details." + since, word: 'Headscale error' }
  }

  if (health.headscaleReason === 'unreachable' && health.headscaleState === 'unavailable') {
    return { tone: 'unavailable', label: 'Headscale unreachable', title: 'Headboard gets no answer from Headscale: it is down, or the network or proxy in between is.', word: 'unreachable' }
  }

  if (health.headscaleState === 'stale') {
    const title = health.headscaleLastSynced
      ? `Last successful sync: ${new Date(health.headscaleLastSynced).toLocaleString()}`
      : 'Headscale is reconnecting'

    return { tone: 'stale', label: 'Headscale reconnecting', title, word: 'reconnecting' }
  }

  return { tone: 'unavailable', label: 'Headscale unavailable', title: 'Headscale cannot be reached', word: 'unavailable' }
}
