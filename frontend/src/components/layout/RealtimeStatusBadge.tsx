import { AppConnectionStatusBadge, type ConnectionStatus } from '@gewuyou/gkit-ui'
import { triggerRealtimeReconnect } from '@/lib/useRealtimeStream'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function RealtimeStatusBadge() {
  const locale = useUIStore((s) => s.locale)
  const status = useUIStore((s) => s.realtimeStatus)
  const t = getMessages(locale)

  const isConnected = status === 'connected'
  const isReconnecting = status === 'reconnecting' || status === 'connecting'
  const badgeStatus: ConnectionStatus =
    status === 'connected' || status === 'connecting' || status === 'reconnecting' ? status : 'polling'

  const label = isConnected
    ? t.queues.realtimeConnected
    : isReconnecting
      ? t.queues.realtimeReconnecting
      : t.queues.realtimePolling
  const tooltip = isConnected ? t.queues.realtimeTooltipConnected : t.queues.realtimeTooltipReconnect

  return (
    <AppConnectionStatusBadge
      status={badgeStatus}
      label={label}
      tooltip={tooltip}
      reconnectAriaLabel={t.queues.realtimeReconnectAria}
      onReconnect={() => triggerRealtimeReconnect()}
      testId="realtime-status-badge"
      className="h-9 min-w-9"
    />
  )
}
