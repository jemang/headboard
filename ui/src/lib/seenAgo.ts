/**
 * "25 minutes ago", "3 hours ago", "7 days ago": how long since a device was
 * seen, in the words the Devices board and the dashboard both use. Minutes
 * under an hour, hours under two days, days after that. In the browser's
 * language unless `locale` says otherwise.
 */
export function seenAgo(iso: string, now = Date.now(), locale?: string): string {
  const t = Date.parse(iso)
  if (!Number.isFinite(t)) return '—'

  const minutes = Math.round((t - now) / 60000)
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  if (Math.abs(minutes) < 60) return rtf.format(minutes, 'minute')
  if (Math.abs(minutes) < 60 * 48) return rtf.format(Math.round(minutes / 60), 'hour')

  return rtf.format(Math.round(minutes / 1440), 'day')
}
