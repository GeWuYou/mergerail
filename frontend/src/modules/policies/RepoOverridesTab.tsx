import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppListFilterToolbar,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExportMenu,
  Button,
  ConfirmDialog,
  EmptyState,
  exportRowsAsJson,
  sortRowsByAccessor,
  useCopyWithFeedback,
  type AppDataTableSort,
} from '@gewuyou/gkit-ui'
import { FolderCog, Plus } from 'lucide-react'
import { api, type RepoOverride } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { EffectivePolicyDrawer } from './EffectivePolicyDrawer'
import { PolicySimulatorDialog } from './PolicySimulatorDialog'
import { buildRepoOverrideContextActions, REPO_OVERRIDE_EXPORT_COLUMNS } from './repoOverrideActions'
import { RepoOverrideDrawer } from './RepoOverrideDrawer'
import { buildRepoOverrideColumns, RepoOverrideRow, type PendingBulkPauseOverrides } from './RepoOverrideRow'
import { useRepoOverrideForm } from './useRepoOverrideForm'

const DEFAULT_OVERRIDE_SORT: AppDataTableSort = { key: 'repo', direction: 'asc' }

export function RepoOverridesTab({ canWritePolicies }: { canWritePolicies: boolean }) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [searchParams, setSearchParams] = useSearchParams()
  const { copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })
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
  const [sort, setSort] = useState<AppDataTableSort | null>(DEFAULT_OVERRIDE_SORT)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [selectedKeys, setSelectedKeys] = useState<(string | number)[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly RepoOverride[]>([])
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingRepoName, setEditingRepoName] = useState<string | null>(null)
  const [effectivePolicyRepo, setEffectivePolicyRepo] = useState<string | null>(null)
  const [deleteOvTarget, setDeleteOvTarget] = useState<{ owner: string; repo: string } | null>(null)
  const [pendingBulkPause, setPendingBulkPause] = useState<PendingBulkPauseOverrides | null>(null)
  const [simState, setSimState] = useState<{ open: boolean; repo: string; draftOverride?: RepoOverride }>({
    open: false,
    repo: '',
  })

  const invalidateAll = () => {
    for (const key of ['policy-repos', 'queues', 'naming-catalog']) {
      void qc.invalidateQueries({ queryKey: [key] })
    }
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
        setSelectedRows([])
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
      updated: (ov) => ov.updated_at ?? null,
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

  const openEditOrCreateForRepo = useCallback(
    (repoFullName: string) => {
      const existing = overrides.find((item) => item.repo_full_name.toLowerCase() === repoFullName.toLowerCase())
      if (existing) {
        openEditDrawer(existing)
        return
      }
      setEditingRepoName(null)
      draft.reset()
      draft.setRepo(repoFullName)
      setDrawerOpen(true)
    },
    [draft, openEditDrawer, overrides],
  )

  const urlEditRepo = searchParams.get('edit_repo')
  useEffect(() => {
    if (!urlEditRepo || !canWritePolicies || isLoading) return
    openEditOrCreateForRepo(urlEditRepo)
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        next.delete('edit_repo')
        return next
      },
      { replace: true },
    )
  }, [canWritePolicies, isLoading, openEditOrCreateForRepo, setSearchParams, urlEditRepo])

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

  function handleSaveOverride(e: React.FormEvent) {
    e.preventDefault()
    const built = buildValidatedPayload()
    if (!built) return
    saveOverrideMut.mutate({ owner: built.owner, repo: built.repo, ov: built.payload })
  }

  function handleSimulateDraft() {
    const built = buildValidatedPayload()
    if (!built) return
    setSimState({ open: true, repo: `${built.owner}/${built.repo}`, draftOverride: built.payload })
  }

  const columns = useMemo(
    () =>
      buildRepoOverrideColumns({
        locale,
        canWritePolicies,
        onInspectPolicy: setEffectivePolicyRepo,
        onEdit: openEditDrawer,
        onDelete: setDeleteOvTarget,
      }),
    [canWritePolicies, locale, openEditDrawer],
  )

  const columnSettings = useTableColumnSettings('policy-repo-overrides', columns)

  const rowContextMenu = useMemo(
    () => ({
      label: t.contextMenu.rowActions,
      getActions: (ov: RepoOverride) =>
        buildRepoOverrideContextActions({
          override: ov,
          locale,
          canWritePolicies,
          onInspectPolicy: setEffectivePolicyRepo,
          onNavigateHistory: (repo) => navigate(`/queues?tab=history&repo=${encodeURIComponent(repo)}`),
          onCopyRepo: (repo) => void copy('repo', repo),
          onEdit: openEditDrawer,
          onDelete: setDeleteOvTarget,
        }),
    }),
    [canWritePolicies, copy, locale, navigate, openEditDrawer, t.contextMenu.rowActions],
  )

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
            onResetAll={() => {
              setSearch('')
              setSort(DEFAULT_OVERRIDE_SORT)
              setPage(1)
            }}
            trailing={
              <div className="flex flex-wrap items-center gap-1.5">
                <AppTableExportMenu
                  rows={filteredOverrides}
                  columns={REPO_OVERRIDE_EXPORT_COLUMNS}
                  filename="mergerail-repo-overrides"
                  label={t.p1.export}
                  csvLabel={t.p1.exportCsv}
                  jsonLabel={t.p1.exportJson}
                  disabled={filteredOverrides.length === 0}
                  onExport={() =>
                    showToast('success', t.p1.exportedToast.replace('{count}', String(filteredOverrides.length)))
                  }
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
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
          sort={sort}
          defaultSort={DEFAULT_OVERRIDE_SORT}
          onSortModelChange={setSort}
          rowContextMenu={rowContextMenu}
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
              onInspectPolicy={setEffectivePolicyRepo}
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
        onClear={() => {
          setSelectedKeys([])
          setSelectedRows([])
        }}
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
            onClick: () => {
              if (selectedRows.length === 0) return
              exportRowsAsJson(selectedRows, { filename: 'mergerail-repo-overrides' })
              showToast('success', t.p1.exportedToast.replace('{count}', String(selectedRows.length)))
            },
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
      <EffectivePolicyDrawer
        repoFullName={effectivePolicyRepo}
        onClose={() => setEffectivePolicyRepo(null)}
        onEditRepoOverride={canWritePolicies ? openEditOrCreateForRepo : undefined}
      />
      <PolicySimulatorDialog
        open={simState.open}
        onOpenChange={(open) => setSimState((prev) => ({ ...prev, open }))}
        initialRepo={simState.repo}
        initialDraftOverride={simState.draftOverride}
      />
      <ConfirmDialog
        open={Boolean(deleteOvTarget)}
        onOpenChange={(open) => !open && setDeleteOvTarget(null)}
        title={t.policies.deleteOverrideConfirmTitle}
        description={
          deleteOvTarget
            ? `${deleteOvTarget.owner}/${deleteOvTarget.repo} — ${t.policies.deleteOverrideConfirmDesc}`
            : t.policies.deleteOverrideConfirmDesc
        }
        confirmLabel={t.policies.delete}
        cancelLabel={t.status.cancel}
        danger
        loading={deleteOverrideMut.isPending}
        onConfirm={() => deleteOvTarget && deleteOverrideMut.mutate(deleteOvTarget)}
      />
      <ConfirmDialog
        open={Boolean(pendingBulkPause)}
        onOpenChange={(open) => !open && setPendingBulkPause(null)}
        title={pendingBulkPause?.paused ? t.p1.bulkPauseOverridesConfirmTitle : t.p1.bulkResumeOverridesConfirmTitle}
        description={
          pendingBulkPause
            ? (pendingBulkPause.paused
                ? t.p1.bulkPauseOverridesConfirmDesc
                : t.p1.bulkResumeOverridesConfirmDesc
              ).replace('{count}', String(pendingBulkPause.rows.length))
            : ''
        }
        confirmLabel={t.status.confirm}
        cancelLabel={t.status.cancel}
        danger={Boolean(pendingBulkPause?.paused)}
        loading={bulkPauseMut.isPending}
        onConfirm={() => pendingBulkPause && bulkPauseMut.mutate(pendingBulkPause)}
      />
    </div>
  )
}
