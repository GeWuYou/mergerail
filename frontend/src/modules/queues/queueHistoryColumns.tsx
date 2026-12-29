import type { ReactNode } from 'react'
import { Badge, type DataTableColumn } from '@gewuyou/gkit-ui'
import type { QueueHistoryItem } from '@/api/client'
import { formatDateTime, formatDuration, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { PrTitleLink, QueueHistoryRowActions } from './QueueHistoryMobileCard'

export function buildQueueHistoryColumns({
  locale,
  canOperate,
  retryPending,
  renderOutcomeBadges,
  onRetry,
  onRevert,
}: {
  locale: Locale
  canOperate: boolean
  retryPending: boolean
  renderOutcomeBadges: (item: QueueHistoryItem) => ReactNode
  onRetry: (item: QueueHistoryItem) => void
  onRevert: (item: QueueHistoryItem) => void
}): DataTableColumn<QueueHistoryItem>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'pr',
      label: t.queues.historyColPR,
      pinned: true,
      sortable: true,
      render: (item) => (
        <div className="min-w-0 max-w-[340px] overflow-hidden">
          <div className="flex items-center gap-2 min-w-0">
            <Badge variant="neutral" className="shrink-0">
              #{item.pr_number}
            </Badge>
            <PrTitleLink url={item.html_url} title={item.title} className="font-medium text-[var(--app-fg)] truncate" />
          </div>
          <div className="mt-1 flex items-center flex-wrap gap-2 text-xs text-[var(--app-fg-faint)] font-mono min-w-0">
            <span className="truncate max-w-full">{item.repo_full_name}</span>
            <span className="shrink-0">· {shortSha(item.head_sha)}</span>
            {item.author && <span className="truncate max-w-full">· @{item.author}</span>}
          </div>
        </div>
      ),
    },
    {
      key: 'result',
      label: t.queues.historyColResult,
      sortable: true,
      render: (item) => (
        <div className="min-w-0 max-w-[260px] overflow-hidden">
          {renderOutcomeBadges(item)}
          {item.last_error && (
            <p className="text-xs text-[var(--app-fg-muted)] mt-1 line-clamp-2 break-words">
              {resolveLocalizedMessage(item.last_error_key, item.last_error_params, item.last_error, locale)}
            </p>
          )}
        </div>
      ),
    },
    {
      key: 'commit_author',
      label: t.queues.historyColCommitAuthor,
      defaultHidden: true,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)]',
      render: (item) => `${shortSha(item.head_sha)}${item.author ? ` · @${item.author}` : ''}`,
    },
    {
      key: 'duration',
      label: t.queues.historyColDuration,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (item) => (
        <>
          <div className="text-xs font-semibold tabular-nums text-[var(--app-fg)]">
            {formatDuration(item.lead_time_sec)}
          </div>
          {(item.wait_time_sec != null || item.ci_time_sec != null) && (
            <div className="text-xs text-[var(--app-fg-faint)] tabular-nums mt-0.5">
              {t.queues.stageWaitShort} {formatDuration(item.wait_time_sec)} · {t.queues.stageCIShort}{' '}
              {formatDuration(item.ci_time_sec)}
            </div>
          )}
        </>
      ),
    },
    {
      key: 'updates',
      label: t.queues.historyColUpdates,
      sortable: true,
      align: 'right',
      cellClassName: 'whitespace-nowrap text-xs tabular-nums text-[var(--app-fg-muted)]',
      render: (item) => item.branch_update_count,
    },
    {
      key: 'completed',
      label: t.queues.historyColCompleted,
      sortable: true,
      cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (item) => (
        <time dateTime={item.completed_at} title={formatDateTime(item.completed_at, locale)}>
          {formatRelativeTime(item.completed_at, locale)}
        </time>
      ),
    },
    {
      key: 'actions',
      label: t.queues.historyColActions,
      pinned: true,
      align: 'right',
      cellClassName: 'whitespace-nowrap',
      render: (item) => (
        <QueueHistoryRowActions
          item={item}
          canOperate={canOperate}
          retryPending={retryPending}
          viewCiLabel={t.dashboard.viewCI}
          retryLabel={t.queues.retry}
          revertLabel={t.queues.revert.button}
          onRetry={onRetry}
          onRevert={onRevert}
        />
      ),
    },
  ]
}
