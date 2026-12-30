import { useCallback, useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppFloatingBatchBar,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExportMenu,
  EmptyState,
  exportRowsAsCsv,
  useCopyWithFeedback,
  useDebouncedValue,
  type AdaptiveFilterValue,
  type AppDataTableSort,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { History } from 'lucide-react'
import { api, type CreateRepoRevertResponse, type QueueHistoryItem } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds, useUrlPagination } from '@/lib/useUrlPagination'
import { cn, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { QueueDiagnosticDialog, type QueueDiagnosticTarget } from './QueueDiagnosticButton'
import {
  buildQueueHistoryColumns,
  buildQueueHistoryContextActions,
  buildQueueHistoryFilterFields,
  COL_TO_SERVER_SORT,
  DEFAULT_HISTORY_SORT,
  parseHistoryUrlSort,
  type ServerHistorySortBy,
} from './queueHistoryColumns'
import {
  QUEUE_HISTORY_EXPORT_COLUMNS,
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
const HISTORY_PAGE_SIZES = [10, 20, 50, 100] as const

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
  const { searchParams, page, pageSize, setPage, updateParams, buildPagination } = useUrlPagination(
    HISTORY_PAGE_SIZES,
    20,
  )
  const { copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

  const [repoFilter, setRepoFilter] = useState(initialRepo)
  const debouncedRepo = useDebouncedValue(repoFilter, 250)
  const [stateFilter, setStateFilter] = useState(initialState)
  const [categoryFilter, setCategoryFilter] = useState(initialCategory)

  useEffect(() => setRepoFilter(initialRepo), [initialRepo])
  useEffect(() => setStateFilter(initialState), [initialState])
  useEffect(() => setCategoryFilter(initialCategory), [initialCategory])

  const sort = useMemo(() => parseHistoryUrlSort(searchParams), [searchParams])
  const serverSortBy: ServerHistorySortBy = COL_TO_SERVER_SORT[sort.key] ?? 'completed'
  const serverSortDir = sort.direction

  const syncHistoryUrl = useCallback(
    (patch: Record<string, string>) => {
      const normalized: Record<string, string | null> = { page: null }
      for (const [k, v] of Object.entries(patch)) {
        normalized[k] = v.trim() || null
      }
      updateParams(normalized)
    },
    [updateParams],
  )

  const handleSortModelChange = useCallback(
    (next: AppDataTableSort | null) => {
      const resolved = next ?? DEFAULT_HISTORY_SORT
      const isDefault =
        resolved.key === DEFAULT_HISTORY_SORT.key && resolved.direction === DEFAULT_HISTORY_SORT.direction
      const mappedBy = COL_TO_SERVER_SORT[resolved.key] ?? 'completed'
      updateParams({
        sort_by: isDefault ? null : mappedBy,
        sort_dir: isDefault ? null : resolved.direction,
        page: null,
      })
    },
    [updateParams],
  )

  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly QueueHistoryItem[]>([])
  const clearSelection = useCallback(() => {
    setSelectedKeys([])
    setSelectedRows([])
  }, [])
  const tableSelection = useMemo(
    () => ({
      selectedKeys,
      onSelectionChange: setSelectedKeys,
      onSelectedRowsChange: setSelectedRows,
      preserveOffPage: true,
    }),
    [selectedKeys],
  )
  const [diagnosticTarget, setDiagnosticTarget] = useState<QueueDiagnosticTarget | null>(null)
  const [retryTarget, setRetryTarget] = useState<QueueHistoryItem | null>(null)
  const [revertTarget, setRevertTarget] = useState<QueueHistoryItem | null>(null)
  const [createdRevert, setCreatedRevert] = useState<CreateRepoRevertResponse | null>(null)
  const [pendingBulkRetry, setPendingBulkRetry] = useState<readonly QueueHistoryItem[] | null>(null)

  const historyPollMs = useAdaptiveRefetchInterval(10_000)
  const { data, isLoading, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: [
      'queue-history',
      debouncedRepo,
      stateFilter,
      categoryFilter,
      serverSortBy,
      serverSortDir,
      page,
      pageSize,
    ],
    queryFn: () =>
      api.listQueueHistory({
        repo: debouncedRepo.trim() || undefined,
        state: stateFilter || undefined,
        eject_category: categoryFilter || undefined,
        sort_by: serverSortBy,
        sort_dir: serverSortDir,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    placeholderData: keepPreviousData,
    refetchInterval: historyPollMs,
  })

  const invalidateAfterRetry = () => {
    for (const key of ['queues', 'queue-history', 'overview', 'analytics']) {
      void qc.invalidateQueries({ queryKey: [key] })
    }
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
  const items = useMemo(() => data?.items ?? [], [data?.items])
  const total = data?.total ?? 0
  const selectedEjected = useMemo(() => selectedRows.filter((item) => item.state === 'EJECTED'), [selectedRows])

  const filterFields = useMemo(
    () => buildQueueHistoryFilterFields(stateFilter, categoryFilter, locale),
    [categoryFilter, locale, stateFilter],
  )

  const applyFilterPatch = useCallback(
    (changes: Readonly<Record<string, AdaptiveFilterValue>>) => {
      const urlPatch: Record<string, string> = {}
      if ('state' in changes) {
        const next = typeof changes.state === 'string' ? changes.state : ''
        setStateFilter(next)
        urlPatch.state = next
      }
      if ('category' in changes) {
        const next = typeof changes.category === 'string' ? changes.category : ''
        setCategoryFilter(next)
        urlPatch.category = next
      }
      if (Object.keys(urlPatch).length > 0) {
        syncHistoryUrl(urlPatch)
        setPage(1)
      }
    },
    [setPage, syncHistoryUrl],
  )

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

  const rowContextMenu = useMemo(
    () => ({
      label: t.contextMenu.rowActions,
      getActions: (item: QueueHistoryItem) =>
        buildQueueHistoryContextActions({
          item,
          locale,
          canOperate,
          retryPending: retryMut.isPending,
          onInspectDiagnostics: (row) =>
            setDiagnosticTarget({ repo: row.repo_full_name, pr: row.pr_number, attemptId: row.id }),
          onCopy: (key, value) => void copy(key, value),
          onFilterRepo: (repo) => {
            setRepoFilter(repo)
            syncHistoryUrl({ repo })
            setPage(1)
          },
          onFilterCategory: (category) => {
            setCategoryFilter(category)
            syncHistoryUrl({ category })
            setPage(1)
          },
          onRetry: setRetryTarget,
          onRevert: setRevertTarget,
        }),
    }),
    [canOperate, copy, locale, retryMut.isPending, setPage, syncHistoryUrl, t.contextMenu.rowActions],
  )

  return (
    <AppListPanel
      toolbar={
        <AppAdaptiveFilterToolbar
          label={t.queues.tabHistory}
          fields={filterFields}
          onFieldChange={(key, value) => applyFilterPatch({ [key]: value })}
          onCommit={applyFilterPatch}
          searchValue={repoFilter}
          onSearchChange={(val) => {
            setRepoFilter(val)
            syncHistoryUrl({ repo: val })
            setPage(1)
          }}
          searchPlaceholder={t.events.filterRepo}
          trailing={
            <div className="flex items-center gap-1.5">
              <AppTableExportMenu
                rows={items}
                columns={QUEUE_HISTORY_EXPORT_COLUMNS}
                filename="mergerail-queue-history"
                label={t.p1.export}
                csvLabel={t.p1.exportCsv}
                jsonLabel={t.p1.exportJson}
                disabled={items.length === 0}
                onExport={() => showToast('success', t.p1.exportedToast.replace('{count}', String(items.length)))}
              />
              <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
            </div>
          }
          onResetAll={() => {
            setRepoFilter('')
            setStateFilter('')
            setCategoryFilter('')
            updateParams({ repo: null, state: null, category: null, sort_by: null, sort_dir: null, page: null })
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
          sort={sort}
          defaultSort={DEFAULT_HISTORY_SORT}
          onSortModelChange={handleSortModelChange}
          rowContextMenu={rowContextMenu}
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
          pagination={buildPagination(total)}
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
            onClick: () => {
              const subset = selectedRows.length > 0 ? selectedRows : items
              if (subset.length === 0) return
              exportRowsAsCsv(subset, { filename: 'mergerail-queue-history', columns: QUEUE_HISTORY_EXPORT_COLUMNS })
              showToast('success', t.p1.exportedToast.replace('{count}', String(subset.length)))
            },
          },
        ]}
      />

      <QueueDiagnosticDialog target={diagnosticTarget} onClose={() => setDiagnosticTarget(null)} />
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
