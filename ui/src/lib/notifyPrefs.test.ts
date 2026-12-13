import { describe, expect, it } from 'vitest'
import { deliverableEmail, mailTarget, reminderStatusLine } from './notifyPrefs'

const all = { critical: true, important: true, info: false }

describe('deliverableEmail', () => {
  it('takes one plain routable address', () => {
    expect(deliverableEmail('ops@example.com')).toBe(true)
    expect(deliverableEmail('first.last@mail.co.uk')).toBe(true)
  })

  it('refuses what cannot receive mail', () => {
    for (const bad of ['', 'ops', 'ops@localhost', 'admin@headboard.local', 'a@b.localhost', 'a@x.invalid', 'Ops <ops@example.com>', 'a@example.com, b@example.org', 'a@@example.com']) {
      expect(deliverableEmail(bad), bad).toBe(false)
    }
  })
})

describe('mailTarget', () => {
  it('uses the notification address, then the sign-in address', () => {
    expect(mailTarget({ email: 'ops@example.com' }, all)).toEqual({ address: 'ops@example.com' })
    expect(mailTarget({ email: 'admin@headboard.local', notifyEmail: 'pager@example.net' }, all)).toEqual({ address: 'pager@example.net' })
  })

  it('says why nothing arrives', () => {
    expect(mailTarget({ email: 'admin@headboard.local' }, all)).toEqual({ address: null, reason: 'undeliverable', tried: 'admin@headboard.local' })
    // regression: the address that fails is the one set, not the valid sign-in address
    expect(mailTarget({ email: 'owner@example.com', notifyEmail: 'admin@headboard.local' }, all)).toEqual({
      address: null,
      reason: 'undeliverable',
      tried: 'admin@headboard.local',
    })
    expect(mailTarget({ email: 'ops@example.com' }, { critical: false, important: false, info: false })).toEqual({ address: null, reason: 'all-off' })
  })
})

describe('reminderStatusLine', () => {
  it('says plainly when nobody would be mailed', () => {
    const line = reminderStatusLine({ enabled: true, recipients: 0 })
    expect(line.tone).toBe('warn')
    expect(line.text).toContain('no recipients')
    expect(line.hint).toContain('Account page')
  })

  it('counts the recipients, and explains off', () => {
    expect(reminderStatusLine({ enabled: true, recipients: 2 }).text).toContain('2 admin addresses')
    expect(reminderStatusLine({ enabled: true, recipients: 1 }).text).toMatch(/1 admin address$/)
    // Retest 2 item 28: "14, 7, 3 and 1 days" read "1 days".
    expect(reminderStatusLine({ enabled: true, recipients: 1 }).hint).toContain('three days and one day before')
    expect(reminderStatusLine({ enabled: true, recipients: 1 }).hint).not.toMatch(/\b1 days\b/)
    expect(reminderStatusLine({ enabled: false }).text).toContain('in-app only')
    expect(reminderStatusLine({ enabled: false }).hint).toContain('HEADBOARD_SMTP_HOST')
  })
})
