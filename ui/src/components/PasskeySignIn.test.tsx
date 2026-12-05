import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { PasskeySignInButton } from './PasskeySignIn'
import { showsPasskey } from '../lib/passkey'

describe('passkey sign-in button', () => {
  it('is hidden when the server has passkeys off or the browser cannot use them', () => {
    expect(showsPasskey({ passkeysEnabled: false }, true)).toBe(false)
    expect(showsPasskey(undefined, true)).toBe(false)
    expect(showsPasskey({ passkeysEnabled: true }, false)).toBe(false)
    expect(showsPasskey({ passkeysEnabled: true }, true)).toBe(true)
    expect(renderToStaticMarkup(<PasskeySignInButton shown={false} busy={false} onClick={() => {}} />)).toBe('')
  })

  it('names the action and shows the wait', () => {
    expect(renderToStaticMarkup(<PasskeySignInButton shown busy={false} onClick={() => {}} />)).toContain('Sign in with passkey')
    expect(renderToStaticMarkup(<PasskeySignInButton shown busy onClick={() => {}} />)).toContain('Waiting for your passkey')
  })
})
