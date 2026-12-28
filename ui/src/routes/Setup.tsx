import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../lib/api'
import { useRouter } from '../lib/routerContext'
import { useTheme } from '../lib/theme'
import { MIN_PASSWORD, setupProblem, setupToken } from '../lib/setup'
import { BrandMark } from '../components/BrandMark'
import { ErrorNote } from '../components/ui'

const GONE = 'This link has expired or was already used. Ask for a new one.'

/**
 * Where a setup link lands: the person an administrator added chooses their
 * own password here, once, and is signed in.
 */
export function Setup() {
  const { hash, navigate } = useRouter()
  const qc = useQueryClient()
  // This page renders outside the app shell, which is what normally applies
  // the theme a browser has stored.
  useTheme()
  const token = setupToken(hash)

  const info = useQuery({
    queryKey: ['setup', token],
    queryFn: () => api.setupInfo(token),
    enabled: token !== '',
    // A link that is refused stays refused; asking again only counts as
    // another wrong attempt from this address.
    retry: false,
    refetchOnWindowFocus: false,
  })

  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const problem = setupProblem(password, confirm)
  const ready = password.length >= MIN_PASSWORD && confirm === password

  const save = useMutation({
    mutationFn: () => api.completeSetup(token, password),
    onSuccess: () => {
      // Leave the link behind: it is spent, and the address still holds it.
      navigate('/', { replace: true })
      void qc.resetQueries()
    },
  })

  return (
    <main className="grid min-h-dvh place-items-center bg-surface-0 p-6">
      <section className="w-full max-w-md space-y-5 rounded-2xl border border-border bg-surface-1 p-6 shadow-raised sm:p-8">
        <div className="flex items-center gap-2.5">
          <BrandMark className="size-9 shrink-0" />
          <div>
            <p className="text-display font-semibold leading-none">Headboard</p>
            <p className="mt-1 text-sm text-muted-foreground">A control plane for Headscale.</p>
          </div>
        </div>

        {token === '' || info.isError ? (
          <div className="space-y-2">
            <h1 className="text-lg font-semibold">This link cannot be used</h1>
            <p role="alert" className="text-sm text-muted-foreground">
              {info.error instanceof Error && info.error.message ? info.error.message : GONE}
            </p>
          </div>
        ) : info.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            Checking the link…
          </p>
        ) : (
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault()
              if (ready && !save.isPending) save.mutate()
            }}
          >
            <div>
              <h1 className="text-lg font-semibold">Set your password</h1>
              <p className="mt-1 text-sm text-muted-foreground">
                For <span className="font-medium text-foreground">{info.data.email}</span>. You sign in with this address and the password you choose here.
              </p>
            </div>

            {/* Lets a password manager file the new password under the right account. */}
            <input type="email" name="username" autoComplete="username" value={info.data.email} readOnly hidden />

            <label className="block space-y-1">
              <span className="text-xs font-medium text-muted-foreground">New password</span>
              <input
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                aria-describedby="setup-hint"
                className="h-11 w-full rounded-lg border border-border bg-surface-0 px-3 text-sm"
              />
            </label>

            <label className="block space-y-1">
              <span className="text-xs font-medium text-muted-foreground">Repeat the password</span>
              <input
                type="password"
                autoComplete="new-password"
                value={confirm}
                onChange={(e) => setConfirm(e.target.value)}
                aria-describedby="setup-hint"
                className="h-11 w-full rounded-lg border border-border bg-surface-0 px-3 text-sm"
              />
            </label>

            <p id="setup-hint" aria-live="polite" className={problem ? 'text-xs text-danger' : 'text-xs text-muted-foreground'}>
              {problem ?? `At least ${MIN_PASSWORD} characters.`}
            </p>

            {save.error && <ErrorNote error={save.error} />}

            <button
              type="submit"
              disabled={!ready || save.isPending}
              className="btn h-11 min-h-0 w-full rounded-lg border-0 bg-accent-700 px-3 text-sm font-semibold text-white shadow-none hover:bg-accent-600 disabled:opacity-50 dark:bg-accent-500 dark:text-slate-950 dark:hover:bg-accent-400"
            >
              {save.isPending ? 'Saving…' : 'Set password and sign in'}
            </button>
          </form>
        )}
      </section>
    </main>
  )
}
