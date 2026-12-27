import { useEffect, type ReactNode } from 'react'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { CircleCheck, ChevronRight } from 'lucide-react'
import { api, type AppNotification, type AuditEntry, type Device, type Health, type Me } from '../lib/api'
import { Link } from '../lib/router'
import { NeedsList } from '../components/NeedsList'
import { ErrorNote } from '../components/ui'
import { Tip } from '../components/Tip'
import { Skeleton } from '../components/Skeleton'
import { HealthWord } from '../components/shell/HealthWord'
import { connectionPresentation } from '../lib/headscaleConnection'
import { describeEntry } from '../lib/activity'
import { SEVERITY, shortTime } from '../lib/notifications'
import { seenAgo } from '../lib/seenAgo'
import { isConnectionNotice, type NeedItem } from '../lib/needs'
import { cn } from '../lib/cn'
import { BarList, Donut, StackedColumns } from '../components/charts'
import { dayTick, fillDays, fleetShares, lastSeenBuckets, niceMax, versionCounts } from '../lib/reports'
import { clientVersionIssue } from '../lib/clientVersion'
import {
  EXPIRING_DAYS,
  RECENT_ACTIVITY,
  SHORT_LIST,
  countTone,
  dashboardCards,
  deviceStats,
  expiresIn,
  headboardKey,
  openNotifications,
  peopleStats,
  userStats,
  type Tone,
  offlineServersNote,
} from '../lib/dashboard'

/** How far back the activity chart looks. */
const REPORT_DAYS = 14

const linkText = 'font-medium text-accent-700 underline-offset-4 hover:underline dark:text-accent-400'
const frame = 'overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card'

/**
 * The admin dashboard. Every card asks only for what the role may read, and
 * each one loads, fails and stays empty on its own, so one failing call never
 * blanks the page. Devices and notifications refresh with the live stream like
 * the other pages; accounts, keys and the audit log poll.
 */
export function Dashboard({ me, needs, health, healthUnavailable }: { me: Me; needs: NeedItem[]; health?: Health; healthUnavailable: boolean }) {
  const cards = dashboardCards(me.capabilities)
  const now = Date.now()

  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices, enabled: cards.devices })
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: api.accounts, enabled: cards.people, refetchInterval: 15000 })
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers, enabled: cards.people, refetchInterval: 60000 })
  // Hourly while it answers; after a failure (Headscale down or erroring) try
  // again every 15 s so the tile recovers with Headscale, like the others do.
  const apiKeys = useQuery({
    queryKey: ['api-keys'], queryFn: api.apiKeys, enabled: cards.apiKey,
    refetchInterval: (q) => (q.state.status === 'error' ? 15_000 : 3_600_000),
  })
  const reminder = useQuery({ queryKey: ['key-reminder'], queryFn: api.keyReminder, enabled: cards.email })
  const audit = useQuery({ queryKey: ['audit', 'dashboard'], queryFn: () => api.audit({}), enabled: cards.activity, refetchInterval: 30000 })
  const notes = useQuery({ queryKey: ['notifications', 'dashboard'], queryFn: () => api.notifications({}), enabled: cards.notifications })
  const daily = useQuery({ queryKey: ['audit', 'daily', REPORT_DAYS], queryFn: () => api.auditDaily(REPORT_DAYS), enabled: cards.activity, refetchInterval: 60_000 })

  const stats = devices.data ? deviceStats(devices.data.devices, now) : null
  const people = accounts.data ? peopleStats(accounts.data.accounts) : null
  const owners = users.data ? userStats(users.data.users) : null
  const key = apiKeys.data ? headboardKey(apiKeys.data.keys, now) : null
  const conn = healthUnavailable ? connectionPresentation({ headscaleState: 'unavailable' }) : connectionPresentation(health)

  // When Headscale comes back, a key list that failed while it was away is
  // fetched again at once rather than at the next retry.
  const connected = conn.tone === 'connected'
  const { isError: keysFailed, refetch: refetchKeys } = apiKeys
  useEffect(() => {
    if (connected && keysFailed) void refetchKeys()
  }, [connected, keysFailed, refetchKeys])

  // An outage is a status, not something waiting on the reader.
  const connection = needs.filter(isConnectionNotice)
  const todo = needs.filter((n) => !isConnectionNotice(n))

  return (
    // A column so the phone can put what needs acting on (offline servers,
    // expiring keys) above the status tiles; the desktop keeps the tiles first.
    <div className="flex flex-col gap-8">
      <header className="space-y-1">
        <h1 className="text-display font-semibold lg:text-page">Dashboard</h1>
        <p className="text-sm text-muted-foreground">What needs you, and how the tailnet is doing.</p>
      </header>

      <NeedsList items={connection} title="Headscale" id="dash-headscale" label="Headscale status" />

      {todo.length > 0 ? (
        <NeedsList items={todo} />
      ) : (
        <section aria-label="Needs you" className={cn(frame, 'flex items-center gap-3 px-4 py-3 text-sm')} data-testid="all-good">
          <CircleCheck aria-hidden className="size-5 shrink-0 text-ok" strokeWidth={1.5} />
          <span className="font-medium">Nothing is waiting on you.</span>
          <Tip
            label="What shows up here"
            content="Accounts and devices to approve, routes, expired keys, offline servers, pre-auth keys that enrol without approval, and Headscale problems you can fix."
          />
        </section>
      )}

      <section aria-labelledby="dash-status" className="space-y-3 max-md:order-1">
        <h2 id="dash-status" className="text-title text-foreground">Status</h2>
        <ul className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-4">
          {cards.devices && (
            <>
              <Tile
                label="Devices online"
                to="/devices?filter=online"
                query={devices}
                value={stats && `${stats.online} of ${stats.total}`}
                sub={stats ? `${stats.offline} offline` : undefined}
              />
              <Tile
                label="Important offline"
                to="/devices?filter=servers-offline"
                query={devices}
                value={stats?.offlineServers.length}
                tone={stats ? countTone(stats.offlineServers.length, 'danger') : undefined}
                sub={offlineServersNote(stats?.offlineServers.length, devices.data?.devices.filter((d) => d.important).length)}
              />
              <Tile
                label={`Keys expiring in ${EXPIRING_DAYS} days`}
                to="#dash-expiring"
                query={devices}
                value={stats?.expiring.length}
                tone={stats ? countTone(stats.expiring.length) : undefined}
                sub="device keys"
              />
            </>
          )}
          {cards.people && (
            <>
              <Tile
                label="Accounts"
                to="/people"
                query={accounts}
                value={people?.total}
                sub={people ? (people.pending ? `${people.pending} waiting for approval` : 'sign in to Headboard') : undefined}
                tone={people ? countTone(people.pending) : undefined}
              />
              <Tile
                label="Headscale users"
                to="/people"
                query={users}
                value={owners?.total}
                sub={owners ? `${owners.withDevices} own devices` : undefined}
              />
            </>
          )}
          <Tile
            label="Headscale"
            value={<HealthWord health={health} unavailable={healthUnavailable} />}
            sub={health ? `version ${health.headscaleServerVersion || 'unknown'}` : undefined}
            title={conn.title}
            loading={!health && !healthUnavailable}
            small
          />
          {cards.apiKey && (
            <Tile
              label="Headboard's API key"
              to="/keys#apikeys"
              query={apiKeys}
              value={key ? key.label : apiKeys.data ? 'not listed' : undefined}
              sub={key ? undefined : apiKeys.data ? 'the key Headboard uses is not in Headscale\'s list' : undefined}
              tone={key ? (key.state === 'expired' || key.state === 'urgent' ? 'danger' : key.state === 'soon' ? 'warn' : 'ok') : undefined}
              small
            />
          )}
          {cards.email && (
            <Tile
              label="E-mail notifications"
              to="/account?tab=notifications"
              query={reminder}
              value={reminder.data ? (reminder.data.enabled ? 'On' : 'Off') : undefined}
              sub={reminder.data ? (reminder.data.enabled ? `${reminder.data.recipients} ${reminder.data.recipients === 1 ? 'recipient' : 'recipients'}` : 'in-app only') : undefined}
              tone={reminder.data ? (!reminder.data.enabled || reminder.data.recipients === 0 ? 'warn' : 'ok') : undefined}
            />
          )}
        </ul>
      </section>

      {(cards.devices || cards.activity) && (
        <section aria-labelledby="dash-reports" className="space-y-3">
          <h2 id="dash-reports" className="text-title text-foreground">Reports</h2>
          <div className="grid gap-4 lg:grid-cols-2">
            {cards.devices && (
              <ChartCard title="Devices" note={devices.data ? `${devices.data.devices.length} in the tailnet` : undefined} to="/devices" query={devices}>
                {devices.data && <FleetChart devices={devices.data.devices} />}
              </ChartCard>
            )}
            {cards.activity && (
              <ChartCard title="Activity" note={`last ${REPORT_DAYS} days`} to="/activity" query={daily}>
                {daily.data && <ActivityChart days={fillDays(daily.data.days, REPORT_DAYS, now)} />}
              </ChartCard>
            )}
            {cards.devices && (
              <ChartCard title="Tailscale versions" note="devices per client version" to="/devices?sort=version" query={devices}>
                {devices.data && <VersionsChart devices={devices.data.devices} server={health?.headscaleServerVersion} />}
              </ChartCard>
            )}
            {cards.devices && (
              <ChartCard title="Last seen" note="how long since each device answered" to="/devices?sort=lastSeen" query={devices}>
                {devices.data && <BarList label="Devices by when they were last seen" rows={lastSeenBuckets(devices.data.devices, now)} />}
              </ChartCard>
            )}
          </div>
        </section>
      )}

      {cards.devices && (
        <div className="grid gap-8 lg:grid-cols-2">
          <ShortList
            id="dash-offline"
            title="Important devices offline"
            query={devices}
            rows={stats?.offlineServers}
            empty={devices.data?.devices.some((d) => d.important) ? 'Every important device is online.' : 'No device is marked important. Mark one on its page (More, Mark as important) to be told when it goes offline.'}
            seeAll="/devices?filter=servers-offline"
            render={(d) => <DeviceRow device={d} detail={d.lastSeen ? `last seen ${seenAgo(d.lastSeen)}` : 'never seen'} exact={d.lastSeen ? `Last seen ${new Date(d.lastSeen).toLocaleString()}` : undefined} tone="danger" />}
          />
          <ShortList
            id="dash-expiring"
            title={`Expiring within ${EXPIRING_DAYS} days`}
            query={devices}
            rows={stats?.expiring}
            empty="No device key expires this week."
            seeAll="/devices?filter=expiring"
            render={(d) => <DeviceRow device={d} detail={expiresIn(d.expiry ?? '', now)} tone="warn" />}
          />
        </div>
      )}

      {(cards.activity || cards.notifications) && (
        <div className="grid gap-8 lg:grid-cols-2 max-md:order-2">
          {cards.activity && (
            <ShortList
              id="dash-activity"
              title="Recent activity"
              query={audit}
              rows={audit.data?.entries.slice(0, RECENT_ACTIVITY)}
              max={RECENT_ACTIVITY}
              empty="Nothing has been changed through Headboard yet."
              seeAll="/activity"
              render={(e) => <ActivityRow entry={e} />}
            />
          )}
          {cards.notifications && (
            <ShortList
              id="dash-notifications"
              title="Open notifications"
              query={notes}
              rows={notes.data ? openNotifications(notes.data.notifications) : undefined}
              empty="No open notifications."
              seeAll="/notifications"
              render={(n) => <NotificationRow note={n} />}
            />
          )}
        </div>
      )}
    </div>
  )
}

const toneDot: Record<NonNullable<Tone>, string> = { ok: 'bg-ok', warn: 'bg-warn', danger: 'bg-danger' }

/** One number with a label; a link to the page with the detail when there is one. */
export function Tile({
  label,
  value,
  sub,
  to,
  tone,
  title,
  query,
  loading,
  small,
}: {
  label: string
  value?: ReactNode
  sub?: string
  to?: string
  tone?: Tone
  title?: string
  /** The query the value comes from: its loading and error states are the tile's. */
  query?: Pick<UseQueryResult, 'isPending' | 'isError' | 'error'>
  loading?: boolean
  /** A sentence rather than a number. */
  small?: boolean
}) {
  const failed = query?.isError
  const waiting = loading || (query?.isPending && !failed)

  const body = (
    <>
      <span className="block text-xs text-muted-foreground">{label}</span>
      {waiting ? (
        <Skeleton className="mt-2 h-7 w-16" />
      ) : failed ? (
        <span className="mt-1 block text-sm text-danger">Could not load</span>
      ) : (
        // Status is a dot beside the value (Dot And Label): colour never carries it alone.
        <span className={cn('mt-1 flex items-center gap-2 font-semibold tabular-nums', small ? 'text-base' : 'text-2xl')}>
          {tone && <span aria-hidden className={cn('size-2 shrink-0 rounded-full', toneDot[tone])} />}
          {value}
        </span>
      )}
      {sub && !waiting && !failed && <span className="mt-0.5 block text-xs text-muted-foreground">{sub}</span>}
    </>
  )

  const box = 'block h-full min-h-24 rounded-xl border border-border bg-surface-1 px-4 py-3 shadow-card'

  return (
    <li title={title}>
      {to?.startsWith('#') ? (
        // a list further down this page: a plain anchor scrolls to it
        <a href={to} className={cn(box, 'transition-colors hover:border-accent-500/40 hover:bg-surface-2')}>
          {body}
        </a>
      ) : to ? (
        <Link to={to} className={cn(box, 'transition-colors hover:border-accent-500/40 hover:bg-surface-2')}>
          {body}
        </Link>
      ) : (
        <div className={box}>{body}</div>
      )}
    </li>
  )
}

/** A titled list of at most SHORT_LIST rows, with its own loading, error and empty states. */
export function ShortList<T>({
  id,
  title,
  query,
  rows,
  render,
  empty,
  seeAll,
  max = SHORT_LIST,
}: {
  id: string
  title: string
  query: Pick<UseQueryResult, 'isPending' | 'isError' | 'error'>
  rows?: T[]
  render: (row: T) => ReactNode
  empty: string
  seeAll: string
  max?: number
}) {
  const total = rows?.length ?? 0

  return (
    <section id={id} aria-labelledby={`${id}-title`} className="min-w-0 scroll-mt-24 space-y-3">
      <div className="flex min-h-8 items-baseline justify-between gap-3">
        <h2 id={`${id}-title`} className="text-title text-foreground">
          {title}
          {total > max && <span className="ml-2 text-sm font-normal text-muted-foreground">{max} of {total}</span>}
        </h2>
        <Link to={seeAll} className={cn(linkText, 'inline-flex min-h-11 items-center text-sm md:min-h-6')}>
          See all<span className="sr-only"> {title.toLowerCase()}</span>
        </Link>
      </div>
      {query.isError ? (
        <ErrorNote error={query.error} />
      ) : query.isPending || !rows ? (
        <div className={cn(frame, 'space-y-3 p-4')} aria-busy="true">
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-4 w-1/2" />
          <Skeleton className="h-4 w-3/5" />
        </div>
      ) : rows.length === 0 ? (
        <p className={cn(frame, 'px-4 py-3 text-sm text-muted-foreground')}>{empty}</p>
      ) : (
        <ul className={cn(frame, 'divide-y divide-border')}>{rows.slice(0, max).map((r, i) => <li key={i}>{render(r)}</li>)}</ul>
      )}
    </section>
  )
}

/** `exact` is the precise time behind a relative detail: a hover tooltip, and read out with the row. */
function DeviceRow({ device, detail, exact, tone }: { device: Device; detail: string; exact?: string; tone: 'warn' | 'danger' }) {
  return (
    <Link to={`/devices?device=${device.id}`} title={exact} className="flex min-h-14 items-center gap-3 px-4 py-2.5 transition-colors hover:bg-surface-2">
      <span aria-hidden className={cn('size-2 shrink-0 rounded-full', tone === 'danger' ? 'bg-danger' : 'bg-attention')} />
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{device.name}</span>
        <span className="block truncate text-xs text-muted-foreground">
          {detail}
          {exact && <span className="sr-only"> ({exact})</span>}
          {device.owner ? ` · ${device.owner}` : ''}
        </span>
      </span>
      <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground" strokeWidth={1.5} />
    </Link>
  )
}

function ActivityRow({ entry }: { entry: AuditEntry }) {
  const d = describeEntry(entry)

  return (
    <div className="flex items-start gap-3 px-4 py-2.5 text-sm">
      <span className="min-w-0 flex-1">
        <span className="block break-words">
          <span className="font-medium">{d.actor}</span>{' '}
          <span className={cn(d.tone === 'danger' && 'text-danger', d.tone === 'warn' && 'text-warn')}>{d.text}</span>
        </span>
        {d.detail && <span className={cn('block truncate text-xs text-muted-foreground', d.mono && 'font-mono')}>{d.detail}</span>}
      </span>
      <time dateTime={entry.createdAt} className="shrink-0 text-xs text-muted-foreground">{shortTime(entry.createdAt)}</time>
    </div>
  )
}

function NotificationRow({ note }: { note: AppNotification }) {
  const sev = SEVERITY[note.severity]
  const inner = (
    <>
      <span aria-hidden className={cn('mt-1.5 size-2 shrink-0 rounded-full', sev.dot)} />
      <span className="min-w-0 flex-1">
        <span className="block break-words font-medium">{note.title}</span>
        <span className="block text-xs text-muted-foreground">
          <span className={sev.text}>{sev.label}</span> · {shortTime(note.lastSeen)}
          {note.occurrences > 1 ? ` · ${note.occurrences} times` : ''}
        </span>
      </span>
    </>
  )

  return note.link ? (
    <Link to={note.link} className="flex min-h-14 items-start gap-3 px-4 py-2.5 text-sm transition-colors hover:bg-surface-2">
      {inner}
    </Link>
  ) : (
    <div className="flex items-start gap-3 px-4 py-2.5 text-sm">{inner}</div>
  )
}

/** One chart in a framed card: a title, what it counts, a link to the list behind it, and its own loading and error state. */
function ChartCard({
  title,
  note,
  to,
  query,
  children,
}: {
  title: string
  note?: string
  to: string
  query: Pick<UseQueryResult, 'isPending' | 'isError' | 'error'>
  children: ReactNode
}) {
  return (
    <article className={cn(frame, 'flex min-w-0 flex-col gap-4 p-4')}>
      <header className="flex items-baseline justify-between gap-3">
        <h3 className="text-sm font-semibold">
          {title}
          {note && <span className="ml-2 font-normal text-muted-foreground">{note}</span>}
        </h3>
        <Link to={to} className={cn(linkText, 'inline-flex min-h-11 shrink-0 items-center text-sm md:min-h-6')}>
          Open<span className="sr-only"> {title.toLowerCase()}</span>
        </Link>
      </header>
      {query.isError ? (
        <ErrorNote error={query.error} />
      ) : query.isPending ? (
        <div className="space-y-3" aria-busy="true">
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : children}
    </article>
  )
}

/** Online, offline and key-expired devices as shares of the tailnet. Status colours, because these are states. */
function FleetChart({ devices }: { devices: Device[] }) {
  const [online, offline, expired] = fleetShares(devices)

  return (
    <Donut
      label={`${online.value} of ${devices.length} devices online, ${offline.value} offline, ${expired.value} with an expired key`}
      center={online.value}
      centerLabel={`of ${devices.length} online`}
      slices={[
        { ...online, color: 'var(--ok)', to: '/devices?filter=online' },
        { ...offline, color: 'var(--chart-absent)', to: '/devices?filter=offline' },
        { ...expired, color: 'var(--warn)', to: '/devices?filter=expired' },
      ]}
    />
  )
}

/** Changes, sign-ins and failed sign-ins per day. */
function ActivityChart({ days }: { days: { day: string; changes: number; signIns: number; failedSignIns: number }[] }) {
  const top = Math.max(0, ...days.map((d) => d.changes + d.signIns + d.failedSignIns))

  return (
    <StackedColumns
      label="Changes, sign-ins and failed sign-ins per day"
      max={niceMax(top)}
      series={[
        { id: 'changes', label: 'Changes', color: 'var(--chart-1)' },
        { id: 'signins', label: 'Sign-ins', color: 'var(--chart-2)' },
        { id: 'failed', label: 'Failed sign-ins', color: 'var(--chart-3)' },
      ]}
      columns={days.map((d) => ({ tick: dayTick(d.day), title: dayTick(d.day, true), values: [d.changes, d.signIns, d.failedSignIns] }))}
    />
  )
}

/** Devices per Tailscale version, newest first; a version Headscale cannot serve properly is flagged. */
function VersionsChart({ devices, server }: { devices: Device[]; server?: string }) {
  const rows = versionCounts(devices).map((r) => {
    const sample = devices.find((d) => d.clientVersion?.replace(/^v/, '').startsWith(`${r.id}.`))
    const issue = sample ? clientVersionIssue(sample.clientVersion, server) : null

    return { ...r, muted: r.id === 'unknown', flag: issue ? issue.detail : undefined }
  })

  if (rows.every((r) => r.id === 'unknown')) {
    return <p className="text-sm text-muted-foreground">No device reports its version yet. Headboard reads it from Headscale&apos;s debug server.</p>
  }

  return <BarList label="Devices per Tailscale version" rows={rows} mono />
}
