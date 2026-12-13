import { Bell, CircleHelp, History, KeyRound, KeySquare, LayoutDashboard, Laptop, Settings2, ShieldCheck, UserRound, Users, type LucideIcon } from 'lucide-react'
import type { RouteId } from '../../lib/routes'

/** One icon per page, shared by the rail, the bottom bar and the More sheet. */
export const ICONS: Record<RouteId, LucideIcon> = {
  dashboard: LayoutDashboard,
  devices: Laptop,
  acl: ShieldCheck,
  people: Users,
  ssh: KeySquare,
  keys: KeyRound,
  activity: History,
  notifications: Bell,
  settings: Settings2,
  help: CircleHelp,
  account: UserRound,
}
