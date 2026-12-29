import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AppHorizontalScroll, Badge, Button, Skeleton } from '@gewuyou/gkit-ui'
import { ArrowRight, ChevronDown, ExternalLink, GitBranch, GitFork, Layers, Loader2, XCircle } from 'lucide-react'
import { api, type ActiveBatchView, type QueueItem } from '@/api/client'
import { formatCandidateRef, formatShortCandidateRef } from '@/lib/refs'
import { cn, shortSha, splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { StateStepper } from '@/modules/dashboard/StateStepper'
import { LaneBadge, StageElapsedFooter } from './RepoQueueWaitingList'

function batchStateTone(state: ActiveBatchView['state']): 'primary' | 'success' | 'warning' | 'danger' | 'info' {
  switch (state) {
    case 'MERGED':
      return 'success'
    case 'MERGING':
      return 'info'
    case 'FALLBACK':
      return 'warning'
    case 'ABORTED':
      return 'danger'
    default:
      return 'primary'
  }
}

export function SpeculativeTrainGraph({
  repo,
  batches,
  nowMs = Date.now(),
  locale,
  canOperate = false,
  abortPending = false,
  onAbortBatch,
  onInspectPR,
}: {
  repo: string
  batches: readonly ActiveBatchView[]
  nowMs?: number
  locale: Locale
  canOperate?: boolean
  abortPending?: boolean
  onAbortBatch?: (repo: string) => void
  onInspectPR: (repo: string, pr: number) => void
}) {
  const t = getMessages(locale)
  const trainBatches = useMemo(
    () =>
      [...batches]
        .filter((b) => b.candidate_kind !== 'bisect' && !b.bisect_parent_id)
        .sort((a, b) => (a.train_position ?? 0) - (b.train_position ?? 0)),
    [batches],
  )
  const [expandedBatchId, setExpandedBatchId] = useState<string | null>(null)

  if (trainBatches.length === 0) return null

  const activeExpandedId =
    expandedBatchId && trainBatches.some((b) => b.id === expandedBatchId)
      ? expandedBatchId
      : trainBatches.length === 1
        ? trainBatches[0].id
        : null
  const expandedBatch = activeExpandedId ? (trainBatches.find((b) => b.id === activeExpandedId) ?? null) : null

  return (
    <div
      data-testid="speculative-train-graph"
      className="rounded-xl border border-[var(--app-primary-border)] bg-[var(--app-surface)] p-3 space-y-3 shadow-2xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--app-fg-muted)]">
          <Layers className="h-3.5 w-3.5 text-[var(--app-primary)]" aria-hidden="true" />
          <span>{t.p1.queues.trainGraphTitle}</span>
          <Badge variant="primary" className="tabular-nums">
            {trainBatches.length}
          </Badge>
        </div>
        {canOperate && onAbortBatch && (
          <Button
            size="sm"
            variant="danger"
            disabled={abortPending}
            data-testid={`abort-batch-btn-${repo}`}
            onClick={() => onAbortBatch(repo)}
          >
            {abortPending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <XCircle className="h-3.5 w-3.5" />}
            <span>{t.queues.batchAbort}</span>
          </Button>
        )}
      </div>

      <AppHorizontalScroll>
        <div className="flex items-stretch gap-2 pb-1">
          {trainBatches.map((batch, idx) => {
            const isExpanded = activeExpandedId === batch.id
            return (
              <div key={batch.id} className="flex items-center gap-2 shrink-0">
                {idx > 0 && <ArrowRight className="h-4 w-4 text-[var(--app-fg-faint)] shrink-0" aria-hidden="true" />}
                <div
                  className={cn(
                    'w-64 rounded-lg border p-2.5 space-y-2 transition-colors',
                    isExpanded
                      ? 'border-[var(--app-primary-border)] bg-[var(--app-primary-soft)]/25'
                      : 'border-[var(--app-border)] bg-[var(--app-surface-muted)]/35',
                  )}
                >
                  <div className="flex items-center justify-between gap-1.5 min-w-0">
                    <Badge variant={batchStateTone(batch.state)} className="font-mono text-xs shrink-0">
                      {t.p1.queues.trainSlot.replace('{pos}', String(batch.train_position ?? idx))}
                    </Badge>
                    <span
                      className="font-mono text-xs text-[var(--app-fg-faint)] min-w-0 truncate"
                      title={formatCandidateRef(batch.id)}
                    >
                      {formatShortCandidateRef(batch.id)}
                    </span>
                    <Button
                      type="button"
                      size="iconSm"
                      variant="ghost"
                      aria-expanded={isExpanded}
                      aria-label={t.wave3.trainStrip.toggleDetailAria.replace(
                        '{ref}',
                        formatShortCandidateRef(batch.id),
                      )}
                      data-testid={`train-slot-toggle-${batch.id}`}
                      onClick={() => setExpandedBatchId((prev) => (prev === batch.id ? null : batch.id))}
                      className="h-6 w-6 shrink-0"
                    >
                      <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', isExpanded && 'rotate-180')} />
                    </Button>
                  </div>
                  <div className="flex flex-wrap items-center gap-1 text-xs">
                    <Badge variant="neutral" className="text-xs">
                      {t.queues.batchStateLabels[batch.state] ?? batch.state}
                    </Badge>
                    <LaneBadge lane={batch.lane} template={t.queues.laneBadge} />
                    <span className="font-mono text-xs text-[var(--app-fg-faint)]">
                      {shortSha(batch.batch_head_sha)}
                    </span>
                  </div>
                  <StateStepper state={batch.state} variant="batch" />
                  {batch.parent_batch_id && (
                    <div
                      className="text-xs font-mono text-[var(--app-fg-muted)] truncate"
                      title={formatCandidateRef(batch.parent_batch_id)}
                    >
                      {t.p1.queues.trainParent.replace('{ref}', formatShortCandidateRef(batch.parent_batch_id))}
                    </div>
                  )}
                  <div className="flex flex-wrap gap-1 pt-0.5">
                    {batch.member_prs.map((pr) => (
                      <Button
                        key={pr}
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-6 px-1.5 font-mono text-xs"
                        onClick={() => onInspectPR(repo, pr)}
                      >
                        #{pr}
                      </Button>
                    ))}
                    {batch.batch_pr_url && (
                      <a
                        href={batch.batch_pr_url}
                        target="_blank"
                        rel="noreferrer"
                        aria-label={t.queues.batchPRLink.replace('{pr}', String(batch.batch_pr_number))}
                        className="inline-flex h-6 items-center gap-0.5 rounded-md px-1 text-xs text-[var(--app-primary-text)] hover:underline"
                      >
                        <span>#{batch.batch_pr_number}</span>
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      </AppHorizontalScroll>

      {expandedBatch && (
        <div
          data-testid={`train-slot-detail-${expandedBatch.id}`}
          className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/25 p-3 space-y-2.5"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-mono text-[var(--app-fg-muted)] break-all">
              {expandedBatch.batch_branch} → {expandedBatch.base_branch}
            </span>
            {expandedBatch.batch_pr_url && (
              <a
                href={expandedBatch.batch_pr_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 font-medium text-[var(--app-primary-text)] hover:underline"
              >
                <span>{t.queues.batchPRLink.replace('{pr}', String(expandedBatch.batch_pr_number))}</span>
                <ExternalLink className="h-3.5 w-3.5" />
              </a>
            )}
          </div>
          <StageElapsedFooter
            summary={resolveLocalizedMessage(
              expandedBatch.last_ci_summary_key,
              expandedBatch.last_ci_summary_params,
              expandedBatch.last_ci_summary || expandedBatch.batch_branch,
              locale,
            )}
            stateEnteredAt={expandedBatch.state_entered_at}
            ciTimeoutMin={expandedBatch.ci_timeout_min}
            ciUrl={expandedBatch.last_ci_url}
            nowMs={nowMs}
            locale={locale}
          />
        </div>
      )}
    </div>
  )
}

export function BisectTree({
  repo,
  batches,
  locale,
  onInspectPR,
}: {
  repo: string
  batches: readonly ActiveBatchView[]
  locale: Locale
  onInspectPR: (repo: string, pr: number) => void
}) {
  const t = getMessages(locale)
  const bisectBatches = useMemo(
    () => batches.filter((b) => b.candidate_kind === 'bisect' || Boolean(b.bisect_parent_id) || Boolean(b.bisect_side)),
    [batches],
  )

  if (bisectBatches.length === 0) return null

  return (
    <div
      data-testid="bisect-tree"
      className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)]/35 p-3 space-y-2.5"
    >
      <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--app-warning)]">
        <GitFork className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t.p1.queues.bisectTreeTitle}</span>
      </div>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
        {bisectBatches.map((node) => {
          const sideLabel =
            node.bisect_side === 'left'
              ? t.p1.queues.bisectLeft
              : node.bisect_side === 'right'
                ? t.p1.queues.bisectRight
                : node.bisect_side || formatShortCandidateRef(node.id)
          return (
            <div
              key={node.id}
              className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] p-2.5 space-y-2 min-w-0"
            >
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <div className="flex items-center gap-1.5 min-w-0">
                  <Badge
                    variant="warning"
                    truncate
                    className="text-xs max-w-[10rem]"
                    title={formatCandidateRef(node.id)}
                  >
                    {sideLabel}
                  </Badge>
                  {node.bisect_depth !== undefined && (
                    <span className="font-mono text-xs text-[var(--app-fg-faint)] shrink-0">
                      {t.p1.queues.bisectDepth.replace('{depth}', String(node.bisect_depth))}
                    </span>
                  )}
                </div>
                <Badge variant={batchStateTone(node.state)} className="text-xs">
                  {t.queues.batchStateLabels[node.state] ?? node.state}
                </Badge>
              </div>
              {node.bisect_parent_id && (
                <div
                  className="text-xs font-mono text-[var(--app-fg-muted)] truncate"
                  title={formatCandidateRef(node.bisect_parent_id)}
                >
                  {t.p1.queues.trainParent.replace('{ref}', formatShortCandidateRef(node.bisect_parent_id))}
                </div>
              )}
              <div className="flex flex-wrap gap-1">
                {node.member_prs.map((pr) => (
                  <Button
                    key={pr}
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-6 px-1.5 font-mono text-xs"
                    onClick={() => onInspectPR(repo, pr)}
                  >
                    #{pr}
                  </Button>
                ))}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

export function QueueDependencyGraph({
  repo,
  items,
  locale,
  onInspectPR,
}: {
  repo: string
  items: readonly QueueItem[]
  locale: Locale
  onInspectPR: (repo: string, pr: number) => void
}) {
  const t = getMessages(locale)
  const parsed = splitRepoPath(repo)
  const owner = parsed?.owner ?? ''
  const name = parsed?.repo ?? ''
  const { data: stacksData, isLoading } = useQuery({
    queryKey: ['repo-stacks', repo],
    queryFn: () => api.listRepoStacks(owner, name),
    enabled: Boolean(owner && name),
    staleTime: 15_000,
  })

  const stacks = stacksData?.stacks ?? []
  const depEdges = useMemo(() => {
    const out: Array<{ from: number; to: number }> = []
    for (const item of items) {
      for (const dep of item.depends_on ?? []) {
        out.push({ from: item.pr_number, to: dep })
      }
    }
    return out
  }, [items])

  return (
    <div
      data-testid="queue-dag-overlay"
      className="rounded-xl border border-[var(--app-info-border)] bg-[var(--app-info-soft)]/35 p-3 space-y-2.5"
    >
      <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--app-info)]">
        <GitBranch className="h-3.5 w-3.5" aria-hidden="true" />
        <span>{t.p1.queues.dagTitle}</span>
      </div>

      {isLoading ? (
        <Skeleton className="h-14 w-full rounded-lg" />
      ) : stacks.length === 0 && depEdges.length === 0 ? (
        <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.p1.queues.dagEmpty}</p>
      ) : (
        <div className="space-y-2.5">
          {stacks.map((stack) => (
            <div
              key={stack.id}
              className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)] p-2.5 space-y-1.5"
            >
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span className="font-mono font-semibold text-[var(--app-fg)]">
                  {t.p1.queues.dagStackLabel
                    .replace('{ref}', stack.id.slice(0, 8))
                    .replace('{branch}', stack.root_base_branch)}
                </span>
                <Badge variant="info" className="text-xs">
                  {t.queues.stackStateLabels[stack.state as keyof typeof t.queues.stackStateLabels] ?? stack.state}
                </Badge>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {stack.member_prs.map((pr, idx) => (
                  <div key={pr} className="flex items-center gap-1">
                    {idx > 0 && <ArrowRight className="h-3 w-3 text-[var(--app-fg-faint)]" aria-hidden="true" />}
                    <Button
                      type="button"
                      size="sm"
                      variant={pr === stack.tip_pr_number ? 'secondary' : 'outline'}
                      className="h-6 px-1.5 font-mono text-xs"
                      onClick={() => onInspectPR(repo, pr)}
                    >
                      #{pr}
                    </Button>
                  </div>
                ))}
              </div>
            </div>
          ))}

          {depEdges.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {depEdges.map((edge) => (
                <button
                  key={`${edge.from}-${edge.to}`}
                  type="button"
                  onClick={() => onInspectPR(repo, edge.from)}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-lg border border-[var(--app-warning-border)] bg-[var(--app-surface)] px-2 py-1 font-mono text-xs text-[var(--app-fg)] hover:bg-[var(--app-surface-hover)] cursor-pointer transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
                  )}
                >
                  <span>
                    {t.p1.queues.dagDependsEdge.replace('{from}', String(edge.from)).replace('{to}', String(edge.to))}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
