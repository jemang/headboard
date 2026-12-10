import { useQuery } from '@tanstack/react-query'
import { api, type TailnetUser } from '../lib/api'
import type { MergePair } from '../lib/duplicateUserNames'
import { mergePlanLines } from '../lib/mergePlan'
import { Confirm, ErrorNote } from './ui'

/** Confirms merging a hand-made Headscale user into the same-name user from
 *  the identity provider. The list comes from the server's plan, read fresh
 *  when the dialog opens, so it shows what the merge will really do. */
export function MergeUserDialog({
  pair,
  users,
  busy,
  needsPin = false,
  onConfirm,
  onCancel,
}: {
  pair: MergePair | null
  users: TailnetUser[]
  busy: boolean
  /** Sudo is off: the PIN prompt comes next, and the dialog says so. */
  needsPin?: boolean
  /** acceptNoRefresh is true when the dialog showed that peer lists cannot be refreshed. */
  onConfirm: (pair: MergePair, acceptNoRefresh: boolean) => void
  onCancel: () => void
}) {
  const plan = useQuery({
    queryKey: ['user-merge-plan', pair?.remove.id, pair?.keep.id],
    queryFn: () => api.userMergePlan(pair!.remove.id, pair!.keep.id),
    enabled: pair !== null,
    staleTime: 0,
    gcTime: 0,
  })

  const name = pair?.keep.name ?? 'this user'
  const blocked = !plan.data || Boolean(plan.data.problem)

  return (
    <Confirm
      open={pair !== null}
      title={`Merge into ${name} (OIDC)?`}
      body={
        plan.isPending ? (
          <p role="status">Checking what the merge would do…</p>
        ) : plan.error ? (
          <ErrorNote error={plan.error} />
        ) : plan.data ? (
          <div className="space-y-3">
            <ul className="list-disc space-y-1 pl-5">
              {mergePlanLines(plan.data, users).map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
            {plan.data.emailNote && (
              <p className="rounded-lg border border-attention/35 bg-attention/5 p-3 text-foreground">
                <span className="font-medium">Same person? </span>
                {plan.data.emailNote}
              </p>
            )}
            {plan.data.peerRefreshNote && !plan.data.problem && (
              <p role="note" className="rounded-lg border border-attention/35 bg-attention/5 p-3 text-foreground">
                <span className="font-medium">Peer lists: </span>
                {plan.data.peerRefreshNote}
              </p>
            )}
            {plan.data.problem ? (
              <p role="alert" className="rounded-lg border border-danger/40 bg-danger/5 p-3 text-foreground">
                <span className="font-medium">Not possible yet. </span>
                {plan.data.problem}
              </p>
            ) : (
              <p>
                Policy rules naming {plan.data.name}@ then point at one user again. This is written to the audit log.
                {needsPin && ' Headboard asks for your sudo PIN next.'}
              </p>
            )}
          </div>
        ) : null
      }
      confirmLabel={plan.data?.peerRefresh === 'file' ? 'Merge without refresh' : 'Merge users'}
      busy={busy || blocked}
      onConfirm={() => pair && !blocked && onConfirm(pair, plan.data?.peerRefresh === 'file')}
      onCancel={onCancel}
    />
  )
}
