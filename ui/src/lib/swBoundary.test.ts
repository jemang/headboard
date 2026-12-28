import { describe, expect, it } from 'vitest'
import { swBypass } from './swBoundary'

const root = 'https://hb.example.com/'
const manage = 'https://hb.example.com/manage/'

describe('swBypass', () => {
  it('never touches the API or auth at the root', () => {
    expect(swBypass('https://hb.example.com/api/devices', 'GET', root)).toBe(true)
    expect(swBypass('https://hb.example.com/api/events', 'GET', root)).toBe(true)
    expect(swBypass('https://hb.example.com/auth/callback?code=x', 'GET', root)).toBe(true)
    expect(swBypass('https://hb.example.com/auth', 'GET', root)).toBe(true)
  })

  it('never touches the API or auth under a base path', () => {
    expect(swBypass('https://hb.example.com/manage/api/me', 'GET', manage)).toBe(true)
    expect(swBypass('https://hb.example.com/manage/auth/oidc', 'GET', manage)).toBe(true)
  })

  it('ignores other origins, other paths and non-GET', () => {
    expect(swBypass('https://idp.example.com/authorize', 'GET', root)).toBe(true)
    expect(swBypass('https://hb.example.com/other/app', 'GET', manage)).toBe(true)
    expect(swBypass('https://hb.example.com/auth/logout', 'POST', root)).toBe(true)
  })

  // Passkey sign-in and registration carry one-time challenges: a cached or
  // replayed answer could only fail, so the worker must never see them, even
  // as a GET from a future change.
  it('never touches the passkey endpoints', () => {
    for (const path of ['auth/passkey/login/begin', 'auth/passkey/login/finish', 'api/me/passkeys', 'api/me/passkeys/register/begin', 'api/me/passkeys/register/finish', 'api/me/passkeys/3', 'api/accounts/7/passkeys']) {
      for (const method of ['GET', 'POST']) {
        expect(swBypass(`https://hb.example.com/${path}`, method, root)).toBe(true)
        expect(swBypass(`https://hb.example.com/manage/${path}`, method, manage)).toBe(true)
      }
    }
  })

  // The built-in sign-in for Headscale answers with redirects to another
  // site and with fresh keys. The worker must never stand in for it.
  it('never touches the sign-in for Headscale', () => {
    expect(swBypass('https://hb.example.com/oidc/authorize?client_id=headscale', 'GET', root)).toBe(true)
    expect(swBypass('https://hb.example.com/manage/oidc/authorize?client_id=headscale', 'GET', manage)).toBe(true)
    expect(swBypass('https://hb.example.com/manage/oidc/jwks', 'GET', manage)).toBe(true)
    expect(swBypass('https://hb.example.com/manage/oidc/.well-known/openid-configuration', 'GET', manage)).toBe(true)
    expect(swBypass('https://hb.example.com/manage/oidc', 'GET', manage)).toBe(true)
  })

  it('does not mistake a page for it', () => {
    expect(swBypass('https://hb.example.com/manage/oidcx', 'GET', manage)).toBe(false)
  })

  it('handles app pages and assets', () => {
    expect(swBypass('https://hb.example.com/manage/devices?device=3', 'GET', manage)).toBe(false)
    expect(swBypass('https://hb.example.com/manage/assets/index-abc.js', 'GET', manage)).toBe(false)
    expect(swBypass('https://hb.example.com/apiary', 'GET', root)).toBe(false)
  })
})
