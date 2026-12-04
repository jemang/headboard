import { countOf } from './plural'

/** The toast after "Revoke active pre-auth keys": what failed, or how many went. */
export function preAuthRevokeMessage(result: { failed: unknown[]; expired: unknown[] }): { ok: boolean; text: string } {
  if (result.failed.length) return { ok: false, text: `${countOf(result.failed.length, 'key revocation')} failed` }

  return { ok: true, text: `${countOf(result.expired.length, 'active pre-auth key')} revoked` }
}

/** The toast after a test reminder e-mail. */
export function testEmailMessage(recipients: number): string {
  return `Test e-mail sent to ${countOf(recipients, 'address', 'addresses')}`
}
