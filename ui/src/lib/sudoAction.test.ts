import { describe, expect, it } from 'vitest'
import { sudoActionLabel } from './sudoAction'

describe('sudoActionLabel', () => {
  it('names the action the PIN is unlocking', () => {
    expect(sudoActionLabel('DELETE', '/api/devices/7')).toBe('Removing a device')
    expect(sudoActionLabel('PUT', '/api/accounts/3/role')).toBe("Changing someone's role")
    expect(sudoActionLabel('post', '/api/registrations/approve')).toBe('Approving a registration')
    expect(sudoActionLabel('DELETE', '/api/headscale-keys/hskey-api-abc')).toBe('Deleting an API key')
  })

  // The method tells remove from rename: the same path prefix is not enough.
  it('tells actions on the same resource apart by method and suffix', () => {
    expect(sudoActionLabel('POST', '/api/devices/7/expire')).toBe("Expiring a device's key")
    expect(sudoActionLabel('PUT', '/api/devices/7/tags')).toBe("Changing a device's tags")
    expect(sudoActionLabel('PUT', '/api/devices/7/important')).toBe("Changing a device's offline alert")
    expect(sudoActionLabel('DELETE', '/api/ssh/agents/2')).toBe('Revoking an agent')
    expect(sudoActionLabel('POST', '/api/ssh/agents/2/rotate')).toBe("Rotating an agent's token")
  })

  it('tells deleting an account from removing its passkeys', () => {
    expect(sudoActionLabel('DELETE', '/api/accounts/3')).toBe('Deleting an account')
    expect(sudoActionLabel('DELETE', '/api/accounts/3/passkeys')).not.toBe('Deleting an account')
    expect(sudoActionLabel('PUT', '/api/accounts/3/profile')).toBe("Changing someone's name or e-mail")
    expect(sudoActionLabel('POST', '/api/accounts/3/convert')).toBe('Converting an account to a password account')
    expect(sudoActionLabel('POST', '/api/accounts/3/setup-link/email')).toBe('E-mailing a setup link')
    expect(sudoActionLabel('POST', '/api/accounts/3/setup-link')).toBe('Making a setup link')
    expect(sudoActionLabel('DELETE', '/api/preauth-keys/3')).toBe('Deleting a pre-auth key')
    expect(sudoActionLabel('DELETE', '/api/headscale-keys/hskey-api-abc')).toBe('Deleting an API key')
    expect(sudoActionLabel('POST', '/api/headscale-keys/hskey-api-abc/expire')).toBe('Revoking an API key')
  })

  it('ignores a query string and returns null for a request it does not know', () => {
    expect(sudoActionLabel('DELETE', '/api/ssh/agents/2?force=true')).toBe('Revoking an agent')
    expect(sudoActionLabel('GET', '/api/devices')).toBeNull()
    expect(sudoActionLabel(undefined, '/api/unknown')).toBeNull()
  })
})
