import { POLICY_TABS, policyTabHref } from './grantEditor'

/** The pages the palette can jump to, gated by the same capabilities as the
 *  sidebar in App.tsx so the two never disagree about what a role can open. */
export function paletteDestinations(capabilities: string[]) {
  const can = (c: string) => capabilities.includes(c)

  return [
    // The landing page for every role that sees the whole tailnet (lib/dashboard.ts).
    { id: 'dashboard', label: 'Dashboard', short: 'Dashboard', to: '/dashboard', show: can('view:all') },
    { id: 'devices', label: can('view:all') ? 'Devices' : 'My devices', short: 'Devices', to: '/devices', show: true },
    { id: 'acl', label: 'Access control', short: 'Access', to: '/acl', show: can('manage:policy') },
    { id: 'people', label: 'People', short: 'People', to: '/people', show: can('manage:users') },
    { id: 'ssh', label: 'SSH access', short: 'SSH', to: '/ssh', show: can('manage:ssh') },
    { id: 'keys', label: 'Keys', short: 'Keys', to: '/keys', show: true },
    { id: 'activity', label: 'Activity', short: 'Activity', to: '/activity', show: can('view:audit') },
    // Owners and admins (the roles that manage keys) are the recipients.
    { id: 'notifications', label: 'Notifications', short: 'Notifications', to: '/notifications', show: can('manage:keys') },
    // Owner only: options that change Headboard for everyone.
    { id: 'settings', label: 'Settings', short: 'Settings', to: '/settings', show: can('manage:settings') },
    { id: 'help', label: 'Help', short: 'Help', to: '/help', show: can('manage:devices') },
  ]
    .filter((d) => d.show)
    .map(({ id, label, short, to }) => ({ id, label, short, to }))
}

/** Palette shortcuts straight to an Access control tab ("Access control: Hosts"). */
export function policyTabDestinations(capabilities: string[]) {
  if (!capabilities.includes('manage:policy')) return []

  return POLICY_TABS.map((t) => ({ id: `acl-${t.id}`, label: `Access control: ${t.label}`, to: policyTabHref(t.id) }))
}

/**
 * Palette actions that open a page's dialog ("New Headscale user…"), gated by
 * the capability the button on that page needs. Each is a `?do=` link the page
 * handles with usePageAction.
 */
export function paletteActions(capabilities: string[]) {
  const can = (c: string) => capabilities.includes(c)

  return [
    { id: 'do-approve', label: 'Approve a registration…', to: '/keys?do=approve', show: can('manage:devices') },
    { id: 'do-enrol-server', label: 'Enrol a server…', to: '/keys?do=enrol-server', show: can('manage:devices') },
    { id: 'do-new-api-key', label: 'New Headscale API key…', to: '/keys?do=new-api-key', show: can('manage:keys') },
    { id: 'do-new-user', label: 'New Headscale user…', to: '/people?do=new-user', show: can('manage:users') },
    { id: 'do-add-agent', label: 'Add an SSH agent…', to: '/ssh?do=add-agent', show: can('manage:ssh') },
  ]
    .filter((a) => a.show)
    .map(({ id, label, to }) => ({ id, label, to }))
}
