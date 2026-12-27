import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Account } from './Account'
import { Tabs } from '../components/Tabs'
import { RouterContext } from '../lib/routerContext'
import { accountTabs, initials, pickAccountTab, pickSecuritySection, securitySections, signInMethod } from '../lib/accountTabs'
import type { Me } from '../lib/api'

const ADMIN = ['view:self', 'manage:keys', 'manage:users']

const me = (over: Partial<Me['user']> = {}, capabilities = ADMIN, extra: Partial<Me> = {}): Me => ({
  local: true,
  user: {
    id: 1,
    role: 'owner',
    admission: 'active',
    email: 'ops@example.com',
    displayName: 'Ops Team',
    createdAt: '2026-01-02T09:00:00Z',
    lastLoginAt: '2026-12-01T08:30:00Z',
    ...over,
  },
  capabilities,
  linked: true,
  admission: 'active',
  needsPin: false,
  pinSet: true,
  reauthFresh: false,
  ...extra,
})

const render = (m: Me, href = '/account') => {
  const url = new URL(href, 'http://x')
  return renderToStaticMarkup(
    <QueryClientProvider client={new QueryClient()}>
      <RouterContext value={{ path: url.pathname, search: url.searchParams, hash: url.hash.replace(/^#/, ''), navigate: () => {} }}>
        <Account me={m} />
      </RouterContext>
    </QueryClientProvider>,
  )
}

const selectedTab = (html: string) => html.match(/role="tab"[^>]*aria-selected="true"[^>]*>([^<]+)</)?.[1]
const panel = (html: string, id: string) => html.match(new RegExp(`<div role="tabpanel" id="account-panel-${id}"[^>]*>`))?.[0] ?? ''

describe('accountTabs', () => {
  it('lists Notifications only for owners and admins', () => {
    expect(accountTabs({ capabilities: ADMIN }).map((t) => t.id)).toEqual(['profile', 'security', 'notifications'])
    expect(accountTabs({ capabilities: ['view:self'] }).map((t) => t.id)).toEqual(['profile', 'security'])
  })
})

describe('pickAccountTab', () => {
  const tabs = accountTabs({ capabilities: ADMIN })
  const none = new URLSearchParams()

  it('opens the tab a link names, by hash or ?tab=', () => {
    expect(pickAccountTab('notifications', none, tabs)).toBe('notifications')
    expect(pickAccountTab('', new URLSearchParams('tab=security'), tabs)).toBe('security')
    expect(pickAccountTab('#Security', none, tabs)).toBe('security')
  })

  it('keeps old section anchors working', () => {
    expect(pickAccountTab('password', none, tabs)).toBe('security')
    expect(pickAccountTab('pin', none, tabs)).toBe('security')
  })

  it('falls back to Profile for anything unknown or not yours', () => {
    expect(pickAccountTab('', none, tabs)).toBe('profile')
    expect(pickAccountTab('nope', none, tabs)).toBe('profile')
    expect(pickAccountTab('notifications', none, accountTabs({ capabilities: ['view:self'] }))).toBe('profile')
  })
})

describe('profile helpers', () => {
  it('says how the account signs in', () => {
    expect(signInMethod({ local: true })).toBe('Password (local account)')
    expect(signInMethod({ local: false })).toBe('Identity provider (OIDC)')
  })

  it('makes initials from the name, else the e-mail', () => {
    expect(initials('Ops Team', 'ops@example.com')).toBe('OT')
    expect(initials('', 'admin@headboard.local')).toBe('AD')
    expect(initials('  ', '')).toBe('?')
  })
})

describe('Account page', () => {
  it('has a profile header with name, e-mail, role and sign-in method', () => {
    const html = render(me())
    expect(html).toContain('data-testid="profile-name">Ops Team<')
    expect(html).toContain('ops@example.com')
    expect(html).toContain('>owner</span>')
    expect(html).toContain('Local account')
    expect(render(me({}, ADMIN, { local: false }))).toContain('Signs in with your identity provider')
  })

  it('opens on Profile, with only what the server reports', () => {
    const html = render(me())
    expect(selectedTab(html)).toBe('Profile')
    expect(panel(html, 'profile')).not.toContain('hidden')
    expect(panel(html, 'security')).toContain('hidden')
    expect(html).toContain('Last sign-in')
    expect(html).toContain('E-mail goes to') // the Notifications panel is mounted, only hidden
    expect(render(me({ lastLoginAt: undefined }))).not.toContain('Last sign-in')
  })

  it('opens the tab in the link: the bell page links to #notifications', () => {
    const html = render(me(), '/account#notifications')
    expect(selectedTab(html)).toBe('Notifications')
    expect(panel(html, 'notifications')).not.toContain('hidden')
    expect(panel(html, 'profile')).toContain('hidden')
    expect(selectedTab(render(me(), '/account?tab=security'))).toBe('Security')
  })

  it('keeps every action in its tab', () => {
    const html = render(me())
    expect(html).toContain('Change password')
    expect(html).toContain('Change PIN')
    // retest (a): there is no current-PIN field, so the help says what really happens
    expect(html).toContain('Dangerous actions ask for this PIN')
    expect(html).not.toContain('asks for the current one first')
    expect(html).toContain('id="notifications"')
    // identity-provider accounts keep the note instead of the form
    expect(render(me({}, ADMIN, { local: false }))).toContain('its password lives there')
    // no PIN set, no PIN section, as before
    expect(render(me({}, ADMIN, { pinSet: false }))).not.toContain('Change PIN')
  })

  it('shows members no notification tab or settings, even when linked to it', () => {
    const html = render(me({ role: 'member' }, ['view:self'], { pinSet: false }), '/account#notifications')
    expect(html).not.toContain('>Notifications<')
    expect(html).not.toContain('id="notifications"')
    expect(html).not.toContain('Notification e-mail')
    expect(selectedTab(html)).toBe('Profile')
  })

  it('names the undeliverable address on the profile', () => {
    expect(render(me({ email: 'admin@headboard.local', displayName: '' }))).toContain('none: admin@headboard.local cannot receive mail')
  })
})

describe('Tabs', () => {
  it('is one tab stop with panels named for screen readers', () => {
    const html = renderToStaticMarkup(
      <Tabs items={[{ id: 'a', label: 'A' }, { id: 'b', label: 'B' }]} value="b" onChange={() => {}} label="Sections" idBase="x" />,
    )
    expect(html).toContain('role="tablist" aria-label="Sections"')
    expect(html).toContain('id="x-tab-a" aria-controls="x-panel-a" aria-selected="false" tabindex="-1"')
    expect(html).toContain('id="x-tab-b" aria-controls="x-panel-b" aria-selected="true" tabindex="0"')
  })
})

describe('security sub-tabs', () => {
  it('lists Passkeys only while the feature is on and Sudo PIN only for an account with one', () => {
    expect(securitySections({ pinSet: true }, true).map((x) => x.id)).toEqual(['password', 'passkeys', 'pin'])
    expect(securitySections({ pinSet: false }, false).map((x) => x.id)).toEqual(['password'])
    expect(securitySections({ pinSet: true }, false).map((x) => x.id)).toEqual(['password', 'pin'])
  })

  it('opens the sub-tab a link names, the first one otherwise', () => {
    const all = securitySections({ pinSet: true }, true)
    expect(pickSecuritySection('#passkeys', all)).toBe('passkeys')
    expect(pickSecuritySection('pin', all)).toBe('pin')
    expect(pickSecuritySection('sudo', all)).toBe('pin')
    expect(pickSecuritySection('security', all)).toBe('password')
    // A member has no PIN: an old #pin link lands on Password, not an empty panel.
    expect(pickSecuritySection('pin', securitySections({ pinSet: false }, true))).toBe('password')
  })

  it('keeps passkeys links on the Security tab', () => {
    expect(pickAccountTab('passkeys', new URLSearchParams(), accountTabs({ capabilities: ['view:self'] }))).toBe('security')
  })
})
