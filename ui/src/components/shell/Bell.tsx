import { Bell as BellIcon } from 'lucide-react'
import { Link } from '../../lib/router'
import { cn } from '../../lib/cn'
import { badgeCount } from '../../lib/notifications'

/** The bell in the shell header, with the unread count. Red when something critical is unread. */
export function Bell({ unread, critical, onRail }: { unread: number; critical: number; onRail?: boolean }) {
  const label = unread === 0 ? 'Notifications, none unread' : `Notifications, ${unread} unread${critical ? `, ${critical} critical` : ''}`

  return (
    <Link
      to="/notifications"
      aria-label={label}
      title={label}
      className={cn(
        'relative grid size-11 place-items-center rounded-lg md:size-9',
        onRail ? 'text-rail-muted hover:bg-white/10 hover:text-rail-fg' : 'text-muted-foreground hover:bg-surface-2 hover:text-foreground',
      )}
    >
      <BellIcon aria-hidden className="size-5" strokeWidth={1.5} />
      {unread > 0 && (
        <span
          data-testid="bell-badge"
          className={cn(
            'absolute right-0.5 top-0.5 min-w-4.5 rounded-full px-1 text-center font-mono text-[0.625rem] font-semibold leading-4.5',
            // White on the light theme's dark amber (3.3:1 with ink); ink on the dark theme's bright amber.
            critical > 0 ? 'bg-danger text-white' : 'bg-attention text-white dark:text-slate-950',
          )}
        >
          {badgeCount(unread)}
        </span>
      )}
    </Link>
  )
}
