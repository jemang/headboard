import { paletteDestinations } from './paletteDestinations'
import { hasDashboard, landingPath } from './dashboard'

export interface AppLocation {
  path: string
  search: URLSearchParams
  hash: string
}

export type RouteId = 'dashboard' | 'devices' | 'acl' | 'people' | 'ssh' | 'keys' | 'activity' | 'notifications' | 'settings' | 'help' | 'account'

export interface NavItem {
  id: RouteId
  label: string
  short: string
  to: string
}

/** Parses an app-absolute href (base path already stripped). */
export function parseLocation(appHref: string): AppLocation {
  const url = new URL(appHref || '/', 'http://app.invalid')

  return { path: url.pathname, search: url.searchParams, hash: url.hash.replace(/^#/, '') }
}

/**
 * The pages a role may open, in rail order. Built on paletteDestinations so
 * the rail, the bottom bar and the palette can never disagree.
 */
function allowed(capabilities: string[]): NavItem[] {
  const pages = paletteDestinations(capabilities).map((d) => ({ id: d.id as RouteId, label: d.label, short: d.short, to: d.to }))

  return [...pages, { id: 'account', label: 'Account', short: 'Account', to: '/account' }]
}

// Every page path, whatever the role. A path in here that the role cannot
// open goes to the role's landing page; a path not in here is not a page at all.
const PAGE_PATHS = new Set([...paletteDestinations(['view:all', 'manage:policy', 'manage:users', 'manage:ssh', 'view:audit', 'manage:keys', 'manage:devices', 'manage:settings']).map((d) => d.to), '/account'])

export function resolveRoute(path: string, capabilities: string[]): { route: RouteId } | { redirect: string } | { notFound: true } {
  const p = path.length > 1 ? path.replace(/\/+$/, '') : path
  // / is the landing page: the dashboard for roles that have one, devices otherwise
  if (p === '/') return { route: hasDashboard(capabilities) ? 'dashboard' : 'devices' }
  if (p === '/devices') return { route: 'devices' }

  const hit = allowed(capabilities).find((i) => i.to === p)
  if (hit) return { route: hit.id }

  // /login after a successful sign-in, or a page this role cannot open
  if (p === '/login' || PAGE_PATHS.has(p)) return { redirect: landingPath(capabilities) }

  return { notFound: true }
}

// The phone tab bar holds four pages and More, chosen for what people do on a
// phone: check the dashboard, find a device, approve a registration (Keys) or
// an account (People). Policy editing is desk work, so Access control is in More.
const PRIMARY: RouteId[] = ['dashboard', 'devices', 'keys', 'people']

export function navItems(capabilities: string[]) {
  const all = allowed(capabilities)

  return {
    all,
    primary: PRIMARY.flatMap((id) => all.filter((i) => i.id === id)),
    more: all.filter((i) => !PRIMARY.includes(i.id)),
  }
}
