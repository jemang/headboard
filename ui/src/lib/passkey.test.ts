import { describe, expect, it } from 'vitest'
import {
  PASSKEY_FAILED,
  PasskeyError,
  createPasskey,
  creationOptions,
  credentialJSON,
  fromBase64url,
  isCancelled,
  passkeyLogin,
  passkeySupported,
  canRemovePasskeys,
  requestOptions,
  signInWithPasskey,
  stepUpFor,
  toBase64url,
  type PasskeyEnv,
} from './passkey'
import { ApiError } from './api'

const bytes = (...b: number[]) => new Uint8Array(b).buffer

describe('base64url', () => {
  it('round-trips bytes without padding or + and /', () => {
    const raw = bytes(0xfb, 0xff, 0xbf, 0x00, 0x01)
    const text = toBase64url(raw)
    expect(text).toBe('-_-_AAE')
    expect(new Uint8Array(fromBase64url(text))).toEqual(new Uint8Array(raw))
  })

  it('decodes every padding length', () => {
    for (const n of [0, 1, 2, 3, 4, 5]) {
      const raw = new Uint8Array(n).map((_, i) => i * 37)
      expect(new Uint8Array(fromBase64url(toBase64url(raw)))).toEqual(raw)
    }
  })
})

describe('options from the server', () => {
  const create = {
    challenge: toBase64url(bytes(1, 2, 3)),
    rp: { id: 'headboard.example.com', name: 'Headboard' },
    user: { id: toBase64url(bytes(9, 9)), name: 'alice@example.com', displayName: 'Alice' },
    excludeCredentials: [{ id: toBase64url(bytes(7)), type: 'public-key', transports: ['internal'] }],
  }

  it('turns base64url fields into bytes when the browser has no JSON parser', () => {
    const o = creationOptions(create, {})
    expect(new Uint8Array(o.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]))
    expect(new Uint8Array(o.user.id as ArrayBuffer)).toEqual(new Uint8Array([9, 9]))
    expect(new Uint8Array(o.excludeCredentials?.[0].id as ArrayBuffer)).toEqual(new Uint8Array([7]))
    expect(o.rp.id).toBe('headboard.example.com')

    const r = requestOptions({ challenge: toBase64url(bytes(4)), rpId: 'headboard.example.com', userVerification: 'required' }, {})
    expect(new Uint8Array(r.challenge as ArrayBuffer)).toEqual(new Uint8Array([4]))
    expect(r.allowCredentials).toBeUndefined()
  })

  it('uses the browser parser when there is one', () => {
    const marker = { challenge: new ArrayBuffer(0) } as unknown as PublicKeyCredentialRequestOptions
    expect(requestOptions({ challenge: 'AA' }, { parseRequestOptionsFromJSON: () => marker })).toBe(marker)
  })
})

describe('credentialJSON', () => {
  it('encodes an assertion by hand', () => {
    const json = credentialJSON({
      id: 'abc',
      rawId: bytes(1),
      type: 'public-key',
      authenticatorAttachment: 'platform',
      response: { clientDataJSON: bytes(2), authenticatorData: bytes(3), signature: bytes(4), userHandle: bytes(5) },
    }) as { response: Record<string, string>; rawId: string; clientExtensionResults: unknown }
    expect(json.rawId).toBe('AQ')
    expect(json.response).toEqual({ clientDataJSON: 'Ag', authenticatorData: 'Aw', signature: 'BA', userHandle: 'BQ' })
    expect(json.clientExtensionResults).toEqual({})
  })

  it('prefers the browser’s own toJSON', () => {
    const own = { from: 'browser' }
    expect(credentialJSON({ id: 'x', rawId: bytes(), type: 'public-key', response: { clientDataJSON: bytes() }, toJSON: () => own })).toBe(own)
  })
})

describe('isCancelled', () => {
  it('treats a closed prompt and an abort as no error', () => {
    expect(isCancelled(new DOMException('closed', 'NotAllowedError'))).toBe(true)
    expect(isCancelled(new DOMException('aborted', 'AbortError'))).toBe(true)
    expect(isCancelled(new DOMException('bad', 'SecurityError'))).toBe(false)
    expect(isCancelled(new Error('x'))).toBe(false)
  })
})

// A fake browser: navigator.credentials and fetch, recording what was asked.
function fakeEnv(opts: { finishStatus?: number; beginStatus?: number; getResult?: () => Promise<unknown>; conditional?: boolean } = {}) {
  const calls: { path: string; body?: string }[] = []
  const gets: CredentialRequestOptions[] = []
  const env: PasskeyEnv = {
    parsers: {},
    conditionalAvailable: async () => opts.conditional ?? true,
    credentials: {
      get: async (o?: CredentialRequestOptions) => {
        gets.push(o ?? {})
        if (opts.getResult) return (await opts.getResult()) as Credential
        return { id: 'cred', rawId: bytes(1), type: 'public-key', response: { clientDataJSON: bytes(2), authenticatorData: bytes(3), signature: bytes(4), userHandle: bytes(5) } } as unknown as Credential
      },
      create: async () => ({ id: 'new', rawId: bytes(8), type: 'public-key', response: { clientDataJSON: bytes(2), attestationObject: bytes(6), getTransports: () => ['internal'] } }) as unknown as Credential,
    },
    fetch: (async (path: string, init?: RequestInit) => {
      calls.push({ path, body: init?.body as string | undefined })
      if (path.endsWith('/begin')) {
        const status = opts.beginStatus ?? 200
        return new Response(status === 200 ? JSON.stringify({ publicKey: { challenge: 'AQID', rpId: 'headboard.example.com' } }) : JSON.stringify({ detail: 'Too many attempts: try again in 40s.' }), { status })
      }
      const status = opts.finishStatus ?? 204
      return new Response(status === 204 ? null : JSON.stringify({ detail: 'Passkey sign-in failed. Try again or use your password.' }), { status })
    }) as typeof fetch,
  }

  return { env, calls, gets }
}

describe('signInWithPasskey', () => {
  it('begins, asks the authenticator, and posts the assertion', async () => {
    const { env, calls, gets } = fakeEnv()
    await signInWithPasskey(env)
    expect(calls.map((c) => c.path)).toEqual(['/auth/passkey/login/begin', '/auth/passkey/login/finish'])
    expect(JSON.parse(calls[1].body ?? '{}').response.userHandle).toBe('BQ')
    expect(gets[0].mediation).toBeUndefined()
  })

  it('asks for conditional mediation for the autofill request', async () => {
    const { env, gets } = fakeEnv()
    await signInWithPasskey(env, { conditional: true })
    expect(gets[0].mediation).toBe('conditional')
  })

  it('shows only the generic message when the server refuses', async () => {
    const { env } = fakeEnv({ finishStatus: 401 })
    await expect(signInWithPasskey(env)).rejects.toEqual(new PasskeyError(PASSKEY_FAILED, 401))
  })

  it('passes on when to try again after too many attempts', async () => {
    const { env } = fakeEnv({ beginStatus: 429 })
    await expect(signInWithPasskey(env)).rejects.toThrow('Too many attempts: try again in 40s.')
  })

  it('lets a cancelled prompt through as a cancellation, not a failure', async () => {
    const { env, calls } = fakeEnv({ getResult: () => Promise.reject(new DOMException('closed', 'NotAllowedError')) })
    const err = await signInWithPasskey(env).catch((e: unknown) => e)
    expect(isCancelled(err)).toBe(true)
    expect(calls.map((c) => c.path)).toEqual(['/auth/passkey/login/begin'])
  })
})

describe('passkeyLogin', () => {
  it('aborts the waiting autofill request when the password form is submitted', async () => {
    let seen: AbortSignal | undefined
    const { env } = fakeEnv({
      getResult: () =>
        new Promise((_, reject) => {
          // a conditional request waits until a passkey is picked or it is aborted
          const timer = setInterval(() => {
            if (seen?.aborted) {
              clearInterval(timer)
              reject(seen.reason)
            }
          }, 1)
        }),
    })
    const realGet = env.credentials!.get
    env.credentials!.get = (o?: CredentialRequestOptions) => {
      seen = o?.signal ?? undefined
      return realGet(o)
    }

    const login = passkeyLogin(env)
    const waiting = login.startConditional().catch((e: unknown) => e)
    await new Promise((r) => setTimeout(r, 5))
    expect(login.pending).not.toBeNull()

    login.abort() // the password submit
    expect(isCancelled(await waiting)).toBe(true)
    expect(login.pending).toBeNull()
  })

  it('the button aborts the autofill request before starting its own', async () => {
    const signals: (AbortSignal | undefined)[] = []
    const { env } = fakeEnv()
    const realGet = env.credentials!.get
    env.credentials!.get = (o?: CredentialRequestOptions) => {
      signals.push(o?.signal ?? undefined)
      return realGet(o)
    }
    const login = passkeyLogin(env)
    const conditional = login.startConditional()
    await login.signIn()
    await conditional
    expect(signals).toHaveLength(2)
    expect(signals[0]?.aborted).toBe(true)
    expect(signals[1]?.aborted).toBe(false)
  })

  it('does not start an autofill request where the browser cannot do one', async () => {
    const { env, calls } = fakeEnv({ conditional: false })
    expect(await passkeyLogin(env).startConditional()).toBe(false)
    expect(calls).toHaveLength(0)
  })
})

describe('createPasskey', () => {
  it('passes the begin options to create() and posts the credential', async () => {
    const { env } = fakeEnv()
    let posted: unknown
    await createPasskey(
      env,
      async () => ({ publicKey: { challenge: 'AQID', rp: { id: 'headboard.example.com', name: 'Headboard' }, user: { id: 'CQk', name: 'a', displayName: 'a' } } }),
      async (c) => (posted = c),
    )
    expect((posted as { response: { attestationObject: string; transports: string[] } }).response).toMatchObject({ attestationObject: 'Bg', transports: ['internal'] })
  })

  it('shows the server’s plain wait message and opens no prompt when adding is paused', async () => {
    const { env } = fakeEnv()
    let prompts = 0
    env.credentials!.create = async () => {
      prompts++
      return null
    }
    const wait = 'You tried to add a passkey several times. Wait 27 seconds and try again.'
    const err = await createPasskey(
      env,
      async () => {
        throw new ApiError(429, wait)
      },
      async () => null,
    ).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).message).toBe(wait)
    expect(isCancelled(err)).toBe(false)
    expect(prompts).toBe(0)
  })

  it('refuses where the browser has no passkeys', async () => {
    await expect(createPasskey({ fetch }, async () => ({ publicKey: {} }), async () => null)).rejects.toThrow('cannot create passkeys')
    expect(passkeySupported({ fetch })).toBe(false)
  })
})

describe('stepUpFor', () => {
  it('mirrors the server: PIN roles, local members, identity-provider members', () => {
    expect(stepUpFor({ capabilities: ['view:self', 'manage:devices'], local: true, reauthFresh: false })).toBe('pin')
    expect(stepUpFor({ capabilities: ['view:self'], local: true, reauthFresh: false })).toBe('password')
    expect(stepUpFor({ capabilities: ['view:self', 'view:all', 'view:audit'], local: false, reauthFresh: false })).toBe('reauth')
    expect(stepUpFor({ capabilities: ['view:self'], local: false, reauthFresh: true })).toBe('ready')
  })
})

describe('canRemovePasskeys', () => {
  const owner = { capabilities: ['view:self', 'manage:users', 'manage:owners'] }
  const admin = { capabilities: ['view:self', 'manage:users'] }
  it('needs passkeys on and user management; an owner only by an owner', () => {
    expect(canRemovePasskeys({ role: 'member' }, admin, true)).toBe(true)
    expect(canRemovePasskeys({ role: 'member' }, admin, false)).toBe(false)
    expect(canRemovePasskeys({ role: 'owner' }, admin, true)).toBe(false)
    expect(canRemovePasskeys({ role: 'owner' }, owner, true)).toBe(true)
    expect(canRemovePasskeys({ role: 'member' }, { capabilities: ['view:self', 'manage:devices'] }, true)).toBe(false)
  })
})
