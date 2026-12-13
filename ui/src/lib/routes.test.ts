import { describe, expect, it } from 'vitest'
import { navItems, parseLocation, resolveRoute } from './routes'

const owner = ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'manage:users', 'manage:keys', 'view:audit', 'manage:owners', 'manage:ssh']
const netAdmin = ['view:self', 'view:all', 'manage:devices', 'manage:policy', 'view:audit']
const member = ['view:self']
const auditor = ['view:self', 'view:all', 'view:audit']

describe('parseLocation', () => {
  it('splits path, query and hash', () => {
    const l = parseLocation('/devices?device=3&section=routing#needs')
    expect(l.path).toBe('/devices')
    expect(l.search.get('device')).toBe('3')
    expect(l.search.get('section')).toBe('routing')
    expect(l.hash).toBe('needs')
  })

  it('defaults an empty path to /', () => {
    expect(parseLocation('').path).toBe('/')
  })
})

describe('resolveRoute', () => {
  it('sends a signed-in person on /login to their landing page', () => {
    expect(resolveRoute('/login', owner)).toEqual({ redirect: '/dashboard' })
    expect(resolveRoute('/login', auditor)).toEqual({ redirect: '/dashboard' })
    expect(resolveRoute('/login', member)).toEqual({ redirect: '/devices' })
  })

  it('lands roles that see the whole tailnet on the dashboard, members on their devices', () => {
    for (const caps of [owner, netAdmin, auditor]) {
      expect(resolveRoute('/', caps)).toEqual({ route: 'dashboard' })
      expect(resolveRoute('/dashboard', caps)).toEqual({ route: 'dashboard' })
    }
    expect(resolveRoute('/dashboard', member)).toEqual({ redirect: '/devices' })
    // deep links keep working
    expect(resolveRoute('/devices', owner)).toEqual({ route: 'devices' })
  })

  // QA finding 7: an unknown URL silently became /devices
  it('says an unknown path is not a page', () => {
    expect(resolveRoute('/nope', owner)).toEqual({ notFound: true })
    expect(resolveRoute('/acls', owner)).toEqual({ notFound: true })
    expect(resolveRoute('/nope-does-not-exist', member)).toEqual({ notFound: true })
  })

  it('ignores a trailing slash', () => {
    expect(resolveRoute('/acl/', owner)).toEqual({ route: 'acl' })
  })

  it('renders devices at / and /devices for a member', () => {
    expect(resolveRoute('/', member)).toEqual({ route: 'devices' })
    expect(resolveRoute('/devices', member)).toEqual({ route: 'devices' })
  })

  it('redirects a page the role cannot open', () => {
    expect(resolveRoute('/people', netAdmin)).toEqual({ redirect: '/dashboard' })
    expect(resolveRoute('/acl', member)).toEqual({ redirect: '/devices' })
  })

  it('opens Activity for anyone who may read the audit log, and no one else', () => {
    expect(resolveRoute('/activity', auditor)).toEqual({ route: 'activity' })
    expect(resolveRoute('/activity', member)).toEqual({ redirect: '/devices' })
  })

  it('always allows keys and account', () => {
    expect(resolveRoute('/keys', member)).toEqual({ route: 'keys' })
    expect(resolveRoute('/account', member)).toEqual({ route: 'account' })
  })
})

describe('navItems', () => {
  it('gives an owner four primary tabs plus more', () => {
    const n = navItems(owner)
    expect(n.primary.map((i) => i.short)).toEqual(['Dashboard', 'Devices', 'Keys', 'People'])
    expect(n.more.map((i) => i.id)).toEqual(['acl', 'ssh', 'activity', 'notifications', 'help', 'account'])
  })

  it('gives a network admin devices and access', () => {
    const n = navItems(netAdmin)
    expect(n.primary.map((i) => i.short)).toEqual(['Dashboard', 'Devices', 'Keys'])
    expect(n.more.map((i) => i.id)).toEqual(['acl', 'activity', 'help', 'account'])
  })

  it('gives a member devices and enrolment', () => {
    expect(navItems(member).primary.map((i) => i.short)).toEqual(['Devices', 'Keys'])
    expect(navItems(member).more.map((i) => i.id)).toEqual(['account'])
  })

  it('keeps the desktop rail order', () => {
    expect(navItems(owner).all.map((i) => i.id)).toEqual(['dashboard', 'devices', 'acl', 'people', 'ssh', 'keys', 'activity', 'notifications', 'help', 'account'])
  })
})
