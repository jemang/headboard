/**
 * Passkeys (WebAuthn) in the browser.
 *
 * The server sends the options as JSON with base64url byte fields and expects
 * the credential back the same way. Browsers that have
 * PublicKeyCredential.parse*OptionsFromJSON and credential.toJSON() do the
 * conversion themselves; the manual path below is for the ones that do not.
 *
 * Everything that touches the browser is passed in, so the flows run in tests
 * with a fake navigator.credentials and fetch.
 */

import { withBase } from './basePath'
import type { Account, AuthStatus, Me } from './api'

/** What a failed passkey sign-in shows. The reason is in the audit log. */
export const PASSKEY_FAILED = 'Passkey sign-in failed. Try again or use your password.'

// ------------------------------------------------------------- encoding ---

export function toBase64url(buf: ArrayBuffer | Uint8Array): string {
  const bytes = buf instanceof Uint8Array ? buf : new Uint8Array(buf)
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)

  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function fromBase64url(s: string): ArrayBuffer {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4)
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)

  return out.buffer
}

type Json = Record<string, unknown>
type Descriptor = { id: string; type: string; transports?: string[] }

interface JsonParsers {
  parseCreationOptionsFromJSON?: (o: Json) => PublicKeyCredentialCreationOptions
  parseRequestOptionsFromJSON?: (o: Json) => PublicKeyCredentialRequestOptions
}

function parsers(): JsonParsers {
  return (typeof PublicKeyCredential === 'undefined' ? {} : PublicKeyCredential) as JsonParsers
}

function descriptors(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
  if (!Array.isArray(list)) return undefined

  return (list as Descriptor[]).map((d) => ({ ...d, id: fromBase64url(d.id) }) as PublicKeyCredentialDescriptor)
}

/** The "publicKey" member of register/begin, as create() options. */
export function creationOptions(publicKey: Json, p: JsonParsers = parsers()): PublicKeyCredentialCreationOptions {
  if (p.parseCreationOptionsFromJSON) return p.parseCreationOptionsFromJSON(publicKey)
  const user = publicKey.user as Json

  return {
    ...publicKey,
    challenge: fromBase64url(publicKey.challenge as string),
    user: { ...user, id: fromBase64url(user.id as string) },
    excludeCredentials: descriptors(publicKey.excludeCredentials),
  } as unknown as PublicKeyCredentialCreationOptions
}

/** The "publicKey" member of login/begin, as get() options. */
export function requestOptions(publicKey: Json, p: JsonParsers = parsers()): PublicKeyCredentialRequestOptions {
  if (p.parseRequestOptionsFromJSON) return p.parseRequestOptionsFromJSON(publicKey)

  return {
    ...publicKey,
    challenge: fromBase64url(publicKey.challenge as string),
    allowCredentials: descriptors(publicKey.allowCredentials),
  } as unknown as PublicKeyCredentialRequestOptions
}

interface CredentialLike {
  id: string
  rawId: ArrayBuffer
  type: string
  authenticatorAttachment?: string | null
  response: {
    clientDataJSON: ArrayBuffer
    attestationObject?: ArrayBuffer
    authenticatorData?: ArrayBuffer
    signature?: ArrayBuffer
    userHandle?: ArrayBuffer | null
    getTransports?: () => string[]
  }
  getClientExtensionResults?: () => unknown
  toJSON?: () => unknown
}

/** The credential as the JSON the server parses. */
export function credentialJSON(cred: CredentialLike): unknown {
  if (typeof cred.toJSON === 'function') return cred.toJSON()
  const r = cred.response
  const response: Json = { clientDataJSON: toBase64url(r.clientDataJSON) }
  if (r.attestationObject) {
    response.attestationObject = toBase64url(r.attestationObject)
    response.transports = r.getTransports?.() ?? []
  }
  if (r.authenticatorData) response.authenticatorData = toBase64url(r.authenticatorData)
  if (r.signature) response.signature = toBase64url(r.signature)
  if (r.userHandle) response.userHandle = toBase64url(r.userHandle)

  return {
    id: cred.id,
    rawId: toBase64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults?.() ?? {},
    response,
  }
}

// ------------------------------------------------------------- browser ---

export interface PasskeyEnv {
  credentials?: Pick<CredentialsContainer, 'get' | 'create'>
  fetch: typeof fetch
  /** PublicKeyCredential.isConditionalMediationAvailable, when the browser has it. */
  conditionalAvailable?: () => Promise<boolean>
  parsers?: JsonParsers
}

export function browserEnv(): PasskeyEnv {
  const pkc = typeof PublicKeyCredential === 'undefined' ? undefined : PublicKeyCredential

  return {
    credentials: typeof navigator !== 'undefined' && pkc ? navigator.credentials : undefined,
    fetch: (...args) => fetch(...args),
    conditionalAvailable: pkc?.isConditionalMediationAvailable ? () => pkc.isConditionalMediationAvailable() : undefined,
  }
}

/** Whether this browser can use passkeys at all. */
export function passkeySupported(env: PasskeyEnv = browserEnv()): boolean {
  return env.credentials !== undefined
}

/**
 * The person closed the passkey prompt, or the request was aborted on
 * purpose (they started the password form). Neither is an error to show.
 */
export function isCancelled(err: unknown): boolean {
  return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError')
}

/** A passkey sign-in that the server or the browser refused. */
export class PasskeyError extends Error {
  readonly status?: number
  constructor(message: string, status?: number) {
    super(message)
    this.name = 'PasskeyError'
    this.status = status
  }
}

async function post(env: PasskeyEnv, path: string, body?: unknown): Promise<Response> {
  return env.fetch(withBase(path), {
    method: 'POST',
    credentials: 'same-origin',
    headers: body === undefined ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

async function refusal(res: Response): Promise<PasskeyError> {
  // Too many attempts says when to try again; every other refusal is generic.
  if (res.status === 429) {
    const body = (await res.json().catch(() => ({}))) as { detail?: string }

    return new PasskeyError(body.detail ?? PASSKEY_FAILED, 429)
  }

  return new PasskeyError(PASSKEY_FAILED, res.status)
}

/**
 * Signs in with a passkey: the button (mediation unset) or the autofill
 * suggestion on the email field (mediation "conditional"). Resolves when the
 * server has started the session; rejects with a cancelled DOMException or a
 * PasskeyError.
 */
export async function signInWithPasskey(env: PasskeyEnv, opts: { signal?: AbortSignal; conditional?: boolean } = {}): Promise<void> {
  if (!env.credentials) throw new PasskeyError(PASSKEY_FAILED)

  const begin = await post(env, '/auth/passkey/login/begin')
  if (!begin.ok) throw await refusal(begin)
  const options = (await begin.json()) as { publicKey: Json }

  const cred = (await env.credentials.get({
    publicKey: requestOptions(options.publicKey, env.parsers),
    signal: opts.signal,
    ...(opts.conditional ? { mediation: 'conditional' as CredentialMediationRequirement } : {}),
  })) as CredentialLike | null
  if (!cred) throw new PasskeyError(PASSKEY_FAILED)

  const finish = await post(env, '/auth/passkey/login/finish', credentialJSON(cred))
  if (!finish.ok) throw await refusal(finish)
}

/**
 * One sign-in screen's passkey requests. The autofill request waits in the
 * background from the moment the screen opens; the button or a password
 * submit aborts it first, because a browser allows one request at a time.
 */
export function passkeyLogin(env: PasskeyEnv) {
  let pending: AbortController | null = null

  const abort = () => {
    pending?.abort(new DOMException('Another sign-in started', 'AbortError'))
    pending = null
  }

  return {
    /** Starts the autofill request if the browser supports it; resolves true once signed in. */
    async startConditional(): Promise<boolean> {
      if (!env.credentials || !env.conditionalAvailable || !(await env.conditionalAvailable())) return false
      abort()
      const controller = new AbortController()
      pending = controller
      await signInWithPasskey(env, { signal: controller.signal, conditional: true })

      return true
    },
    /** The "Sign in with passkey" button. */
    async signIn(): Promise<void> {
      abort()
      const controller = new AbortController()
      pending = controller
      await signInWithPasskey(env, { signal: controller.signal })
    },
    /** Called when the password form is submitted, and on unmount. */
    abort,
    get pending() {
      return pending
    },
  }
}

/**
 * Creates a passkey for the signed-in account. begin and finish are the API
 * calls; begin carries the step-up (the PIN prompt opens by itself for roles
 * with a PIN).
 */
export async function createPasskey(
  env: PasskeyEnv,
  begin: () => Promise<{ publicKey: Json }>,
  finish: (credential: unknown) => Promise<unknown>,
): Promise<unknown> {
  if (!env.credentials) throw new PasskeyError('This browser cannot create passkeys.')
  const options = await begin()
  const cred = (await env.credentials.create({ publicKey: creationOptions(options.publicKey, env.parsers) })) as CredentialLike | null
  if (!cred) throw new PasskeyError('No passkey was created.')

  return finish(credentialJSON(cred))
}

// ------------------------------------------------------------- step-up ---

/**
 * What adding or removing a passkey asks for, mirroring the server's
 * requireStepUp: the sudo PIN for any role that can change things, the
 * password for a local member, a fresh identity-provider sign-in otherwise.
 */
export type StepUp = 'pin' | 'password' | 'reauth' | 'ready'

export function stepUpFor(me: Pick<Me, 'capabilities' | 'local' | 'reauthFresh'>): StepUp {
  if (me.capabilities.some((c) => c.startsWith('manage:'))) return 'pin'
  if (me.local) return 'password'

  return me.reauthFresh ? 'ready' : 'reauth'
}

/** Where an identity-provider member confirms who they are, then comes back to Security. */
export const reauthHref = () => withBase(`/auth/oidc?reauth=1&return_to=${encodeURIComponent('/account?tab=security')}`)

/** The sign-in screen offers passkeys only when the server has them on and this browser can use them. */
export function showsPasskey(status: Pick<AuthStatus, 'passkeysEnabled'> | undefined, supported: boolean): boolean {
  return (status?.passkeysEnabled ?? false) && supported
}

/**
 * Whether the People page offers "Remove passkeys" for an account: passkeys
 * on, the caller manages people, and only an owner may act on an owner. The
 * server checks the same and asks for sudo.
 */
export function canRemovePasskeys(account: Pick<Account, 'role'>, me: Pick<Me, 'capabilities'>, passkeysEnabled: boolean): boolean {
  if (!passkeysEnabled || !me.capabilities.includes('manage:users')) return false

  return account.role !== 'owner' || me.capabilities.includes('manage:owners')
}
