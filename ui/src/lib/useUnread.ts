import { useQuery } from '@tanstack/react-query'
import { api } from './api'

/** Unread notifications, for owners and admins. The event stream refreshes it; the poll is a fallback. */
export function useUnread(enabled: boolean) {
  return useQuery({
    queryKey: ['notifications-unread'],
    queryFn: api.unreadNotifications,
    enabled,
    refetchInterval: 60_000,
  })
}
