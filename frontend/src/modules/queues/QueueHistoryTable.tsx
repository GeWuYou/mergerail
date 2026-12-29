import { useCallback, useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppListFilterToolbar,
  AppListPanel,
  AppSelect,
  AppTableColumnSettings,
  EmptyState,
  useDataTableSelection,
  type AppDataTableSort,
  type AppliedFilterChip,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { History } from 'lucide-react'
import { api, type CreateRepoRevertResponse, type EjectCategory, type QueueHistoryItem } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { getEjectCategoryMeta } from '@/lib/eventMeta'
import { sortRowsByAccessor, useDebouncedValue } from '@/lib/tableExport'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds } from '@/lib/useUrlPagination'
import { cn, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { buildQueueHistoryColumns } from './queueHistoryColumns'
import {
  exportQueueHistoryRows,
  QueueHistoryConfirmDialogs,
  QueueHistoryMobileCard,
  QueueHistoryOutcomeBadges,
} from './QueueHistoryMobileCard'
import { CreatedRevertBanner, RevertHistoryConfirmDialog } from './RevertCommitDialog'

interface QueueHistoryTableProps {
  initialRepo?: string
  initialState?: string
  initialCategory?: string
}

const getHistoryRowKey = (item: QueueHistoryItem) => item.id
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

export function QueueHistoryTable({
  initialRepo = '',
  initialState = '',
  initialCategory = '',
}: QueueHistoryTableProps) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canOperate = can('queues.operate')
  const [, setSearchParams] = useSearchParams()

  const [repoFilter, setRepoFilter] = useState(initialRepo)
  const debouncedRepo = useDebouncedValue(repoFilter, 250)
  const [stateFilter, setStateFilter] = useState(initialState)
  const [categoryFilter, setCategoryFilter] = useState(initialCategory)

  useEffect(() => {
    setRepoFilter(initialRepo)
  }, [initialRepo])
  useEffect(() => {
    setStateFilter(initialState)
  }, [initialState])
  useEffect(() => {
    setCategoryFilter(initialCategory)
  }, [initialCategory])

  const syncHistoryUrl = useCallback(
    (patch: Record<string, string>) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          for (const [k, v] of Object.entries(patch)) {
            if (v.trim()) next.set(k, v.trim())
            else next.delete(k)
          }
          return next
        },
        { replace: true },
      )
    },
    [setSearchParams],
  )
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [sort, setSort] = useState<AppDataTableSort | null>({ key: 'completed', direction: 'desc' })
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const clearSelection = useCallback(() => setSelectedKeys([]), [])
  const tableSelection = useMemo(
    () => ({ selectedKeys, onSelectionChange: setSelectedKeys, preserveOffPage: true }),
    [selectedKeys],
  )
  const [retryTarget, setRetryTarget] = useState<QueueHistoryItem | null>(null)
  const [revertTarget, setRevertTarget] = useState<QueueHistoryItem | null>(null)
  const [createdRevert, setCreatedRevert] = useState<CreateRepoRevertResponse | null>(null)
  const [pendingBulkRetry, setPendingBulkRetry] = useState<readonly QueueHistoryItem[] | null>(null)

  const historyPollMs = useAdaptiveRefetchInterval(10_000)
  const { data, isLoading, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: ['queue-history', debouncedRepo, stateFilter, categoryFilter, page, pageSize],
    queryFn: () =>
      api.listQueueHistory({
        repo: debouncedRepo.trim() || undefined,
        state: stateFilter || undefined,
        eject_category: categoryFilter || undefined,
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
  const items = useMemo(
    () =>
      sortRowsByAccessor(rawItems, sort, {
        pr: (r) => r.pr_number,
        result: (r) => r.state,
        duration: (r) => r.lead_time_sec ?? -1,
        updates: (r) => r.branch_update_count,
        completed: (r) => r.completed_at,
      }),
    [rawItems, sort],
  )
  const total = data?.total ?? 0
  const selectionCtrl = useDataTableSelection(items, getHistoryRowKey, tableSelection)
  const selectedRows = useMemo(() => selectionCtrl?.selectedRows ?? [], [selectionCtrl?.selectedRows])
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

  const categoryOptions = useMemo(
    () => [
      { value: '', label: t.queues.historyAllCategories },
      ...EJECT_CATEGORIES.map((cat) => ({ value: cat, label: getEjectCategoryMeta(cat, locale).label })),
    ],
    [locale, t.queues.historyAllCategories],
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
          syncHistoryUrl({ repo: '' })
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
          syncHistoryUrl({ state: '' })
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
          syncHistoryUrl({ category: '' })
          setPage(1)
        },
      })
    }
    return chips
  }, [categoryFilter, locale, repoFilter, stateFilter, stateOptions, syncHistoryUrl, t.events.repo, t.queues])

  const renderOutcomeBadges = useCallback(
    (item: QueueHistoryItem) => <QueueHistoryOutcomeBadges item={item} locale={locale} />,
    [locale],
  )

  const columns = useMemo(
    () =>
      buildQueueHistoryColumns({
        locale,
        canOperate,
        retryPending: retryMut.isPending,
        renderOutcomeBadges,
        onRetry: setRetryTarget,
        onRevert: setRevertTarget,
      }),
    [canOperate, locale, renderOutcomeBadges, retryMut.isPending],
  )

  const columnSettings = useTableColumnSettings('queue-history', columns)

  return (
    <AppListPanel
      toolbar={
        <AppListFilterToolbar
          searchValue={repoFilter}
          onSearchChange={(val) => {
            setRepoFilter(val)
            syncHistoryUrl({ repo: val })
            setPage(1)
          }}
          searchPlaceholder={t.events.filterRepo}
          filters={
            <>
              <AppSelect
                layout="compact"
                value={stateFilter}
                onValueChange={(v) => {
                  setStateFilter(v)
                  syncHistoryUrl({ state: v })
                  setPage(1)
                }}
                ariaLabel={t.queues.historyAllStates}
                options={stateOptions}
              />
              <AppSelect
                layout="compact"
                value={categoryFilter}
                onValueChange={(v) => {
                  setCategoryFilter(v)
                  syncHistoryUrl({ category: v })
                  setPage(1)
                }}
                ariaLabel={t.queues.historyFilterCategory}
                options={categoryOptions}
              />
            </>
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
            syncHistoryUrl({ repo: '', state: '', category: '' })
            setPage(1)
          }}
        />
      }
    >
      <CreatedRevertBanner result={createdRevert} locale={locale} onDismiss={() => setCreatedRevert(null)} />

      <div className={cn('transition-opacity duration-[var(--app-motion-ui)]', isPlaceholderData && 'opacity-60')}>
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={items}
          rowKey={getHistoryRowKey}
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
              onRevert={setRevertTarget}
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
      <RevertHistoryConfirmDialog
        target={revertTarget}
        locale={locale}
        onClose={() => setRevertTarget(null)}
        onCreated={setCreatedRevert}
      />
    </AppListPanel>
  )
}
