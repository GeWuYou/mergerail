import type { ReactNode } from 'react'
import { Activity, Copy, ExternalLink, Filter, RotateCcw, Undo2 } from 'lucide-react'
import {
  Badge,
  MENU_GROUPS,
  Tooltip,
  type AdaptiveFilterField,
  type AppDataTableSort,
  type DataTableColumn,
  type MenuAction,
} from '@gewuyou/gkit-ui'
import type { EjectCategory, QueueHistoryItem } from '@/api/client'
import { getEjectCategoryMeta } from '@/lib/eventMeta'
import { formatDateTime, formatDuration, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { openExternalUrl } from '@/platform/browser'
import { PrTitleLink, QueueHistoryRowActions } from './QueueHistoryMobileCard'

const EJECT_CATEGORIES: readonly EjectCategory[] = [
  'ci_failed',
  'conflict',
  'ci_timeout',
  'ci_missing',
  'active_push',
  'manual',
  'update_failed',
  'merge_rejected',
  'other',
]

export const DEFAULT_HISTORY_SORT: AppDataTableSort = { key: 'completed', direction: 'desc' }

export type ServerHistorySortBy = 'completed' | 'pr' | 'state' | 'duration'
const SERVER_SORT_TO_COL: Record<ServerHistorySortBy, string> = {
  completed: 'completed',
  pr: 'pr',
  state: 'result',
  duration: 'duration',
}
export const COL_TO_SERVER_SORT: Record<string, ServerHistorySortBy> = {
  completed: 'completed',
  pr: 'pr',
  result: 'state',
  duration: 'duration',
}

export function parseHistoryUrlSort(searchParams: URLSearchParams): AppDataTableSort {
  const rawBy = searchParams.get('sort_by')
  const rawDir = searchParams.get('sort_dir')
  const colKey = rawBy && rawBy in SERVER_SORT_TO_COL ? SERVER_SORT_TO_COL[rawBy as ServerHistorySortBy] : null
  const dir = rawDir === 'asc' || rawDir === 'desc' ? rawDir : null
  if (colKey && dir) return { key: colKey, direction: dir }
  return DEFAULT_HISTORY_SORT
}

export function buildQueueHistoryFilterFields(
  stateFilter: string,
  categoryFilter: string,
  locale: Locale,
): AdaptiveFilterField[] {
  const t = getMessages(locale)
  return [
    {
      key: 'state',
      label: t.queues.historyColResult,
      control: 'select',
      value: stateFilter,
      defaultValue: '',
      options: [
        { value: '', label: t.queues.historyAllStates },
        { value: 'MERGED', label: t.queues.historyStateMerged },
        { value: 'EJECTED', label: t.queues.historyStateEjected },
        { value: 'REMOVED', label: t.queues.historyStateRemoved },
      ],
    },
    {
      key: 'category',
      label: t.queues.historyFilterCategory,
      control: 'select',
      value: categoryFilter,
      defaultValue: '',
      options: [
        { value: '', label: t.queues.historyAllCategories },
        ...EJECT_CATEGORIES.map((cat) => ({ value: cat, label: getEjectCategoryMeta(cat, locale).label })),
      ],
    },
  ]
}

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
      defaultSortDirection: 'desc',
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
      align: 'right',
      cellClassName: 'whitespace-nowrap text-xs tabular-nums text-[var(--app-fg-muted)]',
      render: (item) => item.branch_update_count,
    },
    {
      key: 'completed',
      label: t.queues.historyColCompleted,
      sortable: true,
      defaultSortDirection: 'desc',
      cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (item) => (
        <Tooltip content={formatDateTime(item.completed_at, locale)} side="top">
          <time dateTime={item.completed_at}>{formatRelativeTime(item.completed_at, locale)}</time>
        </Tooltip>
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

export function buildQueueHistoryContextActions({
  item,
  locale,
  canOperate,
  retryPending,
  onInspectDiagnostics,
  onCopy,
  onFilterRepo,
  onFilterCategory,
  onRetry,
  onRevert,
}: {
  item: QueueHistoryItem
  locale: Locale
  canOperate: boolean
  retryPending: boolean
  onInspectDiagnostics: (item: QueueHistoryItem) => void
  onCopy: (key: string, value: string) => void
  onFilterRepo: (repo: string) => void
  onFilterCategory: (category: EjectCategory) => void
  onRetry: (item: QueueHistoryItem) => void
  onRevert: (item: QueueHistoryItem) => void
}): MenuAction[] {
  const t = getMessages(locale)
  const actions: MenuAction[] = [
    {
      key: 'diagnostics',
      group: MENU_GROUPS.primary,
      order: 10,
      label: t.queues.diagnostics.button,
      icon: <Activity className="h-3.5 w-3.5" />,
      onSelect: () => onInspectDiagnostics(item),
    },
  ]
  if (item.last_ci_url) {
    const ciUrl = item.last_ci_url
    actions.push({
      key: 'view-ci',
      group: MENU_GROUPS.primary,
      order: 20,
      label: t.dashboard.viewCI,
      icon: <ExternalLink className="h-3.5 w-3.5" />,
      onSelect: () => openExternalUrl(ciUrl),
    })
  }
  if (item.html_url) {
    const forgeUrl = item.html_url
    actions.push({
      key: 'open-forge',
      group: MENU_GROUPS.primary,
      order: 30,
      label: t.contextMenu.openInForge,
      icon: <ExternalLink className="h-3.5 w-3.5" />,
      onSelect: () => openExternalUrl(forgeUrl),
    })
  }
  actions.push({
    key: 'copy-repo-pr',
    group: MENU_GROUPS.share,
    order: 10,
    label: t.contextMenu.copyRepoPr,
    icon: <Copy className="h-3.5 w-3.5" />,
    onSelect: () => onCopy('repo-pr', `${item.repo_full_name}#${item.pr_number}`),
  })
  if (item.head_sha) {
    const sha = item.head_sha
    actions.push({
      key: 'copy-sha',
      group: MENU_GROUPS.share,
      order: 20,
      label: t.contextMenu.copySha,
      icon: <Copy className="h-3.5 w-3.5" />,
      onSelect: () => onCopy('sha', sha),
    })
  }
  actions.push({
    key: 'filter-repo',
    group: MENU_GROUPS.organize,
    order: 10,
    label: t.contextMenu.filterByRepo,
    icon: <Filter className="h-3.5 w-3.5" />,
    onSelect: () => onFilterRepo(item.repo_full_name),
  })
  if (item.eject_category) {
    const cat = item.eject_category
    actions.push({
      key: 'filter-eject-category',
      group: MENU_GROUPS.organize,
      order: 20,
      label: t.contextMenu.filterByEjectCategory,
      icon: <Filter className="h-3.5 w-3.5" />,
      onSelect: () => onFilterCategory(cat),
    })
  }
  if (canOperate && item.state === 'EJECTED') {
    actions.push({
      key: 'retry',
      group: MENU_GROUPS.edit,
      order: 10,
      label: t.queues.retry,
      icon: <RotateCcw className="h-3.5 w-3.5" />,
      disabled: retryPending,
      onSelect: () => onRetry(item),
    })
  }
  if (canOperate && item.state === 'MERGED') {
    actions.push({
      key: 'revert',
      group: MENU_GROUPS.danger,
      order: 90,
      label: t.queues.revert.button,
      icon: <Undo2 className="h-3.5 w-3.5" />,
      onSelect: () => onRevert(item),
    })
  }
  return actions
}
