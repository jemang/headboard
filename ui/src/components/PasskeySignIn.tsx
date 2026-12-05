import { Fingerprint } from 'lucide-react'

/** "Sign in with passkey", above the identity-provider choice. Renders nothing when passkeys are off. */
export function PasskeySignInButton({ shown, busy, onClick }: { shown: boolean; busy: boolean; onClick: () => void }) {
  if (!shown) return null

  return (
    <button
      type="button"
      onClick={onClick}
      disabled={busy}
      className="flex h-10 w-full items-center justify-center gap-2 rounded-lg border border-border px-3 text-sm font-medium transition-colors hover:border-accent-500/40 hover:bg-surface-2 disabled:opacity-50"
    >
      <Fingerprint aria-hidden className="size-4" strokeWidth={1.75} />
      {busy ? 'Waiting for your passkey…' : 'Sign in with passkey'}
    </button>
  )
}
