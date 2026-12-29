import type { ReactNode } from 'react'
import { ExternalLink, RotateCcw, Undo2 } from 'lucide-react'
import type { QueueHistoryItem } from '@/api/client'
import { Badge, Button, ConfirmDialog, Tooltip } from '@gewuyou/gkit-ui'
import { getEjectCategoryMeta } from '@/lib/eventMeta'
import { formatCandidateRef, formatShortCandidateRef } from '@/lib/refs'
import { exportRowsAsCsv, exportRowsAsJson } from '@/lib/tableExport'
import { cn, formatDateTime, formatDuration, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { QueueDiagnosticButton } from './QueueDiagnosticButton'

export function QueueHistoryOutcomeBadges({ item, locale }: { item: QueueHistoryItem; locale: Locale }) {
  const t = getMessages(locale)
  const catMeta = item.state === 'EJECTED' ? getEjectCategoryMeta(item.eject_category, locale) : null
  return (
    <div className="flex min-w-0 items-center flex-wrap gap-1.5">
      {item.state === 'MERGED' ? (
        <Badge variant={item.merged_by_queue ? 'success' : 'neutral'}>
          {item.merged_by_queue ? t.queues.historyMergedQueue : t.queues.historyMergedExt}
        </Badge>
      ) : item.state === 'EJECTED' ? (
        <>
          <Badge variant="danger">{t.queues.historyStateEjected}</Badge>
          {catMeta && <Badge variant="warning">{catMeta.label}</Badge>}
        </>
      ) : (
        <Badge variant="neutral">{t.queues.historyStateRemoved}</Badge>
      )}
      {item.batch_id && (
        <Tooltip content={formatCandidateRef(item.batch_id)} side="top">
          <Badge
            variant="primary"
            truncate
            data-testid={`history-batch-badge-${item.pr_number}`}
            className="max-w-full font-mono"
            title={formatCandidateRef(item.batch_id)}
          >
            {t.queues.batchHistoryBadge.replace('{ref}', formatShortCandidateRef(item.batch_id))}
          </Badge>
        </Tooltip>
      )}
    </div>
  )
}

export function exportQueueHistoryRows(format: 'csv' | 'json', subset: readonly QueueHistoryItem[]): void {
  if (format === 'json') {
    exportRowsAsJson('mergerail-queue-history.json', subset)
    return
  }
  exportRowsAsCsv('mergerail-queue-history.csv', subset, [
    { key: 'repo', header: 'Repository', value: (r) => r.repo_full_name },
    { key: 'pr', header: 'PR', value: (r) => r.pr_number },
    { key: 'title', header: 'Title', value: (r) => r.title },
    { key: 'state', header: 'State', value: (r) => r.state },
    { key: 'category', header: 'Eject Category', value: (r) => r.eject_category ?? '' },
    { key: 'lead_sec', header: 'Lead Sec', value: (r) => r.lead_time_sec ?? '' },
    { key: 'completed_at', header: 'Completed At', value: (r) => r.completed_at },
  ])
}

export function QueueHistoryRowActions({
  item,
  canOperate,
  retryPending,
  viewCiLabel,
  retryLabel,
  revertLabel,
  onRetry,
  onRevert,
}: {
  item: QueueHistoryItem
  canOperate: boolean
  retryPending: boolean
  viewCiLabel: string
  retryLabel: string
  revertLabel: string
  onRetry: (item: QueueHistoryItem) => void
  onRevert: (item: QueueHistoryItem) => void
}) {
  return (
    <div className="inline-flex items-center gap-1.5">
      <QueueDiagnosticButton repo={item.repo_full_name} pr={item.pr_number} attemptId={item.id} />
      {item.last_ci_url && (
        <Button variant="ghost" size="sm" asChild>
          <a href={item.last_ci_url} target="_blank" rel="noreferrer">
            <ExternalLink className="h-3.5 w-3.5" />
            <span>{viewCiLabel}</span>
          </a>
        </Button>
      )}
      {canOperate && item.state === 'EJECTED' && (
        <Button variant="outline" size="sm" onClick={() => onRetry(item)} disabled={retryPending}>
          <RotateCcw className="h-3.5 w-3.5" />
          <span>{retryLabel}</span>
        </Button>
      )}
      {canOperate && item.state === 'MERGED' && (
        <Button variant="outline" size="sm" data-testid={`revert-pr-${item.pr_number}`} onClick={() => onRevert(item)}>
          <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{revertLabel}</span>
        </Button>
      )}
    </div>
  )
}

export function PrTitleLink({ url, title, className }: { url?: string; title: string; className: string }) {
  return url ? (
    <a
      href={url}
      target="_blank"
      rel="noreferrer"
      className={cn(className, 'hover:text-[var(--app-primary-text)] hover:underline')}
    >
      {title}
    </a>
  ) : (
    <span className={className}>{title}</span>
  )
}

interface QueueHistoryMobileCardProps {
  item: QueueHistoryItem
  locale: Locale
  canOperate: boolean
  retryPending: boolean
  renderOutcomeBadges: (item: QueueHistoryItem) => ReactNode
  onRetry: (item: QueueHistoryItem) => void
  onRevert: (item: QueueHistoryItem) => void
}

export function QueueHistoryMobileCard({
  item,
  locale,
  canOperate,
  retryPending,
  renderOutcomeBadges,
  onRetry,
  onRevert,
}: QueueHistoryMobileCardProps) {
  const t = getMessages(locale)
  const hasCi = Boolean(item.last_ci_url)
  const hasRetry = canOperate && item.state === 'EJECTED'
  const hasRevert = canOperate && item.state === 'MERGED'
  const actionCount = 1 + (hasCi ? 1 : 0) + (hasRetry ? 1 : 0) + (hasRevert ? 1 : 0)

  return (
    <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-2.5">
      <div className="space-y-1">
        <div className="flex items-start gap-2 min-w-0">
          <Badge variant="neutral" className="shrink-0 mt-0.5">
            #{item.pr_number}
          </Badge>
          <PrTitleLink
            url={item.html_url}
            title={item.title}
            className="text-sm font-semibold text-[var(--app-fg)] line-clamp-2 min-w-0"
          />
        </div>
        <div className="flex items-center flex-wrap gap-x-2 gap-y-0.5 text-xs text-[var(--app-fg-faint)] font-mono">
          <span className="break-all">{item.repo_full_name}</span>
          <span>· {shortSha(item.head_sha)}</span>
          {item.author && <span>· @{item.author}</span>}
        </div>
      </div>

      {renderOutcomeBadges(item)}

      {item.last_error && (
        <p className="text-xs text-[var(--app-fg-muted)] line-clamp-2 break-words leading-relaxed">
          {resolveLocalizedMessage(item.last_error_key, item.last_error_params, item.last_error, locale)}
        </p>
      )}

      <div className="grid grid-cols-3 gap-2 rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] px-2.5 py-2 text-xs">
        <div>
          <div className="text-xs text-[var(--app-fg-faint)]">{t.queues.historyColDuration}</div>
          <div className="font-semibold tabular-nums text-[var(--app-fg)]">{formatDuration(item.lead_time_sec)}</div>
          {(item.wait_time_sec != null || item.ci_time_sec != null) && (
            <div className="text-xs text-[var(--app-fg-faint)] tabular-nums truncate">
              {t.queues.stageWaitShort} {formatDuration(item.wait_time_sec)} · {t.queues.stageCIShort}{' '}
              {formatDuration(item.ci_time_sec)}
            </div>
          )}
        </div>
        <div>
          <div className="text-xs text-[var(--app-fg-faint)]">{t.queues.historyColUpdates}</div>
          <div className="font-semibold tabular-nums text-[var(--app-fg)]">{item.branch_update_count}</div>
        </div>
        <div>
          <div className="text-xs text-[var(--app-fg-faint)]">{t.queues.historyColCompleted}</div>
          <time
            dateTime={item.completed_at}
            title={formatDateTime(item.completed_at, locale)}
            className="block tabular-nums text-[var(--app-fg-muted)] truncate"
          >
            {formatRelativeTime(item.completed_at, locale)}
          </time>
        </div>
      </div>

      <div className={cn('grid gap-2 pt-1', actionCount === 1 ? 'grid-cols-1' : 'grid-cols-2')}>
        <QueueDiagnosticButton
          repo={item.repo_full_name}
          pr={item.pr_number}
          attemptId={item.id}
          variant="outline"
          className="w-full"
        />
        {hasCi && (
          <Button variant="outline" size="sm" data-action-layout="block" className="w-full" asChild>
            <a href={item.last_ci_url} target="_blank" rel="noreferrer">
              <ExternalLink className="h-3.5 w-3.5" />
              <span>{t.dashboard.viewCI}</span>
            </a>
          </Button>
        )}
        {hasRetry && (
          <Button
            variant="default"
            size="sm"
            data-action-layout="block"
            className={cn('w-full', actionCount === 3 && 'col-span-2')}
            onClick={() => onRetry(item)}
            disabled={retryPending}
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span>{t.queues.retry}</span>
          </Button>
        )}
        {hasRevert && (
          <Button
            variant="outline"
            size="sm"
            data-action-layout="block"
            className={cn('w-full', actionCount === 3 && 'col-span-2')}
            onClick={() => onRevert(item)}
          >
            <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{t.queues.revert.button}</span>
          </Button>
        )}
      </div>
    </article>
  )
}

export function QueueHistoryConfirmDialogs({
  locale,
  retryTarget,
  retryingSingle,
  onCloseRetry,
  onConfirmRetry,
  pendingBulkRetry,
  retryingBulk,
  onCloseBulkRetry,
  onConfirmBulkRetry,
}: {
  locale: Locale
  retryTarget: QueueHistoryItem | null
  retryingSingle: boolean
  onCloseRetry: () => void
  onConfirmRetry: (item: QueueHistoryItem) => void
  pendingBulkRetry: readonly QueueHistoryItem[] | null
  retryingBulk: boolean
  onCloseBulkRetry: () => void
  onConfirmBulkRetry: (items: readonly QueueHistoryItem[]) => void
}) {
  const t = getMessages(locale)
  return (
    <>
      <ConfirmDialog
        open={Boolean(retryTarget)}
        onOpenChange={(open) => !open && onCloseRetry()}
        title={t.queues.retryConfirmTitle}
        description={
          retryTarget
            ? `${retryTarget.repo_full_name}#${retryTarget.pr_number} — ${t.queues.retryConfirmDesc}`
            : t.queues.retryConfirmDesc
        }
        confirmLabel={t.queues.retry}
        cancelLabel={t.status.cancel}
        loading={retryingSingle}
        onConfirm={() => retryTarget && onConfirmRetry(retryTarget)}
      />

      <ConfirmDialog
        open={Boolean(pendingBulkRetry && pendingBulkRetry.length > 0)}
        onOpenChange={(open) => !open && onCloseBulkRetry()}
        title={t.p1.bulkRetryConfirmTitle}
        description={
          pendingBulkRetry ? t.p1.bulkRetryConfirmDesc.replace('{count}', String(pendingBulkRetry.length)) : ''
        }
        confirmLabel={t.queues.retry}
        cancelLabel={t.status.cancel}
        loading={retryingBulk}
        onConfirm={() => pendingBulkRetry && onConfirmBulkRetry(pendingBulkRetry)}
      />
    </>
  )
}
