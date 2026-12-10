import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Fingerprint, Pencil, Plus, Trash2, X } from 'lucide-react'
import { api, ApiError, type Me, type Passkey } from '../lib/api'
import { browserEnv, createPasskey, isCancelled, passkeySupported, reauthHref, stepUpFor, type PasskeyEnv } from '../lib/passkey'
import { Badge, Button, Confirm, Empty, ErrorNote, IconButton, Input, Section } from './ui'
import { useToast } from './toastContext'
import { ReauthMismatchNote } from './ReauthMismatchNote'
import { Loading, SkeletonRows } from './Skeleton'

function when(iso?: string): string | null {
  if (!iso) return null
  const d = new Date(iso)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return null

  return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/**
 * Your passkeys, on Account → Security. Adding or removing one asks for the
 * same proof the server does (lib/passkey.ts stepUpFor): roles with a PIN get
 * the PIN prompt by themselves, a local member types the password, an
 * identity-provider member signs in there again first. Renaming asks nothing.
 */
export function PasskeysSection({ me, enabled, env = browserEnv() }: { me: Me; enabled: boolean; env?: PasskeyEnv }) {
  const qc = useQueryClient()
  const toast = useToast()
  const supported = passkeySupported(env)
  const keys = useQuery({ queryKey: ['passkeys'], queryFn: api.passkeys, enabled })
  const [password, setPassword] = useState('')
  const [editing, setEditing] = useState<{ id: number; name: string } | null>(null)
  const [removing, setRemoving] = useState<Passkey | null>(null)
  const [needReauth, setNeedReauth] = useState(false)

  const stepUp = needReauth ? 'reauth' : stepUpFor(me)
  const refresh = () => void qc.invalidateQueries({ queryKey: ['passkeys'] })
  const noteReauth = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'reauth_required') setNeedReauth(true)
  }

  const add = useMutation({
    mutationFn: () =>
      createPasskey(
        env,
        () => api.beginPasskeyRegistration(stepUp === 'password' ? password : undefined),
        (credential) => api.finishPasskeyRegistration(credential),
      ),
    onSuccess: () => {
      setPassword('')
      refresh()
      toast.ok('Passkey added')
    },
    onError: noteReauth,
  })

  const rename = useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) => api.renamePasskey(id, name),
    onSuccess: () => {
      setEditing(null)
      refresh()
    },
    onError: toast.error,
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.deletePasskey(id, stepUp === 'password' ? password : undefined),
    onSuccess: () => {
      setRemoving(null)
      setPassword('')
      refresh()
      toast.ok('Passkey removed; your other sessions were signed out')
    },
    onError: (err) => {
      setRemoving(null)
      noteReauth(err)
    },
  })

  if (!enabled) return null

  // A closed passkey prompt is the person's choice, not an error to show.
  const addError = add.error && !isCancelled(add.error) ? add.error : null
  const list = keys.data?.passkeys ?? []

  return (
    <Section title="Passkeys" id="passkeys">
      <div className="max-w-2xl space-y-3">
        <p className="text-sm text-muted-foreground">
          Sign in with your fingerprint, face or device PIN instead of {me.local ? 'your password' : 'your identity provider'}.{' '}
          {me.local ? 'Your password' : 'Your identity provider'} still works if you lose a passkey.
        </p>

        {keys.isPending && (
          <Loading label="Loading your passkeys">
            <SkeletonRows rows={1} cols={3} />
          </Loading>
        )}
        {keys.error ? <ErrorNote error={keys.error} /> : null}
        {keys.data && list.length === 0 && <Empty icon={Fingerprint} title="No passkeys yet" hint="Add one on each device you sign in from, or one synced by your password manager." />}

        {list.length > 0 && (
          <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card" data-testid="passkey-list">
            {list.map((k) => (
              <li key={k.id} className="flex items-center gap-3 px-3 py-2.5 text-sm">
                <Fingerprint aria-hidden className="size-5 shrink-0 text-muted-foreground" strokeWidth={1.5} />
                {editing?.id === k.id ? (
                  <form
                    className="flex min-w-0 flex-1 items-center gap-2"
                    onSubmit={(e) => {
                      e.preventDefault()
                      if (editing.name.trim()) rename.mutate({ id: k.id, name: editing.name.trim() })
                    }}
                  >
                    <Input aria-label="Passkey name" value={editing.name} onChange={(name) => setEditing({ id: k.id, name: name.slice(0, 64) })} autoFocus className="min-w-0 flex-1" />
                    <IconButton icon={Check} label="Save name" onClick={() => editing.name.trim() && rename.mutate({ id: k.id, name: editing.name.trim() })} disabled={rename.isPending || !editing.name.trim()} />
                    <IconButton icon={X} variant="ghost" label="Cancel renaming" onClick={() => setEditing(null)} />
                  </form>
                ) : (
                  <>
                    <div className="min-w-0 flex-1">
                      <p className="flex items-center gap-2">
                        <span className="truncate font-medium">{k.name || 'Passkey'}</span>
                        {k.synced && <Badge tone="accent">synced</Badge>}
                      </p>
                      <p className="mt-0.5 text-xs text-muted-foreground">
                        Added {when(k.createdAt) ?? 'recently'} · {when(k.lastUsedAt) ? `last used ${when(k.lastUsedAt)}` : 'not used yet'}
                      </p>
                    </div>
                    <IconButton icon={Pencil} variant="ghost" label={`Rename ${k.name || 'passkey'}`} onClick={() => setEditing({ id: k.id, name: k.name })} />
                    <IconButton icon={Trash2} variant="danger" label={`Remove ${k.name || 'passkey'}`} onClick={() => setRemoving(k)} disabled={stepUp === 'reauth' || (stepUp === 'password' && password === '')} />
                  </>
                )}
              </li>
            ))}
          </ul>
        )}

        {!supported ? (
          <p className="text-sm text-muted-foreground">This browser cannot create passkeys. Try a current Chrome, Edge, Firefox or Safari.</p>
        ) : stepUp === 'reauth' ? (
          <div className="space-y-2 rounded-xl border border-border bg-surface-1 p-3 text-sm">
            <ReauthMismatchNote />
            <p>To add or remove a passkey, confirm who you are at your identity provider first. You come back here afterwards.</p>
            <Button variant="primary" onClick={() => window.location.assign(reauthHref())}>
              Confirm with your identity provider
            </Button>
          </div>
        ) : (
          <form
            className="flex flex-col gap-2 sm:flex-row sm:items-end"
            onSubmit={(e) => {
              e.preventDefault()
              add.mutate()
            }}
          >
            {stepUp === 'password' && (
              <label className="block space-y-1 sm:flex-1">
                <span className="text-xs text-muted-foreground">Your password, to add or remove a passkey</span>
                <input
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => {
                    setPassword(e.target.value)
                    if (add.error) add.reset()
                  }}
                  className="h-10 w-full rounded-lg border border-border bg-surface-1 px-3 text-sm md:h-9"
                />
              </label>
            )}
            <Button type="submit" variant="primary" icon={Plus} disabled={add.isPending || (stepUp === 'password' && password === '')}>
              {add.isPending ? 'Waiting for your device…' : 'Add a passkey'}
            </Button>
          </form>
        )}
        {addError && <ErrorNote error={addError} />}
        {remove.error && !isCancelled(remove.error) && <ErrorNote error={remove.error} />}
      </div>

      <Confirm
        open={removing !== null}
        title="Remove this passkey?"
        body={`“${removing?.name || 'Passkey'}” will no longer sign you in. Your other sessions are signed out; this one stays.`}
        confirmLabel="Remove passkey"
        onConfirm={() => removing && remove.mutate(removing.id)}
        onCancel={() => setRemoving(null)}
        busy={remove.isPending}
      />
    </Section>
  )
}
