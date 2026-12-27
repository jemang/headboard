import { describe, expect, it } from 'vitest'
import { changedFields, describeEntry } from './activity'
import type { AuditEntry } from './api'

const e = (over: Partial<AuditEntry>): AuditEntry => ({ id: 1, actorLabel: 'ops@example.com', action: 'x', targetType: 'x', createdAt: '2026-10-12T10:00:00Z', ...over })

describe('describeEntry', () => {
  it('reads an API key expiry reminder as a keys event', () => {
    const d = describeEntry(e({ action: 'apikey.reminder', actorLabel: 'headboard:key-reminder', targetType: 'apikey', targetLabel: 'hbAbc', after: { threshold: '3d' } }))
    expect(d.text).toBe('e-mailed an expiry reminder (3d) for API key hbAbc')
    expect(d.category).toBe('keys')
  })

  it('reads turning off the key-expiry e-mails as a warning', () => {
    const off = describeEntry(e({ action: 'account.key_reminders', targetType: 'account', before: { optOut: false }, after: { optOut: true } }))
    expect(off.text).toBe('turned off their key-expiry e-mails')
    expect(off.tone).toBe('warn')
    expect(describeEntry(e({ action: 'account.key_reminders', targetType: 'account', after: { optOut: false, email: 'pager@example.net' } })).text).toBe('changed their key-expiry e-mail settings')
  })

  it('warns when an admin turns critical e-mail off', () => {
    const off = describeEntry(e({ action: 'account.notify_prefs', targetType: 'account', before: { critical: true }, after: { critical: false } }))
    expect(off.text).toBe('turned off their critical notification e-mails')
    expect(off.tone).toBe('warn')
    expect(describeEntry(e({ action: 'account.notify_prefs', targetType: 'account', before: { critical: true, info: false }, after: { critical: true, info: true } })).text).toBe(
      'changed their notification e-mail settings',
    )
  })

  it('reads an automatic user merge as a sentence by Headboard', () => {
    const d = describeEntry(
      e({
        action: 'user.merge',
        actorLabel: 'system',
        targetType: 'user',
        targetLabel: 'dave',
        before: { keep: { id: 4, name: 'dave' }, remove: { id: 3, name: 'dave' } },
        after: { done: true, removedRecords: [{ id: 1, name: 'dave-a' }], moved: { sshKeys: 1, sshRows: 0, accountEmail: 'dave@one.example' }, oldKeys: 0 },
      }),
    )
    expect(d.actor).toBe('Headboard')
    expect(d.text).toBe('automatically merged the hand-made Headscale user dave into dave from the identity provider')
    expect(d.detail).toBe('removed old record of dave-a; moved the link of dave@one.example; moved 1 SSH key')
    expect(d.category).toBe('people')
  })

  it('reads a merge that stopped partway as danger with its message', () => {
    const d = describeEntry(
      e({ action: 'user.merge', targetType: 'user', targetLabel: 'dave', before: { remove: { name: 'dave' } }, after: { done: false, removedRecords: [], message: 'Headscale refused' } }),
    )
    expect(d.text).toBe('stopped partway merging the hand-made dave into dave')
    expect(d.detail).toBe('Headscale refused')
    expect(d.tone).toBe('danger')
  })

  it('reads a reassign as a move between owners', () => {
    const d = describeEntry(e({ action: 'device.reassign', targetLabel: 'dave-b', before: { owner: 'dave' }, after: { owner: 'dave@one.example' } }))
    expect(d.text).toBe('moved device dave-b to dave@one.example')
    expect(d.detail).toBe('dave → dave@one.example')
  })

  it('names a renamed device by its old and new name', () => {
    const d = describeEntry(e({ action: 'device.rename', targetLabel: 'web-1', before: { name: 'web-1' }, after: { name: 'web-2' } }))
    expect(d.text).toBe('renamed device web-1 to web-2')
    expect(d.category).toBe('devices')
  })

  it('shows what a tag change did', () => {
    const d = describeEntry(e({ action: 'device.tags', targetLabel: 'web-1', before: ['tag:a'], after: ['tag:a', 'tag:b'] }))
    expect(d.text).toBe('changed tags on web-1')
    expect(d.detail).toBe('tag:a → tag:a, tag:b')
  })

  it('marks a refused re-confirmation as a warning', () => {
    const d = describeEntry(e({ action: 'auth.reauth_mismatch', actorLabel: 'ops@example.com', after: { method: 'oidc' } }))
    expect(d.text).toBe('confirmed as a different account')
    expect(d.tone).toBe('warn')
    expect(d.category).toBe('signin')
  })

  it('says who could not sign in, and why, without an account', () => {
    const d = describeEntry(e({ action: 'auth.login_failed', actorLabel: '', after: { method: 'password', reason: 'bad credentials' } }))
    expect(d.actor).toBe('Someone')
    expect(d.text).toBe('failed to sign in')
    expect(d.detail).toBe('bad credentials')
    expect(d.tone).toBe('warn')
  })

  it('reads a role change as from → to', () => {
    const d = describeEntry(e({ action: 'account.role', targetLabel: 'a@example.com', before: { role: 'member' }, after: { role: 'admin' } }))
    expect(d.text).toBe('changed the role of a@example.com')
    expect(d.detail).toBe('member → admin')
  })

  it('counts the lines a policy save changed and keeps the note', () => {
    const d = describeEntry(e({ action: 'policy.save', after: { added: ['a', 'b'], removed: ['c'], note: 'open 443' } }))
    expect(d.text).toBe('saved the access policy')
    expect(d.detail).toBe('+2 −1 lines · open 443')
  })

  it('names an agent as the actor of what it did on its own', () => {
    const d = describeEntry(e({ action: 'ssh_target.suspend', actorLabel: 'agent:pve1', targetLabel: 'pve1', after: { servers: ['app-1'] } }))
    expect(d.actor).toBe('Agent pve1')
    expect(d.text).toBe('suspended app-1')
  })

  it('falls back to the raw action and the target id for anything unknown', () => {
    const d = describeEntry(e({ action: 'thing.zap', targetType: 'thing', targetId: '9' }))
    expect(d.text).toBe('thing.zap thing #9')
  })
})

describe('describeEntry on rows written before labels existed', () => {
  it('names the server from the stored host instead of "ssh_host #0"', () => {
    const d = describeEntry(e({ action: 'ssh_access.set', targetType: 'ssh_host', targetId: '0', after: { host: 'web-1', unixUser: 'deploy' } }))
    expect(d.text).toBe('changed who can log in as deploy on web-1')
  })

  it('calls an unnamed agent by its number', () => {
    const d = describeEntry(e({ action: 'ssh_agent.rotate', targetType: 'ssh_agent', targetId: '8' }))
    expect(d.text).toBe('replaced the token of agent #8')
  })

  it('says who asked an agent to update and that it did', () => {
    const asked = describeEntry(e({ action: 'ssh_agent.update_request', targetType: 'ssh_agent', targetLabel: 'pve1', after: { from: '0.4.0', to: '0.5.0' } }))
    expect(asked.text).toBe('asked agent pve1 to update to 0.5.0')

    const done = describeEntry(e({ action: 'ssh_agent.updated', targetType: 'ssh_agent', targetLabel: 'pve1', after: { from: '0.4.0', to: '0.5.0' } }))
    expect(done.text).toBe('updated itself to 0.5.0')
  })
})

describe('changedFields', () => {
  it('lists only what differs between two records', () => {
    expect(changedFields({ id: 3, name: 'a', tags: ['x'] }, { id: 3, name: 'b', tags: ['x', 'y'] })).toEqual([
      { key: 'name', from: 'a', to: 'b' },
      { key: 'tags', from: 'x', to: 'x, y' },
    ])
  })

  it('shows a field that appeared or went away', () => {
    expect(changedFields({ a: 1 }, { b: 2 })).toEqual([
      { key: 'a', from: '1', to: '' },
      { key: 'b', from: '', to: '2' },
    ])
  })

  it('has nothing to compare when either side is not a record', () => {
    expect(changedFields(undefined, { a: 1 })).toEqual([])
    expect(changedFields(['x'], ['y'])).toEqual([])
  })
})

describe('describeEntry for sudo and PIN events', () => {
  it('reads sudo as a sign-in event and flags wrong PINs', () => {
    expect(describeEntry(e({ action: 'sudo.grant' })).text).toBe('turned on sudo')
    const miss = describeEntry(e({ action: 'sudo.fail', after: { failures: 2 } }))
    expect(miss.text).toBe('entered a wrong PIN')
    expect(miss.detail).toBe('2 wrong in a row')
    expect(miss.tone).toBe('warn')
    expect(miss.category).toBe('signin')
    expect(describeEntry(e({ action: 'sudo.locked' })).tone).toBe('danger')
  })

  it('names a reset done from the command line', () => {
    const d = describeEntry(e({ action: 'account.pin_reset', actorLabel: 'cli', targetLabel: 'ops@example.com' }))
    expect(d.actor).toBe('Command line')
    expect(d.text).toBe('reset the sudo PIN of ops@example.com')
  })
})

describe('describeEntry for passkeys', () => {
  it('says a sign-in used a passkey, and which one', () => {
    const d = describeEntry(e({ action: 'auth.login', targetType: 'account', after: { method: 'passkey', passkey_id: '3', passkey: 'YubiKey 5C' } }))
    expect(d.text).toBe('signed in')
    expect(d.detail).toBe('with the passkey YubiKey 5C')
    expect(d.category).toBe('signin')
  })

  it('reads adding, renaming and removing a passkey as sign-in events', () => {
    const add = describeEntry(e({ action: 'passkey.add', targetType: 'account', targetLabel: 'ops@example.com', after: { passkey_id: 3, name: 'Laptop' } }))
    expect(add.text).toBe('added a passkey')
    expect(add.detail).toBe('Laptop')
    expect(add.category).toBe('signin')

    const rename = describeEntry(e({ action: 'passkey.rename', targetType: 'account', before: { name: 'Laptop' }, after: { name: 'Work laptop' } }))
    expect(rename.detail).toBe('Laptop → Work laptop')

    const remove = describeEntry(e({ action: 'passkey.remove', targetType: 'account', before: { passkey_id: 3, name: 'Work laptop' } }))
    expect(remove.text).toBe('removed a passkey')
    expect(remove.tone).toBe('warn')
  })

  it('names whose passkeys an admin removed, and how many', () => {
    const d = describeEntry(e({ action: 'passkey.remove_all', targetType: 'account', targetLabel: 'a@example.com', after: { removed: 2 } }))
    expect(d.text).toBe('removed every passkey of a@example.com')
    expect(d.detail).toBe('2 passkeys')
    expect(d.tone).toBe('warn')
  })
})
