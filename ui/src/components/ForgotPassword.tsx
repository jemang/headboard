import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api } from '../lib/api'
import { ErrorNote } from './ui'

/**
 * The one answer after a request. The server says the same for every address,
 * so this does too: it never tells whether an account exists.
 */
export const RESET_SENT = 'If that address has an account with a password, a link is on its way. It works for 30 minutes.'

const LINK = 'inline-flex min-h-11 items-center text-sm font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-0 dark:text-accent-400'

// The desktop sign-in page has its own heading beside the brand panel; a phone
// shows only the brand, so the form names itself there.
const HEADING = <h2 className="text-title font-semibold md:hidden">Reset your password</h2>

/** "Forgot password?" on the sign-in page: ask for a reset link by e-mail. */
export function ForgotPassword({ email: typed, onBack }: { email: string; onBack: () => void }) {
  const [email, setEmail] = useState(typed)
  const send = useMutation({ mutationFn: () => api.forgotPassword(email.trim()) })

  if (send.isSuccess) {
    return (
      <div className="space-y-4">
        {HEADING}
        <p role="status" className="rounded-lg border border-border bg-surface-0 px-3 py-2.5 text-sm">
          {RESET_SENT}
        </p>
        <button type="button" onClick={onBack} className={LINK}>
          Back to sign in
        </button>
      </div>
    )
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (email.trim() !== '' && !send.isPending) send.mutate()
      }}
    >
      {HEADING}
      {send.error && <ErrorNote error={send.error} />}

      <label className="block space-y-1">
        <span className="text-xs font-medium text-muted-foreground">Email</span>
        <input
          type="email"
          autoComplete="username"
          autoFocus
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          className="h-11 w-full rounded-lg border border-border bg-surface-0 px-3 text-sm"
        />
      </label>

      <button
        type="submit"
        disabled={send.isPending || email.trim() === ''}
        className="btn h-11 min-h-0 w-full rounded-lg border-0 bg-accent-700 px-3 text-sm font-semibold text-white shadow-none hover:bg-accent-600 disabled:opacity-50 dark:bg-accent-500 dark:text-slate-950 dark:hover:bg-accent-400"
      >
        {send.isPending ? 'Sending…' : 'Send reset link'}
      </button>

      <button type="button" onClick={onBack} className={LINK}>
        Back to sign in
      </button>
    </form>
  )
}
