import { useState } from 'react'
import { ChipRadios } from '../components/ChipRadios'
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Bell, CheckCheck, ChevronRight } from 'lucide-react'
import { api, type AppNotification } from '../lib/api'
import { Link } from '../lib/router'
import { cn } from '../lib/cn'
import { Button, Empty, ErrorNote } from '../components/ui'
import { FILTERS, SEVERITY, emailNote, filterQuery, occurrenceLabel, shortTime, type NotificationFilter } from '../lib/notifications'

/** The /notifications route: what Headboard raised for you, newest first. */
export function Notifications() {
  const qc = useQueryClient()
  const [filter, setFilter] = useState<NotificationFilter>('all')
  const list = useInfiniteQuery({
    queryKey: ['notifications', filter],
    queryFn: ({ pageParam }) => api.notifications({ ...filterQuery(filter), before: pageParam || undefined }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next || undefined,
    refetchInterval: 60_000,
  })
  const items = list.data?.pages.flatMap((p) => p.notifications) ?? []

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
          <h1 className="text-display font-semibold lg:text-page">Notifications</h1>
          <p className="max-w-3xl text-sm text-muted-foreground">
            What Headboard raised for the admins: security events and things that need maintenance. Your read state is your
            own. Choose which ones you also get by e-mail on your <Link to="/account#notifications" className="py-1 underline">Account</Link> page.
          </p>
        </div>
        <Button icon={CheckCheck} disabled={readAll.isPending || items.every((n) => !needsAttention(n))} onClick={() => readAll.mutate()}>
          Mark all read
        </Button>
      </header>

      <ChipRadios items={FILTERS} value={filter} onChange={setFilter} />

      {(readOne.error || readAll.error) && <ErrorNote error={readOne.error ?? readAll.error} />}

      {list.error && !list.data ? (
        <ErrorNote error={list.error} />
      ) : list.isPending ? (
        <p className="text-sm text-muted-foreground">Loading…</p>
      ) : items.length === 0 ? (
        <Empty
          icon={Bell}
          title={filter === 'all' ? 'No notifications yet' : 'Nothing matches'}
          hint={filter === 'all' ? 'Security events and maintenance warnings appear here as they happen.' : 'Try another filter.'}
        />
      ) : (
        <NotificationList
          items={items}
          onRead={(id) => readOne.mutate(id)}
          hasMore={list.hasNextPage}
          loadingMore={list.isFetchingNextPage}
          onMore={() => void list.fetchNextPage()}
        />
      )}
    </div>
  )
}

export function NotificationList({
  items,
  onRead,
  hasMore,
  loadingMore,
  onMore,
  now,
}: {
  items: AppNotification[]
  onRead: (id: number) => void
  hasMore: boolean
  loadingMore: boolean
  onMore: () => void
  now?: Date
}) {
  return (
    <div className="space-y-4">
      <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 shadow-card">
        {items.map((n) => (
          <NotificationRow key={n.id} n={n} onRead={onRead} now={now} />
        ))}
      </ul>
      {hasMore && (
        <div className="flex justify-center">
          <Button onClick={onMore} disabled={loadingMore}>{loadingMore ? 'Loading…' : 'Load more'}</Button>
        </div>
      )}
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
          {unread && <span className="rounded-md bg-accent-500/15 px-1.5 py-0.5 font-medium text-accent-700 dark:text-accent-400">New</span>}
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
