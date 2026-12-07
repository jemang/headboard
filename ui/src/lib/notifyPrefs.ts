import { countOf } from './plural'

/**
 * Who gets notification e-mail, from one account's point of view. The rule
 * mirrors the server's (internal/notify): one plain address with a dotted
 * domain that routes. `.local` is mDNS, so the default local owner's sign-in
 * name `admin@headboard.local` is not a mailbox.
 */
const NON_ROUTING = ['.local', '.localhost', '.invalid', '.internal']

export function deliverableEmail(s: string): boolean {
  if (s === '' || s.length > 254 || /[\s<>,;\\"()[\]]/.test(s)) return false
  const at = s.lastIndexOf('@')
  if (at < 1 || at !== s.indexOf('@')) return false
  const domain = s.slice(at + 1).toLowerCase().replace(/\.$/, '')
  if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(domain)) return false

  return !NON_ROUTING.some((bad) => domain.endsWith(bad))
}

export interface MailTarget {
  /** Where the mails go, or null when nothing reaches this account. */
  address: string | null
  /** Why nothing reaches it. */
  reason?: 'all-off' | 'undeliverable'
  /** The address that would be used and cannot receive mail: the one typed, else the sign-in address. */
  tried?: string
}

/** anyKindOn: a per-kind choice still mails something with every severity switch off. */
export function mailTarget(
  user: { email: string; notifyEmail?: string },
  prefs: { critical: boolean; important: boolean; info: boolean },
  anyKindOn = false,
): MailTarget {
  if (!prefs.critical && !prefs.important && !prefs.info && !anyKindOn) return { address: null, reason: 'all-off' }
  const address = (user.notifyEmail ?? '').trim() || user.email.trim()

  return deliverableEmail(address) ? { address } : { address: null, reason: 'undeliverable', tried: address }
}

/** The Keys page status line. */
export function reminderStatusLine(status: { enabled: boolean; recipients?: number }): { text: string; tone?: 'warn' } {
  if (!status.enabled) {
    return { text: 'Notification e-mail is off, so key expiry reminders are in-app only. Set HEADBOARD_SMTP_HOST and HEADBOARD_SMTP_FROM to mail them.' }
  }
  const n = status.recipients ?? 0
  if (n === 0) {
    return {
      tone: 'warn',
      text: 'Notification e-mail is on, but no recipients: every admin has turned it off or has no address that can receive mail, so no reminder is mailed. Set one on your Account page.',
    }
  }

  return {
    text: `Key expiry reminders are notifications, e-mailed to ${countOf(n, 'admin address', 'admin addresses')} two weeks, one week, three days and one day before Headboard's key expires, and once when it has.`,
  }
}
