import { useEffect, useMemo, useState } from 'react'
import { hostEntryProblem } from '../lib/formHints'
import { Tabs } from '../components/Tabs'
import { MD, useMediaQuery } from '../lib/useMediaQuery'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type Grant, type Me, type PatchOp, type Policy, type PolicyPreview, type SshRule } from '../lib/api'
import { Button, Badge, Confirm, Empty, ErrorNote, FormField, Input, Menu, Modal, Section, Select, IconButton } from '../components/ui'
import { Tip } from '../components/Tip'
import { Cell, Table } from '../components/Table'
import { TokenPicker } from '../components/TokenPicker'
import { validateTokens } from '../lib/tokenValidation'
import { TestsTab } from './AclTests'
import { useToast } from '../components/toastContext'
import { Loading, Skeleton } from '../components/Skeleton'
import { cascadePolicyDeletion, type CascadeResult, grantsWithPendingChanges, newMapEntryPatch, schemaWithPendingChanges } from '../lib/policyDraft'
import { draftSummary, loadDraft, saveDraft, type StoredDraft } from '../lib/policyDraftStore'
import { grantsEmptyState, grantStageOp, jumpTarget, POLICY_TABS, policyStateNotice, policyTabHref, tabFromParam, type PolicyTab } from '../lib/grantEditor'
import { useRouter } from '../lib/routerContext'
import { cn } from '../lib/cn'
import { Link } from '../lib/router'
import { ArrowRight, Boxes, Check, Eye, History, Network, Pencil, Plus, Save, ShieldCheck, Tag, Terminal, Trash2, Undo2, UserRound, Users } from 'lucide-react'
import { retryUnlessDenied } from '../lib/policyQuery'


export function Acl() {
  const qc = useQueryClient()
  const toast = useToast()
  // The tab lives in the URL (?tab=hosts), so it can be linked to and survives a reload.
  const { search, navigate } = useRouter()
  const tab = tabFromParam(search.get('tab'))
  const setTab = (t: PolicyTab) => navigate(policyTabHref(t), { replace: true })
  const wide = useMediaQuery(MD)
  const [pending, setPending] = useState<PatchOp[]>([])
  const [rawDraft, setRawDraft] = useState<string | null>(null)
  const [highlight, setHighlight] = useState<string | null>(null)
  const [note, setNote] = useState('')
  // The diff is reviewed in a dialog. Closing it keeps what is staged, so
  // another change can be added before saving.
  const [reviewing, setReviewing] = useState(false)
  const [discarding, setDiscarding] = useState(false)
  // What was staged on an earlier visit. It waits here until the policy has
  // loaded and its revision can be compared with the one the draft was made on.
  const userId = qc.getQueryData<Me>(['me'])?.user.id
  const [held, setHeld] = useState<StoredDraft | null>(() => loadDraft(userId))
  // The revision the staged changes were made on. It is what gets stored and
  // sent, so a save by someone else in between is noticed and not overwritten.
  const [baseSha, setBaseSha] = useState<string | null>(null)
  const staged = rawDraft !== null || pending.length > 0

  // Only routed for manage:policy; a 403 here would not change on a retry.
  const policy = useQuery({ queryKey: ['policy'], queryFn: api.policy, retry: retryUnlessDenied })
  const sha = policy.data?.sha256

  const preview = useMutation({
    mutationFn: (body: { sha256: string; ops?: PatchOp[]; hujson?: string }) =>
      api.previewPolicy(body),
  })
  const resetPreview = preview.reset

  const restore = (draft: StoredDraft, base: string) => {
    setPending(draft.pending)
    setRawDraft(draft.rawDraft)
    setNote(draft.note)
    setBaseSha(base)
    setHeld(null)
  }

  useEffect(() => {
    if (held && held.sha256 === sha) restore(held, held.sha256)
  }, [held, sha])

  // The policy moved under what is staged: the changes are held until the
  // person has seen that and chosen to put them on the new revision.
  useEffect(() => {
    if (!staged || !sha || baseSha === null || baseSha === sha) return

    setHeld({ sha256: baseSha, pending, rawDraft, note })
    setPending([])
    setRawDraft(null)
    setReviewing(false)
    resetPreview()
  }, [staged, sha, baseSha, pending, rawDraft, note, resetPreview])

  useEffect(() => {
    if (held || !sha) return

    saveDraft(userId, staged && baseSha ? { sha256: baseSha, pending, rawDraft, note } : null)
  }, [held, userId, sha, staged, baseSha, pending, rawDraft, note])

  const save = useMutation({
    mutationFn: (body: { sha256: string; ops?: PatchOp[]; hujson?: string; note?: string }) =>
      api.savePolicy(body),
    onSuccess: (next) => {
      setPending([])
      setRawDraft(null)
      setBaseSha(null)
      setNote('')
      qc.setQueryData(['policy'], next)
      setReviewing(false)
      preview.reset()
      toast.ok('Policy saved')
    },
    onError: toast.error,
  })

  if (policy.isPending) {
    return (
      <Loading label="Loading policy">
        <div className="space-y-4">
          <Skeleton className="h-8 w-56" />
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
        </div>
      </Loading>
    )
  }
  if (policy.error && !policy.data) return <ErrorNote error={policy.error} />

  const p = policy.data

  const change = rawDraft !== null ? { hujson: rawDraft } : pending.length > 0 ? { ops: pending } : null

  const queue = (op: PatchOp) => {
    if (!change) setBaseSha(p.sha256)
    setPending((prev) => [...prev, op])
    preview.reset()
  }

  // The simulator answers with a JSON pointer at the entry responsible. Opening
  // the tab and marking the row is what turns that answer into an edit.
  const jump = (pointer: string) => {
    setHighlight(pointer)

    setTab(jumpTarget(pointer))
  }

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          Access control
          <Tip label="About the policy editor" content="Edited as a form, stored as your HuJSON. Comments and layout outside the fields you change are left alone." />
        </h1>
        <div className="rounded-lg border border-border bg-surface-1 px-3 py-2 text-xs text-muted-foreground">
          <span>Revision</span>
          <code className="ml-1 font-mono">{p.sha256.slice(0, 12)}</code>
        </div>
      </header>

      {p.parseError && (
        <div className="rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm">
          The stored policy does not parse, so the form is unavailable. Fix it in the raw editor.
          <div className="mt-1 font-mono text-xs">{p.parseError}</div>
        </div>
      )}

      <PolicyStateNotice policy={p} onRaw={() => setTab('raw')} />

      {held && held.sha256 !== p.sha256 && (
        <div className="rounded-lg border border-warn/40 bg-warn/10 p-3 text-sm">
          <p>
            You staged {draftSummary(held)} on an earlier revision of the policy. The policy has changed since, so check the diff before you save.
          </p>
          <div className="mt-2 flex flex-wrap gap-2">
            <Button
              icon={History}
              onClick={() => {
                try {
                  schemaWithPendingChanges(p.schema, held.pending)
                } catch {
                  toast.error(new Error('Those changes no longer fit the current policy.'))

                  return
                }
                restore(held, p.sha256)
              }}
            >
              Restore
            </Button>
            <Button variant="ghost" icon={Trash2} onClick={() => setHeld(null)}>Discard</Button>
          </div>
        </div>
      )}

      <Tabs items={POLICY_TABS} value={tab} onChange={setTab} label="Policy sections" idBase="acl" panels="active" />

      <div role="tabpanel" id={`acl-panel-${tab}`} aria-labelledby={`acl-tab-${tab}`} className="space-y-4">

        {tab === 'grants' && <GrantsTab policy={p} pending={pending} queue={queue} highlight={highlight} />}
        {tab === 'groups' && <MapListTab policy={p} pending={pending} section="groups" queue={queue} slot="src" />}
        {tab === 'tags' && <MapListTab policy={p} pending={pending} section="tagOwners" queue={queue} slot="src" />}
        {tab === 'hosts' && <HostsTab policy={p} pending={pending} queue={queue} />}
        {tab === 'ssh' && <SshTab policy={p} pending={pending} queue={queue} />}
        {tab === 'auto' && <AutoApproversTab policy={p} pending={pending} queue={queue} />}
        {tab === 'tests' && (
          <TestsTab policy={p} draft={change} queue={queue} onJump={jump} />
        )}
        {tab === 'raw' && !wide && (
          <p className="text-sm text-muted-foreground">Long HuJSON edits are easier on a desktop.</p>
        )}
        {tab === 'raw' && (
          <RawTab
            text={rawDraft ?? p.hujson}
            onChange={(v) => {
              if (!change) setBaseSha(p.sha256)
              setRawDraft(v)
              setPending([])
              preview.reset()
            }}
            dirty={rawDraft !== null}
            onReset={() => setRawDraft(null)}
            location={tab === 'raw' ? highlight : null}
          />
        )}
      </div>

      {change && (
        // Sits above the phone's bottom bar; on desktop it keeps to the page bottom.
        <div className="sticky bottom-[calc(4.75rem+env(safe-area-inset-bottom))] z-10 flex flex-wrap items-center gap-2 rounded-xl border border-accent-500/35 bg-surface-1/95 p-3 shadow-raised backdrop-blur sm:p-4 lg:bottom-4">
          <span className="mr-auto">
            <span className="block text-sm font-semibold">
              {rawDraft !== null ? 'Raw edit staged' : `${pending.length} change${pending.length === 1 ? '' : 's'} staged`}
            </span>
            <span className="block text-xs text-muted-foreground">Not saved yet. Keep editing, or review and save.</span>
          </span>

          <Button icon={Undo2} onClick={() => setDiscarding(true)}>Discard</Button>
          <Button
            variant="primary"
            icon={Eye}
            onClick={() => {
              preview.mutate({ sha256: baseSha ?? p.sha256, ...change })
              setReviewing(true)
            }}
          >
            Review and save
          </Button>
        </div>
      )}

      <Modal
        open={reviewing && change !== null}
        onClose={() => setReviewing(false)}
        size="lg"
        title="Review changes"
        description="This is exactly what will change in the policy. Closing keeps your staged changes."
        icon={Eye}
        footer={
          <>
            <Button onClick={() => setReviewing(false)}>Keep editing</Button>
            <Button
              variant="primary"
              icon={Save}
              disabled={!preview.data?.valid || preview.data.diff.identical || save.isPending || !change}
              onClick={() => change && save.mutate({ sha256: baseSha ?? p.sha256, note, ...change })}
            >
              {save.isPending ? 'Saving…' : 'Save policy'}
            </Button>
          </>
        }
      >
        {preview.isPending && (
          <Loading label="Checking the policy with Headscale">
            <div className="space-y-2">
              <Skeleton className="h-4 w-1/2" />
              <Skeleton className="h-40 w-full" />
            </div>
          </Loading>
        )}
        {preview.error && <ErrorNote error={preview.error} />}
        {preview.data && (
          <>
            <PreviewPanel preview={preview.data} />
            {preview.data.valid && !preview.data.diff.identical && (
              <FormField label="Why this change" hint="Optional. Saved with the revision.">
                <Input value={note} onChange={setNote} placeholder="e.g. let engineers reach the CI runners" className="w-full" />
              </FormField>
            )}
          </>
        )}
      </Modal>

      <Confirm
        open={discarding}
        title={rawDraft !== null ? 'Discard the raw edit?' : `Discard ${pending.length} staged change${pending.length === 1 ? '' : 's'}?`}
        body="Everything you staged and have not saved is dropped. The policy on Headscale stays as it is."
        confirmLabel="Discard"
        onConfirm={() => {
          setPending([])
          setRawDraft(null)
          setReviewing(false)
          setDiscarding(false)
          preview.reset()
        }}
        onCancel={() => setDiscarding(false)}
      />
    </div>
  )
}

/**
 * Nothing is saved without showing the real diff first. An ACL mistake locks
 * people out of machines, so "are you sure" is not enough — the confirm has to
 * show what is actually about to change.
 */
function PreviewPanel({ preview }: { preview: PolicyPreview }) {
  if (preview.diff.identical) {
    return <p className="text-sm text-muted-foreground">That change would not alter the policy.</p>
  }

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-3 text-sm">
        <span className="text-ok">+{preview.diff.added}</span>
        <span className="text-danger">−{preview.diff.removed}</span>
        {preview.valid ? (
          <span className="text-ok">Headscale accepts this policy</span>
        ) : (
          <span className="text-danger">Headscale rejects this policy</span>
        )}
      </div>

      {!preview.valid && preview.error && (
        <pre className="overflow-x-auto rounded-md border border-danger/40 bg-danger/10 p-3 font-mono text-xs text-danger">
          {preview.error}
        </pre>
      )}

      <div className="max-h-72 overflow-auto rounded-md border border-border bg-surface-1">
        <pre className="min-w-max p-3 font-mono text-xs leading-relaxed">
          {preview.diff.hunks.map((h, i) => (
            <div key={i}>
              <div className="text-muted-foreground">
                @@ -{h.oldStart},{h.oldLines} +{h.newStart},{h.newLines} @@
              </div>
              {h.lines.map((l, j) => (
                <div
                  key={j}
                  className={
                    l.startsWith('+')
                      ? 'bg-ok/10 text-ok'
                      : l.startsWith('-')
                        ? 'bg-danger/10 text-danger'
                        : 'text-muted-foreground'
                  }
                >
                  {l}
                </div>
              ))}
            </div>
          ))}
        </pre>
      </div>
    </div>
  )
}

function PolicyStateNotice({ policy, onRaw }: { policy: Policy; onRaw: () => void }) {
  const notice = policyStateNotice(policy.sections ?? [], policy.schema ?? {})
  if (!notice) return null

  return (
    <div className={notice.tone === 'warn' ? 'rounded-lg border border-warn/40 bg-warn/10 p-3 text-sm' : 'rounded-lg border border-accent-500/25 bg-accent-500/5 p-3 text-sm'}>
      <p>{notice.message}</p>
      {notice.rawLabel && <Button className="mt-2" onClick={onRaw}>{notice.rawLabel}</Button>}
    </div>
  )
}

function GrantsTab({
  policy,
  pending,
  queue,
  highlight,
}: {
  policy: Policy
  pending: PatchOp[]
  queue: (op: PatchOp) => void
  highlight: string | null
}) {
  const grants = grantsWithPendingChanges(policy.schema?.grants ?? [], pending)
  const hasGrantsSection = Object.hasOwn(schemaWithPendingChanges(policy.schema, pending), 'grants')
  // The grant open in the dialog: its index, 'new', or null while closed.
  const [editing, setEditing] = useState<number | 'new' | null>(null)
  const wide = useMediaQuery(MD)
  // Said once above the list, not under every row it applies to.
  const routed = grants.flatMap((g, i) => (g.app === undefined && grantNeedsRoute(g, policy) ? [i] : []))
  const rows = grants.map((grant, i) => (
    <GrantRow
      key={i}
      index={i}
      grant={grant}
      policy={policy}
      table={wide}
      onEdit={() => setEditing(i)}
      onDelete={() => queue({ op: 'remove', path: `/grants/${i}` })}
      highlighted={highlight === `/grants/${i}`}
    />
  ))

  return (
    <Section
      title={`${grants.length} grant${grants.length === 1 ? '' : 's'}`}
      actions={<Button icon={Plus} onClick={() => setEditing('new')}>Add grant</Button>}
    >
      {routed.length > 0 && (
        <RouteGuidance grants={routed} />
      )}
      {grants.length === 0 ? (
        <Empty {...grantsEmptyState(policy.sections ?? [])} />
      ) : wide ? (
        <Table fit columns={[{ label: '#', width: 'w-14' }, 'From', 'To', { label: 'Ports', width: 'w-[18%]' }, { label: 'Via', width: 'w-[14%]' }, { label: 'Actions', align: 'right', width: 'w-28' }]}>{rows}</Table>
      ) : (
        <ol className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">{rows}</ol>
      )}

      {/* Mounted per open, so the fields always start from the grant as it is now. */}
      {editing !== null && (
        <GrantDialog
          index={editing}
          grant={editing === 'new' ? { src: [], dst: [], ip: ['*'] } : grants[editing]}
          policy={policy}
          onStage={(next) => {
            queue(grantStageOp(editing, next, editing === 'new' ? hasGrantsSection : true))
            setEditing(null)
          }}
          onClose={() => setEditing(null)}
        />
      )}
    </Section>
  )
}

/** What a policy token names, from its spelling: `alice@`, `group:eng`, `tag:prod`, `autogroup:member`, or a host or address. */
function tokenKind(token: string): { icon: typeof Tag; name: string } | null {
  if (token.startsWith('tag:')) return { icon: Tag, name: 'tag' }
  if (token.startsWith('group:')) return { icon: Users, name: 'group' }
  if (token.startsWith('autogroup:')) return { icon: Boxes, name: 'autogroup' }
  if (token.endsWith('@')) return { icon: UserRound, name: 'user' }
  if (token === '*') return null

  return { icon: Network, name: 'host or address' }
}

/**
 * Policy tokens as read-only chips, each led by an icon for what it names, so
 * a row of users, groups, tags and addresses reads at a glance. Tags are teal
 * as everywhere else; `plain` is for ports, which name nothing.
 */
function TokenChips({ values, label, plain }: { values: string[]; label: string; plain?: boolean }) {
  if (values.length === 0) return <span className="text-sm text-muted-foreground" aria-label={`${label}: none`}>—</span>

  // Every token shows, wrapping onto more lines: which addresses a grant
  // opens is the thing to read here, so none is folded away (2026-12-27).
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-1" aria-label={`${label}: ${values.join(', ')}`}>
      {values.map((v) => {
        const kind = plain ? null : tokenKind(v)
        const KindIcon = kind?.icon

        return (
          <span
            key={v}
            title={kind ? `${v} (${kind.name})` : v}
            className={cn(
              'inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-xs font-medium',
              kind?.name === 'tag' ? 'bg-accent-500/15 text-accent-700 dark:text-accent-400' : 'bg-surface-2 text-foreground',
            )}
          >
            {KindIcon && <KindIcon aria-hidden className="size-3 shrink-0 opacity-70" strokeWidth={1.75} />}
            <span className="truncate">{v}</span>
          </span>
        )
      })}
    </span>
  )
}

/**
 * One grant, read-only: who, where, on which ports, through what. A table row
 * on a desktop, where the columns line up down the list; a sentence on a
 * phone. Editing happens in the dialog.
 */
function GrantRow({
  index,
  grant,
  policy,
  table,
  onEdit,
  onDelete,
  highlighted,
}: {
  index: number
  grant: Grant
  policy: Policy
  table: boolean
  onEdit: () => void
  onDelete: () => void
  highlighted?: boolean
}) {
  const src = grant.src ?? []
  const dst = grant.dst ?? []
  const ip = grant.ip ?? []
  const via = grant.via ?? []
  const raw = grant.app !== undefined
  const issues = raw ? [] : grantIssues({ src, dst, ip, via }, policy)
  const number = <span className="font-mono text-xs text-muted-foreground">#{index}</span>
  const rawNote = (
    <div className="space-y-1">
      <Badge tone="warn">Raw HuJSON only</Badge>
      <p className="text-sm text-muted-foreground">This grant contains application capabilities. It stays in place and can only be edited in Raw HuJSON.</p>
    </div>
  )
  const actions = !raw && (
    <span className="inline-flex items-center">
      <IconButton icon={Pencil} variant="ghost" label={`Edit grant #${index}`} onClick={onEdit} />
      <Menu label={`Actions for grant #${index}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: onDelete }]} />
    </span>
  )
  const notes = issues.length > 0 && <TokenIssues issues={issues} />

  if (table) {
    return (
      <>
        <tr className={cn('border-t border-border', highlighted && 'bg-accent-500/10')}>
          <Cell>{number}</Cell>
          {raw ? (
            <td colSpan={4} className="px-4 py-3">{rawNote}</td>
          ) : (
            <>
              <Cell><TokenChips values={src} label="From" /></Cell>
              <Cell><TokenChips values={dst} label="To" /></Cell>
              <Cell><TokenChips values={ip} label="Ports" plain /></Cell>
              <Cell><TokenChips values={via} label="Via" /></Cell>
            </>
          )}
          <Cell align="right">{actions}</Cell>
        </tr>
        {notes && (
          <tr className={cn(highlighted && 'bg-accent-500/10')}>
            <td />
            <td colSpan={5} className="px-4 pb-3">{notes}</td>
          </tr>
        )}
      </>
    )
  }

  return (
    <li className={cn('px-4 py-3', highlighted && 'bg-accent-500/10 ring-1 ring-inset ring-accent-500')}>
      <div className="flex items-center gap-3">
        <span className="w-7 shrink-0">{number}</span>
        {raw ? (
          <div className="min-w-0 flex-1">{rawNote}</div>
        ) : (
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2.5 gap-y-1.5">
            <TokenChips values={src} label="From" />
            <ArrowRight aria-hidden className="size-4 shrink-0 text-muted-foreground" strokeWidth={1.5} />
            <TokenChips values={dst} label="To" />
            <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
              ports <TokenChips values={ip} label="Ports" plain />
            </span>
            {via.length > 0 && (
              <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
                via <TokenChips values={via} label="Via" />
              </span>
            )}
          </div>
        )}
        {actions}
      </div>
      {notes && <div className="ml-10 mt-1.5">{notes}</div>}
    </li>
  )
}

/**
 * Whether a grant only works once a route is approved: it names a router
 * (`via`), or its destination is an address, a subnet or a host alias. A tag
 * or a group also has a colon in it, which is not an address.
 */
function grantNeedsRoute(g: { dst?: string[]; via?: string[] }, policy: Policy): boolean {
  const address = (v: string) => /^[0-9a-f.:]+(\/\d+)?$/i.test(v) && /\d/.test(v) && /[.:]/.test(v)

  return (g.via?.length ?? 0) > 0 || (g.dst ?? []).some((v) => address(v) || policy.tokens.hosts.includes(v))
}

function grantIssues(g: { src: string[]; dst: string[]; ip: string[]; via: string[] }, policy: Policy) {
  return [
    ...validateTokens(g.src, policy.tokens, 'src'),
    ...validateTokens(g.dst, policy.tokens, 'grant-dst'),
    ...validateTokens(g.ip, policy.tokens, 'ip'),
    ...validateTokens(g.via, policy.tokens, 'via'),
  ]
}

function TokenIssues({ issues, className }: { issues: ReturnType<typeof validateTokens>; className?: string }) {
  if (issues.length === 0) return null

  return (
    <ul className={cn('space-y-0.5 text-xs text-danger', className)}>
      {issues.map((issue) => (
        <li key={issue.token} className={issue.severity === 'warning' ? 'text-warn' : ''}>
          <span className="font-mono">{issue.token}</span> — {issue.reason}
        </li>
      ))}
    </ul>
  )
}

/** The reminder that a grant through a router or to a subnet also needs its route approved; `grants` names which ones. */
function RouteGuidance({ grants, className }: { grants?: number[]; className?: string }) {
  const which = !grants ? 'This grant goes'
    : grants.length === 1 ? `Grant #${grants[0]} goes`
    : `Grants ${grants.slice(0, -1).map((i) => `#${i}`).join(', ')} and #${grants[grants.length - 1]} go`

  return (
    <p className={cn('flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground', className)}>
      <span>
        {which} through a route: also approve the route on <Link to="/devices?filter=routes" className="text-accent-700 underline underline-offset-2 dark:text-accent-400">Devices</Link>.
      </span>
      <Tip label="Why routing is separate" content="Policy permission is separate from routing: advertise and approve the route, enable forwarding on the router, and have clients accept routes." />
    </p>
  )
}

/** Add or edit one grant. Staging adds it to the pending changes; nothing reaches Headscale until Save policy. */
function GrantDialog({
  index,
  grant,
  policy,
  onStage,
  onClose,
}: {
  index: number | 'new'
  grant: Grant
  policy: Policy
  onStage: (next: Grant) => void
  onClose: () => void
}) {
  const [src, setSrc] = useState(grant.src ?? [])
  const [dst, setDst] = useState(grant.dst ?? [])
  const [ip, setIP] = useState(grant.ip ?? [])
  const [via, setVia] = useState(grant.via ?? [])

  const issues = useMemo(() => grantIssues({ src, dst, ip, via }, policy), [src, dst, ip, via, policy])
  const next = { src, dst, ip, ...(via.length ? { via } : {}) }
  const dirty = index === 'new' || JSON.stringify(next) !== JSON.stringify({ src: grant.src ?? [], dst: grant.dst ?? [], ip: grant.ip ?? [], ...(grant.via?.length ? { via: grant.via } : {}) })
  const blocking = issues.some((issue) => issue.severity === 'blocking')
  const routeGuidance = grantNeedsRoute({ dst, via }, policy)

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={index === 'new' ? 'Add a grant' : `Edit grant #${index}`}
      description="Who may reach what. Staged with your other changes; nothing reaches Headscale until you save the policy."
      icon={ShieldCheck}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            icon={Check}
            disabled={!dirty || src.length === 0 || dst.length === 0 || ip.length === 0 || blocking}
            onClick={() => onStage(next)}
          >
            Stage change
          </Button>
        </>
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField group label="From" hint="Users, groups, tags or hosts.">
          <TokenPicker values={src} onChange={setSrc} tokens={policy.tokens} slot="src" label="Grant source" placeholder="alice@, group:eng, tag:prod…" />
        </FormField>
        <FormField group label="To" hint="Where they may connect.">
          <TokenPicker values={dst} onChange={setDst} tokens={policy.tokens} slot="grant-dst" label="Grant destination" placeholder="tag:prod, 198.51.100.0/24…" />
        </FormField>
        <FormField group label="Ports" hint="* for every port, or tcp:443, udp:53.">
          <TokenPicker values={ip} onChange={setIP} tokens={policy.tokens} slot="ip" label="Grant ports" placeholder="*, tcp:443…" />
        </FormField>
        <FormField group label="Via" hint="Optional: the tagged router traffic goes through.">
          <TokenPicker values={via} onChange={setVia} tokens={policy.tokens} slot="via" label="Grant via (optional)" placeholder="tag:router…" />
        </FormField>
      </div>
      <TokenIssues issues={issues} />
      {routeGuidance && <RouteGuidance />}
    </Modal>
  )
}

/** groups and tagOwners share a shape: a name mapped to a list of owners. */
function MapListTab({
  policy,
  pending,
  section,
  queue,
  slot,
}: {
  policy: Policy
  pending: PatchOp[]
  section: 'groups' | 'tagOwners'
  queue: (op: PatchOp) => void
  slot: 'src'
}) {
  const draft = schemaWithPendingChanges(policy.schema, pending)
  const entries = Object.entries((section === 'groups' ? draft.groups : draft.tagOwners) ?? {})
  const [name, setName] = useState('')
  const [pendingDeletion, setPendingDeletion] = useState<{ name: string; cascade: CascadeResult } | null>(null)

  const prefix = section === 'groups' ? 'group:' : 'tag:'

  return (
    <Section
      title={section === 'tagOwners' ? 'Tag owners' : 'Groups'}
      actions={section === 'tagOwners' ? (
        <span className="text-xs text-muted-foreground">
          who may claim a tag — devices get tagged from Devices, not here
        </span>
      ) : undefined}
    >
      {entries.length === 0 && <Empty title={`No ${section} defined`} />}

      <ul className="space-y-2">
        {entries.map(([key, members]) => (
          <MapListRow
            key={key}
            name={key}
            members={members}
            policy={policy}
            slot={slot}
            onStage={(next) => queue({ op: 'replace', path: `/${section}/${escape(key)}`, value: next })}
            onDelete={() => setPendingDeletion({
              name: key,
              cascade: cascadePolicyDeletion(policy.schema, pending, { section, name: key }),
            })}
          />
        ))}
      </ul>

      <div className="flex items-center gap-2">
        <Input aria-label={`New ${prefix}name`} value={name} onChange={setName} placeholder={`${prefix}name`} className="w-64" />
        <Button
          disabled={!name.startsWith(prefix) || name.length <= prefix.length}
          onClick={() => {
            queue(newMapEntryPatch(policy.schema, pending, section, name, []))
            setName('')
          }}
        >
          Add
        </Button>
      </div>

      <PolicyDeletionConfirm
        deletion={pendingDeletion && { name: pendingDeletion.name, affected: pendingDeletion.cascade.affected }}
        onConfirm={() => {
          if (!pendingDeletion) return

          pendingDeletion.cascade.ops.forEach(queue)
          setPendingDeletion(null)
        }}
        onCancel={() => setPendingDeletion(null)}
      />
    </Section>
  )
}

export function PolicyDeletionConfirm({
  deletion,
  onConfirm,
  onCancel,
}: {
  deletion: { name: string; affected: number } | null
  onConfirm: () => void
  onCancel: () => void
}) {
  return (
    <Confirm
      open={deletion !== null}
      title={`Delete ${deletion?.name ?? 'policy entry'} and clean dependencies?`}
      body={
        deletion && (
          <>
            This stages deletion of <code>{deletion.name}</code> and updates {deletion.affected} policy entr
            {deletion.affected === 1 ? 'y' : 'ies'}. Review the diff before saving.
          </>
        )
      }
      confirmLabel="Stage deletion"
      onConfirm={onConfirm}
      onCancel={onCancel}
    />
  )
}

function MapListRow({
  name,
  members,
  policy,
  slot,
  onStage,
  onDelete,
}: {
  name: string
  members: string[]
  policy: Policy
  slot: 'src'
  onStage: (next: string[]) => void
  onDelete: () => void
}) {
  const [values, setValues] = useState(members)
  const dirty = JSON.stringify(values) !== JSON.stringify(members)
  const issues = validateTokens(values, policy.tokens, slot)

  return (
    <li className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-1 shadow-card p-2.5">
      <code className="w-full break-all font-mono text-xs sm:w-48 sm:shrink-0">{name}</code>
      <TokenPicker values={values} onChange={setValues} tokens={policy.tokens} slot={slot} label={`Members of ${name}`} />
      <div className="flex items-center gap-2">
        <Button disabled={!dirty || issues.length > 0} onClick={() => onStage(values)} title="Add to the pending changes; nothing reaches Headscale until Save policy">
          Stage
        </Button>
        <Menu label={`Actions for ${name}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: onDelete }]} />
      </div>
      {issues.length > 0 && (
        <ul className="w-full space-y-0.5 text-xs text-danger">
          {issues.map((issue) => <li key={issue.token}><span className="font-mono">{issue.token}</span> — {issue.reason}</li>)}
        </ul>
      )}
    </li>
  )
}

function HostsTab({ policy, pending, queue }: { policy: Policy; pending: PatchOp[]; queue: (op: PatchOp) => void }) {
  const entries = Object.entries(schemaWithPendingChanges(policy.schema, pending).hosts ?? {})
  const [name, setName] = useState('')
  const [cidr, setCidr] = useState('')
  const hostProblem = hostEntryProblem(name, cidr, entries.map(([host]) => host))

  return (
    <Section title="Hosts">
      {entries.length === 0 && <Empty title="No hosts defined" hint="A host is a name for a CIDR." />}

      <ul className="space-y-2">
        {entries.map(([host, value]) => (
          <HostRow
            key={host}
            host={host}
            value={value}
            queue={queue}
          />
        ))}
      </ul>

      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <Input aria-label="Host name" value={name} onChange={setName} placeholder="office-lan" className="w-full sm:w-48" />
        <Input aria-label="Host address or CIDR" value={cidr} onChange={setCidr} placeholder="10.0.0.0/24" className="w-full sm:w-48" />
        <Button
          disabled={name.trim() === '' || cidr.trim() === '' || hostProblem !== null}
          onClick={() => {
            queue(newMapEntryPatch(policy.schema, pending, 'hosts', name.trim(), cidr.trim()))
            setName('')
            setCidr('')
          }}
        >
          Add
        </Button>
      </div>
      {hostProblem && <p className="text-xs text-danger">{hostProblem}</p>}
    </Section>
  )
}

function HostRow({ host, value, queue }: { host: string; value: string; queue: (op: PatchOp) => void }) {
  const [cidr, setCidr] = useState(value)

  return (
    <li className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-1 shadow-card p-2.5">
      <code className="w-full break-all font-mono text-xs sm:w-48">{host}</code>
      <Input aria-label={`Address of ${host}`} value={cidr} onChange={setCidr} className="min-w-0 flex-1 font-mono text-xs sm:min-w-48" />
      <Button
        disabled={cidr.trim() === '' || cidr === value}
        onClick={() => queue({ op: 'replace', path: `/hosts/${escape(host)}`, value: cidr.trim() })}
        title="Add to the pending changes; nothing reaches Headscale until Save policy"
      >
        Stage
      </Button>
      <Menu label={`Actions for host ${host}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: () => queue({ op: 'remove', path: `/hosts/${escape(host)}` }) }]} />
    </li>
  )
}

function SshTab({ policy, pending, queue }: { policy: Policy; pending: PatchOp[]; queue: (op: PatchOp) => void }) {
  const rules = schemaWithPendingChanges(policy.schema, pending).ssh ?? []
  // The rule open in the dialog: its index, 'new', or null while closed.
  const [editing, setEditing] = useState<number | 'new' | null>(null)
  const wide = useMediaQuery(MD)
  const rows = rules.map((r, i) => (
    <SshRow key={i} index={i} rule={r} policy={policy} table={wide} onEdit={() => setEditing(i)} onDelete={() => queue({ op: 'remove', path: `/ssh/${i}` })} />
  ))

  return (
    <Section title="SSH rules" actions={<Button icon={Plus} onClick={() => setEditing('new')}>Add SSH rule</Button>}>
      {rules.length === 0 ? (
        <Empty title="No SSH rules" hint="Tailscale SSH is denied by default." />
      ) : wide ? (
        <Table fit columns={[{ label: '#', width: 'w-14' }, { label: 'Action', width: 'w-32' }, 'From', 'To', { label: 'Unix users', width: 'w-[18%]' }, { label: 'Actions', align: 'right', width: 'w-28' }]}>{rows}</Table>
      ) : (
        <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">{rows}</ul>
      )}

      {editing !== null && (
        <SshRuleDialog
          index={editing}
          rule={editing === 'new' ? { action: 'accept', src: [], dst: [], users: ['root'] } : rules[editing]}
          policy={policy}
          onStage={(next) => {
            queue(editing === 'new' ? { op: 'add', path: '/ssh/-', value: next } : { op: 'replace', path: `/ssh/${editing}`, value: next })
            setEditing(null)
          }}
          onClose={() => setEditing(null)}
        />
      )}
    </Section>
  )
}

/** One SSH rule, read-only: a table row on a desktop, a sentence on a phone. Editing happens in the dialog. */
function SshRow({
  index,
  rule,
  policy,
  table,
  onEdit,
  onDelete,
}: {
  index: number
  rule: SshRule
  policy: Policy
  table: boolean
  onEdit: () => void
  onDelete: () => void
}) {
  const src = rule.src ?? []
  const dst = rule.dst ?? []
  const issues = [...validateTokens(src, policy.tokens, 'src'), ...validateTokens(dst, policy.tokens, 'src')]
  const number = <span className="font-mono text-xs text-muted-foreground">#{index}</span>
  const action = (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <Badge tone={rule.action === 'check' ? 'warn' : 'accent'}>{rule.action}</Badge>
      {rule.action === 'check' && rule.checkPeriod && (
        <span className="text-xs text-muted-foreground">every <span className="font-mono text-foreground">{rule.checkPeriod}</span></span>
      )}
    </span>
  )
  const actions = (
    <span className="inline-flex items-center">
      <IconButton icon={Pencil} variant="ghost" label={`Edit SSH rule #${index}`} onClick={onEdit} />
      <Menu label={`Actions for SSH rule #${index}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: onDelete }]} />
    </span>
  )

  if (table) {
    return (
      <>
        <tr className="border-t border-border">
          <Cell>{number}</Cell>
          <Cell>{action}</Cell>
          <Cell><TokenChips values={src} label="From" /></Cell>
          <Cell><TokenChips values={dst} label="To" /></Cell>
          <Cell><TokenChips values={rule.users ?? []} label="Unix users" plain /></Cell>
          <Cell align="right">{actions}</Cell>
        </tr>
        {issues.length > 0 && (
          <tr>
            <td />
            <td colSpan={5} className="px-4 pb-3"><TokenIssues issues={issues} /></td>
          </tr>
        )}
      </>
    )
  }

  return (
    <li className="px-4 py-3">
      <div className="flex items-center gap-3">
        <span className="w-7 shrink-0">{number}</span>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2.5 gap-y-1.5">
          {action}
          <TokenChips values={src} label="From" />
          <ArrowRight aria-hidden className="size-4 shrink-0 text-muted-foreground" strokeWidth={1.5} />
          <TokenChips values={dst} label="To" />
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            as <TokenChips values={rule.users ?? []} label="Unix users" plain />
          </span>
        </div>
        {actions}
      </div>
      <TokenIssues issues={issues} className="ml-10 mt-1.5" />
    </li>
  )
}

/** Add or edit one SSH rule; staged like every other policy change. */
function SshRuleDialog({
  index,
  rule,
  policy,
  onStage,
  onClose,
}: {
  index: number | 'new'
  rule: SshRule
  policy: Policy
  onStage: (next: SshRule) => void
  onClose: () => void
}) {
  const [action, setAction] = useState(rule.action)
  const [src, setSrc] = useState(rule.src ?? [])
  const [dst, setDst] = useState(rule.dst ?? [])
  const [users, setUsers] = useState((rule.users ?? []).join(', '))
  const [checkPeriod, setCheckPeriod] = useState(rule.checkPeriod ?? '')
  const nextUsers = users.split(',').map((user) => user.trim()).filter(Boolean)
  const issues = [...validateTokens(src, policy.tokens, 'src'), ...validateTokens(dst, policy.tokens, 'src')]
  const next = { ...rule, action, src, dst, users: nextUsers, ...(checkPeriod ? { checkPeriod } : { checkPeriod: undefined }) }
  const dirty = index === 'new' || JSON.stringify(next) !== JSON.stringify(rule)

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={index === 'new' ? 'Add an SSH rule' : `Edit SSH rule #${index}`}
      description="Who may use Tailscale SSH into what, as which unix user. Staged with your other changes until you save the policy."
      icon={Terminal}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            icon={Check}
            disabled={!dirty || src.length === 0 || dst.length === 0 || nextUsers.length === 0 || issues.length > 0}
            onClick={() => onStage(next)}
          >
            Stage change
          </Button>
        </>
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField group label="From" hint="Users, groups or tags.">
          <TokenPicker values={src} onChange={setSrc} tokens={policy.tokens} slot="src" label="SSH sources" placeholder="group:eng…" />
        </FormField>
        <FormField group label="To" hint="The servers they may log in to.">
          <TokenPicker values={dst} onChange={setDst} tokens={policy.tokens} slot="src" label="SSH destinations" placeholder="tag:prod…" />
        </FormField>
        <FormField label="Unix users" hint="Comma-separated, e.g. root, autogroup:nonroot.">
          <Input value={users} onChange={setUsers} placeholder="root, autogroup:nonroot" className="w-full font-mono text-xs" />
        </FormField>
        <FormField label="Action" hint="check asks the person to sign in again first.">
          <Select value={action} onChange={setAction} className="w-full">
            <option value="accept">accept</option>
            <option value="check">check</option>
          </Select>
        </FormField>
        {action === 'check' && (
          <FormField label="Check period" hint="How long a sign-in counts, e.g. 12h.">
            <Input value={checkPeriod} onChange={setCheckPeriod} placeholder="12h" className="w-full font-mono text-xs" />
          </FormField>
        )}
      </div>
      <TokenIssues issues={issues} />
    </Modal>
  )
}

function AutoApproversTab({
  policy,
  pending,
  queue,
}: {
  policy: Policy
  pending: PatchOp[]
  queue: (op: PatchOp) => void
}) {
  const auto = schemaWithPendingChanges(policy.schema, pending).autoApprovers

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">Approve route advertisements automatically. They grant no traffic; use a Grant for that.</p>
      <AutoApproverMap
        title="Routes"
        entries={auto?.routes ?? {}}
        policy={policy}
        placeholder="e.g. 172.16.0.0/16"
        onAdd={(name) => queueAutoApproverMap(queue, auto, 'routes', name)}
        onStage={(name, owners) => queue({ op: 'replace', path: `/autoApprovers/routes/${escape(name)}`, value: owners })}
        onDelete={(name) => queue({ op: 'remove', path: `/autoApprovers/routes/${escape(name)}` })}
      />

      <ExitNodeApprovers policy={policy} owners={auto?.exitNode ?? []} auto={auto} queue={queue} />
    </div>
  )
}

function AutoApproverMap({
  title,
  entries,
  policy,
  placeholder,
  onAdd,
  onStage,
  onDelete,
}: {
  title: string
  entries: Record<string, string[]>
  policy: Policy
  placeholder: string
  onAdd: (name: string) => void
  onStage: (name: string, owners: string[]) => void
  onDelete: (name: string) => void
}) {
  const [name, setName] = useState('')

  return (
    <Section title={title}>
      {Object.keys(entries).length === 0 && (
        <Empty title={`No ${title} auto-approvers`} hint="Headscale will require manual approval." />
      )}
      <ul className="space-y-2">
        {Object.entries(entries).map(([key, owners]) => (
          <MapListRow
            key={key}
            name={key}
            members={owners}
            policy={policy}
            slot="src"
            onStage={(next) => onStage(key, next)}
            onDelete={() => onDelete(key)}
          />
        ))}
      </ul>
      <div className="flex items-center gap-2">
        <Input aria-label={placeholder ? `New entry, e.g. ${placeholder}` : "New entry"} value={name} onChange={setName} placeholder={placeholder} className="w-64 font-mono text-xs" />
        <Button disabled={name.trim() === ''} onClick={() => { onAdd(name.trim()); setName('') }}>
          Add
        </Button>
      </div>
    </Section>
  )
}

function ExitNodeApprovers({
  policy,
  owners,
  auto,
  queue,
}: {
  policy: Policy
  owners: string[]
  auto: NonNullable<Policy['schema']>['autoApprovers']
  queue: (op: PatchOp) => void
}) {
  const [values, setValues] = useState(owners)
  const issues = validateTokens(values, policy.tokens, 'src')
  const dirty = JSON.stringify(values) !== JSON.stringify(owners)

  return (
    <Section title="Exit nodes">
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-64 flex-1">
          <span className="text-xs text-muted-foreground">approved for</span>
          <TokenPicker values={values} onChange={setValues} tokens={policy.tokens} slot="src" label="Exit nodes approved for" placeholder="group:ops…" />
        </div>
        <Button
          disabled={!dirty || issues.length > 0}
          onClick={() => {
            if (!auto) queue({ op: 'add', path: '/autoApprovers', value: { exitNode: values } })
            else if (!auto.exitNode) queue({ op: 'add', path: '/autoApprovers/exitNode', value: values })
            else queue({ op: 'replace', path: '/autoApprovers/exitNode', value: values })
          }}
        >
          Stage
        </Button>
      </div>
      {issues.length > 0 && (
        <ul className="mt-2 space-y-0.5 text-xs text-danger">
          {issues.map((issue) => <li key={issue.token}><span className="font-mono">{issue.token}</span> — {issue.reason}</li>)}
        </ul>
      )}
    </Section>
  )
}

function queueAutoApproverMap(
  queue: (op: PatchOp) => void,
  auto: NonNullable<Policy['schema']>['autoApprovers'],
  section: 'routes',
  name: string,
) {
  if (!auto) queue({ op: 'add', path: '/autoApprovers', value: { [section]: { [name]: [] } } })
  else if (!auto[section]) queue({ op: 'add', path: `/autoApprovers/${section}`, value: { [name]: [] } })
  else queue({ op: 'add', path: `/autoApprovers/${section}/${escape(name)}`, value: [] })
}

function RawTab({
  text,
  onChange,
  dirty,
  onReset,
  location,
}: {
  text: string
  onChange: (v: string) => void
  dirty: boolean
  onReset: () => void
  location: string | null
}) {
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <p className="text-sm text-muted-foreground">
          The document as stored. Editing here replaces the whole file.
        </p>
        {dirty && (
          <Button variant="ghost" onClick={onReset}>
            Revert
          </Button>
        )}
      </div>
      {location && <p className="text-xs text-muted-foreground">Policy location: <code>{location}</code></p>}
      <textarea
        aria-label="Policy HuJSON"
        value={text}
        onChange={(e) => onChange(e.target.value)}
        spellCheck={false}
        rows={28}
        className="w-full rounded-md border border-border bg-surface-1 p-3 font-mono text-xs leading-relaxed outline-none focus:border-accent-500"
      />
    </div>
  )
}

/** RFC 6901 escaping for pointer segments. */
function escape(token: string): string {
  return token.replaceAll('~', '~0').replaceAll('/', '~1')
}
