import { useQuery } from '@tanstack/react-query'
import { Badge, DomainCard, Skeleton } from '@gewuyou/gkit-ui'
import { MessageSquareCode } from 'lucide-react'
import { p2Api } from '@/api/p2'
import { getMessages, type Locale } from '@/locales'

export function ChatOpsStatusCard({ locale }: { locale: Locale }) {
  const t = getMessages(locale)
  const tp = t.p2.chatops
  const { data, isLoading } = useQuery({
    queryKey: ['chatops-status'],
    queryFn: p2Api.getChatOpsStatus,
    refetchOnWindowFocus: false,
  })

  return (
    <DomainCard title={tp.statusTitle} description={tp.statusDesc} icon={MessageSquareCode}>
      {isLoading && !data ? (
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
              <div className="font-mono text-[11px] text-[var(--app-fg-muted)] break-all">
                {data.slack_callback_url}
              </div>
            </div>
            <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-[var(--app-fg)]">{tp.feishuLabel}</span>
                <Badge variant={data.feishu_enabled ? 'success' : 'neutral'} dot>
                  {data.feishu_enabled ? tp.configured : tp.unconfigured}
                </Badge>
              </div>
              <div className="font-mono text-[11px] text-[var(--app-fg-muted)] break-all">
                {data.feishu_callback_url}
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
