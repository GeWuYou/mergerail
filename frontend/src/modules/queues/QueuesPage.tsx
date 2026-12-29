import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppErrorFeedback,
  AppSegmentedControl,
  Button,
  DomainCard,
  EmptyState,
  Input,
  PageHeader,
  Skeleton,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@gewuyou/gkit-ui'
import { GitBranch, GitPullRequest, History, RefreshCw, Search, Sliders } from 'lucide-react'
import { api, type CreateRepoRevertResponse, type RepoQueueView } from '@/api/client'
import { RealtimePauseBanner } from '@/components/layout/AppShellParts'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useQueueControlMutations } from '@/lib/useQueueControlMutations'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { cn } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { LiveQueueBulkTriageDock } from './LiveQueueBulkTriageDock'
import { QueueHistoryTable } from './QueueHistoryTable'
import type { QueueInspectTarget } from './QueueItemDrawer'
import { QueueSavedViewsBar, useQueueSavedViewsState } from './QueueSavedViewsBar'
import {
  countBuiltInViewMatches,
  filterQueuesBySavedView,
  filterQueuesBySearch,
  isItemLevelQueueView,
  type QueueStatusFilter,
} from './queueSavedViews'
import type { PriorityAdjustTarget } from './PriorityWeightDialog'
import { QueuesPageOverlays } from './QueuesPageOverlays'
import { getActiveBatches, isRepoQueueActive, RepoQueueCard } from './RepoQueueCard'
import { collectQueueInspectTargets, findLiveQueueItem } from './RepoQueueWaitingList'
import { CreatedRevertBanner } from './RevertCommitDialog'
import { useLiveQueueBulkTriage, useLiveQueueRepoMutations } from './useLiveQueueBulkTriage'

export function QueuesPage() {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can, user } = useAuthCapabilities()
  const canOperate = can('queues.operate')
  const canReadQueues = can('queues.read')
  const canReadPolicies = can('policies.read')
  const currentUsername = user?.username ?? null
  const [searchParams, setSearchParams] = useSearchParams()

  const activeTab = searchParams.get('tab') === 'history' ? 'history' : 'live'
  const rawStatus = searchParams.get('status')
  const statusFilter: QueueStatusFilter = rawStatus === 'active' || rawStatus === 'paused' ? rawStatus : 'all'
  const urlView = searchParams.get('view')
  const urlRepo = searchParams.get('repo') ?? ''
  const urlInspectRepo = searchParams.get('inspect_repo') ?? urlRepo
  const urlState = searchParams.get('state') ?? ''
  const urlCategory = searchParams.get('category') ?? ''
  const urlDag = searchParams.get('dag') === '1'
  const urlPr = Number.parseInt(searchParams.get('pr') ?? '', 10)

  const [query, setQuery] = useState(urlRepo)
  const [showDag, setShowDag] = useState(urlDag)
  const [inspectRef, setInspectRef] = useState<{ repo: string; pr: number } | null>(() =>
    urlInspectRepo && Number.isFinite(urlPr) && urlPr > 0 ? { repo: urlInspectRepo, pr: urlPr } : null,
  )
  const [ejectTarget, setEjectTarget] = useState<{ full: string; pr: number } | null>(null)
  const [abortBatchTarget, setAbortBatchTarget] = useState<string | null>(null)
  const [revertRepoTarget, setRevertRepoTarget] = useState<{ repo: string; pr?: number; commitSha?: string } | null>(
    null,
  )
  const [enqueueRepoTarget, setEnqueueRepoTarget] = useState<string | null>(null)
  const [effectivePolicyRepo, setEffectivePolicyRepo] = useState<string | null>(null)
  const [priorityTarget, setPriorityTarget] = useState<PriorityAdjustTarget | null>(null)
  const [createdRevert, setCreatedRevert] = useState<CreateRepoRevertResponse | null>(null)
  const [nowMs, setNowMs] = useState(() => Date.now())

  useEffect(() => setQuery(urlRepo), [urlRepo])
  useEffect(() => setShowDag(urlDag), [urlDag])
  useEffect(() => {
    if (urlInspectRepo && Number.isFinite(urlPr) && urlPr > 0) {
      setInspectRef((prev) =>
        prev && prev.repo === urlInspectRepo && prev.pr === urlPr ? prev : { repo: urlInspectRepo, pr: urlPr },
      )
    } else setInspectRef(null)
  }, [urlInspectRepo, urlPr])

  const queuesPollMs = useAdaptiveRefetchInterval(5000)
  const {
    data: queuesData,
    isLoading: loadingQueues,
    isError: queuesError,
    refetch: refetchQueues,
  } = useQuery({
    queryKey: ['queues'],
    queryFn: api.listQueues,
    enabled: canReadQueues,
    refetchInterval: queuesPollMs,
  })
  const { data: analytics } = useQuery({
    queryKey: ['analytics', '30d', '', 0],
    queryFn: () => api.getAnalytics({ window: '30d' }),
    staleTime: 30_000,
  })

  const queues = useMemo(() => queuesData?.queues ?? [], [queuesData?.queues])
  const hasAnyActive = queues.some((q) => Boolean(q.active_head) || getActiveBatches(q).length > 0)
  useEffect(() => {
    if (!hasAnyActive) return
    const timer = window.setInterval(() => setNowMs(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [hasAnyActive])
  const avgLeadByRepo = useMemo(
    () =>
      new Map(
        (analytics?.repos ?? [])
          .filter((r) => (r.avg_lead_time_sec ?? 0) > 0)
          .map((r) => [r.repo_full_name.toLowerCase(), r.avg_lead_time_sec!]),
      ),
    [analytics?.repos],
  )
  const updateUrlParams = (patch: Record<string, string | null>) =>
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        for (const [k, v] of Object.entries(patch)) {
          if (v && v.trim()) next.set(k, v.trim())
          else next.delete(k)
        }
        return next
      },
      { replace: true },
    )
  const savedViews = useQueueSavedViewsState({
    urlView,
    statusFilter,
    query,
    locale,
    onSetQuery: setQuery,
    onUpdateUrlParams: updateUrlParams,
  })
  const searchMatchedQueues = useMemo(() => filterQueuesBySearch(queues, query), [queues, query])
  const statusCounts = useMemo(
    () => ({
      all: searchMatchedQueues.length,
      active: searchMatchedQueues.filter(isRepoQueueActive).length,
      paused: searchMatchedQueues.filter((item) => item.paused).length,
    }),
    [searchMatchedQueues],
  )
  const statusMatchedQueues = useMemo(
    () =>
      statusFilter === 'active'
        ? searchMatchedQueues.filter(isRepoQueueActive)
        : statusFilter === 'paused'
          ? searchMatchedQueues.filter((item) => item.paused)
          : searchMatchedQueues,
    [searchMatchedQueues, statusFilter],
  )

  const savedViewCounts = useMemo(
    () => countBuiltInViewMatches(statusMatchedQueues, currentUsername),
    [statusMatchedQueues, currentUsername],
  )
  const filteredQueues = useMemo(
    () => filterQueuesBySavedView(statusMatchedQueues, savedViews.effectiveBuiltInView, currentUsername),
    [statusMatchedQueues, savedViews.effectiveBuiltInView, currentUsername],
  )

  const allInspectTargets = useMemo<QueueInspectTarget[]>(
    () => collectQueueInspectTargets(filteredQueues, getActiveBatches),
    [filteredQueues],
  )
  const resolvedInspectTarget = useMemo<QueueInspectTarget | null>(
    () =>
      inspectRef
        ? { repo: inspectRef.repo, pr: inspectRef.pr, item: findLiveQueueItem(queues, inspectRef.repo, inspectRef.pr) }
        : null,
    [inspectRef, queues],
  )

  const handleSelectInspectTarget = (next: QueueInspectTarget | null) => {
    setInspectRef(next ? { repo: next.repo, pr: next.pr } : null)
    updateUrlParams(next ? { inspect_repo: next.repo, pr: String(next.pr) } : { inspect_repo: null, pr: null })
  }

  const handleQueryChange = (val: string) => {
    setQuery(val)
    updateUrlParams({ repo: val.trim() || null })
  }

  const refreshAll = () => {
    for (const key of ['queues', 'queue-history', 'overview', 'analytics']) {
      void qc.invalidateQueries({ queryKey: [key] })
    }
  }

  const bulkTriage = useLiveQueueBulkTriage({ queues: filteredQueues, canOperate, locale, onRefresh: refreshAll })
  const { reconcileAllMut, reconcileMut, ejectMut } = useQueueControlMutations({
    reconcileAllDoneLabel: t.dashboard.reconcileAllDone,
    reconcileRepoDoneLabel: t.dashboard.reconcile,
    onRefresh: refreshAll,
    onEjected: () => setEjectTarget(null),
  })

  const { pauseToggleMut, promoteMut, abortBatchMut } = useLiveQueueRepoMutations({
    locale,
    onRefresh: refreshAll,
    onAbortedBatch: () => setAbortBatchTarget(null),
  })

  const statusFilterOptions: { value: QueueStatusFilter; label: string }[] = [
    { value: 'all', label: t.queues.filterAll.replace('{count}', String(statusCounts.all)) },
    { value: 'active', label: t.queues.filterActive.replace('{count}', String(statusCounts.active)) },
    { value: 'paused', label: t.queues.filterPaused.replace('{count}', String(statusCounts.paused)) },
  ]
  const activePendingKey =
    promoteMut.isPending && promoteMut.variables
      ? `promote:${promoteMut.variables.full}#${promoteMut.variables.pr}`
      : abortBatchMut.isPending && abortBatchMut.variables
        ? `abort:${abortBatchMut.variables}`
        : null
  const clearAllFilters = () => {
    setQuery('')
    updateUrlParams({ repo: null, status: null, view: null })
  }

  return (
    <div className="space-y-4 sm:space-y-6">
      <PageHeader
        title={t.queues.title}
        description={t.queues.subtitle}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <RealtimePauseBanner />
            {canOperate && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => reconcileAllMut.mutate()}
                disabled={reconcileAllMut.isPending}
              >
                <RefreshCw className={cn('h-3.5 w-3.5', reconcileAllMut.isPending && 'animate-spin')} />
                <span>{t.dashboard.reconcileAll}</span>
              </Button>
            )}
          </div>
        }
      />

      <Tabs
        value={activeTab}
        onValueChange={(nextTab) => updateUrlParams({ tab: nextTab === 'history' ? 'history' : null })}
        className="space-y-4 sm:space-y-5"
      >
        <TabsList>
          <TabsTrigger value="live">
            <GitPullRequest className="h-4 w-4" />
            <span>{t.queues.tabLive}</span>
          </TabsTrigger>
          <TabsTrigger value="history">
            <History className="h-4 w-4" />
            <span>{t.queues.tabHistory}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="live" className="space-y-4 sm:space-y-5">
          <CreatedRevertBanner result={createdRevert} locale={locale} onDismiss={() => setCreatedRevert(null)} />

          <QueueSavedViewsBar
            locale={locale}
            activeViewId={savedViews.activeViewId}
            counts={savedViewCounts}
            customViews={savedViews.customViews}
            onSelectBuiltIn={savedViews.selectBuiltIn}
            onSelectCustom={savedViews.selectCustom}
            onSaveCustom={savedViews.saveCustom}
            onDeleteCustom={savedViews.deleteCustom}
          />

          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 sm:gap-3">
            <div className="relative w-full sm:w-80">
              <Search className="h-4 w-4 text-[var(--app-fg-faint)] absolute left-3 top-2.5" />
              <Input
                value={query}
                onChange={(e) => handleQueryChange(e.target.value)}
                placeholder={t.queues.searchRepo}
                aria-label={t.queues.searchRepo}
                className="pl-9"
              />
            </div>
            <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
              <Button
                type="button"
                size="sm"
                variant={showDag ? 'secondary' : 'outline'}
                aria-pressed={showDag}
                data-testid="toggle-dag-btn"
                onClick={() => {
                  const next = !showDag
                  setShowDag(next)
                  updateUrlParams({ dag: next ? '1' : null })
                }}
              >
                <GitBranch className="h-3.5 w-3.5" />
                <span>{t.p1.queues.dagToggle}</span>
              </Button>
              <AppSegmentedControl
                value={statusFilter}
                onValueChange={(nextStatus) => updateUrlParams({ status: nextStatus === 'all' ? null : nextStatus })}
                options={statusFilterOptions}
                size="sm"
                scrollable
                ariaLabel={t.queues.statusFilterLabel}
                className="w-full sm:w-auto"
              />
            </div>
          </div>

          <DomainCard title={t.dashboard.repoQueues} description={t.dashboard.repoQueuesDesc} icon={GitPullRequest}>
            {queuesError && !queuesData ? (
              <AppErrorFeedback
                message={t.status.loadFailed}
                retryLabel={t.status.retry}
                onRetry={() => void refetchQueues()}
              />
            ) : loadingQueues ? (
              <div className="space-y-3">
                <Skeleton className="h-28 w-full" />
              </div>
            ) : queues.length > 0 && filteredQueues.length === 0 ? (
              <EmptyState
                icon={GitPullRequest}
                title={t.queues.filterNoMatch}
                action={
                  <Button variant="outline" size="sm" onClick={clearAllFilters}>
                    <span>{t.queues.clearFilters}</span>
                  </Button>
                }
              />
            ) : filteredQueues.length === 0 ? (
              <EmptyState
                icon={GitPullRequest}
                title={t.dashboard.noRepos}
                action={
                  <Button variant="outline" size="sm" asChild>
                    <Link to="/policies">
                      <Sliders className="h-3.5 w-3.5" />
                      <span>{t.nav.policies}</span>
                    </Link>
                  </Button>
                }
              />
            ) : (
              <div className="space-y-4">
                {filteredQueues.map((q: RepoQueueView) => (
                  <RepoQueueCard
                    key={q.repo_full_name}
                    queue={q}
                    avgLeadSec={avgLeadByRepo.get(q.repo_full_name.toLowerCase())}
                    nowMs={nowMs}
                    locale={locale}
                    canOperate={canOperate}
                    reconcilePending={reconcileMut.isPending && reconcileMut.variables === q.repo_full_name}
                    pausePending={pauseToggleMut.isPending && pauseToggleMut.variables?.full === q.repo_full_name}
                    pendingKey={activePendingKey}
                    showDag={showDag}
                    isFilteredView={isItemLevelQueueView(savedViews.effectiveBuiltInView)}
                    selectedWaitingKeys={bulkTriage.selectedKeySet}
                    onToggleWaitingSelect={bulkTriage.toggleSelect}
                    onToggleWaitingSelectMany={bulkTriage.toggleSelectMany}
                    onInspectPolicy={canReadPolicies ? setEffectivePolicyRepo : undefined}
                    onEnqueuePr={(repo) => setEnqueueRepoTarget(repo)}
                    onAdjustPriority={setPriorityTarget}
                    onRevertCommit={(repo, commitSha) => setRevertRepoTarget({ repo, commitSha })}
                    onInspectItem={(repo, pr, item) => handleSelectInspectTarget({ repo, pr, item })}
                    onReconcile={(full) => reconcileMut.mutate(full)}
                    onTogglePause={(full, paused) => pauseToggleMut.mutate({ full, paused })}
                    onPromote={(full, pr) => promoteMut.mutate({ full, pr })}
                    onEject={setEjectTarget}
                    onAbortBatch={setAbortBatchTarget}
                  />
                ))}
              </div>
            )}
          </DomainCard>

          <LiveQueueBulkTriageDock
            canOperate={canOperate}
            locale={locale}
            selectedTargets={bulkTriage.selectedTargets}
            pendingAction={bulkTriage.pendingAction}
            isPending={bulkTriage.isPending}
            onClearSelection={bulkTriage.clearSelection}
            onRequestAction={bulkTriage.requestAction}
            onCloseAction={bulkTriage.closeAction}
            onConfirmAction={bulkTriage.executeAction}
          />
        </TabsContent>

        <TabsContent value="history">
          <QueueHistoryTable initialRepo={urlRepo} initialState={urlState} initialCategory={urlCategory} />
        </TabsContent>
      </Tabs>

      <QueuesPageOverlays
        locale={locale}
        inspectTarget={resolvedInspectTarget}
        allInspectTargets={allInspectTargets}
        onSelectInspectTarget={handleSelectInspectTarget}
        ejectTarget={ejectTarget}
        ejectPending={ejectMut.isPending}
        onCloseEject={() => setEjectTarget(null)}
        onConfirmEject={(vars) => ejectMut.mutate(vars)}
        abortBatchTarget={abortBatchTarget}
        abortBatchPending={abortBatchMut.isPending}
        onCloseAbortBatch={() => setAbortBatchTarget(null)}
        onConfirmAbortBatch={(full) => abortBatchMut.mutate(full)}
        revertRepoTarget={revertRepoTarget}
        onCloseRevertRepo={() => setRevertRepoTarget(null)}
        onCreatedRevert={setCreatedRevert}
        enqueueRepoTarget={enqueueRepoTarget}
        onCloseEnqueueRepo={() => setEnqueueRepoTarget(null)}
        priorityTarget={priorityTarget}
        onClosePriority={() => setPriorityTarget(null)}
        effectivePolicyRepo={effectivePolicyRepo}
        onCloseEffectivePolicy={() => setEffectivePolicyRepo(null)}
        onOpenRevertPr={(repo, pr) => {
          handleSelectInspectTarget(null)
          setRevertRepoTarget({ repo, pr })
        }}
        onActivateDag={(repo) => {
          setQuery(repo)
          setShowDag(true)
          updateUrlParams({ repo, dag: '1', inspect_repo: null, pr: null })
        }}
        onRefresh={refreshAll}
        onEjectFromDrawer={setEjectTarget}
      />
    </div>
  )
}
