import { describe, expect, it } from 'vitest'
import { preAuthRevokeMessage, testEmailMessage } from './keyMessages'
import { registrationDoneMessage } from './formHints'

// Retest 2 (d): hussen could not trigger a revoke failure, so the plural
// strings are checked here.
describe('key toasts', () => {
  it('counts failed revocations with the right noun', () => {
    expect(preAuthRevokeMessage({ failed: [1], expired: [] })).toEqual({ ok: false, text: '1 key revocation failed' })
    expect(preAuthRevokeMessage({ failed: [1, 2, 3], expired: [4] })).toEqual({ ok: false, text: '3 key revocations failed' })
  })

  it('counts revoked keys', () => {
    expect(preAuthRevokeMessage({ failed: [], expired: [1] }).text).toBe('1 active pre-auth key revoked')
    expect(preAuthRevokeMessage({ failed: [], expired: [1, 2] }).text).toBe('2 active pre-auth keys revoked')
    expect(preAuthRevokeMessage({ failed: [], expired: [] }).text).toBe('0 active pre-auth keys revoked')
  })

  it('counts test e-mail addresses', () => {
    expect(testEmailMessage(1)).toBe('Test e-mail sent to 1 address')
    expect(testEmailMessage(2)).toBe('Test e-mail sent to 2 addresses')
  })
})

// Retest 2 (c): the success messages Keys shows after approve and reject.
describe('registration toasts', () => {
  const id = 'hskey-authreq-AbCdEfGhIjKlMnOpQrStUvWx'
  it('names the device when the server returns it, and the short id otherwise', () => {
    expect(registrationDoneMessage('approved', id, { name: 'web-2' })).toBe('Approved web-2. It is in Devices now.')
    expect(registrationDoneMessage('approved', id)).toMatch(/^Approved .+: the device joins when it next checks in, then appears in Devices\.$/)
    expect(registrationDoneMessage('rejected', id)).toMatch(/^Rejected .+: that device cannot join with this request\.$/)
    expect(registrationDoneMessage('rejected', id)).not.toContain(id)
  })
})
