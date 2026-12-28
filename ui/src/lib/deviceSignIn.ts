/**
 * Signing in on the way to connecting a device.
 *
 * When Headscale sends a browser to Headboard's authorization endpoint and
 * nobody is signed in, the server sends it to the sign-in page with the
 * original request in return_to. After sign-in the app sends the browser back
 * there, and the server checks the whole request again.
 *
 * return_to comes off the address bar, so anyone can write one. It is followed
 * only when it is exactly that endpoint on this site with a query: never
 * another path, never another site.
 */
const PREFIX = '/oidc/authorize?'

/** Longer than any real request; the server refuses long ones too. */
const MAX_LENGTH = 8192

/** The authorization request to go back to after sign-in, or null. */
export function deviceReturn(search: string): string | null {
  const target = new URLSearchParams(search).get('return_to')

  if (!target || !target.startsWith(PREFIX) || target.length <= PREFIX.length || target.length > MAX_LENGTH) return null

  // A backslash, a control character or a fragment is nothing an
  // authorization request contains, and each is something a browser may
  // rewrite into a different address.
  for (const ch of target) {
    const code = ch.charCodeAt(0)
    if (ch === '\\' || ch === '#' || code < 0x20 || code === 0x7f) return null
  }

  return target
}

const MARK = 'hb_return=1'

/**
 * Whether this request already carries the mark: the app sent the browser back
 * to it once, and the server answered by sending it to the sign-in page again.
 * So the server does not see the sign-in, and going back once more would loop
 * for ever.
 *
 * The mark rides in the request itself, which the server hands back unchanged,
 * so it needs no browser storage (some browsers block it).
 */
export function alreadyFollowed(target: string): boolean {
  return target.slice(target.indexOf('?') + 1).split('&').includes(MARK)
}

/** The request with the mark added, for the one hop back to it. */
export function markFollowed(target: string): string {
  return alreadyFollowed(target) ? target : `${target}&${MARK}`
}
