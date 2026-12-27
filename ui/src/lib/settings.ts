/**
 * The words for each owner-editable setting. The server owns the rules
 * (kind, range, default, source); this file only says what a setting is
 * for, in the order and groups the Settings page shows.
 */

export interface SettingMeta {
  label: string
  /** One sentence: what changes when you change it. */
  help: string
  /** What on and off mean, for a switch; read as "On: …". */
  on?: string
  off?: string
  /** Words for a choice's values. */
  choices?: Record<string, string>
  /** The words for an empty URL. */
  emptyLabel?: string
}

export const SETTING_META: Record<string, SettingMeta> = {
  session_lifetime: {
    label: 'Session lifetime',
    help: 'How long a sign-in lasts before the person must sign in again. Applies to the next sign-in; open sessions keep theirs.',
  },
  passkeys: {
    label: 'Passkey sign-in',
    help: 'Lets people add a passkey on their Account page and sign in with it. Off hides passkey sign-in; saved passkeys are kept.',
    on: 'People can sign in with a passkey.',
    off: 'Password and identity provider only.',
  },
  auto_merge_users: {
    label: 'Merge duplicate users automatically',
    help: 'When a hand-made Headscale user and the same-name user from the identity provider share an e-mail, merge them without asking.',
    on: 'Clear pairs are merged; the rest are raised as a notification.',
    off: 'Every duplicate is raised as a notification to merge by hand.',
  },
  server_offline_severity: {
    label: 'Offline alert for important devices',
    help: 'How loudly a device marked important going offline is reported.',
    choices: {
      important: 'Important: E-mails the admins who get important alerts.',
      info: 'Info: In-app only, unless an admin opted in to info e-mail.',
    },
  },
  key_reminder_interval: {
    label: 'API key check',
    help: 'How often Headboard checks API key expiry and raises reminders.',
  },
  key_reminder_all_keys: {
    label: 'Warn before any API key expires',
    help: "Besides Headboard's own key, warn before any other Headscale API key expires.",
    on: 'Every API key is watched.',
    off: "Only Headboard's own key is watched.",
  },
  headscale_debug_url: {
    label: 'Headscale debug server',
    help: "Where Headboard reads each device's Tailscale version (Headscale's metrics_listen_addr). The debug key stays in HEADSCALE_DEBUG_KEY.",
    emptyLabel: 'Off: the Tailscale column is hidden',
  },
}

export interface SettingGroup {
  title: string
  description: string
  keys: string[]
}

export const SETTING_GROUPS: SettingGroup[] = [
  { title: 'Sign-in', description: 'How people get in and how long they stay.', keys: ['session_lifetime', 'passkeys'] },
  { title: 'Alerts', description: 'What Headboard raises, and how loudly.', keys: ['server_offline_severity', 'key_reminder_interval', 'key_reminder_all_keys', 'auto_merge_users'] },
  { title: 'Headscale', description: 'Extra data Headboard reads from Headscale.', keys: ['headscale_debug_url'] },
]

/** The label for a setting key, or the key itself for one this build does not know. */
export function settingLabel(key: string): string {
  return SETTING_META[key]?.label ?? key
}
