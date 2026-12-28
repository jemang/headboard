import { describeRule } from './ruleText'
/**
 * Thin client for Headboard's own API.
 *
 * The browser never talks to Headscale directly — the admin API key lives only
 * in the Go process — so this is the single network surface the UI has.
 */

import { withBase } from './basePath'
import { sudoActionLabel } from './sudoAction'

export class ApiError extends Error {
  readonly status: number
  /** The server's machine-readable reason, e.g. "sudo_required". */
  readonly code?: string
  /** Huma's per-field schema failures, for forms that show them under the field. */
  readonly fields: FieldError[]

  constructor(status: number, message: string, code?: string, fields: FieldError[] = []) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

/** Opens the PIN prompt; `action` says what the PIN unlocks ("Removing a device"). */
type SudoPrompt = (action?: string | null) => Promise<boolean>

let sudoPrompt: SudoPrompt | null = null

/**
 * A sudo_required that reaches a caller means the person saw the PIN prompt
 * and cancelled it. That is their choice, not a failure to report.
 */
export function isCancelledSudo(err: unknown) {
  return err instanceof ApiError && err.code === 'sudo_required'
}

/**
 * Registers the PIN prompt. A request the server refuses with
 * "sudo_required" opens it, and is sent once more if the PIN was accepted, so
 * no caller has to know which actions are dangerous.
 */
export function setSudoPrompt(prompt: SudoPrompt | null) {
  sudoPrompt = prompt
}

/** Whether sudo is on now, given the session's sudoUntil. */
export function sudoActive(until: string | undefined, now = Date.now()) {
  return until !== undefined && Date.parse(until) > now + 5_000
}

/**
 * Opens the PIN prompt before a dangerous request when sudo is off, so the
 * person is asked first instead of the request being refused and retried.
 * True when the request may go ahead; false when they cancelled.
 */
export async function ensureSudo(until: string | undefined, action?: string): Promise<boolean> {
  if (sudoActive(until) || !sudoPrompt) return true

  return sudoPrompt(action)
}

/** The request never reached the server: offline, DNS, a dropped connection. */
export class NetworkError extends Error {
  constructor() {
    super('Could not reach Headboard')
    this.name = 'NetworkError'
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  try {
    return await requestOnce<T>(path, init)
  } catch (err) {
    if (!(err instanceof ApiError) || err.code !== 'sudo_required' || !sudoPrompt) throw err
    if (!(await sudoPrompt(sudoActionLabel(init?.method, path)))) throw err

    return requestOnce<T>(path, init)
  }
}

async function requestOnce<T>(path: string, init?: RequestInit): Promise<T> {
  // Every call goes through here, so prefixing once is what lets the rest of
  // the client keep writing "/api/devices" while the app is served at /manage.
  // fetch rejects only when the request never got an answer; naming that apart
  // from a TypeError in our own code is what the offline screen keys on.
  const res = await fetch(withBase(path), {
    credentials: 'same-origin',
    headers: { Accept: 'application/json', ...init?.headers },
    ...init,
  }).catch(() => {
    throw new NetworkError()
  })

  if (!res.ok) {
    // Huma reports failures as RFC 9457 problem+json; fall back to the status
    // line when the body is not JSON (a proxy error page, say).
    const body = await res
      .json()
      .then((b: ProblemBody) => b)
      .catch(() => undefined)

    const fields = (body?.errors ?? []).filter((e) => e.message).map((e) => ({ field: (e.location ?? '').replace(/^(body|path|query)\./, ''), message: e.message ?? '' }))
    throw new ApiError(res.status, problemMessage(body) ?? `${res.status} ${res.statusText}`, body?.code, fields)
  }

  if (res.status === 204) return undefined as T

  return res.json() as Promise<T>
}

export interface FieldError {
  /** "name", "publicKey", "targetRef": the request field, without huma's body. prefix. */
  field: string
  message: string
}

interface ProblemBody {
  detail?: string
  title?: string
  code?: string
  /** Huma's schema failures: which field and which rule. */
  errors?: { message?: string; location?: string; value?: unknown }[]
}

/**
 * The message to show for a problem+json body. Huma's own schema checks say
 * only "validation failed" in detail; the field and rule are in errors[], so
 * they are turned into a sentence about the value that was sent:
 * "The name is not accepted (too long: 70 characters, at most 63)."
 */
export function problemMessage(body?: ProblemBody): string | undefined {
  const text = rawProblemMessage(body)

  return text === undefined ? undefined : asSentence(text)
}

/**
 * Server and Headscale texts are often lower case without a full stop
 * ("registration not found", "no such account"). Shown as they are, they read
 * like log lines; this starts them with a capital and ends them with a stop.
 * A first word that is a value (tag:prod, alice@example.com, hskey-…, a path)
 * is left alone.
 */
export function asSentence(text: string): string {
  const t = text.trim()
  if (t === '') return t
  const first = t.split(/\s/, 1)[0]
  const start = /^[a-z]/.test(t) && !/[:@/._]|^hskey-/.test(first) ? t[0].toUpperCase() + t.slice(1) : t

  return /[.!?]$/.test(start) ? start : `${start}.`
}

function rawProblemMessage(body?: ProblemBody): string | undefined {
  const base = body?.detail ?? body?.title
  const first = body?.errors?.find((e) => e.message)
  if (!first?.message) return base
  const field = first.location?.replace(/^(body|path|query)\./, '')
  const why = describeRule(first.message, typeof first.value === 'string' ? first.value : undefined)
  // Without a field the error is not about the input (an upstream failure
  // carries its cause in errors[] too), so it is not called "not accepted".
  if (!field) return base ? `${base} (${why})` : why
  const sentence = `The ${field} is not accepted (${why}).`
  // A generic "validation failed" adds nothing once the reason is spelled out.
  if (!base || /^validation failed$/i.test(base)) return sentence

  return `${base}. ${sentence}`
}

function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  return request<T>(path, {
    method,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

// ----------------------------------------------------------------- types ---

/** One recorded change. before/after are whatever the action stored. */
export interface AuditEntry {
  id: number
  actorUserId?: number
  actorLabel: string
  action: string
  targetType: string
  targetId?: string
  targetLabel?: string
  before?: unknown
  after?: unknown
  ip?: string
  /** The caller's User-Agent header as sent; absent for the CLI, agents and older records. */
  userAgent?: string
  createdAt: string
}

/** One local day of the activity log, counted for the dashboard chart. */
export interface AuditDay {
  /** YYYY-MM-DD in the reader's timezone. */
  day: string
  changes: number
  signIns: number
  failedSignIns: number
}

export type AuditCategory = '' | 'devices' | 'policy' | 'people' | 'keys' | 'ssh' | 'signin' | 'settings'

export interface Health {
  status: string
  version: string
  headscaleVersion: string
  headscaleServerVersion: string
  headscaleVersionMatch: boolean
  headscaleState: 'connected' | 'stale' | 'unavailable'
  headscaleLastSynced?: string
  /** Why polls fail: unauthorized (key rejected), unreachable or error. Signed-in admins only. */
  headscaleReason?: 'unauthorized' | 'unreachable' | 'error'
}

export type Role = 'owner' | 'admin' | 'network-admin' | 'auditor' | 'member'
export type AdmissionState = 'active' | 'pending' | 'rejected'

export interface Account {
  id: number
  role: Role
  admission: AdmissionState
  email: string
  displayName: string
  avatarUrl?: string
  /** The name Headscale gives this person's user when they sign in to it through Headboard. */
  username?: string
  /** A password account, as opposed to one that signs in through an identity provider. */
  local?: boolean
  /** For a password account: whether its owner has chosen the password yet. */
  passwordSet?: boolean
  headscaleUserId?: number
  createdAt: string
  lastLoginAt?: string
  /** Where notification e-mails go instead of the sign-in address. */
  notifyEmail?: string
  /** Which notifications this account also gets by e-mail; in-app is always on. */
  emailCritical?: boolean
  emailImportant?: boolean
  emailInfo?: boolean
}

/** A one-time link with which a person chooses their own password. Shown once. */
export interface SetupLink {
  account: Account
  setupUrl: string
  expiresAt: string
  /** The server can mail this link to the account's own address. */
  canEmail?: boolean
}

/** The built-in sign-in for Headscale, and what Headscale must be configured with. */
export interface OidcProvider {
  enabled: boolean
  /** Why it is off although a secret was given. */
  problem?: string
  issuer?: string
  clientId?: string
  redirectUri?: string
  /** Whether Headscale answers its sign-in callback. */
  headscale: 'active' | 'callback-missing' | 'unknown'
}

export type Severity = 'critical' | 'important' | 'info'

export interface AppNotification {
  id: number
  kind: string
  severity: Severity
  title: string
  body: string
  /** A path inside Headboard, or empty. */
  link: string
  occurrences: number
  firstSeen: string
  lastSeen: string
  createdAt: string
  resolvedAt?: string
  readAt?: string
  emailState: 'none' | 'pending' | 'sent' | 'skipped' | 'failed'
  emailError?: string
}

export interface NotificationQuery {
  unread?: boolean
  severity?: Severity
  before?: number
  /** Page size; the server's default is 50. */
  limit?: number
}

export interface NotifyPrefs {
  email: string
  critical: boolean
  important: boolean
  info: boolean
  /** Per-kind changes; kinds not listed keep their current choice. */
  kinds?: KindChoice[]
}

/** One kind's e-mail choice: default true clears it, so the severity switch decides again. */
export interface KindChoice {
  kind: string
  email?: boolean
  default?: boolean
}

/** A notification kind as the Account page lists it. */
export interface KindPrefs {
  kind: string
  label: string
  description: string
  /** The kind's usual severity: its switch decides when there is no choice for the kind. */
  severity: Severity
  /** Whether this account gets it by e-mail now. */
  email: boolean
  /** The account chose for this kind itself. */
  overridden: boolean
}

export interface NotifyPrefsView {
  email: string
  critical: boolean
  important: boolean
  info: boolean
  kinds: KindPrefs[]
}

export interface Me {
  local: boolean
  user: Account
  capabilities: string[]
  linked: boolean
  admission: AdmissionState
  /** The role needs a sudo PIN and this account has none: hold at setup. */
  needsPin: boolean
  pinSet: boolean
  /** When sudo ends; absent when it is off. */
  sudoUntil?: string
  /** Signed in again at the identity provider within the last five minutes. */
  reauthFresh: boolean
}

export interface AuthStatus {
  localEnabled: boolean
  authenticated: boolean
  oidcEnabled: boolean
  issuer?: string
  loginUrl?: string
  /** Passkey sign-in is on: the public URL is https or localhost. */
  passkeysEnabled?: boolean
  /** "Forgot password?" is offered: the server can mail a reset link. */
  passwordResetEnabled?: boolean
}

/** One of your passkeys. The key itself never leaves the server. */
export interface Passkey {
  id: number
  name: string
  createdAt: string
  lastUsedAt?: string
  /** Kept by a password manager or platform keychain, usable on your other devices. */
  synced: boolean
}

export interface Device {
  id: number
  name: string
  hostname: string
  ips: string[]
  tags?: string[]
  owner?: string
  ownerId?: number
  online: boolean
  expired: boolean
  ephemeral: boolean
  lastSeen?: string
  expiry?: string
  advertisedRoutes?: string[]
  approvedRoutes?: string[]
  subnetRoutes?: string[]
  exitNode: boolean
  /** the Tailscale version the device last reported; absent when unknown */
  clientVersion?: string
  mine: boolean
  /** Marked on the device's page: only an important device is reported when it stays offline. */
  important?: boolean
}

/** One owner-editable setting; the server owns its rules and where its value comes from. */
export interface Setting {
  key: string
  kind: 'bool' | 'choice' | 'duration' | 'url'
  /** what Headboard uses now */
  value: string
  default: string
  choices?: string[]
  /** a duration's bounds, written like 15m or 720h */
  min?: string
  max?: string
  /** environment: the variable named by env sets it, read-only here */
  source: 'environment' | 'saved' | 'default'
  env: string
  /** an environment or saved value that is ignored, and why */
  problem?: string
  updatedAt?: string
  /** why it cannot take effect whatever its value */
  unavailable?: string
}

export interface Endpoint {
  raw: string
  label: string
  kind: 'node' | 'nodes' | 'internet' | 'any' | 'prefix'
  nodeIds?: number[]
  owner?: string
}

export type Dest = Endpoint & { ports: string }

export interface EffectiveRule {
  protocols?: number[]
  sources: Endpoint[]
  dests: Dest[]
}

export interface Peer {
  id: number
  givenName: string
  owner?: string
  ips: string[]
  online: boolean
}

export interface DeviceRules {
  inbound: EffectiveRule[]
  outbound: EffectiveRule[]
  peers: Peer[]
}

export interface TailnetUser {
  id: number
  name: string
  displayName?: string
  email?: string
  providerId?: string
  devices: number
  linkedAccountId?: number
}

/** One side of a user merge. */
export interface MergeUserRef {
  id: number
  name: string
  email?: string
  providerId?: string
}

/** A device record named in a merge plan. */
export interface MergeDevice {
  id: number
  name: string
}

/** What merging a hand-made user into the same-name provider user would do. */
export interface MergePlan {
  name: string
  keep: MergeUserRef
  remove: MergeUserRef
  /** Old records of devices that already signed in again as keep; removed. */
  stale: MergeDevice[]
  /** Devices still under remove; Headscale cannot move them, so they block. */
  waiting: MergeDevice[]
  /** Pre-auth keys of remove that can still enrol; they block. */
  activeKeys: string[]
  /** Used or expired keys of remove; Headscale deletes them with the user. */
  oldKeys: number
  sameEmail: boolean
  /** When the e-mails differ or one is missing: why it was not merged automatically. */
  emailNote?: string
  /** After the delete: 'save' re-saves the policy, 'file' cannot (policy in a file), 'none' has nothing to refresh. */
  peerRefresh?: 'save' | 'file' | 'none'
  /** The 'file' case in a sentence, shown before the merge. */
  peerRefreshNote?: string
  /** Why the merge cannot run now; absent when it can. */
  problem?: string
}

export interface MergeResult {
  plan: MergePlan
  removedRecords: MergeDevice[]
  moved: { sshKeys: number; sshRows: number; accountId?: number; accountEmail?: string; accountUnlinked?: boolean }
  done: boolean
  /** Headboard re-applied the policy, so connected devices got fresh peer lists. */
  peersRefreshed: boolean
  /** The refresh failed: devices may need to reconnect to see their peers. */
  warning?: string
}

export interface AclRule {
  action: string
  src: string[]
  dst: string[]
  proto?: string
}

export interface Grant {
  src: string[]
  dst: string[]
  ip?: string[]
  app?: unknown
  via?: string[]
}

export interface SshRule {
  action: string
  src: string[]
  dst: string[]
  users: string[]
  checkPeriod?: string
  acceptEnv?: string[]
}

export interface AclSchema {
  groups?: Record<string, string[]>
  hosts?: Record<string, string>
  tagOwners?: Record<string, string[]>
  acls?: AclRule[]
  grants?: Grant[]
  ssh?: SshRule[]
  autoApprovers?: {
    routes?: Record<string, string[]>
    exitNode?: string[]
  }
  tests?: AclTest[]
  sshTests?: SshTest[]
}

export interface AclTest {
  src: string
  proto?: string
  accept?: string[]
  deny?: string[]
}

export interface SshTest {
  src: string
  dst: string[]
  accept?: string[]
  deny?: string[]
  check?: string[]
}

export interface Tokens {
  users: string[]
  groups: string[]
  tags: string[]
  hosts: string[]
  autogroups: string[]
}

export interface Policy {
  hujson: string
  sha256: string
  sections: string[]
  schema?: AclSchema
  tokens: Tokens
  editable: boolean
  parseError?: string
}

export interface PatchOp {
  op: 'add' | 'remove' | 'replace' | 'move' | 'copy' | 'test'
  path: string
  from?: string
  value?: unknown
}

export interface DiffHunk {
  oldStart: number
  oldLines: number
  newStart: number
  newLines: number
  lines: string[]
}

export interface PolicyPreview {
  hujson: string
  diff: { hunks: DiffHunk[]; added: number; removed: number; identical: boolean }
  valid: boolean
  error?: string
}

/** One claim a tests-block entry makes, evaluated on its own. */
export interface Assertion {
  section: 'tests' | 'sshTests'
  index: number
  pointer: string
  kind: 'accept' | 'deny' | 'check'
  src: string
  dst: string
  proto?: string
  user?: string
  passed: boolean
  error?: string
}

export interface TestRun {
  ran: boolean
  allPassed: boolean
  assertions: Assertion[]
}

export interface Attribution {
  section: string
  index: number
  pointer: string
}

export interface Simulation {
  source: Endpoint
  dest: Endpoint
  port: number
  allowed: boolean
  literalDestination?: boolean
  because?: Attribution
  rule?: EffectiveRule
}

/** A pending change, so tests and the simulator can answer for a draft. */
export type PolicyDraft = { sha256?: string; ops?: PatchOp[]; hujson?: string }

export type SimulationRequest =
  | ({ src: number; dst: number; destinationIP?: never; port: number } & PolicyDraft)
  | ({ src: number; destinationIP: string; dst?: never; port: number } & PolicyDraft)

export interface PolicyRevision {
  id: number
  sha256: string
  body?: string
  authorUserId?: number
  note?: string
  createdAt: string
}

export interface PreAuthKey {
  id: string
  key?: string
  user?: string
  userId?: number
  reusable: boolean
  ephemeral: boolean
  used: boolean
  tags?: string[]
  createdAt?: string
  expiry?: string
}

export interface ApiKey {
  id: string
  prefix: string
  protected?: boolean
  expiration?: string
  createdAt?: string
  lastSeen?: string
}

export interface SshKey {
  id: number
  headscaleUserId: number
  type: string
  fingerprint: string
  label: string
  createdAt: string
}

export type SshBindingState = 'active' | 'suspended' | 'orphan'

export interface SshServer {
  name: string
  ip: string
  binding?: {
    agentId: number
    agentName: string
    targetRef: string
    approvedIp: string
    approvedLabel: string
    state: SshBindingState
    reapprovable: boolean
  }
  suggestions: { agentId: number; agentName: string; targetRef: string; hostname: string; ambiguous: boolean }[]
  rows: { unixUser: string; users: { id: number; name: string; keys: number; missing: boolean }[]; warnings: string[]; otherKeys: number }[]
  pendingClears: string[]
}

export interface SshAccess {
  servers: SshServer[]
  orphans: { hostName: string; unixUsers: string[]; bound: boolean }[]
  /** Every Headscale user with their SSH key count. */
  people?: { id: number; name: string; keys: number }[]
}

export interface SshAgent {
  id: number
  name: string
  mode: string
  version: string
  versionMatch: boolean
  online: boolean
  lastSeenAt?: string
  discovered: { ref: string; hostname: string; ips?: string[] }[]
  warnings: { ref: string; unix_user?: string; message: string }[]
  bindings: number
  pendingClears: number
  /** The agent updates itself when asked. Its host must allow that in the agent's config. */
  canUpdate: boolean
  /** A request to update is on its way to the agent. */
  updateRequested: boolean
}

// ------------------------------------------------------------- endpoints ---

export const api = {
  health: () => request<Health>('/api/health'),
  settings: () => request<{ settings: Setting[] }>('/api/settings'),
  updateSetting: (key: string, value: string) => send<Setting>('PUT', `/api/settings/${encodeURIComponent(key)}`, { value }),
  resetSetting: (key: string) => send<Setting>('DELETE', `/api/settings/${encodeURIComponent(key)}`),
  authStatus: () => request<AuthStatus>('/api/auth/status'),
  me: () => request<Me>('/api/me'),
  login: (email: string, password: string) =>
    send<void>('POST', '/auth/login', { email, password }),
  setupInfo: (token: string) => send<{ email: string; displayName: string }>('POST', '/auth/setup/lookup', { token }),
  completeSetup: (token: string, password: string) => send<void>('POST', '/auth/setup/complete', { token, password }),
  forgotPassword: (email: string) => send<void>('POST', '/auth/password/forgot', { email }),
  setPin: (pin: string, password?: string) => send<{ sudoUntil: string }>('POST', '/api/me/pin', { pin, password }),
  startSudo: (pin: string) => send<{ sudoUntil: string }>('POST', '/api/me/sudo', { pin }),
  endSudo: () => send<void>('DELETE', '/api/me/sudo'),
  changePassword: (current: string, next: string) =>
    send<Me>('POST', '/api/me/password', { current, new: next }),
  passkeys: () => request<{ passkeys: Passkey[] }>('/api/me/passkeys'),
  beginPasskeyRegistration: (password?: string) =>
    send<{ publicKey: Record<string, unknown> }>('POST', '/api/me/passkeys/register/begin', password ? { password } : {}),
  finishPasskeyRegistration: (credential: unknown, name?: string) =>
    send<Passkey>('POST', '/api/me/passkeys/register/finish', name ? { credential, name } : { credential }),
  renamePasskey: (id: number, name: string) => send<Passkey>('PATCH', `/api/me/passkeys/${id}`, { name }),
  deletePasskey: (id: number, password?: string) =>
    send<void>('DELETE', `/api/me/passkeys/${id}`, password ? { password } : undefined),
  removeAccountPasskeys: (id: number) => send<{ removed: number }>('DELETE', `/api/accounts/${id}/passkeys`),

  /** clientVersions: Headboard can read client versions (HEADSCALE_DEBUG_URL is set and answering) */
  devices: () => request<{ devices: Device[]; revision: number; clientVersions?: boolean }>('/api/devices'),
  device: (id: number) => request<Device>(`/api/devices/${id}`),
  deviceRules: (id: number) => request<DeviceRules>(`/api/devices/${id}/rules`),
  renameDevice: (id: number, name: string) =>
    send<Device>('POST', `/api/devices/${id}/rename`, { name }),
  setDeviceTags: (id: number, tags: string[]) =>
    send<Device>('PUT', `/api/devices/${id}/tags`, { tags }),
  approveRoutes: (id: number, routes: string[]) =>
    send<Device>('PUT', `/api/devices/${id}/routes`, { routes }),
  expireDevice: (id: number) => send<Device>('POST', `/api/devices/${id}/expire`),
  deleteDevice: (id: number) => send<void>('DELETE', `/api/devices/${id}`),
  setDeviceImportant: (id: number, important: boolean) => send<Device>('PUT', `/api/devices/${id}/important`, { important }),
  reassignDevice: (id: number, authId: string, user: string, userId?: number) =>
    send<Device>('POST', `/api/devices/${id}/reassign`, { authId, user, userId }),

  tailnetUsers: () => request<{ users: TailnetUser[] }>('/api/users'),
  createTailnetUser: (body: { name: string; displayName?: string; email?: string }) =>
    send<TailnetUser>('POST', '/api/users', body),
  renameTailnetUser: (id: number, name: string) =>
    send<TailnetUser>('POST', `/api/users/${id}/rename`, { name }),
  deleteTailnetUser: (id: number) => send<void>('DELETE', `/api/users/${id}`),
  /** What merging user `id` (hand-made, deleted) into `into` (kept) would do. */
  userMergePlan: (id: number, into: number) => request<MergePlan>(`/api/users/${id}/merge?into=${into}`),
  /** acceptNoRefresh confirms a merge after the page showed that peer lists cannot be refreshed. */
  mergeTailnetUser: (id: number, into: number, acceptNoRefresh = false) =>
    send<MergeResult>('POST', `/api/users/${id}/merge`, { into, acceptNoRefresh }),

  accounts: () => request<{ accounts: Account[] }>('/api/accounts'),
  addMember: (body: { email: string; displayName: string; username: string; headscaleUserId?: number }) =>
    send<SetupLink>('POST', '/api/accounts', body),
  newSetupLink: (id: number) => send<SetupLink>('POST', `/api/accounts/${id}/setup-link`),
  mailSetupLink: (id: number, token: string) => send<void>('POST', `/api/accounts/${id}/setup-link/email`, { token }),
  setUsername: (id: number, username: string) => send<Account>('PUT', `/api/accounts/${id}/username`, { username }),
  setProfile: (id: number, profile: { email: string; displayName: string }) => send<Account>('PUT', `/api/accounts/${id}/profile`, profile),
  deleteAccount: (id: number) => send<void>('DELETE', `/api/accounts/${id}`),
  convertAccount: (id: number) => send<SetupLink>('POST', `/api/accounts/${id}/convert`),
  oidcProvider: () => request<OidcProvider>('/api/oidc-provider'),
  linkAccount: (id: number, headscaleUserId: number | null) =>
    send<Account>('PUT', `/api/accounts/${id}/headscale-user`, { headscaleUserId }),
  setAccountRole: (id: number, role: Role) =>
    send<Account>('PUT', `/api/accounts/${id}/role`, { role }),
  setAccountAdmission: (id: number, admission: 'active' | 'rejected') =>
    send<Account>('PUT', `/api/accounts/${id}/admission`, { admission }),

  policy: () => request<Policy>('/api/policy'),
  previewPolicy: (body: { sha256: string; ops?: PatchOp[]; hujson?: string }) =>
    send<PolicyPreview>('POST', '/api/policy/preview', body),
  savePolicy: (body: { sha256: string; ops?: PatchOp[]; hujson?: string; note?: string }) =>
    send<Policy>('PUT', '/api/policy', body),
  policyRevisions: () => request<{ revisions: PolicyRevision[] }>('/api/policy/revisions'),
  runPolicyTests: (draft?: PolicyDraft) =>
    send<TestRun>('POST', '/api/policy/tests', draft ?? {}),
  simulate: (body: SimulationRequest) =>
    send<Simulation>('POST', '/api/policy/simulate', body),

  preAuthKeys: () => request<{ keys: PreAuthKey[] }>('/api/preauth-keys'),
  revokeActivePreAuthKeys: () => send<{ expired: string[]; failed: string[] }>('POST', '/api/preauth-keys/revoke-active'),
  expirePreAuthKey: (id: string) => send<void>('POST', '/api/preauth-keys/expire', { id }),
  deletePreAuthKey: (id: string) => send<void>('DELETE', `/api/preauth-keys/${encodeURIComponent(id)}`),

  apiKeys: () => request<{ keys: ApiKey[] }>('/api/headscale-keys'),
  createApiKey: (expiresIn?: string) =>
    send<{ key: string; warning: string }>('POST', '/api/headscale-keys', { expiresIn }),
  expireApiKey: (prefix: string) =>
    send<void>('POST', `/api/headscale-keys/${encodeURIComponent(prefix)}/expire`),
  deleteApiKey: (prefix: string) => send<void>('DELETE', `/api/headscale-keys/${encodeURIComponent(prefix)}`),
  keyReminder: () => request<{ enabled: boolean; recipients: number }>('/api/key-reminders'),
  notifications: (q: NotificationQuery = {}) => {
    const params = new URLSearchParams()
    if (q.unread) params.set('unread', 'true')
    if (q.severity) params.set('severity', q.severity)
    if (q.before) params.set('before', String(q.before))
    if (q.limit) params.set('limit', String(q.limit))
    const qs = params.toString()

    return request<{ notifications: AppNotification[]; next?: number }>(`/api/notifications${qs ? `?${qs}` : ''}`)
  },
  unreadNotifications: () => request<{ unread: number; critical: number }>('/api/notifications/unread'),
  readNotification: (id: number) => send<{ unread: number; critical: number }>('POST', `/api/notifications/${id}/read`),
  readAllNotifications: () => send<{ unread: number; critical: number }>('POST', '/api/notifications/read-all'),
  notifyPrefs: () => request<NotifyPrefsView>('/api/me/notifications'),
  setNotifyPrefs: (prefs: NotifyPrefs) => send<Me>('PUT', '/api/me/notifications', prefs),
  testKeyReminder: () => send<{ recipients: number }>('POST', '/api/key-reminders/test'),

  approveRegistration: (authId: string, user?: string) =>
    send<{ approved: boolean; device?: Device }>('POST', '/api/registrations/approve', {
      authId,
      user,
    }),
  rejectRegistration: (authId: string) =>
    send<{ approved: boolean }>('POST', '/api/registrations/reject', { authId }),
  registrationInfo: () => request<{ headscalePublicUrl: string }>('/api/registrations/info'),
  sshKeys: (userId: number) => request<{ keys: SshKey[] }>(`/api/users/${userId}/ssh-keys`),
  addSshKey: (userId: number, publicKey: string, label: string) =>
    send<SshKey>('POST', `/api/users/${userId}/ssh-keys`, { publicKey, label }),
  deleteSshKey: (id: number) => send<void>('DELETE', `/api/ssh-keys/${id}`),
  sshAccess: () => request<SshAccess>('/api/ssh/access'),
  /** Asks idle agents to look at their hosts again; the server allows one a minute. */
  requestSshScan: () => send<void>('POST', '/api/ssh/scan'),
  setSshRow: (host: string, unixUser: string, userIds: number[]) =>
    send<void>('PUT', `/api/ssh/access/${encodeURIComponent(host)}/${encodeURIComponent(unixUser)}`, { userIds }),
  approveSshTarget: (host: string, agentId: number, targetRef: string) =>
    send<void>('POST', `/api/ssh/targets/${encodeURIComponent(host)}`, { agentId, targetRef }),
  unbindSshTarget: (host: string) => send<void>('DELETE', `/api/ssh/targets/${encodeURIComponent(host)}`),
  removeSshOrphan: (host: string) => send<void>('DELETE', `/api/ssh/access/${encodeURIComponent(host)}`),
  audit: (q: { category?: AuditCategory; actor?: string; search?: string; before?: number }) => {
    const p = new URLSearchParams()
    if (q.category) p.set('category', q.category)
    if (q.actor) p.set('actor', q.actor)
    if (q.search) p.set('q', q.search)
    if (q.before) p.set('before', String(q.before))
    const qs = p.toString()

    return request<{ entries: AuditEntry[]; next: number }>(`/api/audit${qs ? `?${qs}` : ''}`)
  },
  /** Changes, sign-ins and failed sign-ins per local day, for the dashboard chart. */
  auditDaily: (days: number) =>
    request<{ days: AuditDay[] }>(`/api/audit/daily?days=${days}&offset=${-new Date().getTimezoneOffset()}`),
  sshAgents: () => request<{ agents: SshAgent[] }>('/api/ssh/agents'),
  createSshAgent: (name: string) => send<{ agent: SshAgent; token: string }>('POST', '/api/ssh/agents', { name }),
  rotateSshAgent: (id: number) => send<{ token: string }>('POST', `/api/ssh/agents/${id}/rotate`),
  updateSshAgent: (id: number) => send<void>('POST', `/api/ssh/agents/${id}/update`),
  revokeSshAgent: (id: number, force = false) =>
    send<{ cleanup: string[] }>('DELETE', `/api/ssh/agents/${id}${force ? '?force=true' : ''}`),
}
