import type { KindChoice, KindPrefs, Severity } from './api'

/**
 * Per-kind e-mail choices on the Account page. The kinds, their labels and
 * their severities come from the server (internal/alerts/kinds.go), so the
 * list and the severity hints never drift from what Headboard raises.
 */

/** The account's own choices: kind → mailed. A kind that is absent follows its severity switch. */
export type KindOverrides = Record<string, boolean>

export const SEVERITIES: Severity[] = ['critical', 'important', 'info']

export function overridesOf(kinds: KindPrefs[]): KindOverrides {
  const out: KindOverrides = {}
  for (const k of kinds) if (k.overridden) out[k.kind] = k.email

  return out
}

/** Whether a kind is mailed: the account's choice, else the switch of its severity (as the form has it now). */
export function effectiveEmail(kind: Pick<KindPrefs, 'kind' | 'severity'>, switches: Record<Severity, boolean>, overrides: KindOverrides): boolean {
  return overrides[kind.kind] ?? switches[kind.severity]
}

/** The changes to send: set what is new or different, clear what was removed. */
export function kindChanges(saved: KindOverrides, next: KindOverrides): KindChoice[] {
  const out: KindChoice[] = []
  for (const [kind, email] of Object.entries(next)) if (saved[kind] !== email) out.push({ kind, email })
  for (const kind of Object.keys(saved)) if (!(kind in next)) out.push({ kind, default: true })

  return out
}

/** The kinds of one severity, in the server's order. */
export function kindsOf(kinds: KindPrefs[], severity: Severity): KindPrefs[] {
  return kinds.filter((k) => k.severity === severity)
}

/** The hint under a severity switch: every kind it covers, by name. */
export function severityHint(kinds: KindPrefs[], severity: Severity): string {
  const names = kindsOf(kinds, severity).map((k) => k.label)

  return names.length ? `${names.join(', ')}.` : ''
}
