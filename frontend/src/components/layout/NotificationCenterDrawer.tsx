import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AppNotificationDrawer, Button, type AppNotificationItem } from '@gewuyou/gkit-ui'
import { ExternalLink } from 'lucide-react'
import { api } from '@/api/client'
import { getEventMeta } from '@/lib/eventMeta'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { isNotificationEventRead, useUIStore } from '@/stores/uiStore'

export function NotificationCenterDrawer() {
  const {
    locale,
    notificationsOpen,
    setNotificationsOpen,
    notificationsLastReadAt,
    notificationsReadIds,
    markNotificationsRead,
    markNotificationItemRead,
  } = useUIStore()
  const t = getMessages(locale)
  const navigate = useNavigate()
  const { can } = useAuthCapabilities()
  const canReadEvents = can('events.read')
  const [unreadOnly, setUnreadOnly] = useState(false)

  const { data } = useQuery({
    queryKey: ['notifications-recent-events'],
    queryFn: () => api.listEvents({ limit: 15 }),
    enabled: canReadEvents && notificationsOpen,
  })

  const events = useMemo(() => data?.events ?? [], [data?.events])
  const cutoffMs = useMemo(() => {
    if (!notificationsLastReadAt) return 0
    const parsed = Date.parse(notificationsLastReadAt)
    return Number.isNaN(parsed) ? 0 : parsed
  }, [notificationsLastReadAt])
  const readIdSet = useMemo(() => new Set(notificationsReadIds), [notificationsReadIds])

  const items = useMemo<AppNotificationItem[]>(() => {
    return events.map((ev) => {
      const meta = getEventMeta(ev.kind, locale)
      const message = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
      return {
        id: ev.id,
        title: (
          <span className="font-mono text-xs font-semibold text-[var(--app-fg)] truncate block">
            {ev.repo_full_name}
            {ev.pr_number > 0 ? `#${ev.pr_number}` : ''}
          </span>
        ),
        description: message,
        createdAt: ev.created_at,
        read: isNotificationEventRead(ev, cutoffMs, readIdSet),
        tone: meta.tone,
        category: meta.label,
      }
    })
  }, [cutoffMs, events, locale, readIdSet])

  const latestEventAt = useMemo(() => {
    let maxMs = 0
    let latestIso: string | undefined
    for (const ev of events) {
      const ms = Date.parse(ev.created_at)
      if (!Number.isNaN(ms) && ms >= maxMs) {
        maxMs = ms
        latestIso = ev.created_at
      }
    }
    return latestIso
  }, [events])

  useEffect(() => {
    if (!notificationsOpen || typeof document === 'undefined') return
    const syncListTestId = () => {
      const drawerBody = document.querySelector('.mergerail-notification-drawer [data-slot="dialog-body"]')
      if (!drawerBody) return false
      const firstList = drawerBody.querySelector('ul')
      const wrapper = firstList?.closest('.space-y-4')
      if (wrapper) {
        wrapper.setAttribute('data-testid', 'notification-center-list')
        return true
      }
      return false
    }
    if (syncListTestId()) return
    const frame = window.requestAnimationFrame(() => {
      syncListTestId()
    })
    return () => window.cancelAnimationFrame(frame)
  }, [notificationsOpen, items, unreadOnly])

  return (
    <AppNotificationDrawer
      open={notificationsOpen}
      onOpenChange={setNotificationsOpen}
      side="right"
      size="md"
      className="mergerail-notification-drawer"
      title={t.notifications.title}
      description={t.notifications.description}
      emptyTitle={t.notifications.empty}
      items={items}
      groupByDate
      unreadOnly={unreadOnly}
      onUnreadOnlyChange={setUnreadOnly}
      onMarkRead={markNotificationItemRead}
      onMarkAllRead={() => markNotificationsRead(latestEventAt ?? new Date().toISOString())}
      footer={
        <div className="flex w-full items-center justify-end gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setNotificationsOpen(false)
              navigate('/events')
            }}
          >
            <span>{t.notifications.viewAllEvents}</span>
            <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
          </Button>
        </div>
      }
    />
  )
}
