import type { AppNotification, NotificationQuery, Severity } from './api'

/**
 * Severity reads as a dot plus a word (DESIGN.md: colour never carries meaning
 * alone). Critical is red, important amber, info the neutral grey.
 */
export const SEVERITY: Record<Severity, { label: string; dot: string; text: string; tint: string }> = {
  critical: { label: 'Critical', dot: 'bg-danger', text: 'text-danger', tint: 'border-danger/40 bg-danger/5' },
  important: { label: 'Important', dot: 'bg-attention', text: 'text-warn', tint: 'border-attention/35 bg-attention/5' },
  info: { label: 'Info', dot: 'bg-muted-foreground/40', text: 'text-muted-foreground', tint: 'border-border bg-surface-1' },
}

/** A severity, or every one. Read state is its own switch, so "unread critical" is one choice away. */
export type NotificationFilter = 'all' | Severity

export const FILTERS: { id: NotificationFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'critical', label: 'Critical' },
  { id: 'important', label: 'Important' },
  { id: 'info', label: 'Info' },
]

export function filterQuery(f: NotificationFilter, unreadOnly = false): NotificationQuery {
  return { ...(f === 'all' ? {} : { severity: f }), ...(unreadOnly ? { unread: true } : {}) }
}

/** "3 times since 09:12" for a merged notification, else nothing. */
export function occurrenceLabel(n: Pick<AppNotification, 'occurrences' | 'firstSeen'>, now = new Date()): string {
  if (n.occurrences <= 1) return ''

  return `${n.occurrences} times since ${shortTime(n.firstSeen, now)}`
}

/** Today's times as HH:MM, older ones with the date. */
export function shortTime(iso: string, now = new Date()): string {
  const d = new Date(iso)
  const sameDay = d.toDateString() === now.toDateString()
  const time = d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

  return sameDay ? time : `${d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })} ${time}`
}

/** The badge text: the count, capped so it fits a small circle. */
export function badgeCount(n: number): string {
  if (n <= 0) return ''

  return n > 99 ? '99+' : String(n)
}

/** Why an admin did not get the e-mail, in their own words. */
export function emailNote(n: Pick<AppNotification, 'emailState' | 'emailError'>): string {
  switch (n.emailState) {
    case 'sent':
      return 'E-mailed'
    case 'pending':
      return n.emailError ? `E-mail failed, retrying: ${n.emailError}` : 'E-mail queued'
    case 'failed':
      return `E-mail failed: ${n.emailError ?? 'unknown error'}`
    case 'skipped':
      return n.emailError ? `Not e-mailed: ${n.emailError}` : 'Not e-mailed'
    default:
      return ''
  }
}
