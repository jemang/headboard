import { describe, expect, it } from 'vitest'
import { paletteActions } from './paletteDestinations'

describe('paletteActions', () => {
  it('offers an owner every dialog', () => {
    const ids = paletteActions(['manage:devices', 'manage:keys', 'manage:users', 'manage:ssh']).map((a) => a.id)
    expect(ids).toEqual(['do-approve', 'do-enrol-server', 'do-new-api-key', 'do-new-user', 'do-add-agent'])
  })

  // A network admin approves devices but manages no people, keys or SSH access.
  it('offers a network admin only what manage:devices allows', () => {
    expect(paletteActions(['manage:devices', 'manage:policy']).map((a) => a.id)).toEqual(['do-approve', 'do-enrol-server'])
  })

  it('offers a member nothing', () => {
    expect(paletteActions(['view:own'])).toEqual([])
  })

  it('links each action to its page with a do parameter', () => {
    for (const a of paletteActions(['manage:devices', 'manage:keys', 'manage:users', 'manage:ssh'])) {
      expect(a.to).toMatch(/^\/(keys|people|ssh)\?do=[a-z-]+$/)
    }
  })
})
