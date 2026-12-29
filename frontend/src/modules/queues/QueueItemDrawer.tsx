import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppDrawer, AppErrorFeedback, Badge, Button, ConfirmDialog, Skeleton } from '@gewuyou/gkit-ui'
import { ChevronDown, ChevronUp, Clock, ExternalLink, RotateCw } from 'lucide-react'
import { api, type QueueItem } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { cn, formatDateTime, shortSha, splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { StateStepper } from '@/modules/dashboard/StateStepper'
import { useUIStore } from '@/stores/uiStore'
import { AnsiLogViewer } from './AnsiLogViewer'
import {
  DiagnosticEvidenceSection,
  DiagnosticMetadataList,
  NextActionCtaCard,
  PoolSaturationCard,
  QueueItemDrawerFooter,
} from './QueueDrawerSections'

export interface QueueInspectTarget {
  repo: string
  pr: number
  item?: QueueItem
}

interface QueueItemDrawerProps {
  target: QueueInspectTarget | null
  allTargets: readonly QueueInspectTarget[]
  onSelectTarget: (next: QueueInspectTarget | null) => void
  onEject: (target: { full: string; pr: number }) => void
  onRevertPr?: (repo: string, pr: number) => void
  onActivateDag?: (repo: string) => void
  onRefresh: () => void
}

type PrMutVars = { owner: string; name: string; pr: number }

function isEditableElement(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  const tag = el.tagName.toLowerCase()
  return tag === 'input' || tag === 'textarea' || tag === 'select' || el.isContentEditable
}

export function QueueItemDrawer({
  target,
  allTargets,
  onSelectTarget,
  onEject,
  onRevertPr,
  onActivateDag,
  onRefresh,
}: QueueItemDrawerProps) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canOperate = can('queues.operate')
  const [confirmDequeue, setConfirmDequeue] = useState(false)

  const currentIdx = target ? allTargets.findIndex((entry) => entry.repo === target.repo && entry.pr === target.pr) : -1
  const canPrev = currentIdx > 0
  const canNext = currentIdx >= 0 && currentIdx < allTargets.length - 1

  // j / k stepping while drawer is open
  useEffect(() => {
    if (!target || allTargets.length <= 1) return
    const handleKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isEditableElement(e.target)) return
      if (e.key === 'j' && canNext) {
        e.preventDefault()
        onSelectTarget(allTargets[currentIdx + 1])
      } else if (e.key === 'k' && canPrev) {
        e.preventDefault()
        onSelectTarget(allTargets[currentIdx - 1])
      }
    }
    window.addEventListener('keydown', handleKey)
    return () => window.removeEventListener('keydown', handleKey)
  }, [allTargets, canNext, canPrev, currentIdx, onSelectTarget, target])

  const parsed = target ? splitRepoPath(target.repo) : null
  const owner = parsed?.owner ?? ''
  const name = parsed?.repo ?? ''
  const diagPollMs = useAdaptiveRefetchInterval(5000)

  const {
    data: diag,
    isLoading,
    isError,
    refetch,
  } = useQuery({
    queryKey: ['queue-item-diagnostics', target?.repo ?? '', target?.pr ?? 0, undefined],
    queryFn: ({ signal }) => api.getQueueItemDiagnostics(owner, name, target!.pr, undefined, signal),
    enabled: Boolean(target && owner && name),
    refetchInterval: target ? diagPollMs : false,
  })

  const invalidateAll = () => {
    void refetch()
    void qc.invalidateQueries({ queryKey: ['queues'] })
    onRefresh()
  }

  const rerunMut = useMutation({
    mutationFn: ({ owner: o, name: n, pr }: PrMutVars) => api.rerunFailedItem(o, n, pr),
    onSuccess: () => {
      showToast('success', t.queues.diagnostics.rerunFailedDone)
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const holdMut = useMutation({
    mutationFn: ({ owner: o, name: n, pr }: PrMutVars) => api.holdItem(o, n, pr),
    onSuccess: (_data, vars) => {
      showToast('success', t.p1.queues.holdDone.replace('{pr}', String(vars.pr)))
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const unholdMut = useMutation({
    mutationFn: ({ owner: o, name: n, pr }: PrMutVars) => api.unholdItem(o, n, pr),
    onSuccess: (_data, vars) => {
      showToast('success', t.p1.queues.unholdDone.replace('{pr}', String(vars.pr)))
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const dequeueMut = useMutation({
    mutationFn: ({ owner: o, name: n, pr }: PrMutVars) => api.dequeueItem(o, n, pr),
    onSuccess: (_data, vars) => {
      setConfirmDequeue(false)
      showToast('success', t.p1.queues.dequeueDone.replace('{pr}', String(vars.pr)))
      onSelectTarget(null)
      invalidateAll()
    },
    onError: (e: Error) => {
      setConfirmDequeue(false)
      showToast('error', resolveApiErrorMessage(e, t.apiErrors))
    },
  })

  const retryMut = useMutation({
    mutationFn: ({ owner: o, name: n, pr }: PrMutVars) => api.retryItem(o, n, pr),
    onSuccess: () => {
      showToast('success', t.queues.retrySuccess)
      invalidateAll()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const item = target?.item
  const effectiveState = diag?.state ?? item?.state
  const isHeld = Boolean(diag?.held ?? item?.held)
  const holdReason = diag?.hold_reason ?? item?.hold_reason
  const pool = diag?.pool
  const failedJobs = diag?.failed_jobs ?? []
  const nextActionLabel = diag && diag.next_action !== 'none' ? t.queues.diagnostics.actions[diag.next_action] : null

  function handleNextAction() {
    if (!diag || !target) return
    if (diag.next_action === 'inspect_events') {
      onSelectTarget(null)
      navigate(`/events?repo=${encodeURIComponent(target.repo)}&pr=${target.pr}`)
    } else if (diag.next_action === 'inspect_ci') {
      const ciUrl = item?.last_ci_url ?? failedJobs.find((j) => j.url)?.url ?? diag.evidence.find((e) => e.url)?.url
      if (ciUrl) {
        window.open(ciUrl, '_blank', 'noopener,noreferrer')
      } else if (canOperate && diag.state === 'WAITING_CI' && owner && name) {
        rerunMut.mutate({ owner, name, pr: target.pr })
      } else {
        onSelectTarget(null)
        navigate(`/events?repo=${encodeURIComponent(target.repo)}&pr=${target.pr}`)
      }
    } else if (diag.next_action === 'wait_for_slot') {
      onSelectTarget(null)
      navigate('/policies?tab=pools')
    } else if (diag.next_action === 'review_dependencies') {
      onSelectTarget(null)
      if (onActivateDag) {
        onActivateDag(target.repo)
      } else {
        navigate(`/queues?repo=${encodeURIComponent(target.repo)}&dag=1`)
      }
    }
  }

  const timelineSteps = item
    ? [
        { key: 'enqueued', label: t.p1.queues.waterfallEnqueued, stamp: item.enqueued_at },
        { key: 'promoted', label: t.p1.queues.waterfallPromoted, stamp: item.promoted_at },
        { key: 'ci', label: t.p1.queues.waterfallCiStart, stamp: item.ci_started_at },
        { key: 'now', label: t.p1.queues.waterfallNow, stamp: item.state_entered_at || item.updated_at },
      ]
    : []

  return (
    <>
      <AppDrawer
        open={Boolean(target)}
        onOpenChange={(open) => !open && onSelectTarget(null)}
        side="right"
        size="lg"
        title={
          <div className="flex flex-wrap items-center justify-between gap-2 pr-6">
            <span>{target ? t.p1.queues.drawerTitle.replace('{pr}', String(target.pr)) : ''}</span>
            {allTargets.length > 1 && (
              <div className="inline-flex items-center gap-1">
                <Button
                  type="button"
                  size="iconSm"
                  variant="outline"
                  disabled={!canPrev}
                  aria-label={t.p1.queues.drawerPrev}
                  onClick={() => canPrev && onSelectTarget(allTargets[currentIdx - 1])}
                >
                  <ChevronUp className="h-3.5 w-3.5" />
                </Button>
                <Button
                  type="button"
                  size="iconSm"
                  variant="outline"
                  disabled={!canNext}
                  aria-label={t.p1.queues.drawerNext}
                  onClick={() => canNext && onSelectTarget(allTargets[currentIdx + 1])}
                >
                  <ChevronDown className="h-3.5 w-3.5" />
                </Button>
              </div>
            )}
          </div>
        }
        description={target ? `${target.repo} · ${t.p1.queues.drawerStepHint}` : undefined}
        footer={
          target && canOperate && effectiveState ? (
            <QueueItemDrawerFooter
              state={effectiveState}
              isHeld={isHeld}
              locale={locale}
              holdPending={holdMut.isPending}
              unholdPending={unholdMut.isPending}
              dequeuePending={dequeueMut.isPending}
              retryPending={retryMut.isPending}
              onHold={() => owner && name && holdMut.mutate({ owner, name, pr: target.pr })}
              onUnhold={() => owner && name && unholdMut.mutate({ owner, name, pr: target.pr })}
              onDequeue={() => setConfirmDequeue(true)}
              onEject={() => onEject({ full: target.repo, pr: target.pr })}
              onRetry={() => owner && name && retryMut.mutate({ owner, name, pr: target.pr })}
              onRevert={onRevertPr ? () => onRevertPr(target.repo, target.pr) : undefined}
            />
          ) : undefined
        }
      >
        {target && (
          <div className="space-y-4" data-testid="queue-item-drawer-body">
            {item && (
              <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-sm font-semibold text-[var(--app-fg)] break-words">{item.title}</span>
                  {item.html_url && (
                    <a
                      href={item.html_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 text-xs text-[var(--app-primary-text)] hover:underline shrink-0"
                    >
                      #{item.pr_number}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2 text-xs font-mono text-[var(--app-fg-muted)]">
                  <span>
                    {item.head_branch} → {item.base_branch}
                  </span>
                  <span>· {shortSha(item.head_sha)}</span>
                  {item.author && <span>· @{item.author}</span>}
                  {item.lane && <Badge variant="info">{item.lane}</Badge>}
                  {isHeld && (
                    <Badge variant="warning" data-testid="drawer-held-badge">
                      {t.queues.heldBadge}
                    </Badge>
                  )}
                </div>
                {isHeld && holdReason && (
                  <p className="text-xs text-[var(--app-warning)] m-0 break-words">
                    <span className="font-semibold">{t.queues.heldReasonLabel}: </span>
                    {holdReason}
                  </p>
                )}
                <StateStepper state={item.state} />
              </div>
            )}

            {/* Lifecycle Waterfall */}
            {timelineSteps.length > 0 && (
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
                  {t.p1.queues.waterfallTitle}
                </h3>
                <ol className="grid grid-cols-2 sm:grid-cols-4 gap-2 m-0 p-0 list-none">
                  {timelineSteps.map((st) => (
                    <li
                      key={st.key}
                      className={cn(
                        'rounded-lg border px-2.5 py-2 text-xs',
                        st.stamp
                          ? 'border-[var(--app-primary-border)] bg-[var(--app-primary-soft)]/35'
                          : 'border-[var(--app-border)] bg-[var(--app-surface-muted)]/25 opacity-60',
                      )}
                    >
                      <div className="font-medium text-[var(--app-fg)] truncate">{st.label}</div>
                      <div className="font-mono text-xs text-[var(--app-fg-muted)] tabular-nums mt-0.5 truncate">
                        {st.stamp ? formatDateTime(st.stamp, locale) : '—'}
                      </div>
                    </li>
                  ))}
                </ol>
              </section>
            )}

            {/* Live Diagnostics, Pool Saturation, Failed Jobs ANSI Logs & 1-click CTA */}
            {isError ? (
              <AppErrorFeedback
                message={t.queues.diagnostics.failure}
                retryLabel={t.queues.diagnostics.refresh}
                onRetry={() => void refetch()}
              />
            ) : isLoading || !diag ? (
              <Skeleton className="h-28 w-full rounded-xl" />
            ) : (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] p-3">
                  <div className="space-y-0.5 min-w-0">
                    <div className="text-sm font-semibold text-[var(--app-fg)]">
                      {t.queues.diagnostics.reasons[diag.reason] ?? t.queues.diagnostics.reasons.unknown}
                    </div>
                    {diag.waiting_for_runner && (
                      <div className="inline-flex items-center gap-1 text-xs text-[var(--app-warning)]">
                        <Clock className="h-3.5 w-3.5" />
                        <span>
                          {t.queues.diagnostics.waitingForRunner.replace('{seconds}', String(diag.queue_wait_sec ?? 0))}
                        </span>
                      </div>
                    )}
                  </div>
                  {canOperate && diag.state === 'WAITING_CI' && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={rerunMut.isPending}
                      onClick={() => owner && name && rerunMut.mutate({ owner, name, pr: target.pr })}
                    >
                      <RotateCw className={cn('h-3.5 w-3.5', rerunMut.isPending && 'animate-spin')} />
                      <span>{t.queues.diagnostics.rerunFailed}</span>
                    </Button>
                  )}
                </div>

                <DiagnosticMetadataList diag={diag} locale={locale} />

                {/* Runner Pool Saturation Bar */}
                {pool && <PoolSaturationCard pool={pool} queueWaitSec={diag.queue_wait_sec} locale={locale} />}

                {/* 1-Click Next Action CTA */}
                {nextActionLabel && diag.next_action !== 'none' && (
                  <NextActionCtaCard label={nextActionLabel} locale={locale} onAction={handleNextAction} />
                )}

                {/* Check-Runs / Failed Jobs with ANSI Log Viewer */}
                <section className="space-y-2">
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
                    {t.p1.queues.jobsTitle} ({failedJobs.length})
                  </h3>
                  {failedJobs.length === 0 ? (
                    <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.p1.queues.jobsEmpty}</p>
                  ) : (
                    <ul className="space-y-2 m-0 p-0 list-none">
                      {failedJobs.map((job, idx) => (
                        <AnsiLogViewer
                          key={`${job.id}-${job.name}`}
                          job={job}
                          locale={locale}
                          defaultExpanded={idx === 0}
                        />
                      ))}
                    </ul>
                  )}
                </section>

                <DiagnosticEvidenceSection evidence={diag.evidence} locale={locale} />
              </div>
            )}
          </div>
        )}
      </AppDrawer>

      <ConfirmDialog
        open={confirmDequeue}
        onOpenChange={setConfirmDequeue}
        title={t.p1.queues.dequeueConfirmTitle}
        description={
          target ? `${target.repo}#${target.pr} — ${t.p1.queues.dequeueConfirmDesc}` : t.p1.queues.dequeueConfirmDesc
        }
        confirmLabel={t.p1.queues.actionDequeue}
        cancelLabel={t.status.cancel}
        loading={dequeueMut.isPending}
        onConfirm={() => target && owner && name && dequeueMut.mutate({ owner, name, pr: target.pr })}
      />
    </>
  )
}
