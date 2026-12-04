import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { NotificationList } from './Notifications'
import { NotifySection } from './NotifySection'
import { Account } from './Account'
import { Bell } from '../components/shell/Bell'
import { TopBar } from '../components/shell/TopBar'
import type { AppNotification, Me } from '../lib/api'

const render = (node: React.ReactNode) =>
  renderToStaticMarkup(<QueryClientProvider client={new QueryClient()}>{node}</QueryClientProvider>)

const now = new Date('2026-12-01T15:00:00Z')
const note = (over: Partial<AppNotification>): AppNotification => ({
  id: 1,
  kind: 'apikey.expiry',
  severity: 'critical',
  title: "Headboard's own API key (hbOwnKey12) expires in 3 day(s)",
  body: 'Mint a new key.',
  link: '/keys#apikeys',
  occurrences: 1,
  firstSeen: '2026-12-01T12:00:00Z',
  lastSeen: '2026-12-01T12:00:00Z',
  createdAt: '2026-12-01T12:00:00Z',
  emailState: 'sent',
  ...over,
})

describe('NotificationList', () => {
  const html = render(
    <NotificationList
      items={[
        note({}),
        note({ id: 2, severity: 'info', title: 'Device web-1 deleted', link: '', readAt: '2026-12-01T13:00:00Z', emailState: 'none' }),
        note({ id: 3, severity: 'important', title: 'Failed sign-ins', occurrences: 6, emailState: 'skipped', emailError: 'no address that can receive mail' }),
      ]}
      onRead={() => {}}
      hasMore
      loadingMore={false}
      onMore={() => {}}
      now={now}
    />,
  )

  it('shows severity as a dot and a word, with the unread ones marked', () => {
    expect(html).toContain('Critical')
    expect(html).toContain('Important')
    expect(html).toContain('Info')
    expect(html.match(/data-unread="true"/g)?.length).toBe(2)
    expect(html).toContain('>New<')
  })

  it('links through and offers mark read only on unread rows', () => {
    expect(html).toContain('href="/keys#apikeys"')
    expect(html.match(/Mark read/g)?.length).toBe(2)
    expect(html).toContain('Load more')
  })

  it('counts merged events and explains the e-mail', () => {
    expect(html).toContain('6 times since')
    expect(html).toContain('Not e-mailed: no address that can receive mail')
    expect(html).toContain('E-mailed')
  })
})

describe('Bell', () => {
  it('shows the unread count, red when something critical waits', () => {
    const html = render(<Bell unread={3} critical={1} />)
    expect(html).toContain('href="/notifications"')
    expect(html).toContain('aria-label="Notifications, 3 unread, 1 critical"')
    expect(html).toMatch(/data-testid="bell-badge"[^>]*bg-danger[^>]*>3</)
  })

  it('has no badge when everything is read', () => {
    const html = render(<Bell unread={0} critical={0} />)
    expect(html).not.toContain('bell-badge')
    expect(html).toContain('none unread')
  })

  it('sits in the desktop top bar only for roles that get notifications', () => {
    expect(render(<TopBar onSearch={() => {}} unread={{ unread: 2, critical: 0 }} />)).toContain('bell-badge')
    expect(render(<TopBar onSearch={() => {}} />)).not.toContain('/notifications')
  })
})

const me = (user: Partial<Me['user']> = {}, capabilities = ['manage:keys']): Me => ({
  local: true,
  user: { id: 1, role: 'owner', admission: 'active', email: 'ops@example.com', displayName: '', createdAt: '2026-01-01T00:00:00Z', emailCritical: true, emailImportant: true, emailInfo: false, ...user },
  capabilities,
  linked: true,
  admission: 'active',
  needsPin: false,
  pinSet: false,
  reauthFresh: false,
})

describe('NotifySection', () => {
  it('has one e-mail toggle per severity, critical and important on, info off', () => {
    const html = render(<NotifySection me={me()} />)
    const boxes = html.match(/<input type="checkbox"[^>]*>/g) ?? []
    expect(boxes.length).toBe(3)
    expect(boxes.map((b) => b.includes('checked'))).toEqual([true, true, false])
    expect(html).toContain('In-app notifications are always on')
    expect(html).toContain('E-mail goes to <span class="font-medium">ops@example.com</span>')
    expect(html).not.toContain('role="alert"')
  })

  it('warns when critical e-mail is off, as the old key-expiry opt-out did', () => {
    const html = render(<NotifySection me={me({ emailCritical: false, emailImportant: false })} />)
    expect(html).toContain('role="alert"')
    expect(html).toContain('stops syncing with')
  })

  it('flags a sign-in name that is not a mailbox, and uses the address set instead', () => {
    expect(render(<NotifySection me={me({ email: 'admin@headboard.local' })} />)).toContain('is not an address that can receive mail')
    expect(render(<NotifySection me={me({ email: 'admin@headboard.local', notifyEmail: 'pager@example.net' })} />)).toContain(
      'E-mail goes to <span class="font-medium">pager@example.net</span>',
    )
  })

  it('names the address that cannot receive mail, not a valid sign-in address', () => {
    const html = render(<NotifySection me={me({ email: 'owner@example.com', notifyEmail: 'admin@headboard.local' })} />)
    expect(html).toContain('E-mail cannot reach you: admin@headboard.local is not an address')
    expect(html).not.toContain('owner@example.com is not')
  })

  it('is on the Account page for admins only', () => {
    expect(render(<Account me={me()} />)).toContain('id="notifications"')
    expect(render(<Account me={me({ role: 'member' }, ['view:self'])} />)).not.toContain('id="notifications"')
  })
})

// Retest 2 (f): the inline "Account" link was 17px tall. Inline links are
// exempt from the 24px target rule; the vertical padding still makes its hit
// area 25px without moving the text.
describe('Notifications intro', () => {
  it('pads the inline Account link vertically', async () => {
    const { Notifications } = await import('./Notifications')
    const html = render(<Notifications />)
    expect(html).toMatch(/<a[^>]*href="[^"]*\/account#notifications"[^>]*class="py-1 underline"[^>]*>Account<\/a>/)
  })
})

// A resolved notification stays in the list, marked resolved, but is not new:
// the bell does not count it (server side), so the row must not look unread.
describe('resolved notifications', () => {
  const html = render(
    <NotificationList
      items={[note({ id: 9, title: 'Headscale is unreachable', resolvedAt: '2026-12-01T14:00:00Z' })]}
      onRead={() => {}}
      hasMore={false}
      loadingMore={false}
      onMore={() => {}}
      now={now}
    />,
  )

  it('shows it as resolved, without New, the unread tint or Mark read', () => {
    expect(html).toContain('Headscale is unreachable')
    expect(html).toContain('resolved')
    expect(html).not.toContain('data-unread')
    expect(html).not.toContain('>New<')
    expect(html).not.toContain('Mark read')
  })
})
