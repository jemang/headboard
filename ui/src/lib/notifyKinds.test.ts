import { describe, expect, it } from 'vitest'
import type { KindPrefs } from './api'
import { effectiveEmail, kindChanges, kindsOf, overridesOf, severityHint } from './notifyKinds'
import { mailTarget } from './notifyPrefs'

const k = (kind: string, severity: KindPrefs['severity'], over: Partial<KindPrefs> = {}): KindPrefs => ({
  kind,
  label: kind,
  description: `${kind} happened.`,
  severity,
  email: severity !== 'info',
  overridden: false,
  ...over,
})

const kinds = [
  k('headscale.down', 'critical', { label: 'Headscale unreachable' }),
  k('node.offline', 'important', { label: 'Server offline', email: false, overridden: true }),
  k('routes.pending', 'important', { label: 'Routes waiting for approval' }),
  k('database.size', 'info', { label: 'Database is large' }),
]
const switches = { critical: true, important: true, info: false }

describe('per-kind e-mail choices', () => {
  it('reads the saved choices and decides each kind like the server', () => {
    const own = overridesOf(kinds)
    expect(own).toEqual({ 'node.offline': false })
    expect(effectiveEmail(kinds[1], switches, own)).toBe(false) // muted although important is on
    expect(effectiveEmail(kinds[2], switches, own)).toBe(true) // the important switch
    expect(effectiveEmail(kinds[3], switches, own)).toBe(false) // the info switch
    expect(effectiveEmail(kinds[3], switches, { 'database.size': true })).toBe(true)
    expect(effectiveEmail(kinds[2], { ...switches, important: false }, own)).toBe(false)
  })

  it('sends only what changed: new or flipped choices, and resets as default', () => {
    expect(kindChanges({ 'node.offline': false }, { 'node.offline': false })).toEqual([])
    expect(kindChanges({ 'node.offline': false }, { 'node.offline': true, 'database.size': true })).toEqual([
      { kind: 'node.offline', email: true },
      { kind: 'database.size', email: true },
    ])
    expect(kindChanges({ 'node.offline': false, 'database.size': true }, {})).toEqual([
      { kind: 'node.offline', default: true },
      { kind: 'database.size', default: true },
    ])
  })

  it('builds each severity hint from every kind of that severity', () => {
    expect(severityHint(kinds, 'important')).toBe('Server offline, Routes waiting for approval.')
    expect(severityHint(kinds, 'critical')).toBe('Headscale unreachable.')
    expect(severityHint([], 'info')).toBe('')
    expect(kindsOf(kinds, 'info').map((x) => x.kind)).toEqual(['database.size'])
  })

  it('does not say "no e-mail" while a kind is still mailed with every switch off', () => {
    const user = { email: 'ops@example.com' }
    const off = { critical: false, important: false, info: false }
    expect(mailTarget(user, off).reason).toBe('all-off')
    expect(mailTarget(user, off, true).address).toBe('ops@example.com')
  })
})
