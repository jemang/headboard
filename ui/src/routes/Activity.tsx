import { useEffect, useState } from 'react'
import { ChipRadios } from '../components/ChipRadios'
import { useInfiniteQuery } from '@tanstack/react-query'
import { ChevronRight, History, KeyRound, KeySquare, Laptop, ListFilter, LogIn, Search, Settings2, ShieldCheck, Users, X } from 'lucide-react'
import { api, type AuditCategory, type AuditEntry } from '../lib/api'
import { changedFields, dayLabel, describeEntry, type Described } from '../lib/activity'
import { agentLabel, parseUserAgent } from '../lib/userAgent'
import { cn } from '../lib/cn'
import { Button, Empty, ErrorNote, Input, Modal } from '../components/ui'
import { Tip } from '../components/Tip'

const CHIPS: { id: AuditCategory; label: string }[] = [
  { id: '', label: 'All' },
  { id: 'devices', label: 'Devices' },
  { id: 'policy', label: 'Policy' },
  { id: 'people', label: 'People' },
  { id: 'keys', label: 'Keys' },
  { id: 'ssh', label: 'SSH' },
  { id: 'signin', label: 'Sign-ins' },
  { id: 'settings', label: 'Settings' },
]

const ICON: Record<Described['category'], typeof Laptop> = {
  devices: Laptop,
  policy: ShieldCheck,
  people: Users,
  keys: KeyRound,
  ssh: KeySquare,
  signin: LogIn,
  settings: Settings2,
}

const TONE: Record<Described['tone'], string> = {
  default: 'bg-accent-500/12 text-accent-700 dark:text-accent-400',
  warn: 'bg-attention/12 text-warn',
  danger: 'bg-danger/10 text-danger',
}

/** The /activity route: every change made through Headboard, newest first. */
export function Activity() {
  const [category, setCategory] = useState<AuditCategory>('')
  const [actor, setActor] = useState('')
  // What is typed, and what is searched: the query waits for a pause in typing.
  const [typed, setTyped] = useState('')
  const [search, setSearch] = useState('')
  useEffect(() => {
    const t = setTimeout(() => setSearch(typed.trim()), 250)

    return () => clearTimeout(t)
  }, [typed])
  const log = useInfiniteQuery({
    queryKey: ['audit', category, actor, search],
    queryFn: ({ pageParam }) => api.audit({ category, actor, search, before: pageParam || undefined }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next || undefined,
    refetchInterval: 30_000,
  })
  const entries = log.data?.pages.flatMap((p) => p.entries) ?? []
  const narrowed = category !== '' || actor !== '' || search !== ''

  return (
    <div className="space-y-6">
      <header>
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          Activity
          <Tip label="About Activity" content="Headscale keeps no history of its own, so changes made with the headscale command line do not appear here." />
        </h1>
        <p className="text-sm text-muted-foreground">Every change made through Headboard, and every sign-in, newest first.</p>
      </header>

      <div className="relative md:w-80">
        <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" strokeWidth={1.5} />
        <Input aria-label="Search activity" value={typed} onChange={setTyped} placeholder="Search person, target, action, IP or browser" className="w-full pl-9 pr-10" />
        {typed !== '' && (
          <button
            type="button"
            aria-label="Clear search"
            onClick={() => setTyped('')}
            className="absolute right-0 top-0 grid size-11 place-items-center rounded-lg text-muted-foreground hover:text-foreground md:size-9"
          >
            <X aria-hidden className="size-4" strokeWidth={1.75} />
          </button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <ChipRadios items={CHIPS} value={category} onChange={setCategory} />
        {actor && (
          <button
            type="button"
            onClick={() => setActor('')}
            aria-label={`Show everyone, not only ${actor}`}
            className="inline-flex h-11 max-w-full items-center gap-1.5 rounded-full border border-accent-500/50 bg-accent-500/15 pl-3 pr-2 text-sm font-medium text-accent-700 md:h-9 dark:text-accent-400"
          >
            <span className="truncate">by {actor}</span>
            <X aria-hidden className="size-4 shrink-0" strokeWidth={1.75} />
          </button>
        )}
      </div>

      {log.error && !log.data ? (
        <ErrorNote error={log.error} />
      ) : log.isPending ? (
        <p className="text-sm text-muted-foreground">Loading…</p>
      ) : entries.length === 0 ? (
        <Empty
          icon={History}
          title={narrowed ? 'Nothing matches' : 'No activity yet'}
          hint={narrowed ? (search ? `No record has “${search}” in its person, target, action, address or browser.` : 'Try another category, or show everyone.') : 'Changes and sign-ins appear here as they happen.'}
        />
      ) : (
        <ActivityList
          entries={entries}
          hasMore={log.hasNextPage}
          loadingMore={log.isFetchingNextPage}
          onMore={() => void log.fetchNextPage()}
          onActor={setActor}
        />
      )}
    </div>
  )
}

export function ActivityList({
  entries,
  hasMore,
  loadingMore,
  onMore,
  onActor,
  now,
}: {
  entries: AuditEntry[]
  hasMore: boolean
  loadingMore: boolean
  onMore: () => void
  onActor: (label: string) => void
  now?: Date
}) {
  const days: { label: string; entries: AuditEntry[] }[] = []
  for (const e of entries) {
    const label = dayLabel(e.createdAt, now)
    const last = days[days.length - 1]
    if (last?.label === label) last.entries.push(e)
    else days.push({ label, entries: [e] })
  }
  const [detail, setDetail] = useState<AuditEntry | null>(null)

  return (
    <div className="space-y-6">
      {days.map((day) => (
        <section key={day.label} aria-label={day.label} className="space-y-2">
          <h2 className="text-xs font-medium text-muted-foreground">{day.label}</h2>
          <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">
            {day.entries.map((e) => (
              <Row key={e.id} entry={e} onOpen={() => setDetail(e)} />
            ))}
          </ul>
        </section>
      ))}
      {hasMore && (
        <div className="flex justify-center">
          <Button onClick={onMore} disabled={loadingMore}>{loadingMore ? 'Loading…' : 'Load more'}</Button>
        </div>
      )}
      <ActivityDetail
        entry={detail}
        onClose={() => setDetail(null)}
        onActor={(label) => {
          setDetail(null)
          onActor(label)
        }}
      />
    </div>
  )
}

/** One record as a sentence; the whole row opens its detail. */
function Row({ entry, onOpen }: { entry: AuditEntry; onOpen: () => void }) {
  const d = describeEntry(entry)
  const Icon = ICON[d.category]
  const at = new Date(entry.createdAt)
  const agent = parseUserAgent(entry.userAgent)

  return (
    <li>
      <button
        type="button"
        aria-haspopup="dialog"
        onClick={onOpen}
        className="group flex w-full items-start gap-3 px-4 py-3 text-left transition-colors hover:bg-surface-2/60"
      >
        <span aria-hidden className={cn('mt-0.5 grid size-8 shrink-0 place-items-center rounded-full', TONE[d.tone])}>
          <Icon className="size-4" strokeWidth={1.6} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block break-words text-sm">
            <span className="font-medium">{d.actor}</span> {d.text}
          </span>
          {d.detail && <span className={cn('mt-0.5 block break-words text-xs text-muted-foreground', d.mono && 'font-mono')}>{d.detail}</span>}
        </span>
        <span className="shrink-0 text-right text-xs text-muted-foreground">
          <time dateTime={entry.createdAt} title={at.toLocaleString()}>
            {at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}
          </time>
          {entry.ip && <span className="mt-0.5 block font-mono">{entry.ip}</span>}
          {agent && <span className="mt-0.5 block max-md:hidden">{agentLabel(agent)}</span>}
        </span>
        <ChevronRight aria-hidden className="mt-1.5 size-4 shrink-0 text-muted-foreground/60 transition-colors group-hover:text-foreground" strokeWidth={1.5} />
      </button>
    </li>
  )
}

/** Everything one record holds: who, when, from where, the target, and what changed. */
function ActivityDetail({ entry, onClose, onActor }: { entry: AuditEntry | null; onClose: () => void; onActor: (label: string) => void }) {
  if (!entry) return null

  const d = describeEntry(entry)
  const at = new Date(entry.createdAt)
  // A masked or empty label names nobody, so there is no one to filter by.
  const filterable = entry.actorLabel !== '' && !entry.actorLabel.includes('***')
  const hasChange = entry.before !== undefined || entry.after !== undefined
  const changes = changedFields(entry.before, entry.after)
  const agent = parseUserAgent(entry.userAgent)

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title="Activity record"
      description={<><span className="font-medium text-foreground">{d.actor}</span> {d.text}</>}
      icon={ICON[d.category]}
      footer={
        <>
          {filterable && (
            <Button icon={ListFilter} onClick={() => onActor(entry.actorLabel)} className="mr-auto">Show only {d.actor}</Button>
          )}
          <Button onClick={onClose}>Close</Button>
        </>
      }
    >
      <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[7rem_1fr]">
        <dt className="text-muted-foreground">When</dt>
        <dd>{at.toLocaleString()}</dd>
        <dt className="text-muted-foreground">Who</dt>
        <dd className="break-all">{entry.actorLabel || d.actor}</dd>
        {entry.ip && (
          <>
            <dt className="text-muted-foreground">Address</dt>
            <dd className="font-mono text-xs leading-5">{entry.ip}</dd>
          </>
        )}
        {agent && (
          <>
            <dt className="text-muted-foreground">Browser</dt>
            <dd>{agent.browser}</dd>
            <dt className="text-muted-foreground">System</dt>
            <dd>{agent.os ? `${agent.os} · ${agent.device.toLowerCase()}` : agent.device}</dd>
            <dt className="text-muted-foreground">User agent</dt>
            <dd className="break-words font-mono text-xs leading-5 text-muted-foreground">{entry.userAgent}</dd>
          </>
        )}
        <dt className="text-muted-foreground">Action</dt>
        <dd className="font-mono text-xs leading-5">{entry.action}</dd>
        {(entry.targetLabel || entry.targetId) && (
          <>
            <dt className="text-muted-foreground">Target</dt>
            <dd className="break-all">
              {entry.targetLabel || entry.targetType}
              {entry.targetId && entry.targetId !== '0' && <span className="font-mono text-xs text-muted-foreground"> · {entry.targetType} #{entry.targetId}</span>}
            </dd>
          </>
        )}
        {d.detail && (
          <>
            <dt className="text-muted-foreground">Detail</dt>
            <dd className={cn('break-words', d.mono && 'font-mono text-xs leading-5')}>{d.detail}</dd>
          </>
        )}
      </dl>

      {changes.length > 0 && (
        <div>
          <h3 className="mb-1.5 text-sm font-medium">What changed</h3>
          <ul className="divide-y divide-border rounded-lg border border-border bg-surface-1 text-sm">
            {changes.map((c) => (
              <li key={c.key} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 break-words px-3 py-2">
                <span className="font-mono text-xs text-muted-foreground">{c.key}</span>
                <span className="text-muted-foreground line-through decoration-danger/60">{c.from || 'none'}</span>
                <span aria-hidden className="text-muted-foreground">→</span>
                <span className="font-medium">{c.to || 'none'}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {hasChange && (
        <div>
          <h3 className="mb-1.5 text-sm font-medium">Full record</h3>
          <div className="grid gap-3 text-xs md:grid-cols-2">
            <Snapshot label="Before" value={entry.before} />
            <Snapshot label="After" value={entry.after} />
          </div>
        </div>
      )}
    </Modal>
  )
}

function Snapshot({ label, value }: { label: string; value: unknown }) {
  return (
    <div className="min-w-0">
      <p className="mb-1 text-muted-foreground">{label}</p>
      <pre className="max-h-64 overflow-auto rounded-lg border border-border bg-surface-1 p-2 font-mono text-[0.6875rem] leading-relaxed">
        {value === undefined ? '—' : JSON.stringify(value, null, 2)}
      </pre>
    </div>
  )
}
