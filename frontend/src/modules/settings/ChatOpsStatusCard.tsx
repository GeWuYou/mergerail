import { useQuery } from '@tanstack/react-query'
import { AppErrorFeedback, Badge, Button, DomainCard, Skeleton, useCopyWithFeedback } from '@gewuyou/gkit-ui'
import { Check, Copy, MessageSquareCode } from 'lucide-react'
import { p2Api } from '@/api/p2'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function ChatOpsStatusCard({ locale }: { locale: Locale }) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const tp = t.p2.chatops
  const { copiedKey, copy: copyText } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })
  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['chatops-status'],
    queryFn: p2Api.getChatOpsStatus,
    refetchOnWindowFocus: false,
  })

  return (
    <DomainCard title={tp.statusTitle} description={tp.statusDesc} icon={MessageSquareCode}>
      {isError && !data ? (
        <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={() => void refetch()} />
      ) : isLoading && !data ? (
        <Skeleton className="h-14 w-full rounded-xl" />
      ) : data ? (
        <div className="space-y-3 text-xs" data-testid="chatops-status-card">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-[var(--app-fg)]">{tp.slackLabel}</span>
                <Badge variant={data.slack_enabled ? 'success' : 'neutral'} dot>
                  {data.slack_enabled ? tp.configured : tp.unconfigured}
                </Badge>
              </div>
              <div className="flex items-center justify-between gap-2 min-w-0">
                <span className="font-mono text-xs text-[var(--app-fg-muted)] break-all">
                  {data.slack_callback_url}
                </span>
                <Button
                  type="button"
                  size="iconSm"
                  variant="ghost"
                  aria-label={`${tp.copyCallbackUrl}: ${tp.slackLabel}`}
                  onClick={() => void copyText('slack', data.slack_callback_url)}
                >
                  {copiedKey === 'slack' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                </Button>
              </div>
            </div>
            <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-[var(--app-fg)]">{tp.feishuLabel}</span>
                <Badge variant={data.feishu_enabled ? 'success' : 'neutral'} dot>
                  {data.feishu_enabled ? tp.configured : tp.unconfigured}
                </Badge>
              </div>
              <div className="flex items-center justify-between gap-2 min-w-0">
                <span className="font-mono text-xs text-[var(--app-fg-muted)] break-all">
                  {data.feishu_callback_url}
                </span>
                <Button
                  type="button"
                  size="iconSm"
                  variant="ghost"
                  aria-label={`${tp.copyCallbackUrl}: ${tp.feishuLabel}`}
                  onClick={() => void copyText('feishu', data.feishu_callback_url)}
                >
                  {copiedKey === 'feishu' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                </Button>
              </div>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="neutral">{tp.replayWindow.replace('{sec}', String(data.replay_window_sec))}</Badge>
            <Badge variant="neutral">
              {data.allowed_users_count > 0
                ? tp.allowedUsers.replace('{count}', String(data.allowed_users_count))
                : tp.allOperators}
            </Badge>
            <Badge variant="info" className="font-mono">
              {tp.supportedActions.replace('{actions}', data.supported_actions.join(', '))}
            </Badge>
          </div>
        </div>
      ) : null}
    </DomainCard>
  )
}
