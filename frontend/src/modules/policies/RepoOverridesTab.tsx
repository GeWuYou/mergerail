import { useCallback, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppListFilterToolbar,
  AppListPanel,
  AppTableColumnSettings,
  Badge,
  Button,
  EmptyState,
  type AppDataTableSort,
  type DataTableColumn,
} from '@gewuyou/gkit-ui'
import { FolderCog, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, type RepoOverride } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { exportRowsAsCsv, exportRowsAsJson, sortRowsByAccessor } from '@/lib/tableExport'
import { formatRelativeTime, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { PolicySimulatorDialog } from './PolicySimulatorDialog'
import { RepoOverrideDrawer } from './RepoOverrideDrawer'
import { RepoOverrideRow, RepoOverridesConfirmDialogs, type PendingBulkPauseOverrides } from './RepoOverrideRow'
import { useRepoOverrideForm } from './useRepoOverrideForm'

export function RepoOverridesTab({ canWritePolicies }: { canWritePolicies: boolean }) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()
  const {
    data: overridesData,
    isLoading,
    isError,
    refetch,
  } = useQuery({
    queryKey: ['policy-repos'],
    queryFn: api.listRepoOverrides,
  })
  const draft = useRepoOverrideForm()
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<AppDataTableSort | null>({ key: 'repo', direction: 'asc' })
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [selectedKeys, setSelectedKeys] = useState<(string | number)[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly RepoOverride[]>([])
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingRepoName, setEditingRepoName] = useState<string | null>(null)
  const [deleteOvTarget, setDeleteOvTarget] = useState<{ owner: string; repo: string } | null>(null)
  const [pendingBulkPause, setPendingBulkPause] = useState<PendingBulkPauseOverrides | null>(null)
  const [simState, setSimState] = useState<{ open: boolean; repo: string; draftOverride?: RepoOverride }>({
    open: false,
    repo: '',
  })

  const invalidateAll = () => {
    void qc.invalidateQueries({ queryKey: ['policy-repos'] })
    void qc.invalidateQueries({ queryKey: ['queues'] })
    void qc.invalidateQueries({ queryKey: ['naming-catalog'] })
  }

  const saveOverrideMut = useMutation({
    mutationFn: ({ owner, repo, ov }: { owner: string; repo: string; ov: RepoOverride }) =>
      api.upsertRepoOverride(owner, repo, ov),
    onSuccess: () => {
      showToast('success', t.policies.saved)
      setDrawerOpen(false)
      setEditingRepoName(null)
      draft.reset()
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const deleteOverrideMut = useMutation({
    mutationFn: ({ owner, repo }: { owner: string; repo: string }) => api.deleteRepoOverride(owner, repo),
    onSuccess: () => {
      setDeleteOvTarget(null)
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const bulkPauseMut = useMutation({
    mutationFn: ({ rows, paused }: PendingBulkPauseOverrides) =>
      runSettledBulk(rows, (ov) => {
        const parsed = splitRepoPath(ov.repo_full_name)
        if (!parsed) return Promise.reject(new Error(t.policies.invalidRepoFormat))
        return api.upsertRepoOverride(parsed.owner, parsed.repo, { ...ov, paused })
      }),
    onSuccess: (result) => {
      setPendingBulkPause(null)
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => t.p1.bulkOverridesUpdated.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        setSelectedKeys([])
        invalidateAll()
      }
    },
  })

  const overrides = useMemo(() => overridesData?.overrides ?? [], [overridesData?.overrides])
  const filteredOverrides = useMemo(() => {
    const q = search.trim().toLowerCase()
    const matched = q ? overrides.filter((ov) => ov.repo_full_name.toLowerCase().includes(q)) : overrides
    return sortRowsByAccessor(matched, sort, {
      repo: (ov) => ov.repo_full_name,
      status: (ov) => (ov.paused ? 1 : 0),
      lanes: (ov) => (ov.lanes?.length ?? 0) + (ov.freeze_windows?.length ?? 0),
      updated: (ov) => ov.updated_at ?? '',
    })
  }, [overrides, search, sort])

  const openCreateDrawer = useCallback(() => {
    setEditingRepoName(null)
    draft.reset()
    setDrawerOpen(true)
  }, [draft])

  const openEditDrawer = useCallback(
    (ov: RepoOverride) => {
      setEditingRepoName(ov.repo_full_name)
      draft.populate(ov)
      setDrawerOpen(true)
    },
    [draft],
  )

  function buildValidatedPayload(): { owner: string; repo: string; payload: RepoOverride } | null {
    const parsed = splitRepoPath(draft.repo)
    if (!parsed) {
      showToast('error', t.policies.invalidRepoFormat)
      return null
    }
    const { owner, repo } = parsed
    const fullName = `${owner}/${repo}`
    const existing = overrides.find((item) => item.repo_full_name.toLowerCase() === fullName.toLowerCase())
    const built = draft.buildPayload(fullName, existing)
    if (!built.ok) {
      showToast('error', t.policies.authorPriorityWeightsInvalid)
      return null
    }
    return { owner, repo, payload: built.payload }
  }

  function saveCurrentOverride() {
    const built = buildValidatedPayload()
    if (!built) return
    saveOverrideMut.mutate({ owner: built.owner, repo: built.repo, ov: built.payload })
  }

  function handleSaveOverride(e: React.FormEvent) {
    e.preventDefault()
    saveCurrentOverride()
  }

  function handleSimulateDraft() {
    const built = buildValidatedPayload()
    if (!built) return
    setSimState({ open: true, repo: `${built.owner}/${built.repo}`, draftOverride: built.payload })
  }

  const exportOverrides = useCallback(
    (format: 'csv' | 'json', subset: readonly RepoOverride[]) => {
      if (subset.length === 0) return
      if (format === 'json') {
        exportRowsAsJson('mergerail-repo-overrides.json', subset)
      } else {
        exportRowsAsCsv('mergerail-repo-overrides.csv', subset, [
          { key: 'repo', header: 'Repository', value: (r) => r.repo_full_name },
          { key: 'paused', header: 'Paused', value: (r) => r.paused },
          { key: 'enrollment', header: 'Enrollment', value: (r) => r.enrollment_mode ?? '' },
          { key: 'merge_method', header: 'Merge Method', value: (r) => r.merge_method ?? '' },
          { key: 'lanes', header: 'Lanes', value: (r) => r.lanes?.length ?? 0 },
          { key: 'freezes', header: 'Freeze Windows', value: (r) => r.freeze_windows?.length ?? 0 },
        ])
      }
      showToast('success', t.p1.exportedToast.replace('{count}', String(subset.length)))
    },
    [showToast, t.p1.exportedToast],
  )

  const columns = useMemo<DataTableColumn<RepoOverride>[]>(
    () => [
      {
        key: 'repo',
        label: t.p1.policies.overrideColRepo,
        pinned: true,
        sortable: true,
        cellClassName: 'font-mono text-xs font-semibold text-[var(--app-fg)]',
        render: (ov) => ov.repo_full_name,
      },
      {
        key: 'status',
        label: t.p1.policies.overrideColStatus,
        sortable: true,
        render: (ov) => (
          <div className="flex flex-wrap gap-1.5">
            {ov.paused ? (
              <Badge variant="warning" dot>
                {t.status.paused}
              </Badge>
            ) : (
              <Badge variant="success" dot>
                {t.status.live}
              </Badge>
            )}
            {ov.dry_run === true && <Badge variant="warning">{t.status.dryRun}</Badge>}
            {ov.batch_enabled === true && <Badge variant="primary">{t.queues.batchBadge}</Badge>}
          </div>
        ),
      },
      {
        key: 'summary',
        label: t.p1.policies.overrideColSummary,
        render: (ov) => (
          <div className="flex flex-wrap gap-1 text-xs">
            {ov.enrollment_mode && <Badge variant="info">{ov.enrollment_mode}</Badge>}
            {ov.merge_method && <Badge variant="neutral">{ov.merge_method}</Badge>}
            {ov.ci_timeout_min != null && <Badge variant="neutral">{ov.ci_timeout_min}m</Badge>}
          </div>
        ),
      },
      {
        key: 'lanes',
        label: t.p1.policies.overrideColLanes,
        sortable: true,
        render: (ov) => (
          <div className="flex flex-wrap gap-1 text-xs">
            {(ov.lanes?.length ?? 0) > 0 && (
              <Badge variant="info" className="font-mono">
                {ov.lanes!.length} lane(s)
              </Badge>
            )}
            {(ov.freeze_windows?.length ?? 0) > 0 && (
              <Badge variant="warning" className="font-mono">
                {ov.freeze_windows!.length} freeze(s)
              </Badge>
            )}
            {!(ov.lanes?.length || ov.freeze_windows?.length) && <span className="text-[var(--app-fg-faint)]">—</span>}
          </div>
        ),
      },
      {
        key: 'updated',
        label: t.p1.policies.overrideColUpdated,
        sortable: true,
        cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
        render: (ov) => (ov.updated_at ? formatRelativeTime(ov.updated_at, locale) : '—'),
      },
      {
        key: 'actions',
        label: t.p1.policies.overrideColActions,
        pinned: true,
        align: 'right',
        render: (ov) =>
          canWritePolicies ? (
            <div className="inline-flex items-center gap-1.5">
              <Button type="button" size="sm" variant="outline" onClick={() => openEditDrawer(ov)}>
                <Pencil className="h-3.5 w-3.5" />
                <span>{t.policies.edit}</span>
              </Button>
              <Button
                type="button"
                size="iconSm"
                variant="ghost"
                aria-label={`${t.policies.delete} ${ov.repo_full_name}`}
                onClick={() => {
                  const parsed = splitRepoPath(ov.repo_full_name)
                  if (parsed) setDeleteOvTarget(parsed)
                }}
              >
                <Trash2 className="h-4 w-4 text-[var(--app-danger)]" />
              </Button>
            </div>
          ) : (
            <span className="text-xs text-[var(--app-fg-faint)]">—</span>
          ),
      },
    ],
    [canWritePolicies, locale, openEditDrawer, t],
  )

  const columnSettings = useTableColumnSettings('policy-repo-overrides', columns)

  return (
    <div className="space-y-4">
      <AppListPanel
        toolbar={
          <AppListFilterToolbar
            searchValue={search}
            onSearchChange={(val) => {
              setSearch(val)
              setPage(1)
            }}
            searchPlaceholder={t.repos.searchPlaceholder}
            countBadge={`${filteredOverrides.length} / ${overrides.length}`}
            trailing={
              <div className="flex flex-wrap items-center gap-1.5">
                <ExportMenuButton
                  locale={locale}
                  disabled={filteredOverrides.length === 0}
                  onExportCsv={() => exportOverrides('csv', filteredOverrides)}
                  onExportJson={() => exportOverrides('json', filteredOverrides)}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="lg" />
                {canWritePolicies && (
                  <Button type="button" size="sm" data-testid="add-repo-override-btn" onClick={openCreateDrawer}>
                    <Plus className="h-3.5 w-3.5" />
                    <span>{t.p1.policies.addOverride}</span>
                  </Button>
                )}
              </div>
            }
          />
        }
      >
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={filteredOverrides}
          rowKey={(ov) => ov.repo_full_name}
          sort={sort ?? undefined}
          onSortChange={(key, direction) => setSort({ key, direction })}
          selection={
            canWritePolicies
              ? {
                  selectedKeys,
                  onSelectionChange: setSelectedKeys,
                  onSelectedRowsChange: setSelectedRows,
                  preserveOffPage: true,
                }
              : undefined
          }
          loading={isLoading && !overridesData}
          responsiveBreakpoint="md"
          error={isError && !overridesData ? t.status.loadFailed : undefined}
          onRetry={() => void refetch()}
          empty={
            <EmptyState
              icon={FolderCog}
              title={t.policies.noOverrides}
              action={
                canWritePolicies ? (
                  <Button type="button" size="sm" onClick={openCreateDrawer}>
                    <Plus className="h-3.5 w-3.5" />
                    <span>{t.p1.policies.addOverride}</span>
                  </Button>
                ) : undefined
              }
            />
          }
          mobileCardsTestId="repo-overrides-mobile-cards"
          renderMobileCard={(ov) => (
            <RepoOverrideRow
              override={ov}
              canWritePolicies={canWritePolicies}
              t={t}
              onEdit={openEditDrawer}
              onDelete={setDeleteOvTarget}
            />
          )}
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
      </AppListPanel>

      <AppFloatingBatchBar
        visible={canWritePolicies && selectedKeys.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedKeys.length))}
        onClear={() => setSelectedKeys([])}
        clearLabel={t.p1.bulkClear}
        primaryAction={{
          label: t.p1.bulkPauseOverrides,
          loading: bulkPauseMut.isPending,
          onClick: () => setPendingBulkPause({ rows: selectedRows, paused: true }),
        }}
        secondaryActions={[
          {
            key: 'bulk-resume',
            label: t.p1.bulkResumeOverrides,
            loading: bulkPauseMut.isPending,
            onClick: () => setPendingBulkPause({ rows: selectedRows, paused: false }),
          },
          {
            key: 'bulk-export',
            label: t.p1.bulkExportSelected,
            onClick: () => exportOverrides('json', selectedRows),
          },
        ]}
      />

      <RepoOverrideDrawer
        open={drawerOpen}
        onOpenChange={(nextOpen) => {
          setDrawerOpen(nextOpen)
          if (!nextOpen) setEditingRepoName(null)
        }}
        editingRepoName={editingRepoName}
        draft={draft}
        canWritePolicies={canWritePolicies}
        saving={saveOverrideMut.isPending}
        locale={locale}
        existingOverrides={overrides}
        onSubmit={handleSaveOverride}
        onSimulateDraft={handleSimulateDraft}
      />
      <PolicySimulatorDialog
        open={simState.open}
        onOpenChange={(open) => setSimState((prev) => ({ ...prev, open }))}
        initialRepo={simState.repo}
        initialDraftOverride={simState.draftOverride}
      />
      <RepoOverridesConfirmDialogs
        t={t}
        deleteTarget={deleteOvTarget}
        deleting={deleteOverrideMut.isPending}
        onCloseDelete={() => setDeleteOvTarget(null)}
        onConfirmDelete={(target) => deleteOverrideMut.mutate(target)}
        pendingBulkPause={pendingBulkPause}
        bulkPending={bulkPauseMut.isPending}
        onCloseBulkPause={() => setPendingBulkPause(null)}
        onConfirmBulkPause={(bulk) => bulkPauseMut.mutate(bulk)}
      />
    </div>
  )
}
