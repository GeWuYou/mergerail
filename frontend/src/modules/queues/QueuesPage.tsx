import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppErrorFeedback,
  AppSegmentedControl,
  Button,
  ConfirmDialog,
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
import { api, type RepoQueueView } from '@/api/client'
import { RealtimePauseBanner } from '@/components/layout/AppShellParts'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { buildEjectConfirmProps, useQueueControlMutations } from '@/lib/useQueueControlMutations'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { cn, splitRepoPath } from '@/lib/utils'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { QueueHistoryTable } from './QueueHistoryTable'
import { QueueItemDrawer, type QueueInspectTarget } from './QueueItemDrawer'
import { getActiveBatches, isRepoQueueActive, RepoQueueCard } from './RepoQueueCard'
import { collectQueueInspectTargets, findLiveQueueItem } from './RepoQueueWaitingList'

type QueueStatusFilter = 'all' | 'active' | 'paused'

function parseQueueStatusFilter(raw: string | null): QueueStatusFilter {
  if (raw === 'active' || raw === 'paused') return raw
  return 'all'
}

export function QueuesPage() {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canOperate = can('queues.operate')
  const [searchParams, setSearchParams] = useSearchParams()

  const activeTab = searchParams.get('tab') === 'history' ? 'history' : 'live'
  const statusFilter = parseQueueStatusFilter(searchParams.get('status'))
  const urlRepo = searchParams.get('repo') ?? ''
  const urlInspectRepo = searchParams.get('inspect_repo') ?? urlRepo
  const urlState = searchParams.get('state') ?? ''
  const urlCategory = searchParams.get('category') ?? ''
  const urlPr = Number.parseInt(searchParams.get('pr') ?? '', 10)

  const [query, setQuery] = useState(urlRepo)
  const [showDag, setShowDag] = useState(false)
  const [inspectRef, setInspectRef] = useState<{ repo: string; pr: number } | null>(() =>
    urlInspectRepo && Number.isFinite(urlPr) && urlPr > 0 ? { repo: urlInspectRepo, pr: urlPr } : null,
  )
  const [ejectTarget, setEjectTarget] = useState<{ full: string; pr: number } | null>(null)
  const [abortBatchTarget, setAbortBatchTarget] = useState<string | null>(null)
  const [nowMs, setNowMs] = useState(() => Date.now())

  useEffect(() => {
    setQuery(urlRepo)
  }, [urlRepo])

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

  const avgLeadByRepo = useMemo(() => {
    const m = new Map<string, number>()
    for (const r of analytics?.repos ?? []) {
      if (r.avg_lead_time_sec && r.avg_lead_time_sec > 0) {
        m.set(r.repo_full_name.toLowerCase(), r.avg_lead_time_sec)
      }
    }
    return m
  }, [analytics?.repos])

  const searchMatchedQueues = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return queues
    return queues.filter(
      (item) => item.repo_full_name.toLowerCase().includes(q) || (item.pool_name || '').toLowerCase().includes(q),
    )
  }, [queues, query])

  const statusCounts = useMemo(() => {
    let active = 0
    let paused = 0
    for (const item of searchMatchedQueues) {
      if (isRepoQueueActive(item)) active += 1
      if (item.paused) paused += 1
    }
    return { all: searchMatchedQueues.length, active, paused }
  }, [searchMatchedQueues])

  const filteredQueues = useMemo(() => {
    if (statusFilter === 'active') return searchMatchedQueues.filter(isRepoQueueActive)
    if (statusFilter === 'paused') return searchMatchedQueues.filter((item) => item.paused)
    return searchMatchedQueues
  }, [searchMatchedQueues, statusFilter])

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
    setSearchParams(
      (prev) => {
        const params = new URLSearchParams(prev)
        if (next) {
          params.set('inspect_repo', next.repo)
          params.set('pr', String(next.pr))
        } else {
          params.delete('inspect_repo')
          params.delete('pr')
        }
        return params
      },
      { replace: true },
    )
  }

  const handleQueryChange = (val: string) => {
    setQuery(val)
    setSearchParams(
      (prev) => {
        const params = new URLSearchParams(prev)
        if (val.trim()) params.set('repo', val.trim())
        else params.delete('repo')
        return params
      },
      { replace: true },
    )
  }

  const refreshAll = () => {
    void qc.invalidateQueries({ queryKey: ['queues'] })
    void qc.invalidateQueries({ queryKey: ['queue-history'] })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    void qc.invalidateQueries({ queryKey: ['analytics'] })
  }

  const { reconcileAllMut, reconcileMut, ejectMut } = useQueueControlMutations({
    reconcileAllDoneLabel: t.dashboard.reconcileAllDone,
    reconcileRepoDoneLabel: t.dashboard.reconcile,
    onRefresh: refreshAll,
    onEjected: () => setEjectTarget(null),
  })

  const pauseToggleMut = useMutation({
    mutationFn: ({ full, paused }: { full: string; paused: boolean }) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return paused ? api.resumeRepo(parsed.owner, parsed.repo) : api.pauseRepo(parsed.owner, parsed.repo)
    },
    onSuccess: refreshAll,
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const promoteMut = useMutation({
    mutationFn: ({ full, pr }: { full: string; pr: number }) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.promoteItem(parsed.owner, parsed.repo, pr)
    },
    onSuccess: refreshAll,
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const abortBatchMut = useMutation({
    mutationFn: (full: string) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.abortRepoBatch(parsed.owner, parsed.repo)
    },
    onSuccess: () => {
      setAbortBatchTarget(null)
      showToast('success', t.queues.batchAborted)
      refreshAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const handleTabChange = (nextTab: string) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (nextTab === 'history') next.set('tab', 'history')
        else next.delete('tab')
        return next
      },
      { replace: true },
    )
  }

  const handleStatusFilterChange = (nextStatus: QueueStatusFilter) => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (nextStatus === 'all') next.delete('status')
        else next.set('status', nextStatus)
        return next
      },
      { replace: true },
    )
  }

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

      <Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4 sm:space-y-5">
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
                onClick={() => setShowDag((v) => !v)}
              >
                <GitBranch className="h-3.5 w-3.5" />
                <span>{t.p1.queues.dagToggle}</span>
              </Button>
              <AppSegmentedControl
                value={statusFilter}
                onValueChange={handleStatusFilterChange}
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
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      handleQueryChange('')
                      handleStatusFilterChange('all')
                    }}
                  >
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
        </TabsContent>

        <TabsContent value="history">
          <QueueHistoryTable initialRepo={urlRepo} initialState={urlState} initialCategory={urlCategory} />
        </TabsContent>
      </Tabs>

      <QueueItemDrawer
        target={resolvedInspectTarget}
        allTargets={allInspectTargets}
        onSelectTarget={handleSelectInspectTarget}
        onEject={setEjectTarget}
        onRefresh={refreshAll}
      />

      <ConfirmDialog
        {...buildEjectConfirmProps({
          target: ejectTarget,
          loading: ejectMut.isPending,
          t,
          onClose: () => setEjectTarget(null),
          onConfirm: (target, reason) => ejectMut.mutate({ ...target, reason }),
        })}
      />
      <ConfirmDialog
        open={Boolean(abortBatchTarget)}
        onOpenChange={(open) => !open && setAbortBatchTarget(null)}
        title={t.queues.batchAbortConfirmTitle}
        description={
          abortBatchTarget ? `${abortBatchTarget} — ${t.queues.batchAbortConfirmDesc}` : t.queues.batchAbortConfirmDesc
        }
        confirmLabel={t.queues.batchAbort}
        cancelLabel={t.status.cancel}
        danger
        loading={abortBatchMut.isPending}
        onConfirm={() => {
          if (abortBatchTarget) abortBatchMut.mutate(abortBatchTarget)
        }}
      />
    </div>
  )
}
