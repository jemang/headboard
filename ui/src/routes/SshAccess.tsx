import { Link } from '../lib/router'
import { useEffect, useMemo, useState } from 'react'
import { ChipRadios } from '../components/ChipRadios'
import { unixUserProblem } from '../lib/formHints'
import { fieldProblem } from '../lib/fieldProblem'
import { countOf } from '../lib/plural'
import { cn } from '../lib/cn'
import { seenAgo } from '../lib/seenAgo'
import { useRouter } from '../lib/routerContext'
import { usePageAction } from '../lib/pageAction'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle, Check, ChevronRight, CircleAlert, Clock, Info, KeyRound, Link2, Link2Off, Plus, RotateCw, Search, Server, Trash2 } from 'lucide-react'
import { api, type SshAccess as SshAccessData, type SshAgent, type SshServer } from '../lib/api'
import { Badge, Button, Confirm, Empty, ErrorNote, FormField, Input, Menu, Modal, Mono, Section, Status, IconButton } from '../components/ui'
import { Tip } from '../components/Tip'
import { TagSelector } from '../components/TagSelector'
import { useToast } from '../components/toastContext'
import { CommandCard } from './Help'
import { AGENT_NAME_RULE, agentNameProblem } from '../lib/sshAgentName'
import { agentUpdateBlock, otherKeysNote, headboardUrl, sshAgentInstallCommand, sshNewMachineCommand, tokenFor, userTokens, visibleRows, insecureInstallUrl, revokeRefusal, saveCleanup, loadCleanup, sshAgentOneLiner, withRow, idsFromTokens, pickableTokens, serverIssues, serverMatches, groupByAgent, rowSaveFailure, type ServerFilter } from '../lib/sshAccess'

type User = { id: number; name: string; keys?: number }

const FILTERS: { id: ServerFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'attention', label: 'Needs attention' },
  { id: 'active', label: 'Active' },
  { id: 'unbound', label: 'Not bound' },
]

/** The /ssh route. The server enforces manage:ssh regardless; this keeps other
 *  roles from a page of polling 403s and a form they cannot use. */
export function SshRoute({ capabilities }: { capabilities: string[] }) {
  if (!capabilities.includes('manage:ssh')) {
    return <p className="text-sm text-muted-foreground">You do not have access to SSH access.</p>
  }

  return <SshAccess />
}

export function SshAccess() {
  const qc = useQueryClient()
  const toast = useToast()
  const access = useQuery({ queryKey: ['ssh-access'], queryFn: api.sshAccess, refetchInterval: 15000 })
  // Agents sleep while no key changes. While this page is open they are asked
  // to look at their hosts again, so a new container turns up for approval.
  useQuery({ queryKey: ['ssh-scan'], queryFn: () => api.requestSshScan().then(() => null), refetchInterval: 60000, staleTime: 0 })
  const target = useRouter().search.get('server')
  const [highlight, setHighlight] = useState<string | null>(null)
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<ServerFilter>('all')
  const [open, setOpen] = useState<Set<string>>(new Set())
  const toggle = (name: string) =>
    setOpen((prev) => {
      const next = new Set(prev)
      if (!next.delete(name)) next.add(name)

      return next
    })

  // Arrived from "is suspended" in the needs list: bring that server into view
  // and mark it briefly once the list has loaded.
  const loaded = access.isSuccess
  useEffect(() => {
    if (!target || !loaded) return

    setOpen((prev) => new Set(prev).add(target))
    document.getElementById(`server-${target}`)?.scrollIntoView({ block: 'start' })
    setHighlight(target)
    const t = setTimeout(() => setHighlight(null), 2000)

    return () => clearTimeout(t)
  }, [target, loaded])
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers })

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['ssh-access'] })
    void qc.invalidateQueries({ queryKey: ['ssh-agents'] })
  }
  const onError = toast.error

  const [rowFailure, setRowFailure] = useState<{ host: string; unixUser: string; message: string } | null>(null)
  const setRow = useMutation({
    mutationFn: (v: { host: string; unixUser: string; ids: number[]; before?: SshAccessData }) =>
      api.setSshRow(v.host, v.unixUser, v.ids),
    // One at a time: two PUTs in flight can land out of order, and the server
    // keeps whichever came last.
    scope: { id: 'ssh-row' },
    onMutate: (v) => setRowFailure((f) => (f && f.host === v.host && f.unixUser === v.unixUser ? null : f)),
    onError: (err, v) => {
      if (v.before) qc.setQueryData(['ssh-access'], v.before)
      // On the row, where the pick just disappeared; a cancelled PIN prompt
      // shows no toast, so this is the only place that says why.
      setRowFailure({ host: v.host, unixUser: v.unixUser, message: rowSaveFailure(err) })
      onError(err)
    },
    onSettled: refresh,
  })
  // The selector builds each save from the cached rows, so the cache takes the
  // change synchronously, before the request: a second pick must include the
  // first. An in-flight refetch is dropped rather than allowed to overwrite it.
  const saveRow = (host: string, unixUser: string, ids: number[]) => {
    const before = qc.getQueryData<SshAccessData>(['ssh-access'])
    if (before) qc.setQueryData(['ssh-access'], withRow(before, host, unixUser, ids, people))
    void qc.cancelQueries({ queryKey: ['ssh-access'] }, { revert: false })
    setRow.mutate({ host, unixUser, ids, before })
  }
  const approve = useMutation({
    mutationFn: (v: { host: string; agentId: number; ref: string }) => api.approveSshTarget(v.host, v.agentId, v.ref),
    onSuccess: () => { refresh(); toast.ok('Binding approved') },
    onError,
  })
  const [unbinding, setUnbinding] = useState<string | null>(null)
  const [removingOrphan, setRemovingOrphan] = useState<string | null>(null)
  const unbind = useMutation({
    mutationFn: (host: string) => api.unbindSshTarget(host),
    onSuccess: () => { refresh(); toast.ok('Unbound; its keys are cleared on the next sync') },
    onError,
    onSettled: () => setUnbinding(null),
  })
  const removeOrphan = useMutation({
    mutationFn: (host: string) => api.removeSshOrphan(host),
    onSuccess: refresh,
    onError,
    onSettled: () => setRemovingOrphan(null),
  })

  // The access response carries key counts; the users list is the fallback
  // while it loads, and for a server that predates the people field.
  const people: User[] = access.data?.people ?? users.data?.users.map((u) => ({ id: u.id, name: u.name })) ?? []
  const servers = access.data?.servers ?? []
  const counts: Record<ServerFilter, number> = {
    all: servers.length,
    attention: servers.filter((s) => serverMatches(s, '', 'attention')).length,
    active: servers.filter((s) => serverMatches(s, '', 'active')).length,
    unbound: servers.filter((s) => serverMatches(s, '', 'unbound')).length,
  }
  const groups = groupByAgent(servers.filter((s) => serverMatches(s, query, filter)))

  return (
    <div className="space-y-6">
      <header>
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          SSH access
          <Tip label="How SSH access works" content="Servers come from the Hosts tab in Access control; an agent on the Proxmox host or server writes the keys. Changes reach servers within about 30 seconds. Who may connect over the tailnet is the SSH tab in Access control." />
        </h1>
        <p className="text-sm text-muted-foreground">Who may log in as which unix user on each server.</p>
      </header>

      {access.error ? <ErrorNote error={access.error} /> : null}

      {target && access.data && !access.data.servers.some((s) => s.name === target) && (
        <div role="status" className="rounded-lg border border-border bg-surface-1 shadow-card px-4 py-3 text-sm">
          That server is no longer in the policy.
        </div>
      )}

      {access.data?.servers.length === 0 && (
        <Empty
          icon={KeyRound}
          title="No servers yet"
          hint="Add a single-IP entry in Access control → Hosts first."
          action={<Link to="/acl?tab=hosts" className="inline-flex min-h-11 items-center text-sm font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-0 dark:text-accent-400">Open the Hosts tab</Link>}
        />
      )}

      {servers.length > 0 && (
        <div className="space-y-5">
          <div className="flex flex-col gap-3 md:flex-row md:items-center">
            <div className="relative md:w-80">
              <Search
                aria-hidden
                className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
                strokeWidth={1.5}
              />
              <Input aria-label="Find a server" value={query} onChange={setQuery} placeholder="Find a server, IP, unix user or person" className="w-full pl-9" />
            </div>
            <ChipRadios
              items={FILTERS.map((f) => ({
                id: f.id,
                label: (
                  <>
                    {f.label}
                    <span className={cn('font-mono text-xs tabular-nums', f.id === 'attention' && counts.attention > 0 && filter !== f.id && 'text-warn')}>
                      {counts[f.id]}
                    </span>
                  </>
                ),
              }))}
              value={filter}
              onChange={setFilter}
            />
          </div>

          {groups.length === 0 && (
            <p className="rounded-xl border border-dashed border-border px-4 py-8 text-center text-sm text-muted-foreground">
              No server matches{query.trim() ? ` "${query.trim()}"` : ''} in {FILTERS.find((f) => f.id === filter)?.label.toLowerCase()}.
            </p>
          )}

          {groups.map((g) => (
            <section key={g.agent ?? ''} className="space-y-2" aria-label={g.agent ? `Servers on ${g.agent}` : 'Servers not bound to an agent'}>
              <h2 className="flex items-baseline gap-2 px-1 text-sm">
                <span className="font-semibold">{g.agent ?? 'Not bound to an agent'}</span>
                <span className="text-muted-foreground">
                  {g.servers.length} {g.servers.length === 1 ? 'server' : 'servers'}
                </span>
              </h2>
              <div className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">
                {g.servers.map((s) => (
                  <ServerCard
                    key={s.name}
                    server={s}
                    users={people}
                    open={open.has(s.name)}
                    onToggle={() => toggle(s.name)}
                    onSetRow={(unixUser, ids) => saveRow(s.name, unixUser, ids)}
                    rowFailure={rowFailure?.host === s.name ? rowFailure : null}
                    onApprove={(agentId, ref) => approve.mutate({ host: s.name, agentId, ref })}
                    onUnbind={() => setUnbinding(s.name)}
                    highlighted={s.name === highlight}
                  />
                ))}
              </div>
            </section>
          ))}
        </div>
      )}

      {access.data && access.data.orphans.length > 0 && (
        <Section title="No longer in the policy" tip={<Tip label="About hosts no longer in the policy" content="Removed from Access control › Hosts; their logins stay until you remove them." />}>
          <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">
            {access.data.orphans.map((o) => (
              <li key={o.hostName} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 sm:px-4">
                <span aria-hidden className="grid size-9 shrink-0 place-items-center rounded-full bg-surface-2 text-muted-foreground">
                  <Server className="size-4" strokeWidth={1.6} />
                </span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-semibold" title={o.hostName}>{o.hostName}</p>
                  <p className="truncate text-xs text-muted-foreground">
                    {o.unixUsers.length > 0 ? `Unix users: ${o.unixUsers.join(', ')}` : 'No unix users'}
                    {o.bound ? ' · still bound to an agent' : ''}
                  </p>
                </div>
                <IconButton icon={Trash2} variant="danger" label={`Remove ${o.hostName}`} onClick={() => setRemovingOrphan(o.hostName)} />
              </li>
            ))}
          </ul>
        </Section>
      )}

      <AgentsSection />

      <Confirm
        open={unbinding !== null}
        title={`Unbind ${unbinding}?`}
        body="Every key Headboard wrote on this server is removed on the agent's next sync. Binding it again needs a new approval."
        confirmLabel="Unbind"
        onConfirm={() => unbinding && unbind.mutate(unbinding)}
        onCancel={() => setUnbinding(null)}
        busy={unbind.isPending}
      />
      <Confirm
        open={removingOrphan !== null}
        title={`Remove ${removingOrphan}?`}
        body="Deletes its unix-user rows and binding from Headboard. Keys already written stay until the agent clears them."
        confirmLabel="Remove"
        onConfirm={() => removingOrphan && removeOrphan.mutate(removingOrphan)}
        onCancel={() => setRemovingOrphan(null)}
        busy={removeOrphan.isPending}
      />
    </div>
  )
}

export function ServerCard({
  server,
  users,
  onSetRow,
  onApprove,
  onUnbind,
  highlighted = false,
  open = true,
  onToggle,
  rowFailure = null,
}: {
  server: SshServer
  users: User[]
  /** The last save on this server that did not stick, shown on its row. */
  rowFailure?: { unixUser: string; message: string } | null
  /** Shows the unix-user editor; the collapsed row is a one-line summary. */
  open?: boolean
  onToggle?: () => void
  onSetRow: (unixUser: string, ids: number[]) => void
  onApprove: (agentId: number, ref: string) => void
  onUnbind: () => void
  /** Arrived here from the needs list for this server. */
  highlighted?: boolean
}) {
  const tokens = useMemo(() => userTokens(users), [users])
  const [newUnixUser, setNewUnixUser] = useState('')
  const [pending, setPending] = useState<string[]>([])
  const [removing, setRemoving] = useState<string | null>(null)
  const rows = visibleRows(server.rows, pending)
  const removingRow = rows.find((r) => r.unixUser === removing)
  const unixProblem = unixUserProblem(newUnixUser, rows.map((r) => r.unixUser))
  const b = server.binding
  const ambiguous = server.suggestions.some((s) => s.ambiguous)
  const issues = serverIssues(server)
  // Counts, not names: a row can hold many people. The full list is the tooltip.
  const summary =
    server.rows.length === 0 ? 'No unix users' : server.rows.map((r) => `${r.unixUser} → ${r.users.length}`).join(' · ')
  const summaryTitle = server.rows.map((r) => `${r.unixUser}: ${r.users.map((u) => u.name).join(', ') || 'nobody'}`).join('\n')

  return (
    <article
      id={`server-${server.name}`}
      className={cn('scroll-mt-24 transition-colors', highlighted && 'bg-attention/5 ring-2 ring-inset ring-attention')}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 sm:px-4">
        <button
          type="button"
          aria-expanded={open}
          onClick={onToggle}
          className="-my-1 flex min-h-11 min-w-0 flex-1 basis-64 items-center gap-3 rounded-lg py-1 text-left"
        >
          <ChevronRight
            aria-hidden
            className={cn('size-4 shrink-0 text-muted-foreground transition-transform duration-150', open && 'rotate-90')}
            strokeWidth={1.5}
          />
          <span
            aria-hidden
            className={cn(
              'grid size-9 shrink-0 place-items-center rounded-full',
              !b ? 'bg-surface-2 text-muted-foreground' : b.state === 'active' ? 'bg-accent-500/12 text-accent-700 dark:text-accent-400' : 'bg-danger/10 text-danger',
            )}
          >
            <Server className="size-4" strokeWidth={1.6} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="flex min-w-0 items-baseline gap-2">
              <h2 className="truncate text-sm font-semibold" title={server.name}>{server.name}</h2>
              <span className="shrink-0 font-mono text-xs tabular-nums text-muted-foreground">{server.ip}</span>
              {b && <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">CT {b.targetRef}</span>}
            </span>
            <span className="block truncate text-xs text-muted-foreground" title={summaryTitle || undefined}>{summary}</span>
          </span>
        </button>
        <div className="ml-auto flex items-center gap-2 pl-7 sm:pl-0">
          {issues > 0 && <Badge tone="warn">{issues} to fix</Badge>}
          {b ? (
            <>
              <Status ok={b.state === 'active'} bad={b.state !== 'active'} label={b.state === 'active' ? 'active' : 'suspended'} />
              {b.state === 'suspended' && b.reapprovable && (
                <Button icon={Link2} onClick={() => onApprove(b.agentId, b.targetRef)}>Re-approve</Button>
              )}
            </>
          ) : ambiguous ? (
            <Status ok={false} bad label="conflict" />
          ) : server.suggestions.length === 1 ? (
            <Button variant="primary" icon={Link2} onClick={() => onApprove(server.suggestions[0].agentId, server.suggestions[0].targetRef)}>
              Approve
            </Button>
          ) : (
            <Status ok={false} label="not bound" />
          )}
          {b && <Menu label={`More actions for ${server.name}`} items={[{ label: 'Unbind', icon: Link2Off, danger: true, onSelect: onUnbind }]} />}
        </div>
      </div>

      {open && (
        <div className="space-y-3 border-t border-border bg-surface-2/40 px-3 py-4 sm:px-4 sm:pl-[4.25rem]">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
            <Mono value={server.ip} />
            {b ? (
              <span className="text-muted-foreground">{b.agentName} / CT {b.targetRef}</span>
            ) : ambiguous ? (
              <span className="text-danger">
                Two targets report this IP:{' '}
                {server.suggestions.map((s) => `${s.agentName} / CT ${s.targetRef} (${s.hostname})`).join(', ')}. Fix the
                duplicate before approving.
              </span>
            ) : server.suggestions.length === 1 ? (
              <span className="text-muted-foreground">
                Reported by {server.suggestions[0].agentName} / CT {server.suggestions[0].targetRef} ({server.suggestions[0].hostname})
              </span>
            ) : (
              <span className="text-muted-foreground">No agent has reported this IP yet.</span>
            )}
          </div>

          {b?.state === 'suspended' && (
            <p className="flex gap-2.5 rounded-lg bg-surface-2 px-3 py-2.5 text-sm text-muted-foreground">
              <Info aria-hidden className="mt-0.5 size-4 shrink-0" strokeWidth={1.6} />
              <span>
                The approved IP was {b.approvedIp}. Nothing is written or cleared until someone with SSH access re-approves.
                {!b.reapprovable && ` Waiting for ${b.agentName} to report CT ${b.targetRef} at ${server.ip}; or unbind it.`}
              </span>
            </p>
          )}

          <div className="space-y-3">
            {rows.length === 0 ? (
              <p className="rounded-lg border border-dashed border-border px-4 py-4 text-center text-sm text-muted-foreground">
                No unix users yet. Add one below, then choose who may log in as it.
              </p>
            ) : (
              <div className="divide-y divide-border rounded-lg border border-border bg-surface-1">
                {rows.map((r) => (
                  <div key={r.unixUser} className="grid gap-2 px-3 py-3 sm:grid-cols-[10rem_1fr] sm:items-start">
                    <div className="flex items-center gap-2 sm:pt-0.5">
                      <Mono value={r.unixUser} />
                      {r.unixUser === 'root' && <Badge tone="danger">root login</Badge>}
                      {/* An unsaved row only lives in this card; a saved one takes away access, so it asks. */}
                      <IconButton
                        icon={Trash2}
                        variant="danger"
                        label={`Remove ${r.unixUser} from ${server.name}`}
                        className="ml-auto"
                        onClick={() => (r.pending ? setPending(pending.filter((u) => u !== r.unixUser)) : setRemoving(r.unixUser))}
                      />
                    </div>
                    <div>
                      <TagSelector
                        tags={pickableTokens(tokens, users)}
                        value={r.users.map((u) => tokenFor(tokens, u.id))}
                        onChange={(next) => onSetRow(r.unixUser, idsFromTokens(tokens, next))}
                        placeholder="Add a person…"
                        searchLabel={`Find people for ${r.unixUser}`}
                        emptyHint="Nobody has an SSH key yet. Add one from People, on the person's sheet."
                      />
                      <div className="mt-1 flex flex-wrap gap-2 text-xs text-muted-foreground">
                        {rowFailure?.unixUser === r.unixUser ? (
                          <span role="alert" className="text-danger">{rowFailure.message}</span>
                        ) : (
                          r.pending && <span>Not saved yet: the row is saved when you add a person (it asks for your sudo PIN).</span>
                        )}
                        {r.users.filter((u) => u.keys === 0 && !u.missing).map((u) => (
                          <span key={u.id}>{u.name} has no keys</span>
                        ))}
                        {r.users.filter((u) => u.missing).map((u) => (
                          <span key={u.id} className="text-danger">user #{u.id} no longer exists</span>
                        ))}
                        {r.warnings.map((w, i) => (
                          <span key={`${i}-${w}`} className="text-danger">{w}</span>
                        ))}
                        {otherKeysNote(r.otherKeys) && (
                          <span className="inline-flex items-center gap-1 text-warn">
                            {otherKeysNote(r.otherKeys)}
                            <Tip label="About keys not managed here" content="This account's authorized_keys holds keys Headboard did not write. Removing people here does not remove those: they stay until someone deletes them on the server." />
                          </span>
                        )}
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}

            <div className="flex gap-2">
              <Input aria-label="New unix user" value={newUnixUser} onChange={setNewUnixUser} placeholder="unix user, e.g. deploy" className="min-w-0 flex-1" />
              <Button
                icon={Plus}
                disabled={newUnixUser === '' || unixProblem !== null}
                onClick={() => {
                  setPending([...pending, newUnixUser])
                  setNewUnixUser('')
                }}
              >
                Unix user
              </Button>
            </div>
            {unixProblem && <p className="text-xs text-danger">{unixProblem}</p>}
          </div>

          {server.pendingClears.length > 0 &&
            (server.binding?.state === 'suspended' ? (
              <p className="flex items-start gap-2 text-sm text-warn">
                <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" strokeWidth={1.6} />
                Not removed yet, server suspended: {server.pendingClears.join(', ')}. Re-approve or unbind to remove.
              </p>
            ) : (
              <p className="text-xs text-muted-foreground">Clearing: {server.pendingClears.join(', ')}</p>
            ))}
        </div>
      )}
      <Confirm
        open={removingRow !== undefined}
        title={`Remove ${removing} from ${server.name}?`}
        body={
          removingRow && removingRow.users.length > 0
            ? `${removingRow.users.map((u) => u.name).join(', ')} will no longer be able to log in as ${removing}. Their keys are cleared on the agent's next sync.`
            : `Nobody will be able to log in as ${removing}.`
        }
        confirmLabel="Remove"
        onConfirm={() => {
          // Also forget it locally: a row added in this card stays in `pending`
          // and would come back as an unsaved row once the server drops it.
          if (removing) {
            onSetRow(removing, [])
            setPending(pending.filter((u) => u !== removing))
          }
          setRemoving(null)
        }}
        onCancel={() => setRemoving(null)}
      />
    </article>
  )
}

export function AgentsSection() {
  const qc = useQueryClient()
  const toast = useToast()
  const agents = useQuery({ queryKey: ['ssh-agents'], queryFn: api.sshAgents, refetchInterval: 15000 })
  const reg = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  // The name being typed; null while the Add agent dialog is closed.
  const [name, setNameState] = useState<string | null>(null)
  const typed = name ?? ''
  usePageAction({ 'add-agent': () => setNameState('') })
  const [token, setToken] = useState<{ agent: string; token: string } | null>(null)
  const [revoking, setRevoking] = useState<SshAgent | null>(null)
  const [rotating, setRotating] = useState<SshAgent | null>(null)
  const [updating, setUpdating] = useState<SshAgent | null>(null)
  const [refused, setRefused] = useState<{ agent: SshAgent; message: string } | null>(null)
  const [cleanup, setCleanup] = useState<string[]>(loadCleanup)

  const keepCleanup = (cmds: string[]) => {
    saveCleanup(cmds)
    setCleanup(cmds)
  }

  const refresh = () => void qc.invalidateQueries({ queryKey: ['ssh-agents'] })

  const create = useMutation({
    mutationFn: () => api.createSshAgent(typed.trim()),
    onSuccess: (r) => { setToken({ agent: r.agent.name, token: r.token }); setNameState(null); refresh() },
    // shown under the field, where it stays until the name changes
  })
  const setName = (v: string | null) => {
    setNameState(v)
    if (create.error) create.reset()
  }
  // The local rule first; else what the server said about the value it got.
  const nameProblem = agentNameProblem(typed.trim()) ?? fieldProblem(create.error, 'name', typed.trim())
  const rotate = useMutation({
    mutationFn: (a: SshAgent) => api.rotateSshAgent(a.id).then((r) => ({ agent: a.name, token: r.token })),
    onSuccess: (t) => { setToken(t); setRotating(null) },
    onError: (err) => { setRotating(null); toast.error(err) },
  })
  const update = useMutation({
    mutationFn: (a: SshAgent) => api.updateSshAgent(a.id),
    onSuccess: (_, a) => { toast.ok(`Asked ${a.name} to update`); setUpdating(null); refresh() },
    onError: (err) => { setUpdating(null); toast.error(err) },
  })
  const revoke = useMutation({
    mutationFn: (v: { agent: SshAgent; force: boolean }) => api.revokeSshAgent(v.agent.id, v.force),
    onSuccess: (r, v) => {
      toast.ok(`Revoked ${v.agent.name}`)
      if (r.cleanup.length > 0) keepCleanup(r.cleanup)
      setRevoking(null)
      setRefused(null)
      refresh()
      // Its bindings are gone with it; the server cards above must not keep
      // offering Unbind or Approve against an agent that no longer exists.
      void qc.invalidateQueries({ queryKey: ['ssh-access'] })
    },
    onError: (err, v) => {
      setRevoking(null)
      const message = revokeRefusal(err)
      if (message) setRefused({ agent: v.agent, message })
      else toast.error(err)
    },
  })

  const url = headboardUrl()

  return (
    <Section
      title="Agents"
      tip={<Tip label="About agents" content="One agent per Proxmox host or plain server. An agent on a Proxmox host writes keys into every container. A normal tailnet device still needs only tailscale up." />}
      actions={<Button icon={Plus} onClick={() => setName('')}>Add agent</Button>}
    >
      <div className="space-y-4">
        {agents.error ? <ErrorNote error={agents.error} /> : null}

        <ul className="divide-y divide-border rounded-xl border border-border bg-surface-1">
          {agents.data?.agents.map((a) => (
            <li key={a.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 text-sm">
              <span className="font-mono font-medium">{a.name}</span>
              <Status ok={a.online} label={a.online ? 'online' : a.mode ? 'offline' : 'never connected'} />
              {a.mode && <Badge tone="neutral">{a.mode}</Badge>}
              {a.version && !a.versionMatch && <Badge tone="danger">agent {a.version} ≠ Headboard</Badge>}
              {a.updateRequested && <Badge tone="warn">updating</Badge>}
              {/* A never-connected agent has nothing to count; its status already says so. */}
              {(a.lastSeenAt || a.discovered.length > 0) && (
                <span className="inline-flex items-center gap-3 text-xs text-muted-foreground tabular-nums">
                  <span
                    className="inline-flex items-center gap-1"
                    title={`Writes keys to ${countOf(a.bindings, 'server')} of the ${a.discovered.length} it found`}
                    aria-label={`Writes keys to ${countOf(a.bindings, 'server')} of the ${a.discovered.length} it found`}
                  >
                    <Server aria-hidden className="size-3.5" strokeWidth={1.7} />
                    {a.bindings}/{a.discovered.length}
                  </span>
                  {a.lastSeenAt && (
                    <span className="inline-flex items-center gap-1" title={`Last seen ${new Date(a.lastSeenAt).toLocaleString()}`}>
                      <Clock aria-hidden className="size-3.5" strokeWidth={1.7} />
                      {seenAgo(a.lastSeenAt)}
                    </span>
                  )}
                  {a.pendingClears > 0 && (
                    <span title={`${countOf(a.pendingClears, 'key removal')} waiting for the agent to connect`}>
                      <Badge tone="warn">{a.pendingClears} pending</Badge>
                    </span>
                  )}
                </span>
              )}
              <Menu
                label={`Actions for agent ${a.name}`}
                className="ml-auto"
                items={[
                  // Offered only to an agent that is behind this Headboard.
                  ...(a.version && !a.versionMatch
                    ? [{ label: 'Update agent', icon: ArrowUpCircle, disabled: agentUpdateBlock(a) !== null, hint: agentUpdateBlock(a) ?? undefined, onSelect: () => setUpdating(a) }]
                    : []),
                  { label: 'Rotate token', icon: RotateCw, onSelect: () => setRotating(a) },
                  { label: 'Revoke', icon: Trash2, danger: true, separated: true, onSelect: () => setRevoking(a) },
                ]}
              />
              {a.warnings.length > 0 && (
                <ul className="w-full space-y-0.5 text-xs text-danger">
                  {a.warnings.map((w, i) => (
                    <li key={`${i}-${w.ref}-${w.unix_user ?? ''}`}>
                      {w.ref === 'self' ? 'this host' : `CT ${w.ref}`}
                      {w.unix_user ? ` ${w.unix_user}` : ''}: {w.message}
                    </li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ul>

        {refused && (
          <div className="space-y-2 rounded-lg border border-danger/40 bg-danger/5 p-3 text-sm">
            <p>
              <strong>{refused.agent.name}</strong> was not revoked: {refused.message}.
            </p>
            <p className="text-xs text-muted-foreground">
              Forcing leaves the keys it wrote on the servers; you will get commands to remove them by hand.
            </p>
            <div className="flex gap-2">
              <Button variant="danger-solid" icon={Trash2} disabled={revoke.isPending} onClick={() => revoke.mutate({ agent: refused.agent, force: true })}>
                Force revoke
              </Button>
              <Button variant="ghost" onClick={() => setRefused(null)}>Cancel</Button>
            </div>
          </div>
        )}

        {cleanup.length > 0 && (
          <div className="space-y-2">
            <p className="text-sm">Run these to remove keys the revoked agent had written:</p>
            {cleanup.map((c) => <Mono key={c} value={c} />)}
            <Button variant="ghost" onClick={() => keepCleanup([])}>I ran these</Button>
          </div>
        )}
      </div>

      <Modal
        open={name !== null}
        onClose={() => setName(null)}
        title="Add an agent"
        description="One agent per Proxmox host or plain server. You get its token and install commands next."
        icon={Server}
        onSubmit={() => {
          if (typed.trim() !== '' && !nameProblem && !create.isPending) create.mutate()
        }}
        footer={
          <>
            <Button onClick={() => setName(null)}>Cancel</Button>
            <Button type="submit" variant="primary" icon={Plus} disabled={typed.trim() === '' || nameProblem !== null || create.isPending}>
              {create.isPending ? 'Adding…' : 'Add agent'}
            </Button>
          </>
        }
      >
        {create.error && !fieldProblem(create.error, 'name', typed.trim()) ? <ErrorNote error={create.error} /> : null}
        <FormField label="Agent name" hint={AGENT_NAME_RULE} error={nameProblem ? `Not a valid agent name: ${nameProblem}.` : null}>
          <Input invalid={nameProblem !== null} value={typed} onChange={setName} placeholder="e.g. pve1" className="w-full font-mono" />
        </FormField>
      </Modal>

      <Modal
        open={token !== null}
        onClose={() => setToken(null)}
        dismissible={false}
        size="lg"
        title={`Token for ${token?.agent ?? 'the agent'}`}
        description="Shown once. The installer asks for it; it is not part of the last command."
        icon={KeyRound}
        footer={<Button variant="primary" icon={Check} onClick={() => setToken(null)}>I saved the token</Button>}
      >
        {token && (
          <>
            <div className="flex items-center gap-2 rounded-lg bg-surface-2 p-2">
              <code className="min-w-0 flex-1 select-all break-all font-mono text-xs">{token.token}</code>
              {/* Labelled, or the copy tooltip would show the token itself. */}
              <Mono compact value={token.token} label="agent token" className="shrink-0 bg-surface-1" />
            </div>
            {insecureInstallUrl(url) && (
              <p className="text-xs text-danger">
                Headboard is reached over {new URL(url).protocol.replace(':', '')}, not https. The installer and agent
                refuse that; publish Headboard behind https before running these commands.
              </p>
            )}
            <CommandCard
              title="Install on the Proxmox host or server"
              description="One command, token included. Run it where the agent should live."
              command={sshAgentOneLiner(url, token.token)}
              note="Run as root in bash. It turns off history for that shell so the token is not saved to .bash_history; rotate the token if it was saved anyway."
            />
            {reg.data?.headscalePublicUrl && (
              <CommandCard
                title="New machine"
                description="Joins the tailnet (an admin approves the registration), then installs the agent."
                command={sshNewMachineCommand(reg.data.headscalePublicUrl, url)}
                note="Run as root on the Proxmox host or server."
              />
            )}
            <CommandCard
              title="Without the token in the command"
              description="Installs the agent and asks for the token on the terminal."
              command={sshAgentInstallCommand(url)}
              note="Run as root. Headboard must be reached over https."
            />
          </>
        )}
      </Modal>

      <Confirm
        open={updating !== null}
        title={`Update ${updating?.name}?`}
        body="The agent downloads the version this Headboard serves, checks that it runs, and restarts. Keys already on its servers stay in place."
        confirmLabel="Update agent"
        onConfirm={() => updating && update.mutate(updating)}
        onCancel={() => setUpdating(null)}
        busy={update.isPending}
      />
      <Confirm
        open={revoking !== null}
        title={`Revoke ${revoking?.name}?`}
        body="The agent stops syncing. Headboard refuses while it still has bound servers or keys waiting to be cleared."
        confirmLabel="Revoke"
        onConfirm={() => revoking && revoke.mutate({ agent: revoking, force: false })}
        onCancel={() => setRevoking(null)}
        busy={revoke.isPending}
      />
      <Confirm
        open={rotating !== null}
        title={`Rotate the token for ${rotating?.name}?`}
        body="The current token stops working at once. The agent stays offline until you reinstall it with the new token."
        confirmLabel="Rotate token"
        onConfirm={() => rotating && rotate.mutate(rotating)}
        onCancel={() => setRotating(null)}
        busy={rotate.isPending}
      />
    </Section>
  )
}
