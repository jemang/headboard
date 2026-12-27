import { useState, type ReactNode } from 'react'
import { ChipRadios } from '../components/ChipRadios'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, CheckCheck, ChevronRight } from 'lucide-react'
import { api, type AppNotification } from '../lib/api'
import { Link } from '../lib/router'
import { cn } from '../lib/cn'
import { Button, Empty, ErrorNote, Pager } from '../components/ui'
import { Tip } from '../components/Tip'
import { FILTERS, SEVERITY, emailNote, filterQuery, occurrenceLabel, shortTime, type NotificationFilter } from '../lib/notifications'

/** The /notifications route: what Headboard raised for you, newest first. */
export function Notifications() {
  const qc = useQueryClient()
  const [filter, setFilter] = useState<NotificationFilter>('all')
  const [unreadOnly, setUnreadOnly] = useState(false)
  const [pageSize, setPageSize] = useState(10)
  // The server pages by cursor, so going back needs the cursor each page
  // started from: cursors[i] opens page i + 1, and 0 is the newest.
  const [cursors, setCursors] = useState<number[]>([0])
  const before = cursors[cursors.length - 1]
  const firstPage = () => setCursors([0])
  const list = useQuery({
    queryKey: ['notifications', filter, unreadOnly, pageSize, before],
    queryFn: () => api.notifications({ ...filterQuery(filter, unreadOnly), before: before || undefined, limit: pageSize }),
    refetchInterval: 60_000,
    // The page on screen stays while the next one loads, so the list does not blink.
    placeholderData: keepPreviousData,
  })
  const items = list.data?.notifications ?? []
  const filtered = filter !== 'all' || unreadOnly

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['notifications'] })
    void qc.invalidateQueries({ queryKey: ['notifications-unread'] })
  }
  const readOne = useMutation({ mutationFn: (id: number) => api.readNotification(id), onSuccess: refresh })
  const readAll = useMutation({ mutationFn: api.readAllNotifications, onSuccess: refresh })

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
            Notifications
            <Tip label="About notifications" content="Security events and things that need maintenance, raised for every owner and admin. Your read state is your own." />
          </h1>
          <p className="text-sm text-muted-foreground">
            Choose which ones you also get by e-mail on your <Link to="/account#notifications" className="py-1 underline">Account</Link> page.
          </p>
        </div>
        <Button icon={CheckCheck} disabled={readAll.isPending || items.every((n) => !needsAttention(n))} onClick={() => readAll.mutate()}>
          Mark all read
        </Button>
      </header>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <ChipRadios items={FILTERS} value={filter} onChange={(f) => { setFilter(f); firstPage() }} />
        <label className="inline-flex min-h-11 cursor-pointer items-center gap-2 text-sm md:min-h-0">
          <input type="checkbox" checked={unreadOnly} onChange={(e) => { setUnreadOnly(e.target.checked); firstPage() }} />
          Unread only
        </label>
      </div>

      {(readOne.error || readAll.error) && <ErrorNote error={readOne.error ?? readAll.error} />}

      {list.error && !list.data ? (
        <ErrorNote error={list.error} />
      ) : list.isPending ? (
        <p className="text-sm text-muted-foreground">Loading…</p>
      ) : items.length === 0 && cursors.length === 1 ? (
        <Empty
          icon={Bell}
          title={filtered ? 'Nothing matches' : 'No notifications yet'}
          hint={filtered ? 'Try another filter.' : 'Security events and maintenance warnings appear here as they happen.'}
        />
      ) : (
        <NotificationList
          items={items}
          onRead={(id) => readOne.mutate(id)}
          footer={
            <Pager
              page={cursors.length}
              shown={items.length}
              pageSize={pageSize}
              onPageSize={(n) => { setPageSize(n); firstPage() }}
              hasNext={Boolean(list.data?.next)}
              onPrev={() => setCursors(cursors.slice(0, -1))}
              onNext={() => list.data?.next && setCursors([...cursors, list.data.next])}
              busy={list.isPlaceholderData}
            />
          }
        />
      )}
    </div>
  )
}

export function NotificationList({
  items,
  onRead,
  footer,
  now,
}: {
  items: AppNotification[]
  onRead: (id: number) => void
  /** The pager, under the list. */
  footer?: ReactNode
  now?: Date
}) {
  return (
    <div className="space-y-4">
      {items.length > 0 && (
        <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">
          {items.map((n) => (
            <NotificationRow key={n.id} n={n} onRead={onRead} now={now} />
          ))}
        </ul>
      )}
      {footer}
    </div>
  )
}

/**
 * Unread and not resolved: what the bell counts and the Unread filter shows.
 * A resolved notification stays in the list, marked resolved, but is not new.
 */
function needsAttention(n: AppNotification): boolean {
  return !n.readAt && !n.resolvedAt
}

function NotificationRow({ n, onRead, now }: { n: AppNotification; onRead: (id: number) => void; now?: Date }) {
  const sev = SEVERITY[n.severity]
  const unread = needsAttention(n)
  const repeats = occurrenceLabel(n, now)
  const mail = emailNote(n)

  return (
    <li
      data-severity={n.severity}
      data-unread={unread || undefined}
      className={cn('flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-start', unread && n.severity !== 'info' && sev.tint)}
    >
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
          <span className={cn('inline-flex items-center gap-1.5 font-semibold', sev.text)}>
            <span aria-hidden className={cn('size-2 rounded-full', sev.dot)} />
            {sev.label}
          </span>
          <span className="text-muted-foreground">{shortTime(n.lastSeen, now)}</span>
          {repeats && <span className="text-muted-foreground">· {repeats}</span>}
          {n.resolvedAt && <span className="text-ok">· resolved</span>}
          {unread && <span className="rounded-md bg-accent-500/10 px-1.5 py-0.5 font-semibold text-accent-700 dark:text-accent-400">New</span>}
        </div>
        <p className={cn('text-sm', unread ? 'font-semibold' : 'font-medium')}>{n.title}</p>
        {n.body && <p className="whitespace-pre-line text-sm text-muted-foreground">{n.body}</p>}
        {mail && <p className="text-xs text-muted-foreground">{mail}</p>}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {unread && (
          <Button variant="ghost" onClick={() => onRead(n.id)}>
            Mark read
          </Button>
        )}
        {n.link && (
          <Link
            to={n.link}
            onClick={() => unread && onRead(n.id)}
            className="inline-flex min-h-11 items-center gap-1 rounded-lg px-3 text-sm font-medium text-accent-700 hover:bg-surface-2 md:min-h-9 dark:text-accent-400"
          >
            Open
            <ChevronRight aria-hidden className="size-4" strokeWidth={1.5} />
          </Link>
        )}
      </div>
    </li>
  )
}
