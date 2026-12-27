import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { ChipRadios } from '../components/ChipRadios'
import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type Device, type DeviceRules, type EffectiveRule, type Me } from '../lib/api'
import { Badge, Button, Confirm, Drawer, Empty, ErrorNote, FormField, Input, Menu, Modal, Mono, Section, Select, Status } from '../components/ui'
import { Cell, GroupBody, Row, SpanRow, Table } from '../components/Table'
import { CardList, ListRow } from '../components/ListRow'
import { HealthBand } from '../components/HealthBand'
import { NeedsList } from '../components/NeedsList'
import { Loading, Skeleton, SkeletonRows } from '../components/Skeleton'
import { useToast } from '../components/toastContext'
import { devicePulse } from '../lib/devicePulse'
import { accessibleDevices, ownedDevices, type AccessibleDevice } from '../lib/deviceAccess'
import { approveRoutes, revokeRoutes, routeSummary } from '../lib/deviceRouting'
import { boardGroups, boardRows, filterFromParam, FILTERS, groupOrderNote, initialSort, rememberSort, sortFromParam, SORTS, tagSuggestions, type DeviceFilter, type DeviceSort } from '../lib/board'
import type { NeedItem } from '../lib/needs'
import { Link } from '../lib/router'
import { useRouter } from '../lib/routerContext'
import { MD, XL, useMediaQuery } from '../lib/useMediaQuery'
import { useStatusFlips, type FlipField } from '../lib/statusFlip'
import { useHashScroll } from '../lib/useHashScroll'
import { FlipStatus } from '../components/FlipStatus'
import { Tip } from '../components/Tip'
import { Tabs } from '../components/Tabs'
import { Laptop, Search, Trash2, Pencil, TimerReset, Check, X, Tag, ArrowRightLeft, TriangleAlert, Star, StarOff, UserRound, ChevronRight } from 'lucide-react'
import { cn } from '../lib/cn'
import { expiresIn } from '../lib/dashboard'
import { clientVersionIssue, shortVersion, type ClientVersionIssue } from '../lib/clientVersion'
import { tagIssues, tagsToSave } from '../lib/tagEdit'
import { registrationIdHint } from '../lib/formHints'
import { reassignCommand } from '../lib/serverRegistrationCommand'
import { reassignBlocked, userOptionLabel } from '../lib/duplicateUserNames'
import { CHIP_REMOVE } from '../components/chipRemove'
import { seenAgo } from '../lib/seenAgo'
import { forgetDevice } from '../lib/forgetDevice'
import { useKeepRowFocus } from '../lib/keepRowFocus'
import { policyQuery } from '../lib/policyQuery'

export function Devices({ me, needs }: { me: Me; needs: NeedItem[] }) {
  const { search, navigate } = useRouter()
  const selected = Number(search.get('device')) || null
  const section = search.get('section')
  const qParam = search.get('q')
  const sortParam = search.get('sort')
  // ?q= fills the search box (People links an owner's device count here).
  const [query, setQuery] = useState(() => qParam ?? '')
  const [filter, setFilter] = useState<DeviceFilter>(() => filterFromParam(search.get('filter'), me.capabilities.includes('view:all')))
  // ?sort= wins; otherwise the sort this browser chose last time.
  const [sort, setSortState] = useState<DeviceSort>(() => initialSort(sortParam))
  const setSort = (next: DeviceSort) => {
    setSortState(next)
    rememberSort(next)
    // A choice made here replaces the link's ?sort=, so a reload keeps it.
    if (sortParam !== null) {
      const rest = new URLSearchParams(search)
      rest.delete('sort')
      navigate(`/devices${rest.size ? `?${rest}` : ''}`, { replace: true })
    }
  }

  // A new ?q= or ?sort= while the board is already open (the palette, a link).
  useEffect(() => {
    if (qParam !== null) setQuery(qParam)
  }, [qParam])
  useEffect(() => {
    const fromLink = sortFromParam(sortParam)
    if (fromLink) setSortState(fromLink)
  }, [sortParam])
  const wide = useMediaQuery(MD)

  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices })
  const health = useQuery({ queryKey: ['health'], queryFn: api.health })

  const admin = me.capabilities.includes('view:all')
  const all = useMemo(() => devices.data?.devices ?? [], [devices.data])
  const mine = useMemo(() => ownedDevices(all), [all])
  const policyQueries = useQueries({
    queries: !admin && me.linked
      ? mine.map((device) => ({ queryKey: ['device-rules', device.id], queryFn: () => api.deviceRules(device.id) }))
      : [],
  })
  const policyByDevice = useMemo(() => {
    const rules = new Map<number, DeviceRules>()
    for (const [index, q] of policyQueries.entries()) {
      if (q.data && mine[index]) rules.set(mine[index].id, q.data)
    }
    return rules
  }, [mine, policyQueries])
  const accessible = useMemo(() => accessibleDevices(mine, policyByDevice), [mine, policyByDevice])
  const pulse = devicePulse(admin ? all : mine)
  const flips = useStatusFlips(devices.data?.devices, me.user.id)

  const rows = useMemo(() => boardRows(all, query, filter, sort), [all, query, filter, sort])

  const accessibleRows = useMemo(() => {
    const q = query.trim().toLowerCase()
    return accessible.filter((device) => {
      if (filter === 'online' && !device.online) return false
      if (filter === 'offline' && device.online) return false
      if (q === '') return true

      return (
        device.name.toLowerCase().includes(q) ||
        (device.owner ?? '').toLowerCase().includes(q) ||
        device.ips.some((ip) => ip.includes(q)) ||
        device.sources.some((source) => source.toLowerCase().includes(q))
      )
    })
  }, [accessible, query, filter])
  const policyError = policyQueries.find((q) => q.error)?.error
  const policyPending = policyQueries.some((q) => q.isPending)

  // #needs is reached from the top bar and the health band.
  useHashScroll(needs.length)

  const open = (id: number) => navigate(`/devices?device=${id}`)
  const close = () => navigate('/devices', { replace: true })
  const filtered = query !== '' || filter !== 'all'
  // Only when Headboard can read client versions: a column of dashes says nothing.
  const versions = Boolean(devices.data?.clientVersions)
  const server = health.data?.headscaleServerVersion
  const missing = selected !== null && devices.isSuccess && !all.some((d) => d.id === selected)

  if (devices.error && !devices.data) return <ErrorNote error={devices.error} />

  return (
    <div className="space-y-5">
      <header>
        <h1 className="text-display font-semibold lg:text-page">Devices</h1>
        <p className="text-sm text-muted-foreground">
          {admin
            ? 'Every machine in the tailnet.'
            : 'The machines you own and the tailnet devices they can reach.'}
        </p>
      </header>

      {!me.linked && !admin && (
        <div className="rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm">
          Your account is not linked to a Headscale user yet, so there is nothing to show. An
          administrator has to link it.
        </div>
      )}

      {devices.data && (
        <HealthBand
          health={health.data}
          unavailable={health.isError}
          online={pulse.online}
          total={pulse.total}
          needCount={needs.length}
          updatedAt={devices.dataUpdatedAt}
        />
      )}

      <NeedsList items={needs} />

      {missing && (
        <div role="status" className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-surface-1 shadow-card px-4 py-3 text-sm">
          That device is no longer in the tailnet.
          <Link to="/devices" className="font-medium text-accent-700 underline-offset-4 hover:underline dark:text-accent-400">Back to devices</Link>
        </div>
      )}

      <FilterRow query={query} setQuery={setQuery} filter={filter} setFilter={setFilter} sort={sort} setSort={setSort} admin={admin} versions={versions} />

      {admin ? (
        <DeviceBoard rows={rows} sort={sort} flips={flips} wide={wide} pending={devices.isPending} filtered={filtered} onSelect={open} versions={versions} server={server} />
      ) : (
        <>
          <Section title="My devices" actions={<span className="text-xs text-muted-foreground">machines owned by you</span>}>
            <DeviceBoard
              rows={rows.filter((device) => device.mine)}
              sort={sort}
              versions={versions}
              server={server}
              headingLevel="h3"
              flips={flips}
              wide={wide}
              pending={devices.isPending}
              filtered={filtered}
              onSelect={open}
              emptyHint={me.linked ? undefined : UNLINKED_HINT}
            />
          </Section>
          <Section title="Devices I can access" actions={<span className="text-xs text-muted-foreground">based on active Grants</span>}>
            {policyError ? (
              <div className="space-y-2">
                <p className="text-sm text-muted-foreground">The live access view is unavailable because policy evaluation failed.</p>
                <ErrorNote error={policyError} />
              </div>
            ) : (
              <AccessibleBoard
                rows={accessibleRows}
                wide={wide}
                pending={devices.isPending || policyPending}
                filtered={filtered}
                hasOwnedDevices={mine.length > 0}
                unlinked={!me.linked}
              />
            )}
          </Section>
        </>
      )}

      <DeviceDrawer id={missing ? null : selected} section={section} me={me} onClose={close} />
    </div>
  )
}

function FilterRow({
  query,
  setQuery,
  filter,
  setFilter,
  sort,
  setSort,
  admin,
  versions,
}: {
  query: string
  setQuery: (v: string) => void
  filter: DeviceFilter
  setFilter: (f: DeviceFilter) => void
  sort: DeviceSort
  setSort: (s: DeviceSort) => void
  admin: boolean
  /** client versions are known, so sorting by them means something */
  versions: boolean
}) {
  // Members only see online/offline: routes, expiry and tags are operator facts.
  const chips = admin ? FILTERS : FILTERS.filter((f) => f.id === 'all' || f.id === 'online' || f.id === 'offline')

  return (
    // From md up: search and sort share a row, the chips get the full row
    // below, so eight chips never wrap unevenly beside the search box.
    <div className="flex flex-col gap-3 md:flex-row md:flex-wrap md:items-center">
      <div className="relative md:w-64">
        <Search
          aria-hidden
          className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
          strokeWidth={1.5}
        />
        <Input aria-label="Find a device" value={query} onChange={setQuery} placeholder="Find a device, owner, tag or IP" className="w-full pl-9" />
      </div>
      <div className="min-w-0 md:order-last md:basis-full">
        <ChipRadios items={chips} value={filter} onChange={setFilter} />
      </div>
      <div className="flex items-center gap-2 md:ml-auto">
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          Sort
          <Select value={sort} onChange={(v) => setSort(v as DeviceSort)} className="text-foreground">
            {SORTS.filter((o) => o.id !== 'version' || versions || sort === 'version').map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
          </Select>
        </label>
        {/* The choice is remembered, so going back to Default is one click. */}
        {sort !== 'default' && (
          <Button variant="ghost" onClick={() => setSort('default')}>Reset sort</Button>
        )}
      </div>
    </div>
  )
}

function lastSeen(d: Device) {
  if (d.online) return 'now'
  if (!d.lastSeen) return '—'

  return seenAgo(d.lastSeen)
}


const awaitingRoutes = (d: Device) => (d.advertisedRoutes ?? []).some((r) => !(d.approvedRoutes ?? []).includes(r))
const hasRoutes = (d: Device) => d.exitNode || (d.subnetRoutes ?? []).length > 0 || awaitingRoutes(d)

function RouteBadges({ d }: { d: Device }) {
  return (
    <>
      {d.exitNode && <Badge tone="accent">exit node</Badge>}
      {(d.subnetRoutes ?? []).map((r) => <Badge key={r}>{r}</Badge>)}
      {awaitingRoutes(d) && <Badge tone="warn">awaiting approval</Badge>}
    </>
  )
}

function DeviceBoard({
  rows,
  sort,
  flips,
  wide,
  pending,
  filtered,
  onSelect,
  headingLevel = 'h2',
  emptyHint = 'Enrol one from the Keys page to see it here.',
  versions = false,
  server,
}: {
  rows: Device[]
  sort: DeviceSort
  wide: boolean
  pending: boolean
  filtered: boolean
  onSelect: (id: number) => void
  flips: Map<number, { field: FlipField; key: number }>
  /** h3 when the board sits under a section title (a member's My devices). */
  headingLevel?: 'h2' | 'h3'
  /** What to do when there are none; an unlinked member cannot enrol yet. */
  emptyHint?: string
  /** client versions are known: show the Tailscale column */
  versions?: boolean
  /** the Headscale server version the client versions are judged against */
  server?: string
}) {
  const full = useMediaQuery(XL)
  const baseId = useId()
  const keepFocus = useKeepRowFocus()
  const empty = (
    <Empty
      icon={Laptop}
      title="No devices"
      hint={filtered ? 'Nothing matches the current filter.' : emptyHint}
    />
  )

  // Online first, then offline. A group the filter or search emptied is
  // hidden; with nothing narrowing the board an empty group says so in one line.
  const split = boardGroups(rows, sort)
  const groups = ([
    { key: 'online', online: true, rows: split.online, none: 'No devices online right now.' },
    { key: 'offline', online: false, rows: split.offline, none: 'Nothing is offline.' },
  ] as const).filter((g) => g.rows.length > 0 || !filtered)
  const title = (g: (typeof groups)[number]) => (
    <GroupTitle online={g.online} count={g.rows.length} note={groupOrderNote(sort, g.online, g.rows.length)} />
  )
  const status = (d: Device) => <FlipStatus online={d.online} expired={d.expired} flip={flips.get(d.id)?.field ?? null} flipKey={flips.get(d.id)?.key} />

  if (!wide) {
    if (pending) return <Loading label="Loading devices"><SkeletonRows rows={4} cols={1} /></Loading>
    if (rows.length === 0) return empty
    const Heading = headingLevel

    return (
      <div className="space-y-5" {...keepFocus}>
        {groups.map((g) => (
          <section key={g.key} data-group={g.key} aria-labelledby={`${baseId}-${g.key}`} className="space-y-2">
            <Heading id={`${baseId}-${g.key}`} tabIndex={-1} data-group-header className="px-1 text-sm font-semibold focus:outline-none">{title(g)}</Heading>
            {g.rows.length === 0 ? (
              <p className="px-1 text-sm text-muted-foreground">{g.none}</p>
            ) : (
              <CardList label={g.online ? 'Online devices' : 'Offline devices'}>
                {g.rows.map((d) => (
                  <ListRow
                    key={d.id}
                    title={<span className="inline-flex items-center gap-1.5">{d.name}{d.important && <ImportantMark />}</span>}
                    trailing={status(d)}
                    meta={<><span className="font-mono">{d.ips[0] ?? ''}</span> · {d.owner ?? 'tagged'}{versions && d.clientVersion && <> · <span className="font-mono">{shortVersion(d.clientVersion)}</span></>}{versions && <VersionIssue d={d} server={server} lead />}</>}
                    onOpen={() => onSelect(d.id)}
                    openLabel={`Open ${d.name}`}
                    rowKey={String(d.id)}
                    aside={d.ips[0] && <Mono compact value={d.ips[0]} label={`${d.name} address`} />}
                  />
                ))}
              </CardList>
            )}
          </section>
        ))}
      </div>
    )
  }

  // Between md and xl the sidebar leaves too little room for six columns;
  // routes and last seen stay in the sheet and the needs list there.
  // The Tailscale column shows at every table width: the version is the point,
  // not just the problem badge.
  const tailscale = versions ? ['Tailscale'] : []
  const cols = full
    ? ['Device', 'Status', 'Addresses', 'Owner', ...tailscale, 'Routes', 'Last seen']
    : ['Device', 'Status', 'Addresses', 'Owner', ...tailscale]

  if (pending || rows.length === 0) {
    return (
      <Table columns={cols}>
        <SpanRow columns={cols.length}>
          {pending ? (
            <Loading label="Loading devices">
              <SkeletonRows rows={4} cols={cols.length} />
            </Loading>
          ) : empty}
        </SpanRow>
      </Table>
    )
  }

  // One table with a titled body per group, so the columns line up across both.
  return (
    <div {...keepFocus}>
    <Table columns={cols} bodies>
      {groups.map((g) => (
        <GroupBody key={g.key} group={g.key} columns={cols.length} title={title(g)}>
          {g.rows.length === 0 ? (
            <tr className="border-t border-border">
              <td colSpan={cols.length} className="px-4 py-3 text-sm text-muted-foreground">{g.none}</td>
            </tr>
          ) : g.rows.map((d) => (
            <Row key={d.id} onClick={() => onSelect(d.id)} label={`Open ${d.name}`} rowKey={String(d.id)}>
              <Cell>
                <span className="flex items-center gap-1.5">
                  <button type="button" data-row-open aria-label={`Open ${d.name}`} className="block max-w-44 truncate text-left font-medium xl:max-w-52 2xl:max-w-64" title={d.name}>{d.name}</button>
                  {d.important && <ImportantMark />}
                </span>
                {((d.tags ?? []).length > 0 || (!full && hasRoutes(d))) && (
                  <div className="mt-1 flex max-w-64 flex-wrap gap-1">
                    {d.tags?.map((t) => <Badge key={t} tone="accent">{t}</Badge>)}
                    {/* No Routes column below xl, so route state rides under the name. */}
                    {!full && <RouteBadges d={d} />}
                  </div>
                )}
              </Cell>
              <Cell>{status(d)}</Cell>
              <Cell>
                {/* Copy buttons stop here so Enter or a click on them never opens the row. */}
                <div className="flex flex-col gap-0.5" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
                  {d.ips.map((ip) => <Mono key={ip} value={ip} />)}
                </div>
              </Cell>
              <Cell muted><div className="max-w-40 truncate xl:max-w-48 2xl:max-w-56" title={d.owner}>{d.owner ?? <span className="text-xs">tagged</span>}</div></Cell>
              {versions && <Cell><ClientVersion d={d} server={server} /></Cell>}
              {full && <Cell>
                <div className="flex flex-wrap gap-1">
                  <RouteBadges d={d} />
                </div>
              </Cell>}
              {full && <Cell muted>
                <span title={d.lastSeen ? new Date(d.lastSeen).toLocaleString() : undefined}>{lastSeen(d)}</span>
              </Cell>}
            </Row>
          ))}
        </GroupBody>
      ))}
    </Table>
    </div>
  )
}

/**
 * The release the client reported (full build on hover), with a warning icon
 * when this Headscale cannot serve it properly. The reason is in the icon's
 * tooltip; the drawer (`explain`) also writes it out.
 */
function ClientVersion({ d, server, explain }: { d: Device; server?: string; explain?: boolean }) {
  if (!d.clientVersion) return <span className="text-xs text-muted-foreground" title="This device has not reported a Tailscale version">—</span>
  const issue = clientVersionIssue(d.clientVersion, server)

  return (
    <span className="flex flex-col items-start gap-1">
      <span className="inline-flex items-center gap-1.5">
        <span className="font-mono text-xs" title={d.clientVersion}>{shortVersion(d.clientVersion)}</span>
        {issue && <IssueIcon issue={issue} />}
      </span>
      {explain && issue && <span className="text-xs text-muted-foreground">{issue.detail}</span>}
    </span>
  )
}

/** A warning icon whose tooltip names the problem and what to do. */
function IssueIcon({ issue }: { issue: ClientVersionIssue }) {
  return (
    <Tip
      label={issue.label}
      className={issue.tone === 'danger' ? 'text-danger hover:text-danger' : 'text-warn hover:text-warn'}
      content={
        <>
          <span className={cn('block font-medium', issue.tone === 'danger' ? 'text-danger' : 'text-warn')}>{issue.label}</span>
          {issue.detail}
        </>
      }
    >
      <TriangleAlert aria-hidden className="size-4" strokeWidth={1.75} />
    </Tip>
  )
}

/** The phone row's words for a version problem (no hover on touch); nothing otherwise. `lead` adds the " · ". */
function VersionIssue({ d, server, lead }: { d: Device; server?: string; lead?: boolean }) {
  const issue = clientVersionIssue(d.clientVersion, server)
  if (!issue) return null

  return (
    <>
      {lead && ' · '}
      <span title={issue.detail}><Badge tone={issue.tone}>{issue.label}</Badge></span>
    </>
  )
}

/** "● Online (8)": the dot-plus-label status vocabulary, with the count. */
function GroupTitle({ online, count, note }: { online: boolean; count: number; note?: string }) {
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2">
      <span aria-hidden className={cn('size-2 shrink-0 rounded-full', online ? 'bg-ok' : 'bg-muted-foreground/40')} />
      <span>{online ? 'Online' : 'Offline'}</span>
      <span className="font-normal tabular-nums text-muted-foreground">({count})</span>
      {note && <span className="text-xs font-normal text-muted-foreground">{note}</span>}
    </span>
  )
}

/** Agrees with the banner: an unlinked member waits for an admin, and cannot enrol yet. */
const UNLINKED_HINT = 'Your devices appear here once an administrator links your account.'

function AccessibleBoard({
  rows,
  wide,
  pending,
  filtered,
  hasOwnedDevices,
  unlinked = false,
}: {
  rows: AccessibleDevice[]
  wide: boolean
  pending: boolean
  filtered: boolean
  hasOwnedDevices: boolean
  unlinked?: boolean
}) {
  const baseId = useId()
  const empty = (
    <Empty
      icon={Laptop}
      title="No accessible devices"
      hint={filtered ? 'Nothing matches the current filter.' : unlinked ? UNLINKED_HINT : hasOwnedDevices ? 'The active Grants do not expose other tailnet devices.' : 'Enrol a device to see what it can access.'}
    />
  )

  // The same Online / Offline split as My devices, by name: Headscale's peer
  // list carries no last-seen time to order the offline group by.
  const groups = ([
    { key: 'online', online: true, rows: rows.filter((d) => d.online), none: 'None of these is online right now.' },
    { key: 'offline', online: false, rows: rows.filter((d) => !d.online), none: 'Nothing is offline.' },
  ] as const).filter((g) => g.rows.length > 0 || !filtered)

  if (!wide) {
    if (pending) return <Loading label="Calculating device access"><SkeletonRows rows={3} cols={1} /></Loading>
    if (rows.length === 0) return empty

    // The source devices stay on the row: a phone may reach a peer that the
    // laptop cannot, so a source-free list would be misleading.
    return (
      <div className="space-y-5">
        {groups.map((g) => (
          <section key={g.key} aria-labelledby={`${baseId}-${g.key}`} className="space-y-2">
            <h3 id={`${baseId}-${g.key}`} className="px-1 text-sm font-semibold"><GroupTitle online={g.online} count={g.rows.length} /></h3>
            {g.rows.length === 0 ? (
              <p className="px-1 text-sm text-muted-foreground">{g.none}</p>
            ) : (
              <CardList label={g.online ? 'Online devices I can access' : 'Offline devices I can access'}>
                {g.rows.map((d) => (
                  <ListRow
                    key={d.id}
                    title={d.name}
                    trailing={<Status ok={d.online} label={d.online ? 'online' : 'offline'} />}
                    meta={<><span className="font-mono">{d.ips[0] ?? ''}</span> · from {d.sources.join(', ')}</>}
                    aside={d.ips[0] && <Mono compact value={d.ips[0]} label={`${d.name} address`} />}
                  />
                ))}
              </CardList>
            )}
          </section>
        ))}
      </div>
    )
  }

  const cols = ['Device', 'Owner', 'Addresses', 'Status', 'Accessible from']

  if (pending || rows.length === 0) {
    return (
      <Table columns={cols}>
        <SpanRow columns={cols.length}>
          {pending ? (
            <Loading label="Calculating device access">
              <SkeletonRows rows={3} cols={cols.length} />
            </Loading>
          ) : empty}
        </SpanRow>
      </Table>
    )
  }

  return (
    <Table columns={cols} bodies>
      {groups.map((g) => (
        <GroupBody key={g.key} columns={cols.length} title={<GroupTitle online={g.online} count={g.rows.length} />}>
          {g.rows.length === 0 ? (
            <tr className="border-t border-border">
              <td colSpan={cols.length} className="px-4 py-3 text-sm text-muted-foreground">{g.none}</td>
            </tr>
          ) : g.rows.map((d) => (
            <Row key={d.id}>
              <Cell>
                <div className="font-medium">{d.name}</div>
              </Cell>
              <Cell muted>{d.owner ?? <span className="text-xs">tagged</span>}</Cell>
              <Cell>
                <div className="flex flex-col gap-0.5">{d.ips.map((ip) => <Mono key={ip} value={ip} />)}</div>
              </Cell>
              <Cell>
                <Status ok={d.online} label={d.online ? 'online' : 'offline'} />
              </Cell>
              <Cell muted>{d.sources.join(', ')}</Cell>
            </Row>
          ))}
        </GroupBody>
      ))}
    </Table>
  )
}

function DeviceDrawer({ id, section, me, onClose }: { id: number | null; section: string | null; me: Me; onClose: () => void }) {
  const qc = useQueryClient()
  const toast = useToast()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [confirmExpire, setConfirmExpire] = useState(false)
  const [exitAction, setExitAction] = useState<'approve' | 'revoke' | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [editingTags, setEditingTags] = useState<string[] | null>(null)
  const [tagDraft, setTagDraft] = useState('')
  const [tagSuggestionsOpen, setTagSuggestionsOpen] = useState(false)
  const [confirmTags, setConfirmTags] = useState<string[] | null>(null)
  const [reassigning, setReassigning] = useState(false)

  // Same query the Access control page uses, so the suggestion list is the
  // tagOwners actually declared in policy rather than freehand guessing.
  const policy = useQuery(policyQuery(me.capabilities))
  const health = useQuery({ queryKey: ['health'], queryFn: api.health })
  const knownTags = policy.data?.tokens.tags ?? []
  const issues = editingTags === null ? [] : tagIssues(tagsToSave(editingTags, tagDraft), policy.data ? knownTags : undefined)
  const suggestions = editingTags === null ? [] : tagSuggestions(knownTags, tagDraft, editingTags)
  const listOpen = tagSuggestionsOpen && suggestions.length > 0

  // The tag field's Escape must not reach the drawer, whose own listener sits
  // on the drawer element and would close it with the edit unsaved. A native
  // listener on the input runs first: Escape closes the list, then cancels the
  // tag edit, and only a further Escape closes the drawer.
  const tagInput = useRef<HTMLInputElement>(null)
  const tagBox = useRef<HTMLDivElement>(null)
  const editing = editingTags !== null
  useEffect(() => {
    const el = tagInput.current
    if (!editing || !el) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      e.preventDefault()
      if (listOpen) setTagSuggestionsOpen(false)
      else setEditingTags(null)
    }
    el.addEventListener('keydown', onKey)
    return () => el.removeEventListener('keydown', onKey)
  }, [editing, listOpen])

  // A press anywhere outside the field and its list closes the list.
  useEffect(() => {
    if (!listOpen) return
    const onDown = (e: PointerEvent) => {
      if (!tagBox.current?.contains(e.target as Node)) setTagSuggestionsOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    return () => document.removeEventListener('pointerdown', onDown)
  }, [listOpen])
  const [tab, setTab] = useState<'inbound' | 'outbound' | 'peers'>('inbound')

  // Set while Remove device or Reassign runs and after it succeeds (a
  // reassign deletes the old node): the server announces the removal on the
  // live stream, often before the request answers, and that must not refetch
  // a device that no longer exists (#87, #92).
  const [removedId, setRemovedId] = useState<number | null>(null)
  const live = id !== null && id !== removedId

  const device = useQuery({
    queryKey: ['device', id],
    queryFn: () => api.device(id as number),
    enabled: live,
  })

  const rules = useQuery({
    queryKey: ['device-rules', id],
    queryFn: () => api.deviceRules(id as number),
    enabled: live,
  })

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['devices'] })
    void qc.invalidateQueries({ queryKey: ['device', id] })
    void qc.invalidateQueries({ queryKey: ['device-rules', id] })
  }

  const rename = useMutation({
    mutationFn: (name: string) => api.renameDevice(id as number, name),
    onSuccess: (d) => {
      setRenaming(null)
      invalidate()
      toast.ok(`Renamed to ${d.name}`)
    },
    onError: toast.error,
  })

  const setTags = useMutation({
    mutationFn: (tags: string[]) => api.setDeviceTags(id as number, tags),
    onSuccess: (updated) => {
      setEditingTags(null)
      invalidate()
      toast.ok(updated.tags?.length ? `Tags set to ${updated.tags.join(', ')}` : 'Tags cleared')
    },
    onError: toast.error,
  })

  const routes = useMutation({
    mutationFn: ({ next }: { next: string[]; notice: string }) => api.approveRoutes(id as number, next),
    onSuccess: (_, { notice }) => {
      invalidate()
      toast.ok(notice)
    },
    onError: toast.error,
  })

  const important = useMutation({
    mutationFn: (on: boolean) => api.setDeviceImportant(id as number, on),
    onSuccess: (updated) => {
      invalidate()
      toast.ok(updated.important ? `${updated.name} is marked important: you are told when it goes offline` : `${updated.name} is no longer watched`)
    },
    onError: toast.error,
  })

  const expire = useMutation({
    mutationFn: () => api.expireDevice(id as number),
    onSuccess: () => {
      invalidate()
      toast.ok('Key expired — the device must sign in again')
    },
    onError: toast.error,
  })

  const remove = useMutation({
    mutationFn: () => api.deleteDevice(id as number),
    onMutate: () => setRemovedId(id),
    onSuccess: () => {
      setConfirmDelete(false)
      onClose()
      if (id !== null) forgetDevice(qc, id)
      toast.ok('Device removed')
    },
    onError: (err) => {
      setRemovedId(null)
      toast.error(err)
    },
  })

  const d = device.data
  const canManage = me.capabilities.includes('manage:devices')
  // People is where a user is opened; only roles that have that page get the link.
  const canOpenPeople = me.capabilities.includes('manage:users')

  // Arrived from "advertises a route" in the needs list: show the routing section.
  useEffect(() => {
    if (section === 'routing' && d) document.getElementById('routing')?.scrollIntoView({ block: 'start' })
  }, [section, d])
  const routing = d ? routeSummary(d.advertisedRoutes ?? [], d.approvedRoutes ?? []) : null

  return (
    <Drawer
      open={id !== null}
      onClose={onClose}
      title={d?.name ?? 'Device'}
      icon={Laptop}
      subtitle={d && <span className="break-all font-mono text-xs">{d.ips.join('  ')}</span>}
      actions={d && (d.mine || canManage) && (
        // Two everyday actions stay visible; the rest sit in a labelled
        // dropdown, so the footer is one row on a phone and Remove is never
        // the biggest target.
        <div className="flex w-full flex-wrap items-center gap-2">
          <Button icon={Pencil} onClick={() => setRenaming(d.name)}>Rename</Button>
          {canManage && (
            <Button icon={Tag} onClick={() => { setEditingTags(d.tags ?? []); setTagDraft('') }}>Edit tags</Button>
          )}
          {canManage ? (
            <Menu
              label={`More actions for ${d.name}`}
              text="More"
              className="ml-auto"
              items={[
                ...(d.owner ? [{ label: 'Reassign', icon: ArrowRightLeft, onSelect: () => setReassigning(true) }] : []),
                d.important
                  ? { label: 'Stop watching', icon: StarOff, hint: 'No alert when it goes offline', onSelect: () => important.mutate(false) }
                  : { label: 'Mark as important', icon: Star, hint: 'Alert when it goes offline', onSelect: () => important.mutate(true) },
                { label: 'Expire key', icon: TimerReset, hint: 'Signs the device out', onSelect: () => setConfirmExpire(true) },
                { label: 'Remove', icon: Trash2, danger: true, separated: true, onSelect: () => setConfirmDelete(true) },
              ]}
            />
          ) : (
            <Button icon={Trash2} variant="danger" onClick={() => setConfirmDelete(true)} className="ml-auto">Remove</Button>
          )}
        </div>
      )}
    >
      {device.error && <ErrorNote error={device.error} />}
      {d && (
        <div className="space-y-6">
          {/* One row per fact, label left and value right, so the eye runs down
              one column. The owner opens their page on People. */}
          <dl className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 text-sm shadow-card">
            <DetailRow term="Owner">
              {!d.owner ? (
                <span className="text-muted-foreground">none: a tagged device</span>
              ) : canOpenPeople && d.ownerId != null ? (
                <Link
                  to={`/people?user=${d.ownerId}`}
                  aria-label={`Open ${d.owner} on People`}
                  className="group inline-flex min-h-11 max-w-full items-center gap-1.5 font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-0 dark:text-accent-400"
                >
                  <UserRound aria-hidden className="size-4 shrink-0" strokeWidth={1.5} />
                  <span className="truncate">{d.owner}</span>
                  <ChevronRight aria-hidden className="size-4 shrink-0 opacity-60 transition-opacity group-hover:opacity-100" strokeWidth={1.5} />
                </Link>
              ) : (
                <span className="break-all">{d.owner}</span>
              )}
            </DetailRow>
            <DetailRow term="Status">
              <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                <Status ok={d.online} label={d.online ? 'online' : d.expired ? 'offline, key expired' : 'offline'} />
                {!d.online && (
                  <span className="text-xs text-muted-foreground">
                    {d.lastSeen ? <span title={new Date(d.lastSeen).toLocaleString()}>last seen {lastSeen(d)}</span> : 'never seen'}
                  </span>
                )}
              </span>
            </DetailRow>
            <DetailRow term="Addresses">
              <span className="-mx-1 flex flex-wrap gap-x-1">
                {d.ips.map((ip) => <Mono key={ip} value={ip} />)}
              </span>
            </DetailRow>
            <DetailRow term="Hostname"><code className="break-all font-mono text-xs">{d.hostname}</code></DetailRow>
            <DetailRow term="Tags">
              {(d.tags ?? []).length > 0 ? (
                <span className="flex flex-wrap gap-1">
                  {d.tags?.map((tag) => <Badge key={tag} tone="accent">{tag}</Badge>)}
                </span>
              ) : <span className="text-muted-foreground">none</span>}
            </DetailRow>
            {d.clientVersion && (
              <DetailRow term="Tailscale">
                <ClientVersion d={d} server={health.data?.headscaleServerVersion} explain />
              </DetailRow>
            )}
            <DetailRow term="Key expiry">
              {d.expiry ? (
                <span title={new Date(d.expiry).toLocaleString()}>{d.expired ? 'expired' : expiresIn(d.expiry, Date.now())}</span>
              ) : 'never expires'}
            </DetailRow>
            <DetailRow term="Offline alert">
              {d.important ? (
                <span className="inline-flex items-center gap-1.5">
                  <Star aria-hidden className="size-3.5 text-warn" strokeWidth={1.75} />
                  on: marked important
                </span>
              ) : (
                <span className="text-muted-foreground">off</span>
              )}
            </DetailRow>
            <DetailRow term="Node ID"><code className="font-mono text-xs">{d.id}</code></DetailRow>
          </dl>

          {routing && canManage && (routing.exit.state !== 'none' || routing.subnets.length > 0) && (
            <div id="routing" className="scroll-mt-4">
            <Section title="Networking & routing">
              <div className="space-y-4">
                {routing.exit.state !== 'none' && (
                  <div className={routing.exit.state === 'incomplete' ? 'rounded-lg border border-warn/40 bg-warn/10 p-3' : 'rounded-lg border border-border bg-surface-1 p-3'}>
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div>
                        <h3 className="text-sm font-medium">Exit node</h3>
                        {routing.exit.state === 'incomplete' ? (
                          <p className="mt-1 text-xs text-warn">This device must advertise both IPv4 and IPv6 default routes before it can be approved as an exit node.</p>
                        ) : (
                          <p className="mt-1 text-xs text-muted-foreground">Lets tailnet users send general internet traffic through this device.</p>
                        )}
                      </div>
                      {routing.exit.state !== 'incomplete' && (
                        <Status
                          ok={routing.exit.state === 'approved'}
                          warn={routing.exit.state !== 'approved'}
                          label={routing.exit.state === 'approved' ? 'approved' : 'pending approval'}
                        />
                      )}
                    </div>
                    <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
                      <span className="font-mono text-xs text-muted-foreground">{routing.exit.routes.join(' · ')}</span>
                      {routing.exit.state !== 'incomplete' && (
                        <Button
                          disabled={routes.isPending}
                          onClick={() => setExitAction(routing.exit.state === 'approved' ? 'revoke' : 'approve')}
                        >
                          {routing.exit.state === 'approved' ? 'Revoke exit node' : 'Approve exit node'}
                        </Button>
                      )}
                    </div>
                  </div>
                )}

                {routing.subnets.length > 0 && (
                  <div>
                    <h3 className="text-sm font-medium">Subnet routes</h3>
                    <p className="mt-1 text-xs text-muted-foreground">Allow tailnet devices to reach these private networks through this device.</p>
                    <ul className="mt-2 space-y-1">
                      {routing.subnets.map(({ route, approved }) => (
                        <li key={route} className="flex items-center justify-between gap-3 rounded-md border border-border bg-surface-1 px-3 py-2">
                          <code className="font-mono text-xs">{route}</code>
                          <Status ok={approved} warn={!approved} label={approved ? 'approved' : 'pending'} />
                          <Button
                            disabled={routes.isPending}
                            onClick={() => routes.mutate({
                              next: approved
                                ? revokeRoutes(d.approvedRoutes ?? [], [route])
                                : approveRoutes(d.approvedRoutes ?? [], [route]),
                              notice: approved ? `Revoked ${route}` : `Approved ${route}`,
                            })}
                          >
                            {approved ? 'Revoke' : 'Approve'}
                          </Button>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            </Section>
            </div>
          )}

          <Section title="Effective rules">
            <p className="-mt-1 text-xs text-muted-foreground">
              Computed by Headscale&apos;s own policy engine, not an approximation.
            </p>

            <Tabs
              items={[
                { id: 'inbound', label: 'Who can reach this' },
                { id: 'outbound', label: 'What this can reach' },
                { id: 'peers', label: 'Peers it can see' },
              ] as const}
              value={tab}
              onChange={setTab}
              label="Effective rules"
              idBase="device-rules"
              panels="active"
            />

            <div role="tabpanel" id={`device-rules-panel-${tab}`} aria-labelledby={`device-rules-tab-${tab}`} className="space-y-2">

              {rules.isPending && (
                <Loading label="Computing effective rules">
                  <div className="space-y-2">
                    <Skeleton className="h-9 w-full" />
                    <Skeleton className="h-9 w-4/5" />
                  </div>
                </Loading>
              )}
              {rules.error && <ErrorNote error={rules.error} />}

              {rules.data && tab === 'inbound' && <RuleList rules={rules.data.inbound} empty="Nothing can reach this device." />}
              {rules.data && tab === 'outbound' && <RuleList rules={rules.data.outbound} empty="This device cannot reach anything." />}
              {rules.data && tab === 'peers' && (
                <ul className="space-y-1">
                  {rules.data.peers.length === 0 && (
                    <Empty title="No peers" hint="This device sees nothing else on the tailnet." />
                  )}
                  {rules.data.peers.map((p) => (
                    <li
                      key={p.id}
                      className="flex items-center justify-between gap-3 rounded-md border border-border bg-surface-1 px-3 py-2"
                    >
                      <span className="font-medium">{p.givenName}</span>
                      <span className="font-mono text-xs text-muted-foreground">{p.ips.join(' ')}</span>
                      <Status ok={p.online} label={p.online ? 'online' : 'offline'} />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </Section>
        </div>
      )}

      <Modal
        open={d !== undefined && renaming !== null}
        onClose={() => setRenaming(null)}
        title={`Rename ${d?.name ?? 'device'}`}
        description="The name other devices reach it by. Its addresses stay the same."
        icon={Pencil}
        onSubmit={() => {
          if (renaming && renaming.trim() !== '' && !rename.isPending) rename.mutate(renaming.trim())
        }}
        footer={
          <>
            <Button onClick={() => setRenaming(null)}>Cancel</Button>
            <Button type="submit" variant="primary" icon={Check} disabled={!renaming || renaming.trim() === '' || renaming.trim() === d?.name || rename.isPending}>
              {rename.isPending ? 'Renaming…' : 'Rename'}
            </Button>
          </>
        }
      >
        <FormField label="New name">
          <Input value={renaming ?? ''} onChange={setRenaming} className="w-full" />
        </FormField>
      </Modal>

      <Modal
        open={d !== undefined && canManage && editingTags !== null}
        onClose={() => setEditingTags(null)}
        title={`Tags for ${d?.name ?? 'device'}`}
        description="Tags replace the owner, for good: Headscale will not let a tagged device go back to having one."
        icon={Tag}
        footer={
          <>
            <Button onClick={() => setEditingTags(null)}>Cancel</Button>
            <Button
              variant="primary"
              icon={Check}
              disabled={issues.length > 0 || setTags.isPending}
              onClick={() => {
                if (!d || editingTags === null) return
                const tags = tagsToSave(editingTags, tagDraft)
                if (tagIssues(tags, policy.data ? knownTags : undefined).length > 0) return
                if (d.owner && tags.length > 0) {
                  setConfirmTags(tags)
                } else {
                  setTags.mutate(tags)
                }
              }}
            >
              {setTags.isPending ? 'Saving…' : 'Save tags'}
            </Button>
          </>
        }
      >
        {editingTags !== null && (
          <FormField group label="Tags" hint="Enter or comma adds a tag. Only tags with an owner in tag owners are accepted.">
            <div ref={tagBox} className="space-y-1">
            <div className="relative flex flex-1 flex-wrap items-center gap-1 rounded-lg border border-border bg-surface-1 px-1.5 py-1 transition-colors focus-within:border-accent-500">
              {editingTags.map((tag) => {
                const valid = !issues.some((i) => i.tag === tag)

                return (
                  <span
                    key={tag}
                    className={cn(
                      'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-xs',
                      valid
                        ? 'bg-surface-2 text-foreground'
                        : 'bg-danger/15 text-danger ring-1 ring-danger/40',
                    )}
                    title={
                      valid
                        ? undefined
                        : tag.startsWith('tag:')
                          ? `"${tag}" has no owner in tagOwners`
                          : 'tags must start with "tag:"'
                    }
                  >
                    {tag}
                    <button
                      type="button"
                      aria-label={`Remove ${tag}`}
                      className={CHIP_REMOVE}
                      onClick={() => setEditingTags(editingTags.filter((t) => t !== tag))}
                    >
                      <X aria-hidden className="size-3" strokeWidth={2} />
                    </button>
                  </span>
                )
              })}
              <input
                ref={tagInput}
                aria-label="Add a tag"
                aria-expanded={listOpen}
                aria-controls="tag-suggestions"
                role="combobox"
                aria-autocomplete="list"
                value={tagDraft}
                autoFocus
                placeholder={editingTags.length === 0 ? 'tag:prod' : ''}
                onChange={(e) => { setTagDraft(e.target.value); setTagSuggestionsOpen(true) }}
                onFocus={() => setTagSuggestionsOpen(true)}
                onBlur={() => setTimeout(() => setTagSuggestionsOpen(false), 120)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ',') {
                    e.preventDefault()
                    const t = tagDraft.trim()
                    if (t && !editingTags.includes(t)) setEditingTags([...editingTags, t])
                    setTagDraft('')
                  }
                  if (e.key === 'Backspace' && tagDraft === '' && editingTags.length > 0) {
                    setEditingTags(editingTags.slice(0, -1))
                  }
                }}
                className="bare min-w-24 flex-1 bg-transparent px-1 py-0.5 font-mono text-xs outline-none placeholder:text-muted-foreground"
              />
            </div>
            {/* In the flow, not floating: it pushes Save down instead of covering it. */}
            {listOpen && (
              <ul id="tag-suggestions" role="listbox" aria-label="Tag suggestions" className="max-h-40 w-full overflow-y-auto rounded-lg border border-border bg-surface-0 py-1 shadow-card sm:w-56">
                {suggestions.map((s) => (
                  <li key={s} role="option" aria-selected={false}>
                    <button
                      type="button"
                      tabIndex={-1}
                      className="block w-full px-2.5 py-1.5 text-left font-mono text-xs hover:bg-surface-2"
                      onMouseDown={(e) => {
                        e.preventDefault()
                        setEditingTags([...editingTags, s])
                        setTagDraft('')
                      }}
                    >
                      {s}
                    </button>
                  </li>
                ))}
              </ul>
            )}
            </div>
            {issues.length > 0 && (
              <ul role="alert" className="mt-1.5 space-y-1 text-xs text-danger">
                {issues.map((i) => <li key={i.tag}>{i.message}</li>)}
              </ul>
            )}
          </FormField>
        )}
      </Modal>

      {d && canManage && d.owner && (
        <ReassignDialog
          open={reassigning}
          device={d}
          onCancel={() => setReassigning(false)}
          onStart={() => setRemovedId(id)}
          onFailed={() => setRemovedId(null)}
          onDone={(moved) => {
            setReassigning(false)
            onClose()
            if (id !== null) forgetDevice(qc, id)
            void qc.invalidateQueries({ queryKey: ['tailnet-users'] })
            toast.ok(`${moved.name} now belongs to ${moved.owner ?? 'its new owner'} at ${moved.ips[0] ?? 'a new address'}`)
          }}
        />
      )}

      {/* Expiring cuts the device off until someone signs it in again, so it asks first. */}
      <Confirm
        open={confirmExpire}
        title={`Expire the key for ${d?.name ?? 'this device'}?`}
        body={
          <>
            <span className="font-mono">{d?.name}</span> is disconnected now and stays off the tailnet until it signs
            in again with <span className="font-mono">tailscale up</span>.
          </>
        }
        confirmLabel="Expire key"
        onConfirm={() => expire.mutate(undefined, { onSettled: () => setConfirmExpire(false) })}
        onCancel={() => setConfirmExpire(false)}
        busy={expire.isPending}
      />
      <Confirm
        open={confirmDelete}
        title={`Remove ${d?.name ?? 'this device'}?`}
        body={
          <>
            <span className="font-mono">{d?.name}</span> will be removed from the tailnet and will
            have to register again. Its addresses may be reassigned.
          </>
        }
        confirmLabel="Remove device"
        onConfirm={() => remove.mutate()}
        onCancel={() => setConfirmDelete(false)}
      />
      <Confirm
        open={exitAction !== null}
        title={`${exitAction === 'approve' ? 'Approve' : 'Revoke'} exit node for ${d?.name ?? 'this device'}?`}
        body={
          exitAction === 'approve'
            ? <>Tailnet users will be able to send general internet traffic through <span className="font-mono">{d?.name}</span>.</>
            : <>Tailnet users will no longer be able to use <span className="font-mono">{d?.name}</span> as an exit node.</>
        }
        confirmLabel={exitAction === 'approve' ? 'Approve exit node' : 'Revoke exit node'}
        onConfirm={() => {
          if (!d || !routing || !exitAction) return

          routes.mutate({
            next: exitAction === 'approve'
              ? approveRoutes(d.approvedRoutes ?? [], routing.exit.routes)
              : revokeRoutes(d.approvedRoutes ?? [], routing.exit.routes),
            notice: exitAction === 'approve' ? 'Exit node approved' : 'Exit node revoked',
          })
          setExitAction(null)
        }}
        onCancel={() => setExitAction(null)}
      />
      <Confirm
        open={confirmTags !== null}
        title={`Tag ${d?.name ?? 'this device'}?`}
        body={
          <>
            <span className="font-mono">{d?.owner}</span> will stop owning{' '}
            <span className="font-mono">{d?.name}</span>. Headscale has no way to remove every tag
            from a device once it has one, so this cannot be undone from here.
          </>
        }
        confirmLabel="Set tags"
        onConfirm={() => {
          if (confirmTags) setTags.mutate(confirmTags)
          setConfirmTags(null)
        }}
        onCancel={() => setConfirmTags(null)}
      />
    </Drawer>
  )
}

// Headscale cannot change a node's owner, so moving a device is a fresh sign-in
// that an admin approves for the new user; the server then removes the old node.
function ReassignDialog({
  open,
  device,
  onCancel,
  onStart,
  onFailed,
  onDone,
}: {
  open: boolean
  device: Device
  onCancel: () => void
  /** The old node is about to go: stop the drawer's queries for it. */
  onStart: () => void
  onFailed: () => void
  onDone: (moved: Device) => void
}) {
  const [userId, setUserId] = useState('')
  const [authId, setAuthId] = useState('')
  const [confirming, setConfirming] = useState(false)
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers })
  const allUsers = users.data?.users ?? []
  const target = allUsers.find((u) => String(u.id) === userId)
  const user = target?.name ?? ''
  const blocked = reassignBlocked(target, allUsers)
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })

  const reassign = useMutation({
    mutationFn: () => api.reassignDevice(device.id, authId.trim(), user, target?.id),
    onMutate: onStart,
    onError: onFailed,
    onSuccess: onDone,
    onSettled: () => setConfirming(false),
  })

  const command = registrationInfo.data?.headscalePublicUrl ? reassignCommand(registrationInfo.data.headscalePublicUrl) : ''
  const idHint = registrationIdHint(authId)
  const ready = user !== '' && !blocked && authId.trim().length > 13 && idHint === null
  // By id: `owner` is Headscale's display username, which is the email when one is set.
  const others = allUsers.filter((u) => u.id !== device.ownerId)

  return (
    <>
      <Modal
        open={open}
        onClose={onCancel}
        size="lg"
        title={`Reassign ${device.name}`}
        description="Headscale cannot change a device's owner, so the device signs in again and you approve that sign-in for the new owner."
        icon={ArrowRightLeft}
        footer={
          <>
            <Button onClick={onCancel}>Cancel</Button>
            <Button variant="primary" icon={ArrowRightLeft} disabled={!ready || reassign.isPending} onClick={() => setConfirming(true)}>
              Reassign
            </Button>
          </>
        }
      >
        {(reassign.error || users.error || registrationInfo.error) && (
          <ErrorNote error={reassign.error ?? users.error ?? registrationInfo.error} />
        )}

        <FormField label="1. New owner">
          <Select
            value={userId}
            onChange={setUserId}
            aria-describedby={blocked ? 'reassign-blocked' : undefined}
            invalid={Boolean(blocked)}
            className="w-full sm:w-72"
          >
            <option value="">— choose a user —</option>
            {others.map((u) => (
              <option key={u.id} value={u.id}>{userOptionLabel(u, allUsers)}</option>
            ))}
          </Select>
        </FormField>
        {blocked && (
          <p id="reassign-blocked" role="alert" className="rounded-lg border border-danger/40 bg-danger/5 p-3 text-sm">
            {blocked}
          </p>
        )}

        <div>
          <p className="text-sm font-medium">2. On <span className="font-mono">{device.name}</span>, sign in again</p>
          {command ? (
            <div className="mt-1.5 flex items-center gap-2 rounded-lg bg-surface-2 py-1.5 pl-3 pr-1.5">
              <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
              <Mono compact label="re-sign-in command" value={command} className="shrink-0 bg-surface-1" />
            </div>
          ) : !registrationInfo.error && <p className="mt-1.5 text-xs text-muted-foreground">Loading the Headscale address…</p>}
          <p className="mt-1.5 text-xs text-muted-foreground">
            The device goes offline until you approve below. If it asks for flags it already uses, add them as it lists.
          </p>
        </div>

        <FormField label="3. Registration ID it prints" error={idHint}>
          <Input value={authId} onChange={setAuthId} placeholder="hskey-authreq-…" className="w-full font-mono text-xs" invalid={idHint !== null} />
        </FormField>

        <p className="text-xs text-muted-foreground">
          The device gets a new address; anything pinned to{' '}
          <span className="font-mono">{device.ips.join(', ')}</span> needs updating. An id from a different machine is refused and changes nothing.
        </p>
      </Modal>

      <Confirm
        open={confirming}
        title={`Move ${device.name} to ${target ? userOptionLabel(target, allUsers) : user}?`}
        body={
          <>
            <span className="font-mono">{device.name}</span> stops belonging to{' '}
            <span className="font-mono">{device.owner}</span>. Its old entry is removed and it rejoins with a new address.
          </>
        }
        confirmLabel="Reassign"
        onConfirm={() => reassign.mutate()}
        onCancel={() => setConfirming(false)}
        busy={reassign.isPending}
      />
    </>
  )
}

function RuleList({ rules, empty }: { rules: EffectiveRule[]; empty: string }) {
  if (rules.length === 0) return <Empty title={empty} />

  return (
    <ul className="space-y-1.5">
      {rules.map((r, i) => (
        <li key={i} className="rounded-md border border-border bg-surface-1 px-3 py-2 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <span className="flex flex-wrap gap-1">
              {r.sources.map((s) => (
                <span key={s.raw} title={s.raw} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs">
                  {s.label}
                </span>
              ))}
            </span>
            <span className="text-muted-foreground">→</span>
            <span className="flex flex-wrap gap-1">
              {r.dests.map((dst) => (
                <span
                  key={dst.raw + dst.ports}
                  title={dst.raw}
                  className="rounded bg-accent-500/15 px-1.5 py-0.5 text-xs text-accent-700 dark:text-accent-400"
                >
                  {dst.label}
                  <span className="opacity-70">:{dst.ports}</span>
                </span>
              ))}
            </span>
          </div>
        </li>
      ))}
    </ul>
  )
}

function DetailRow({ term, children }: { term: string; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[6.5rem_1fr] items-center gap-3 px-3 py-2.5">
      <dt className="text-xs text-muted-foreground">{term}</dt>
      <dd className="min-w-0">{children}</dd>
    </div>
  )
}

/** The star beside a device someone marked important: it is reported when it stays offline. */
function ImportantMark() {
  return (
    <span role="img" aria-label="important" title="Marked important: you are told when it goes offline" className="inline-flex shrink-0">
      <Star aria-hidden className="size-3.5 text-warn" strokeWidth={1.75} />
    </span>
  )
}

export type { Device }
