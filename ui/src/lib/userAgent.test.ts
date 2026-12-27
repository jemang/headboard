import { describe, expect, it } from 'vitest'
import { agentLabel, parseUserAgent } from './userAgent'

const read = (ua: string) => {
  const info = parseUserAgent(ua)

  return info ? `${agentLabel(info)} · ${info.device}` : null
}

describe('parseUserAgent', () => {
  it('names the browser and the system of desktop browsers', () => {
    expect(read('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36')).toBe('Chrome 131 on macOS · Desktop')
    expect(read('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15')).toBe('Safari 18 on macOS · Desktop')
    expect(read('Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0')).toBe('Firefox 133 on Linux · Desktop')
  })

  // Edge and Opera also say "Chrome"; the more specific name must win.
  it('tells Edge and Opera from Chrome', () => {
    expect(read('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0')).toBe('Edge 131 on Windows · Desktop')
    expect(read('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 OPR/115.0.0.0')).toBe('Opera 115 on Windows · Desktop')
  })

  it('reads phones and tablets with their system version', () => {
    expect(read('Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1')).toBe('Safari 18 on iOS 18.1 · Phone')
    expect(read('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.0.0 Mobile/15E148 Safari/604.1')).toBe('Chrome 131 on iOS 17 · Phone')
    expect(read('Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36')).toBe('Chrome 131 on Android 15 · Phone')
    expect(read('Mozilla/5.0 (iPad; CPU OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1')).toBe('Safari 17 on iPadOS 17.5 · Tablet')
  })

  it('names command-line tools instead of calling them browsers', () => {
    expect(read('curl/8.7.1')).toBe('curl 8.7.1 · Tool')
    expect(read('Go-http-client/2.0')).toBe('Go client 2.0 · Tool')
  })

  it('has nothing to say about an empty header, and admits what it cannot read', () => {
    expect(parseUserAgent('')).toBeNull()
    expect(parseUserAgent(undefined)).toBeNull()
    expect(read('SomethingNew/1.0')).toBe('Unknown browser · Desktop')
  })
})
