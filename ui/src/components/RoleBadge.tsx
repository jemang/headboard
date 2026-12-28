import { cn } from '../lib/cn'
import { roleTone, type RoleTone } from '../lib/members'

const TONE: Record<RoleTone, string> = {
  owner: 'bg-role-owner/15 text-role-owner',
  admin: 'bg-role-admin/15 text-role-admin',
  network: 'bg-accent-500/15 text-accent-700 dark:text-accent-400',
  neutral: 'bg-surface-2 text-muted-foreground',
}

/**
 * A role as a badge. The three roles that can change things each have a colour
 * of their own, so the few people with power are found at a glance in a long
 * list; an auditor and a member stay plain. The word is always there, so the
 * colour never carries the meaning alone.
 */
export function RoleBadge({ role }: { role: string }) {
  return (
    <span className={cn('badge inline-flex h-auto items-center rounded-md border-0 px-1.5 py-0.5 font-mono text-xs font-medium', TONE[roleTone(role)])}>
      {role}
    </span>
  )
}
