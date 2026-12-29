import { useCallback, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppListFilterToolbar,
  AppListPanel,
  AppSelect,
  AppTableColumnSettings,
  Badge,
  Button,
  EmptyState,
  type AppDataTableSort,
  type AppliedFilterChip,
  type DataTableColumn,
} from '@gewuyou/gkit-ui'
import { ExternalLink, History, RotateCcw } from 'lucide-react'
import { api, type EjectCategory, type QueueHistoryItem } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { getEjectCategoryMeta } from '@/lib/eventMeta'
import { sortRowsByAccessor, useDebouncedValue, useTableSelection } from '@/lib/tableExport'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds } from '@/lib/useUrlPagination'
import { cn, formatDateTime, formatDuration, formatRelativeTime, shortSha, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { useUIStore } from '@/stores/uiStore'
import { QueueDiagnosticButton } from './QueueDiagnosticButton'
import {
  exportQueueHistoryRows,
  PrTitleLink,
  QueueHistoryConfirmDialogs,
  QueueHistoryMobileCard,
  QueueHistoryOutcomeBadges,
} from './QueueHistoryMobileCard'

interface QueueHistoryTableProps {
  initialRepo?: string
  initialState?: string
  initialCategory?: string
}

export function QueueHistoryTable({
  initialRepo = '',
  initialState = '',
  initialCategory = '',
}: QueueHistoryTableProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canOperate = can('queues.operate')

  const [repoFilter, setRepoFilter] = useState(initialRepo)
  const debouncedRepo = useDebouncedValue(repoFilter, 250)
  const [stateFilter, setStateFilter] = useState(initialState)
  const [categoryFilter, setCategoryFilter] = useState(initialCategory)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [sort, setSort] = useState<AppDataTableSort | null>({ key: 'completed', direction: 'desc' })
  const { selectedKeys, selectedRows, clearSelection, tableSelection } = useTableSelection<QueueHistoryItem>()
  const [retryTarget, setRetryTarget] = useState<QueueHistoryItem | null>(null)
  const [pendingBulkRetry, setPendingBulkRetry] = useState<readonly QueueHistoryItem[] | null>(null)

  const historyPollMs = useAdaptiveRefetchInterval(10_000)
  const { data, isLoading, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: ['queue-history', debouncedRepo, stateFilter, page, pageSize],
    queryFn: () =>
      api.listQueueHistory({
        repo: debouncedRepo.trim() || undefined,
        state: stateFilter || undefined,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    placeholderData: keepPreviousData,
    refetchInterval: historyPollMs,
  })

  const invalidateAfterRetry = () => {
    void qc.invalidateQueries({ queryKey: ['queues'] })
    void qc.invalidateQueries({ queryKey: ['queue-history'] })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    void qc.invalidateQueries({ queryKey: ['analytics'] })
  }

  const retryMut = useMutation({
    mutationFn: (item: QueueHistoryItem) => {
      const parsed = splitRepoPath(item.repo_full_name)
      if (!parsed) return Promise.reject(new Error(t.repos.onboarding.invalidRepo))
      return api.retryItem(parsed.owner, parsed.repo, item.pr_number)
    },
    onSuccess: () => {
      setRetryTarget(null)
      showToast('success', t.queues.retrySuccess)
      invalidateAfterRetry()
    },
    onError: (e: Error) => {
      setRetryTarget(null)
      showToast('error', resolveApiErrorMessage(e, t.apiErrors))
    },
  })

  const bulkRetryMut = useMutation({
    mutationFn: (targets: readonly QueueHistoryItem[]) =>
      runSettledBulk(targets, (item) => {
        const parsed = splitRepoPath(item.repo_full_name)
        if (!parsed) return Promise.reject(new Error(t.repos.onboarding.invalidRepo))
        return api.retryItem(parsed.owner, parsed.repo, item.pr_number)
      }),
    onSuccess: (result) => {
      setPendingBulkRetry(null)
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => t.p1.bulkRetryDone.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        clearSelection()
        invalidateAfterRetry()
      }
    },
  })

  useServerPageBounds(page, pageSize, data?.total, setPage, isPlaceholderData)
  const rawItems = useMemo(() => data?.items ?? [], [data?.items])
  const items = useMemo(() => {
    const filtered = categoryFilter ? rawItems.filter((item) => item.eject_category === categoryFilter) : rawItems
    return sortRowsByAccessor(filtered, sort, {
      pr: (r) => r.pr_number,
      result: (r) => r.state,
      duration: (r) => r.lead_time_sec ?? -1,
      updates: (r) => r.branch_update_count,
      completed: (r) => r.completed_at,
    })
  }, [rawItems, categoryFilter, sort])
  const total = categoryFilter ? items.length : (data?.total ?? 0)

  const selectedEjected = useMemo(() => selectedRows.filter((item) => item.state === 'EJECTED'), [selectedRows])

  const stateOptions = useMemo(
    () => [
      { value: '', label: t.queues.historyAllStates },
      { value: 'MERGED', label: t.queues.historyStateMerged },
      { value: 'EJECTED', label: t.queues.historyStateEjected },
      { value: 'REMOVED', label: t.queues.historyStateRemoved },
    ],
    [t.queues],
  )

  const exportRows = useCallback(
    (format: 'csv' | 'json', subset: readonly QueueHistoryItem[]) => {
      if (subset.length === 0) return
      exportQueueHistoryRows(format, subset)
      showToast('success', t.p1.exportedToast.replace('{count}', String(subset.length)))
    },
    [showToast, t.p1.exportedToast],
  )

  const appliedFilters = useMemo<AppliedFilterChip[]>(() => {
    const chips: AppliedFilterChip[] = []
    if (repoFilter.trim()) {
      chips.push({
        key: 'repo',
        label: t.events.repo,
        value: repoFilter.trim(),
        onRemove: () => {
          setRepoFilter('')
          setPage(1)
        },
      })
    }
    if (stateFilter) {
      const opt = stateOptions.find((o) => o.value === stateFilter)
      chips.push({
        key: 'state',
        label: t.queues.historyColResult,
        value: opt?.label ?? stateFilter,
        onRemove: () => {
          setStateFilter('')
          setPage(1)
        },
      })
    }
    if (categoryFilter) {
      chips.push({
        key: 'category',
        label: t.queues.historyFilterCategory,
        value: getEjectCategoryMeta(categoryFilter as EjectCategory, locale).label,
        onRemove: () => {
          setCategoryFilter('')
          setPage(1)
        },
      })
    }
    return chips
  }, [categoryFilter, locale, repoFilter, stateFilter, stateOptions, t.events.repo, t.queues])

  const renderOutcomeBadges = useCallback(
    (item: QueueHistoryItem) => <QueueHistoryOutcomeBadges item={item} locale={locale} />,
    [locale],
  )

  const columns = useMemo<DataTableColumn<QueueHistoryItem>[]>(
    () => [
      {
        key: 'pr',
        label: t.queues.historyColPR,
        pinned: true,
        sortable: true,
        cellClassName: 'max-w-[340px]',
        render: (item) => (
          <>
            <div className="flex items-center gap-2 min-w-0">
              <Badge variant="neutral">#{item.pr_number}</Badge>
              <PrTitleLink
                url={item.html_url}
                title={item.title}
                className="font-medium text-[var(--app-fg)] truncate"
              />
            </div>
            <div className="mt-1 flex items-center flex-wrap gap-2 text-[11px] text-[var(--app-fg-faint)] font-mono">
              <span>{item.repo_full_name}</span>
              <span>· {shortSha(item.head_sha)}</span>
              {item.author && <span>· @{item.author}</span>}
            </div>
          </>
        ),
      },
      {
        key: 'result',
        label: t.queues.historyColResult,
        sortable: true,
        cellClassName: 'max-w-[260px]',
        render: (item) => (
          <>
            {renderOutcomeBadges(item)}
            {item.last_error && (
              <p className="text-xs text-[var(--app-fg-muted)] mt-1 line-clamp-2 break-words">
                {resolveLocalizedMessage(item.last_error_key, item.last_error_params, item.last_error, locale)}
              </p>
            )}
          </>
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
              <div className="text-[11px] text-[var(--app-fg-faint)] tabular-nums mt-0.5">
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
          <div className="inline-flex items-center gap-1.5">
            <QueueDiagnosticButton repo={item.repo_full_name} pr={item.pr_number} attemptId={item.id} />
            {item.last_ci_url && (
              <Button variant="ghost" size="sm" asChild>
                <a href={item.last_ci_url} target="_blank" rel="noreferrer">
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>{t.dashboard.viewCI}</span>
                </a>
              </Button>
            )}
            {canOperate && item.state === 'EJECTED' && (
              <Button variant="outline" size="sm" onClick={() => setRetryTarget(item)} disabled={retryMut.isPending}>
                <RotateCcw className="h-3.5 w-3.5" />
                <span>{t.queues.retry}</span>
              </Button>
            )}
          </div>
        ),
      },
    ],
    [canOperate, locale, renderOutcomeBadges, retryMut.isPending, t.dashboard.viewCI, t.queues],
  )

  const columnSettings = useTableColumnSettings('queue-history', columns)

  return (
    <AppListPanel
      toolbar={
        <AppListFilterToolbar
          searchValue={repoFilter}
          onSearchChange={(val) => {
            setRepoFilter(val)
            setPage(1)
          }}
          searchPlaceholder={t.events.filterRepo}
          filters={
            <AppSelect
              layout="compact"
              value={stateFilter}
              onValueChange={(v) => {
                setStateFilter(v)
                setPage(1)
              }}
              ariaLabel={t.queues.historyAllStates}
              options={stateOptions}
            />
          }
          trailing={
            <div className="flex items-center gap-1.5">
              <ExportMenuButton
                locale={locale}
                disabled={items.length === 0}
                onExportCsv={() => exportRows('csv', items)}
                onExportJson={() => exportRows('json', items)}
              />
              <AppTableColumnSettings controller={columnSettings} hideBelow="lg" />
            </div>
          }
          appliedFilters={appliedFilters}
          onResetAll={() => {
            setRepoFilter('')
            setStateFilter('')
            setCategoryFilter('')
            setPage(1)
          }}
        />
      }
    >
      <div className={cn('transition-opacity duration-[var(--app-motion-ui)]', isPlaceholderData && 'opacity-60')}>
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={items}
          rowKey={(item) => item.id}
          sort={sort ?? undefined}
          onSortChange={(key, direction) => setSort({ key, direction })}
          selection={tableSelection}
          loading={isLoading}
          error={isError ? t.dataTable.errorTitle : undefined}
          onRetry={() => void refetch()}
          empty={<EmptyState icon={History} title={t.queues.historyEmpty} />}
          responsiveBreakpoint="md"
          mobileCardsTestId="queue-history-mobile-cards"
          renderMobileCard={(item) => (
            <QueueHistoryMobileCard
              item={item}
              locale={locale}
              canOperate={canOperate}
              retryPending={retryMut.isPending}
              renderOutcomeBadges={renderOutcomeBadges}
              onRetry={setRetryTarget}
            />
          )}
          pagination={{
            mode: 'server',
            page,
            pageSize,
            total,
            onPageChange: setPage,
            onPageSizeChange: (nextSize) => {
              setPageSize(nextSize)
              setPage(1)
            },
          }}
        />
      </div>

      <AppFloatingBatchBar
        visible={selectedKeys.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedKeys.length))}
        onClear={clearSelection}
        clearLabel={t.p1.bulkClear}
        primaryAction={
          canOperate && selectedEjected.length > 0
            ? {
                label: t.p1.bulkRetry.replace('{count}', String(selectedEjected.length)),
                loading: bulkRetryMut.isPending,
                onClick: () => setPendingBulkRetry(selectedEjected),
              }
            : undefined
        }
        secondaryActions={[
          {
            key: 'bulk-export',
            label: t.p1.bulkExportSelected,
            onClick: () => exportRows('csv', selectedRows.length > 0 ? selectedRows : items),
          },
        ]}
      />

      <QueueHistoryConfirmDialogs
        locale={locale}
        retryTarget={retryTarget}
        retryingSingle={retryMut.isPending}
        onCloseRetry={() => setRetryTarget(null)}
        onConfirmRetry={(item) => retryMut.mutate(item)}
        pendingBulkRetry={pendingBulkRetry}
        retryingBulk={bulkRetryMut.isPending}
        onCloseBulkRetry={() => setPendingBulkRetry(null)}
        onConfirmBulkRetry={(targets) => bulkRetryMut.mutate(targets)}
      />
    </AppListPanel>
  )
}
