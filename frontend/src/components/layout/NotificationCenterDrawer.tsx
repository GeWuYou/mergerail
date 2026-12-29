import { useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AppDrawer, Badge, Button, EmptyState } from '@gewuyou/gkit-ui'
import { Bell, CheckCheck, ExternalLink } from 'lucide-react'
import { api } from '@/api/client'
import { getEventMeta } from '@/lib/eventMeta'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { formatDateTime, formatRelativeTime } from '@/lib/utils'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { useUIStore } from '@/stores/uiStore'

export function NotificationCenterDrawer() {
  const { locale, notificationsOpen, setNotificationsOpen, notificationsLastReadAt, markNotificationsRead } =
    useUIStore()
  const t = getMessages(locale)
  const navigate = useNavigate()
  const { can } = useAuthCapabilities()
  const canReadEvents = can('events.read')

  const { data } = useQuery({
    queryKey: ['notifications-recent-events'],
    queryFn: () => api.listEvents({ limit: 15 }),
    enabled: canReadEvents && notificationsOpen,
  })

  const events = useMemo(() => data?.events ?? [], [data?.events])
  const cutoff = notificationsLastReadAt ? Date.parse(notificationsLastReadAt) : 0

  return (
    <AppDrawer
      open={notificationsOpen}
      onOpenChange={setNotificationsOpen}
      side="right"
      size="md"
      title={t.notifications.title}
      description={t.notifications.description}
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={events.length === 0}
            onClick={() => markNotificationsRead(events[0]?.created_at ?? new Date().toISOString())}
          >
            <CheckCheck className="h-3.5 w-3.5" />
            <span>{t.notifications.markAllRead}</span>
          </Button>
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
            <ExternalLink className="h-3.5 w-3.5" />
          </Button>
        </div>
      }
    >
      {events.length === 0 ? (
        <EmptyState icon={Bell} title={t.notifications.empty} />
      ) : (
        <div className="space-y-2.5" data-testid="notification-center-list">
          {events.map((ev) => {
            const meta = getEventMeta(ev.kind, locale)
            const isUnread = !cutoff || Date.parse(ev.created_at) > cutoff
            const message = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
            return (
              <div
                key={ev.id}
                className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3 space-y-1.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center flex-wrap gap-1.5 min-w-0">
                    {isUnread && <span className="h-2 w-2 rounded-full bg-[var(--app-primary)] shrink-0" />}
                    <Badge variant={meta.tone}>{meta.label}</Badge>
                    <span className="font-mono text-xs font-semibold text-[var(--app-fg)] truncate">
                      {ev.repo_full_name}
                      {ev.pr_number > 0 ? `#${ev.pr_number}` : ''}
                    </span>
                  </div>
                  <time
                    dateTime={ev.created_at}
                    title={formatDateTime(ev.created_at, locale)}
                    className="text-[11px] text-[var(--app-fg-faint)] tabular-nums shrink-0"
                  >
                    {formatRelativeTime(ev.created_at, locale)}
                  </time>
                </div>
                <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed break-words m-0">{message}</p>
              </div>
            )
          })}
        </div>
      )}
    </AppDrawer>
  )
}
