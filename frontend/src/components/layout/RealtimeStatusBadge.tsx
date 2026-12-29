import { AppConnectionStatusBadge, mapRealtimeStatusToBadge } from '@gewuyou/gkit-ui'
import { triggerRealtimeReconnect, useRealtimePauseControls } from '@/lib/useRealtimeStream'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function RealtimeStatusBadge() {
  const locale = useUIStore((s) => s.locale)
  const status = useUIStore((s) => s.realtimeStatus)
  const realtimePaused = useUIStore((s) => s.realtimePaused)
  const bufferedCount = useUIStore((s) => s.bufferedTopics.length)
  const { resume } = useRealtimePauseControls()
  const t = getMessages(locale)

  const badgeStatus = mapRealtimeStatusToBadge(status)
  const isConnected = badgeStatus === 'connected'
  const isReconnecting = badgeStatus === 'reconnecting' || badgeStatus === 'connecting'

  const label = isConnected
    ? t.queues.realtimeConnected
    : isReconnecting
      ? t.queues.realtimeReconnecting
      : t.queues.realtimePolling
  const tooltip = realtimePaused
    ? t.realtimeBuffer.badgeResumeTooltip
    : isConnected
      ? t.queues.realtimeTooltipConnected
      : t.queues.realtimeTooltipReconnect

  return (
    <AppConnectionStatusBadge
      status={status}
      label={label}
      tooltip={tooltip}
      reconnectAriaLabel={t.queues.realtimeReconnectAria}
      onReconnect={() => triggerRealtimeReconnect()}
      paused={realtimePaused}
      bufferedCount={bufferedCount}
      pausedLabel={t.realtimeBuffer.badgePaused}
      onResume={resume}
      resumeAriaLabel={t.realtimeBuffer.resumeBtn}
      testId="realtime-status-badge"
      className="h-9 min-w-9"
    />
  )
}
