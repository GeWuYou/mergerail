import {
  AlertTriangle,
  CheckCircle2,
  ExternalLink,
  GitBranch,
  Layers,
  Loader2,
  PanelRightOpen,
  Pause,
  Play,
  RefreshCw,
  Undo2,
  XCircle,
} from 'lucide-react'
import type { QueueItem, RepoQueueView } from '@/api/client'
import { Badge, Button } from '@gewuyou/gkit-ui'
import { formatCandidateRef, formatShortCandidateRef } from '@/lib/refs'
import { cn, shortSha } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { StateStepper } from '@/modules/dashboard/StateStepper'
import { BisectTree, QueueDependencyGraph, SpeculativeTrainGraph } from './BatchTopologyViews'
import { QueueDiagnosticButton } from './QueueDiagnosticButton'
import { LaneBadge, RepoQueueWaitingList, StageElapsedFooter } from './RepoQueueWaitingList'

export function getActiveBatches(item: RepoQueueView) {
  return item.active_batches && item.active_batches.length > 0
    ? item.active_batches
    : item.active_batch
      ? [item.active_batch]
      : []
}

export function isRepoQueueActive(item: RepoQueueView): boolean {
  return getActiveBatches(item).length > 0 || Boolean(item.active_head) || item.items.length > 0
}

export interface RepoQueueCardProps {
  queue: RepoQueueView
  avgLeadSec?: number
  nowMs: number
  locale: Locale
  canOperate: boolean
  reconcilePending: boolean
  pausePending?: boolean
  promotePending?: boolean
  pendingKey?: string | null
  showDag?: boolean
  isFilteredView?: boolean
  selectedWaitingKeys?: ReadonlySet<string>
  onToggleWaitingSelect?: (key: string, checked: boolean) => void
  onRevertCommit?: (full: string) => void
  onInspectItem?: (repo: string, pr: number, item?: QueueItem) => void
  onReconcile: (full: string) => void
  onTogglePause: (full: string, paused: boolean) => void
  onPromote: (full: string, pr: number) => void
  onEject: (target: { full: string; pr: number }) => void
  onAbortBatch: (full: string) => void
}

export function RepoQueueCard({
  queue: q,
  avgLeadSec,
  nowMs,
  locale,
  canOperate,
  reconcilePending,
  pausePending = false,
  promotePending = false,
  pendingKey = null,
  showDag = false,
  isFilteredView = false,
  selectedWaitingKeys,
  onToggleWaitingSelect,
  onRevertCommit,
  onInspectItem,
  onReconcile,
  onTogglePause,
  onPromote,
  onEject,
  onAbortBatch,
}: RepoQueueCardProps) {
  const t = getMessages(locale)
  const activeBatches = getActiveBatches(q)
  const activeAheadCount = (q.active_head ? 1 : 0) + activeBatches.length
  const isReconciling = reconcilePending || pendingKey === `reconcile:${q.repo_full_name}`
  const isPausePending = pausePending || pendingKey === `pause:${q.repo_full_name}`
  const isAbortPending = pendingKey === `abort:${q.repo_full_name}`

  return (
    <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 overflow-hidden">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 px-3 sm:px-4 py-2.5 sm:py-3.5 bg-[var(--app-surface)] border-b border-[var(--app-border)]">
        <div className="flex items-center flex-wrap gap-1.5 sm:gap-2 min-w-0">
          <span className="font-mono text-sm font-semibold text-[var(--app-fg)] break-all sm:truncate">
            {q.repo_full_name}
          </span>
          {q.pool_name && <Badge variant="neutral">{t.queues.poolBadge.replace('{pool}', q.pool_name)}</Badge>}
          <Badge variant={q.enrollment_mode === 'auto_ready' ? 'info' : 'neutral'}>
            {q.enrollment_mode === 'auto_ready' ? t.dashboard.enrollmentAutoReady : t.dashboard.enrollmentLabel}
          </Badge>
          {q.batch_enabled && (
            <Badge variant="primary">
              <Layers className="h-3 w-3" />
              {t.queues.batchBadge}
            </Badge>
          )}
          {q.red_main_paused && (
            <Badge variant="danger" dot data-testid="red-main-paused-badge" title={t.queues.redMainPausedHint}>
              <AlertTriangle className="h-3 w-3" aria-hidden="true" />
              <span>{t.queues.redMainPausedBadge}</span>
            </Badge>
          )}
          {q.paused && (
            <Badge variant="warning" dot>
              {t.status.paused}
            </Badge>
          )}
          {q.dry_run && <Badge variant="warning">{t.status.dryRun}</Badge>}
        </div>
        {canOperate && (
          <div className="flex flex-wrap sm:items-center gap-2 shrink-0">
            {onRevertCommit && (
              <Button
                size="sm"
                variant="outline"
                data-testid={`repo-revert-btn-${q.repo_full_name}`}
                onClick={() => onRevertCommit(q.repo_full_name)}
              >
                <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
                <span>{t.queues.revert.repoTrigger}</span>
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => onReconcile(q.repo_full_name)} disabled={isReconciling}>
              <RefreshCw className={cn('h-3.5 w-3.5', isReconciling && 'animate-spin')} />
              <span>{t.dashboard.reconcile}</span>
            </Button>
            <Button
              size="sm"
              variant={q.paused ? 'default' : 'secondary'}
              onClick={() => onTogglePause(q.repo_full_name, q.paused)}
              disabled={isPausePending}
            >
              {isPausePending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : q.paused ? (
                <Play className="h-3.5 w-3.5" />
              ) : (
                <Pause className="h-3.5 w-3.5" />
              )}
              <span>{q.paused ? t.dashboard.resume : t.dashboard.pause}</span>
            </Button>
          </div>
        )}
      </div>

      <div className="p-2 sm:p-3 space-y-2.5 sm:space-y-4">
        {activeBatches.length > 0 && (
          <>
            <SpeculativeTrainGraph
              repo={q.repo_full_name}
              batches={activeBatches}
              locale={locale}
              onInspectPR={(repo, pr) => onInspectItem?.(repo, pr)}
            />
            <BisectTree
              repo={q.repo_full_name}
              batches={activeBatches}
              locale={locale}
              onInspectPR={(repo, pr) => onInspectItem?.(repo, pr)}
            />
          </>
        )}

        {showDag && (q.items.length > 0 || Boolean(q.active_head)) && (
          <QueueDependencyGraph
            repo={q.repo_full_name}
            items={[...(q.active_head ? [q.active_head] : []), ...q.items]}
            locale={locale}
            onInspectPR={(repo, pr) => {
              const found = [q.active_head, ...q.items].find((it) => it?.pr_number === pr)
              onInspectItem?.(repo, pr, found ?? undefined)
            }}
          />
        )}

        {q.active_head && (
          <div className="rounded-xl border border-[var(--app-primary-border)] bg-[var(--app-surface)] p-2.5 sm:p-4 space-y-3 shadow-2xs">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
              <div className="flex items-start sm:items-center flex-wrap gap-1.5 sm:gap-2 min-w-0">
                <Badge variant="primary">#{q.active_head.pr_number}</Badge>
                <LaneBadge lane={q.active_head.lane} template={t.queues.laneBadge} />
                {q.active_head.held && (
                  <Badge
                    variant="warning"
                    title={q.active_head.hold_reason}
                    data-testid={`held-badge-${q.active_head.pr_number}`}
                  >
                    {t.queues.heldBadge}
                  </Badge>
                )}
                {q.active_head.html_url ? (
                  <a
                    href={q.active_head.html_url}
                    target="_blank"
                    rel="noreferrer"
                    className="text-sm font-semibold text-[var(--app-fg)] hover:text-[var(--app-primary-text)] hover:underline line-clamp-2 sm:truncate min-w-0"
                  >
                    {q.active_head.title}
                  </a>
                ) : (
                  <span className="text-sm font-semibold text-[var(--app-fg)] line-clamp-2 sm:truncate min-w-0">
                    {q.active_head.title}
                  </span>
                )}
                <span className="font-mono text-xs text-[var(--app-fg-faint)]">{shortSha(q.active_head.head_sha)}</span>
                {(q.active_head.branch_update_count ?? 0) > 0 && (
                  <Badge variant="info">
                    <GitBranch className="h-3 w-3" />
                    {t.queues.branchUpdatesBadge.replace('{count}', String(q.active_head.branch_update_count))}
                  </Badge>
                )}
              </div>
              <div className="flex flex-wrap gap-2">
                {onInspectItem ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => onInspectItem(q.repo_full_name, q.active_head!.pr_number, q.active_head)}
                  >
                    <PanelRightOpen className="h-3.5 w-3.5" />
                    <span>{t.p1.queues.inspectBtn}</span>
                  </Button>
                ) : (
                  <QueueDiagnosticButton repo={q.repo_full_name} pr={q.active_head.pr_number} />
                )}
                {canOperate && (
                  <Button
                    size="sm"
                    variant="danger"
                    onClick={() => onEject({ full: q.repo_full_name, pr: q.active_head!.pr_number })}
                  >
                    <XCircle className="h-3.5 w-3.5" />
                    <span>{t.dashboard.eject}</span>
                  </Button>
                )}
              </div>
            </div>

            <StateStepper state={q.active_head.state} />

            <StageElapsedFooter
              summary={resolveLocalizedMessage(
                q.active_head.last_ci_summary_key,
                q.active_head.last_ci_summary_params,
                q.active_head.last_ci_summary || `${q.active_head.head_branch} → ${q.active_head.base_branch}`,
                locale,
              )}
              stateEnteredAt={q.active_head.state_entered_at}
              ciTimeoutMin={q.active_head.ci_timeout_min}
              ciUrl={q.active_head.last_ci_url}
              updatedAt={q.active_head.updated_at}
              nowMs={nowMs}
              locale={locale}
            />
          </div>
        )}

        {activeBatches.map((batch, idx, list) => (
          <div
            key={batch.id}
            className="rounded-xl border border-[var(--app-primary-border)] bg-[var(--app-surface)] p-2.5 sm:p-4 space-y-3 shadow-2xs"
          >
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
              <div className="flex items-start sm:items-center flex-wrap gap-1.5 sm:gap-2 min-w-0">
                <Badge variant="primary" truncate className="max-w-full font-mono" title={formatCandidateRef(batch.id)}>
                  <Layers className="h-3 w-3 shrink-0" />
                  {t.queues.batchTitle.replace('{ref}', formatShortCandidateRef(batch.id))}
                </Badge>
                <LaneBadge lane={batch.lane} template={t.queues.laneBadge} />
                {(list.length > 1 || (batch.train_position ?? 0) > 0) && (
                  <Badge variant="info">
                    {t.queues.trainSlotBadge.replace('{pos}', String(batch.train_position ?? 0))}
                  </Badge>
                )}
                <span className="font-mono text-xs text-[var(--app-fg-muted)] break-all">
                  {batch.batch_branch} → {batch.base_branch}
                </span>
                <span className="font-mono text-xs text-[var(--app-fg-faint)]">{shortSha(batch.batch_head_sha)}</span>
                {batch.batch_pr_url && (
                  <a
                    href={batch.batch_pr_url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-xs font-medium text-[var(--app-primary-text)] hover:underline"
                  >
                    {t.queues.batchPRLink.replace('{pr}', String(batch.batch_pr_number))}
                    <ExternalLink className="h-3.5 w-3.5" />
                  </a>
                )}
              </div>
              {canOperate && idx === 0 && (
                <Button
                  size="sm"
                  variant="danger"
                  data-action-layout="block"
                  className="w-full sm:w-auto shrink-0"
                  disabled={isAbortPending}
                  onClick={() => onAbortBatch(q.repo_full_name)}
                >
                  {isAbortPending ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <XCircle className="h-3.5 w-3.5" />
                  )}
                  <span>{t.queues.batchAbort}</span>
                </Button>
              )}
            </div>

            <div className="flex items-center flex-wrap gap-1.5 text-xs">
              <span className="text-[var(--app-fg-muted)]">{t.queues.batchMembers}:</span>
              {batch.member_prs.map((n) =>
                onInspectItem ? (
                  <Button
                    key={n}
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2 font-mono text-xs"
                    onClick={() => onInspectItem(q.repo_full_name, n)}
                  >
                    #{n}
                  </Button>
                ) : (
                  <QueueDiagnosticButton key={n} repo={q.repo_full_name} pr={n} compact />
                ),
              )}
            </div>

            <StateStepper state={batch.state} variant="batch" />

            <StageElapsedFooter
              summary={resolveLocalizedMessage(
                batch.last_ci_summary_key,
                batch.last_ci_summary_params,
                batch.last_ci_summary || batch.batch_branch,
                locale,
              )}
              stateEnteredAt={batch.state_entered_at}
              ciTimeoutMin={batch.ci_timeout_min}
              ciUrl={batch.last_ci_url}
              nowMs={nowMs}
              locale={locale}
            />
          </div>
        ))}

        {!q.active_head && activeBatches.length === 0 && !isFilteredView && (
          <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] px-3 sm:px-4 py-3 sm:py-3.5 flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-3 min-w-0">
              <span className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--app-success-soft)] text-[var(--app-success)]">
                <CheckCircle2 className="h-4 w-4" />
              </span>
              <div className="min-w-0">
                <div className="text-sm font-medium text-[var(--app-fg)]">{t.dashboard.noActive}</div>
                <div className="text-xs text-[var(--app-fg-muted)]">
                  {q.enrollment_mode === 'auto_ready' ? t.dashboard.idleHintAutoReady : t.dashboard.idleHint}
                </div>
              </div>
            </div>
          </div>
        )}

        <RepoQueueWaitingList
          repoFullName={q.repo_full_name}
          items={q.items}
          activeAheadCount={activeAheadCount}
          avgLeadSec={avgLeadSec}
          locale={locale}
          canOperate={canOperate}
          promotePending={promotePending}
          pendingKey={pendingKey}
          selectedKeys={selectedWaitingKeys}
          onToggleSelect={onToggleWaitingSelect}
          onPromote={onPromote}
          onEject={onEject}
          onInspectItem={onInspectItem}
        />
      </div>
    </div>
  )
}
