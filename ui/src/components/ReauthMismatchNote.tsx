import { reauthMismatched, REAUTH_MISMATCH } from '../lib/reauth'

/**
 * Shown where a re-confirmation started when the identity provider came back
 * as someone else. The server refused it and kept this session as it was.
 */
export function ReauthMismatchNote({ search }: { search?: string }) {
  if (!reauthMismatched(search)) return null

  return (
    <p role="alert" className="rounded-lg border border-danger/40 bg-danger/10 px-3 py-2 text-left text-sm">
      {REAUTH_MISMATCH}
    </p>
  )
}
