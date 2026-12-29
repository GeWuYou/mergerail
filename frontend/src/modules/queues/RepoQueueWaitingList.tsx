import { Badge, Button } from '@gewuyou/gkit-ui'
import { ArrowUp, Loader2, PanelRightOpen, XCircle } from 'lucide-react'
import type { QueueItem } from '@/api/client'
import { formatDuration } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { QueueDiagnosticButton } from './QueueDiagnosticButton'

export function RepoQueueWaitingList({
  repoFullName,
  items,
  activeAheadCount,
  avgLeadSec,
  locale,
  canOperate,
  promotePending,
  pendingKey,
  onPromote,
  onEject,
  onInspectItem,
}: {
  repoFullName: string
  items: readonly QueueItem[]
  activeAheadCount: number
  avgLeadSec?: number | null
  locale: Locale
  canOperate: boolean
  promotePending: boolean
  pendingKey: string | null
  onPromote: (full: string, pr: number) => void
  onEject: (target: { full: string; pr: number }) => void
  onInspectItem?: (repo: string, pr: number, item?: QueueItem) => void
}) {
  const t = getMessages(locale)
  if (items.length === 0) return null

  return (
    <div className="space-y-2">
      <div className="text-xs font-semibold text-[var(--app-fg-muted)]">
        {t.dashboard.waitingQueue} ({items.length})
      </div>
      <div className="divide-y divide-[var(--app-border)] rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] overflow-hidden">
        {items.map((item, idx) => {
          const queuePosition = idx + 1 + activeAheadCount
          const etaUnits = Math.max(1, idx + activeAheadCount)
          const etaSec = avgLeadSec ? Math.round(avgLeadSec * etaUnits) : null
          const isPromotingItem = promotePending || pendingKey === `promote:${repoFullName}#${item.pr_number}`
          return (
            <div
              key={item.id}
              className="px-2.5 sm:px-4 py-2.5 sm:py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 text-sm hover:bg-[var(--app-surface-hover)] transition-colors"
            >
              <div className="flex items-start sm:items-center flex-wrap gap-1.5 sm:gap-2 min-w-0">
                <Badge variant={item.state === 'WAITING_DEP' ? 'warning' : 'neutral'}>#{item.pr_number}</Badge>
                <span
                  data-testid={`queue-pos-${item.pr_number}`}
                  className="font-mono text-[11px] text-[var(--app-fg-faint)] tabular-nums"
                >
                  {t.queues.queuePosition.replace('{pos}', String(queuePosition))}
                </span>
                {item.lane && (
                  <Badge variant={item.lane === 'shared' ? 'warning' : 'neutral'} className="font-mono text-[10px]">
                    {t.queues.laneBadge.replace('{lane}', item.lane)}
                  </Badge>
                )}
                {item.html_url ? (
                  <a
                    href={item.html_url}
                    target="_blank"
                    rel="noreferrer"
                    className="font-medium text-[var(--app-fg)] hover:text-[var(--app-primary-text)] hover:underline line-clamp-2 sm:truncate min-w-0"
                  >
                    {item.title}
                  </a>
                ) : (
                  <span className="font-medium text-[var(--app-fg)] line-clamp-2 sm:truncate min-w-0">
                    {item.title}
                  </span>
                )}
                {item.priority_label && <Badge variant="info">{item.priority_label}</Badge>}
                {(item.depends_on?.length ?? 0) > 0 && (
                  <Badge variant="warning">
                    {t.dashboard.dependsOn}: {item.depends_on!.map((d) => `#${d}`).join(', ')}
                  </Badge>
                )}
                {etaSec !== null && (
                  <span
                    data-testid={`queue-eta-${item.pr_number}`}
                    className="text-[11px] text-[var(--app-fg-faint)] tabular-nums"
                  >
                    · {t.queues.etaPrefix} ~{formatDuration(etaSec)}
                  </span>
                )}
              </div>
              <div className="flex flex-wrap items-center sm:justify-end gap-1.5 pt-1 sm:pt-0 border-t sm:border-t-0 border-[var(--app-border)]/60">
                <span className="font-mono text-xs text-[var(--app-fg-faint)] mr-1">
                  {t.queues.weightPrefix.replace('{weight}', String(item.priority_weight))}
                </span>
                {onInspectItem && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => onInspectItem(repoFullName, item.pr_number, item)}
                  >
                    <PanelRightOpen className="h-3.5 w-3.5" />
                    <span>{t.p1.queues.inspectBtn}</span>
                  </Button>
                )}
                <QueueDiagnosticButton repo={repoFullName} pr={item.pr_number} />
                {canOperate && (
                  <div className="flex items-center gap-1.5">
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={isPromotingItem}
                      onClick={() => onPromote(repoFullName, item.pr_number)}
                    >
                      {isPromotingItem ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <ArrowUp className="h-3.5 w-3.5" />
                      )}
                      <span>{t.dashboard.promote}</span>
                    </Button>
                    <Button
                      size="iconSm"
                      variant="ghost"
                      className="h-9 w-9 sm:h-8 sm:w-8"
                      aria-label={`${t.dashboard.eject} #${item.pr_number}`}
                      onClick={() => onEject({ full: repoFullName, pr: item.pr_number })}
                    >
                      <XCircle className="h-4 w-4 text-[var(--app-danger)]" />
                    </Button>
                  </div>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
