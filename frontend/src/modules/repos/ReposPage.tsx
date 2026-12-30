import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppFloatingBatchBar,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExportMenu,
  Button,
  Card,
  EmptyState,
  exportRowsAsCsv,
  PageHeader,
  sortRowsByAccessor,
  Tooltip,
  useCopyWithFeedback,
  useDebouncedValue,
  type AppDataTableSort,
} from '@gewuyou/gkit-ui'
import { ClipboardCheck, FolderGit2, Link2, RefreshCw } from 'lucide-react'
import { api, type RepoDiagnostic } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { cn, formatDateTime, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import {
  buildRepoPoolFilterFields,
  createRepoColumns,
  filterAndCountRepos,
  isRepoUnprotected,
  REPO_DIAGNOSTICS_EXPORT_COLUMNS,
} from './repoColumns'
import { RepoMobileCard, RepoSummaryCards } from './RepoDiagnosticsWidgets'
import { buildRepoRowActions, type RepoRowActionDeps } from './repoRowActions'
import { ReposPageDialogs, type PendingBulkRepoAction } from './ReposPageDialogs'

type RepoStatusFilter = 'all' | 'managed' | 'unprotected' | 'batch_pending'
const DEFAULT_REPO_SORT: AppDataTableSort = { key: 'repo', direction: 'asc' }

export function ReposPage() {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canWriteRepos = can('repos.write')
  const canLinkRepos = can('repos.write') && can('policies.write')
  const canReadPolicies = can('policies.read')
  const [searchParams, setSearchParams] = useSearchParams()
  const urlQuery = searchParams.get('q') ?? ''
  const [queryInput, setQueryInput] = useState(urlQuery)
  const debouncedQuery = useDebouncedValue(queryInput, 200)
  const statusFilter = (searchParams.get('status') as RepoStatusFilter) || 'all'
  const poolFilter = searchParams.get('pool') ?? ''
  const [sort, setSort] = useState<AppDataTableSort | null>(DEFAULT_REPO_SORT)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [selectedKeys, setSelectedKeys] = useState<(string | number)[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly RepoDiagnostic[]>([])
  const [linkOpen, setLinkOpen] = useState(false)
  const [unlinkTarget, setUnlinkTarget] = useState<string | null>(null)
  const [pendingBulk, setPendingBulk] = useState<PendingBulkRepoAction | null>(null)
  const [onboardingTarget, setOnboardingTarget] = useState<string | null>(null)
  const [effectivePolicyTarget, setEffectivePolicyTarget] = useState<string | null>(null)
  const [recentlyLinked, setRecentlyLinked] = useState<string | null>(null)
  const onboardingTrigger = useRef<HTMLButtonElement | null>(null)

  const { copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

  useEffect(() => setQueryInput(urlQuery), [urlQuery])

  const updateFilterParams = useCallback(
    (patch: Record<string, string | null>) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          for (const [k, v] of Object.entries(patch)) {
            if (!v || (k === 'status' && v === 'all')) next.delete(k)
            else next.set(k, v)
          }
          return next
        },
        { replace: true },
      )
      setPage(1)
    },
    [setSearchParams],
  )

  const { data, dataUpdatedAt, isLoading, isFetching, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: ['repos'],
    queryFn: api.listRepos,
    placeholderData: keepPreviousData,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })

  function refreshRepoData(fullName: string) {
    void qc.invalidateQueries({ queryKey: ['repos'] })
    void qc.invalidateQueries({ queryKey: ['repo-onboarding', fullName.toLowerCase()] })
  }

  function withRepoPath<T>(fullName: string, fn: (owner: string, repo: string) => Promise<T>): Promise<T> {
    const p = splitRepoPath(fullName)
    if (!p) return Promise.reject(new Error(t.repos.onboarding.invalidRepo))
    return fn(p.owner, p.repo)
  }

  const syncMut = useMutation({
    mutationFn: (fullName: string) => withRepoPath(fullName, api.syncRepoLabels),
    onSuccess: (res, fullName) => {
      showToast('success', `${t.repos.synced}: +${res.created.length} / =${res.existing.length}`)
      refreshRepoData(fullName)
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const enableBatchMut = useMutation({
    mutationFn: (fullName: string) => withRepoPath(fullName, api.enableRepoBatchPrerequisites),
    onSuccess: (_, fullName) => {
      showToast('success', t.repos.batchPrereqEnabled)
      refreshRepoData(fullName)
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const runBulkRepoAction = useMutation({
    mutationFn: async ({ mode, targets }: PendingBulkRepoAction) => {
      const result = await runSettledBulk(targets, (r) =>
        withRepoPath<unknown>(r.full_name, mode === 'sync' ? api.syncRepoLabels : api.enableRepoBatchPrerequisites),
      )
      return { mode, result }
    },
    onSuccess: ({ mode, result }) => {
      setPendingBulk(null)
      const msg = mode === 'sync' ? t.p1.bulkSyncLabelsDone : t.p1.bulkEnableBatchDone
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => msg.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        setSelectedKeys([])
        setSelectedRows([])
        void qc.invalidateQueries({ queryKey: ['repos'] })
      }
    },
  })

  const eligibleBatchTargets = useMemo(
    () => selectedRows.filter((r) => !r.batch_compatible && (r.required_approvals ?? 0) === 0),
    [selectedRows],
  )

  const unlinkMut = useMutation({
    mutationFn: (fullName: string) => withRepoPath(fullName, api.unlinkRepo),
    onSuccess: (_, fullName) => {
      showToast('success', t.repos.unlinkSuccess)
      setUnlinkTarget(null)
      if (recentlyLinked?.toLowerCase() === fullName.toLowerCase()) setRecentlyLinked(null)
      refreshRepoData(fullName)
      for (const key of ['repos-available', 'queues', 'overview', 'policy-global']) {
        void qc.invalidateQueries({ queryKey: [key] })
      }
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const repos = useMemo(() => data?.repos ?? [], [data?.repos])
  const filterFields = useMemo(() => buildRepoPoolFilterFields(repos, poolFilter, t), [poolFilter, repos, t])

  const { filtered: statusFiltered, counts: filterCounts } = useMemo(
    () => filterAndCountRepos(repos, debouncedQuery, poolFilter, statusFilter),
    [repos, debouncedQuery, poolFilter, statusFilter],
  )

  const filtered = useMemo(
    () =>
      sortRowsByAccessor(statusFiltered, sort, {
        repo: (r) => r.full_name,
        enrollment: (r) => (r.managed ? 1 : 0),
        branch: (r) => r.default_branch,
        pool: (r) => r.pool_name ?? null,
        protection: (r) => (isRepoUnprotected(r) ? 0 : 1),
        approvals: (r) => r.required_approvals ?? 0,
      }),
    [statusFiltered, sort],
  )
  const statusChips = useMemo(
    () => [
      { id: 'all', label: t.repos.filterAll.replace('{count}', String(filterCounts.all)) },
      { id: 'managed', label: t.repos.filterManaged.replace('{count}', String(filterCounts.managed)) },
      { id: 'unprotected', label: t.repos.filterUnprotected.replace('{count}', String(filterCounts.unprotected)) },
      { id: 'batch_pending', label: t.repos.filterBatchPending.replace('{count}', String(filterCounts.batch_pending)) },
    ],
    [filterCounts, t.repos],
  )
  const managedCount = repos.filter((r) => r.managed).length
  const healthyCount = repos.filter((r) => !isRepoUnprotected(r)).length
  const openOnboarding = useCallback((fullName: string, trigger?: HTMLButtonElement | null) => {
    onboardingTrigger.current = trigger ?? null
    setOnboardingTarget(fullName)
  }, [])

  const actionDeps = useMemo<RepoRowActionDeps>(
    () => ({
      locale,
      canWriteRepos,
      canLinkRepos,
      canReadPolicies,
      syncPending: syncMut.isPending,
      enableBatchPending: enableBatchMut.isPending,
      onOpenOnboarding: openOnboarding,
      onInspectPolicy: setEffectivePolicyTarget,
      onNavigateHistory: (fullName) => navigate(`/queues?tab=history&repo=${encodeURIComponent(fullName)}`),
      onNavigateEvents: (fullName) => navigate(`/events?repo=${encodeURIComponent(fullName)}`),
      onCopyRepo: (fullName) => void copy('repo', fullName),
      onSyncLabels: (fullName) => syncMut.mutate(fullName),
      onEnableBatch: (fullName) => enableBatchMut.mutate(fullName),
      onUnlink: setUnlinkTarget,
    }),
    [canLinkRepos, canReadPolicies, canWriteRepos, copy, enableBatchMut, locale, navigate, openOnboarding, syncMut],
  )

  const columns = useMemo(() => createRepoColumns(actionDeps), [actionDeps])
  const columnSettings = useTableColumnSettings('repos', columns)
  const rowContextMenu = useMemo(
    () => ({
      label: t.contextMenu.rowActions,
      getActions: (r: RepoDiagnostic) => buildRepoRowActions(r, actionDeps),
    }),
    [actionDeps, t.contextMenu.rowActions],
  )

  return (
    <div className="space-y-4 sm:space-y-6">
      <PageHeader
        title={t.repos.title}
        description={t.repos.subtitle}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {canLinkRepos && (
              <Button size="sm" onClick={() => setLinkOpen(true)}>
                <Link2 className="h-3.5 w-3.5" />
                <span>{t.repos.linkRepo}</span>
              </Button>
            )}
            <Button variant="outline" size="sm" onClick={(event) => openOnboarding('', event.currentTarget)}>
              <ClipboardCheck className="h-3.5 w-3.5" />
              {t.repos.onboarding.action}
            </Button>
            <Tooltip content={t.repos.syncForgeTooltip} side="bottom">
              <Button variant="outline" size="sm" onClick={() => void refetch()} disabled={isFetching}>
                <RefreshCw className={cn('h-3.5 w-3.5', isFetching && 'animate-spin')} />
                <span>{t.repos.syncForge}</span>
              </Button>
            </Tooltip>
          </div>
        }
      />

      {dataUpdatedAt > 0 && (
        <p className="text-xs text-[var(--app-fg-muted)]">
          {t.repos.snapshotLoaded}{' '}
          <time dateTime={new Date(dataUpdatedAt).toISOString()}>{formatDateTime(dataUpdatedAt, locale)}</time>
        </p>
      )}
      {isError && data && (
        <p className="text-sm text-[var(--app-warning)]" role="alert">
          {t.repos.snapshotRefreshFailed}
        </p>
      )}

      {recentlyLinked && (
        <Card className="flex min-w-0 flex-wrap items-center justify-between gap-2 p-3.5">
          <p className="min-w-0 text-sm text-[var(--app-fg-muted)] [overflow-wrap:anywhere]">
            {t.repos.onboarding.afterLink.replace('{repo}', () => recentlyLinked)}
          </p>
          <Button size="sm" variant="outline" onClick={(event) => openOnboarding(recentlyLinked, event.currentTarget)}>
            <ClipboardCheck className="h-3.5 w-3.5" />
            {t.repos.onboarding.checkLinked}
          </Button>
        </Card>
      )}

      <RepoSummaryCards
        hasData={Boolean(data)}
        totalCount={repos.length}
        managedCount={managedCount}
        healthyCount={healthyCount}
        locale={locale}
      />

      <AppListPanel
        toolbar={
          <AppAdaptiveFilterToolbar
            label={t.repos.filterLabel}
            fields={filterFields}
            onFieldChange={(key, val) => {
              if (key === 'pool') updateFilterParams({ pool: typeof val === 'string' ? val : null })
            }}
            searchValue={queryInput}
            onSearchChange={(val) => {
              setQueryInput(val)
              updateFilterParams({ q: val || null })
            }}
            searchPlaceholder={t.repos.searchPlaceholder}
            quickFilters={statusChips}
            activeQuickFilter={statusFilter}
            onQuickFilterChange={(id) => updateFilterParams({ status: id })}
            quickFilterAriaLabel={t.repos.filterLabel}
            trailing={
              <div className="flex items-center gap-1.5">
                <AppTableExportMenu
                  rows={filtered}
                  columns={REPO_DIAGNOSTICS_EXPORT_COLUMNS}
                  filename="mergerail-repos"
                  label={t.p1.export}
                  csvLabel={t.p1.exportCsv}
                  jsonLabel={t.p1.exportJson}
                  disabled={filtered.length === 0}
                  onExport={() => showToast('success', t.p1.exportedToast.replace('{count}', String(filtered.length)))}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
              </div>
            }
            onResetAll={() => {
              setQueryInput('')
              setSort(DEFAULT_REPO_SORT)
              updateFilterParams({ q: null, pool: null, status: null })
            }}
          />
        }
      >
        <div className={cn('transition-opacity duration-[var(--app-motion-ui)]', isPlaceholderData && 'opacity-60')}>
          <AppDataTable
            columns={columns}
            columnSettings={columnSettings}
            rows={filtered}
            rowKey={(r) => r.full_name}
            sort={sort}
            defaultSort={DEFAULT_REPO_SORT}
            onSortModelChange={setSort}
            rowContextMenu={rowContextMenu}
            selection={{
              selectedKeys,
              onSelectionChange: setSelectedKeys,
              onSelectedRowsChange: setSelectedRows,
              preserveOffPage: true,
            }}
            loading={isLoading}
            error={isError && !data ? t.repos.snapshotLoadFailed : undefined}
            onRetry={() => void refetch()}
            empty={<EmptyState icon={FolderGit2} title={t.repos.empty} />}
            responsiveBreakpoint="md"
            mobileCardsTestId="repos-mobile-cards"
            renderMobileCard={(r) => <RepoMobileCard repo={r} actionDeps={actionDeps} />}
            pagination={{
              mode: 'client',
              page,
              pageSize,
              onPageChange: setPage,
              onPageSizeChange: (nextSize) => {
                setPageSize(nextSize)
                setPage(1)
              },
            }}
          />
        </div>
      </AppListPanel>

      <AppFloatingBatchBar
        visible={selectedKeys.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedKeys.length))}
        onClear={() => {
          setSelectedKeys([])
          setSelectedRows([])
        }}
        clearLabel={t.p1.bulkClear}
        primaryAction={
          canWriteRepos
            ? {
                label: t.p1.bulkSyncLabels.replace('{count}', String(selectedRows.length)),
                loading: runBulkRepoAction.isPending,
                onClick: () => setPendingBulk({ mode: 'sync', targets: selectedRows }),
              }
            : undefined
        }
        secondaryActions={[
          ...(canWriteRepos && eligibleBatchTargets.length > 0
            ? [
                {
                  key: 'bulk-batch',
                  label: t.p1.bulkEnableBatch,
                  loading: runBulkRepoAction.isPending,
                  onClick: () => setPendingBulk({ mode: 'batch', targets: eligibleBatchTargets }),
                },
              ]
            : []),
          {
            key: 'bulk-export',
            label: t.p1.bulkExportSelected,
            onClick: () => {
              if (selectedRows.length === 0) return
              exportRowsAsCsv(selectedRows, { filename: 'mergerail-repos', columns: REPO_DIAGNOSTICS_EXPORT_COLUMNS })
              showToast('success', t.p1.exportedToast.replace('{count}', String(selectedRows.length)))
            },
          },
        ]}
      />

      <ReposPageDialogs
        locale={locale}
        canLinkRepos={canLinkRepos}
        linkOpen={linkOpen}
        onLinkOpenChange={setLinkOpen}
        onLinked={(fullName) => {
          setRecentlyLinked(fullName)
          refreshRepoData(fullName)
        }}
        onboardingTarget={onboardingTarget}
        onCloseOnboarding={() => setOnboardingTarget(null)}
        onRestoreOnboardingFocus={() => onboardingTrigger.current?.focus()}
        effectivePolicyTarget={effectivePolicyTarget}
        onCloseEffectivePolicy={() => setEffectivePolicyTarget(null)}
        unlinkTarget={unlinkTarget}
        unlinkPending={unlinkMut.isPending}
        onCloseUnlink={() => setUnlinkTarget(null)}
        onConfirmUnlink={(fullName) => unlinkMut.mutate(fullName)}
        pendingBulk={pendingBulk}
        bulkPending={runBulkRepoAction.isPending}
        onCloseBulk={() => setPendingBulk(null)}
        onConfirmBulk={(bulk) => runBulkRepoAction.mutate(bulk)}
      />
    </div>
  )
}
