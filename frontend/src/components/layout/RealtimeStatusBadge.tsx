import { Pause, Play } from 'lucide-react'
import { AppConnectionStatusBadge, Tooltip, type ConnectionStatus } from '@gewuyou/gkit-ui'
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

  if (realtimePaused) {
    const pausedLabel =
      bufferedCount > 0
        ? t.realtimeBuffer.badgePausedBuffered.replace('{count}', String(bufferedCount))
        : t.realtimeBuffer.badgePaused
    return (
      <Tooltip content={t.realtimeBuffer.badgeResumeTooltip} side="bottom">
        <button
          type="button"
          onClick={resume}
          data-testid="realtime-status-badge"
          data-status="paused"
          data-buffered-count={bufferedCount}
          aria-label={`${pausedLabel} — ${t.realtimeBuffer.resumeBtn}`}
          className="inline-flex h-9 min-w-9 items-center gap-1.5 rounded-lg border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] px-2.5 text-xs font-medium text-[var(--app-warning)] hover:opacity-90 transition-opacity cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
        >
          <Pause className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span className="hidden sm:inline tabular-nums">{pausedLabel}</span>
          {bufferedCount > 0 && <span className="sm:hidden tabular-nums">{bufferedCount}</span>}
          <Play className="h-3 w-3 shrink-0" aria-hidden="true" />
        </button>
      </Tooltip>
    )
  }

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
