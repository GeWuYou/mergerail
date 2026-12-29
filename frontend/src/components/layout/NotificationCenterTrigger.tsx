import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AppNotificationTrigger, Tooltip } from '@gewuyou/gkit-ui'
import { api } from '@/api/client'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { getMessages } from '@/locales'
import { isNotificationEventRead, useUIStore } from '@/stores/uiStore'

export function NotificationCenterTrigger() {
  const { locale, notificationsOpen, setNotificationsOpen, notificationsLastReadAt, notificationsReadIds } =
    useUIStore()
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
    const parsedCutoff = notificationsLastReadAt ? Date.parse(notificationsLastReadAt) : 0
    const cutoffMs = Number.isNaN(parsedCutoff) ? 0 : parsedCutoff
    const readIdSet = new Set(notificationsReadIds)
    return events.filter((ev) => !isNotificationEventRead(ev, cutoffMs, readIdSet)).length
  }, [data?.events, notificationsLastReadAt, notificationsReadIds])

  if (!canReadEvents) return null

  return (
    <Tooltip content={t.notifications.triggerAria} side="bottom">
      <span className="inline-flex" data-testid="notification-center-trigger">
        <AppNotificationTrigger
          count={unreadCount}
          maxCount={9}
          active={notificationsOpen}
          label={t.notifications.triggerAria}
          onOpen={() => setNotificationsOpen(true)}
        />
      </span>
    </Tooltip>
  )
}
