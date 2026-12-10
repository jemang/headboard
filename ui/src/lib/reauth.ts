/** What the page says when a re-confirmation came back as a different account. */
export const REAUTH_MISMATCH = 'You confirmed as a different account at the identity provider. Sign out of it there and try again.'

/**
 * The server sends a refused re-confirmation back with ?reauth=mismatch.
 * `search` defaults to the current address.
 */
export function reauthMismatched(search: string = typeof window === 'undefined' ? '' : window.location.search): boolean {
  return new URLSearchParams(search).get('reauth') === 'mismatch'
}
