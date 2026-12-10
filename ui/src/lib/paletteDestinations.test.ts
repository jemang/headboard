import { describe, expect, it } from 'vitest'
import { paletteDestinations, policyTabDestinations } from './paletteDestinations'

describe('paletteDestinations', () => {
  it('offers every page the sidebar offers an owner', () => {
    const labels = paletteDestinations(['view:all', 'manage:policy', 'manage:users', 'manage:ssh', 'manage:devices', 'manage:keys', 'view:audit']).map((d) => d.label)
    expect(labels).toEqual(['Dashboard', 'Devices', 'Access control', 'People', 'SSH access', 'Keys', 'Activity', 'Notifications', 'Help'])
  })

  it('hides pages a member cannot use', () => {
    expect(paletteDestinations(['view:self']).map((d) => d.label)).toEqual(['My devices', 'Keys'])
  })
})

describe('policyTabDestinations (D2)', () => {
  it('offers each Access control tab to a role that edits the policy', () => {
    const tabs = policyTabDestinations(['manage:policy'])
    expect(tabs.find((t) => t.label === 'Access control: Hosts')?.to).toBe('/acl?tab=hosts')
    expect(tabs.find((t) => t.label === 'Access control: Grants')?.to).toBe('/acl')
    expect(tabs).toHaveLength(8)
  })

  it('offers none to a role that cannot', () => {
    expect(policyTabDestinations(['view:all', 'manage:ssh'])).toEqual([])
  })
})
