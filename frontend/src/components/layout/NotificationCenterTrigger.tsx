import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Tooltip } from '@gewuyou/gkit-ui'
import { Bell } from 'lucide-react'
import { api } from '@/api/client'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function NotificationCenterTrigger() {
  const { locale, notificationsOpen, setNotificationsOpen, notificationsLastReadAt } = useUIStore()
  const t = getMessages(locale)
  const { can } = useAuthCapabilities()
  const canReadEvents = can('events.read')
  const pollMs = useAdaptiveRefetchInterval(15_000)

  const { data } = useQuery({
    queryKey: ['notifications-recent-events'],
    queryFn: () => api.listEvents({ limit: 15 }),
    enabled: canReadEvents,
    refetchInterval: pollMs,
  })

  const unreadCount = useMemo(() => {
    const events = data?.events ?? []
    if (!notificationsLastReadAt) return events.length
    const cutoff = Date.parse(notificationsLastReadAt)
    if (Number.isNaN(cutoff)) return events.length
    return events.filter((ev) => Date.parse(ev.created_at) > cutoff).length
  }, [data?.events, notificationsLastReadAt])

  if (!canReadEvents) return null

  return (
    <Tooltip content={t.notifications.triggerAria} side="bottom">
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="relative"
        aria-label={t.notifications.triggerAria}
        aria-expanded={notificationsOpen}
        data-testid="notification-center-trigger"
        onClick={() => setNotificationsOpen(true)}
      >
        <Bell className="h-4 w-4" aria-hidden="true" />
        {unreadCount > 0 && (
          <span
            data-testid="notification-unread-badge"
            className="absolute -right-0.5 -top-0.5 inline-flex min-w-4 h-4 px-1 items-center justify-center rounded-full bg-[var(--app-primary)] text-[var(--app-on-primary)] text-[10px] font-semibold tabular-nums"
          >
            {unreadCount > 9 ? '9+' : unreadCount}
          </span>
        )}
      </Button>
    </Tooltip>
  )
}
