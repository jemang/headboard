import { describe, expect, it } from 'vitest'
import { alreadyFollowed, deviceReturn, markFollowed } from './deviceSignIn'

const q = (returnTo: string) => `?return_to=${encodeURIComponent(returnTo)}`

describe('deviceReturn', () => {
  it('returns the authorization request it was given', () => {
    const target = '/oidc/authorize?client_id=headscale&state=x&redirect_uri=https%3A%2F%2Fhs.example.com%2Foidc%2Fcallback'

    expect(deviceReturn(q(target))).toBe(target)
  })

  it('is null without one', () => {
    expect(deviceReturn('')).toBeNull()
    expect(deviceReturn('?return_to=')).toBeNull()
    expect(deviceReturn('?other=1')).toBeNull()
  })

  it('never follows another site', () => {
    expect(deviceReturn(q('//evil.example/oidc/authorize?x=1'))).toBeNull()
    expect(deviceReturn(q('https://evil.example/oidc/authorize?x=1'))).toBeNull()
    expect(deviceReturn(q('/\\evil.example/oidc/authorize?x=1'))).toBeNull()
  })

  it('never follows another path on this site', () => {
    expect(deviceReturn(q('/oidc/authorize/../../api/x?y=1'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorizeX?y=1'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorize'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorize?'))).toBeNull()
    expect(deviceReturn(q('/devices'))).toBeNull()
    expect(deviceReturn(q('/auth/logout?x=/oidc/authorize?y'))).toBeNull()
  })

  it('refuses characters a browser may rewrite', () => {
    expect(deviceReturn(q('/oidc/authorize?a=1\\b'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorize?a=1\tb'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorize?a=1\nb'))).toBeNull()
    expect(deviceReturn(q('/oidc/authorize?a=1#frag'))).toBeNull()
  })

  it('refuses an absurdly long request', () => {
    expect(deviceReturn(q('/oidc/authorize?a=' + 'x'.repeat(9000)))).toBeNull()
  })
})

describe('markFollowed / alreadyFollowed', () => {
  const target = '/oidc/authorize?client_id=headscale&state=a'

  it('a fresh request has not been followed', () => {
    expect(alreadyFollowed(target)).toBe(false)
  })

  it('marks the request it sends the browser back to', () => {
    const marked = markFollowed(target)

    expect(marked).toBe(target + '&hb_return=1')
    expect(alreadyFollowed(marked)).toBe(true)
  })

  // If the server still sees no session it sends the browser to the sign-in
  // page again with the same request, mark included. Following it once more
  // would loop for ever, so the mark is what stops it. It needs no browser
  // storage, which some browsers block.
  it('survives the trip through the sign-in page', () => {
    const search = `?return_to=${encodeURIComponent(markFollowed(target))}`
    const back = deviceReturn(search)

    expect(back).not.toBeNull()
    expect(alreadyFollowed(back!)).toBe(true)
  })

  it('is not fooled by the words appearing inside another value', () => {
    expect(alreadyFollowed('/oidc/authorize?state=hb_return%3D1')).toBe(false)
    expect(alreadyFollowed('/oidc/authorize?xhb_return=1')).toBe(false)
  })

  it('does not mark twice', () => {
    expect(markFollowed(markFollowed(target))).toBe(target + '&hb_return=1')
  })
})
