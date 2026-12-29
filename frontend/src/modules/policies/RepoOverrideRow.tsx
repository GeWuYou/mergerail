import { Pencil, Trash2 } from 'lucide-react'
import type { RepoOverride } from '@/api/client'
import { Badge, Button, ConfirmDialog, type DataTableColumn } from '@gewuyou/gkit-ui'
import { formatRelativeTime, splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { countNamingOverrides, formatMergeMethodLabel } from './policyHelpers'

export function buildRepoOverrideColumns({
  locale,
  canWritePolicies,
  onEdit,
  onDelete,
}: {
  locale: Locale
  canWritePolicies: boolean
  onEdit: (ov: RepoOverride) => void
  onDelete: (target: { owner: string; repo: string }) => void
}): DataTableColumn<RepoOverride>[] {
  const t = getMessages(locale)
  return [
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
          {ov.red_main_paused && (
            <Badge variant="danger" dot>
              {t.queues.redMainPausedBadge}
            </Badge>
          )}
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
          {ov.enrollment_mode && (
            <Badge variant="info">
              {ov.enrollment_mode === 'auto_ready' ? t.dashboard.enrollmentAutoReady : t.dashboard.enrollmentLabel}
            </Badge>
          )}
          {ov.merge_method && <Badge variant="neutral">{formatMergeMethodLabel(ov.merge_method, t.policies)}</Badge>}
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
          {ov.require_codeowners_approval !== null && ov.require_codeowners_approval !== undefined && (
            <Badge variant={ov.require_codeowners_approval ? 'info' : 'neutral'}>
              {t.wave3.badgeCodeowners.replace(
                '{value}',
                ov.require_codeowners_approval ? t.policies.optionTrue : t.policies.optionFalse,
              )}
            </Badge>
          )}
          {ov.auto_pause_on_red_main !== null && ov.auto_pause_on_red_main !== undefined && (
            <Badge variant={ov.auto_pause_on_red_main ? 'danger' : 'neutral'}>
              {t.wave3.badgeRedMainCircuit.replace(
                '{value}',
                ov.auto_pause_on_red_main ? t.policies.optionTrue : t.policies.optionFalse,
              )}
            </Badge>
          )}
          {(ov.lanes?.length ?? 0) > 0 && (
            <Badge variant="info" className="font-mono">
              {t.p1.policies.lanesCount.replace('{count}', String(ov.lanes!.length))}
            </Badge>
          )}
          {(ov.freeze_windows?.length ?? 0) > 0 && (
            <Badge variant="warning" className="font-mono">
              {t.p1.policies.freezesCount.replace('{count}', String(ov.freeze_windows!.length))}
            </Badge>
          )}
          {(ov.rules?.length ?? 0) > 0 && (
            <Badge variant="neutral" className="font-mono">
              {t.p1.policies.rulesCount.replace('{count}', String(ov.rules!.length))}
            </Badge>
          )}
          {!(
            (ov.require_codeowners_approval !== null && ov.require_codeowners_approval !== undefined) ||
            (ov.auto_pause_on_red_main !== null && ov.auto_pause_on_red_main !== undefined) ||
            ov.lanes?.length ||
            ov.freeze_windows?.length ||
            ov.rules?.length
          ) && <span className="text-[var(--app-fg-faint)]">—</span>}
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
            <Button type="button" size="sm" variant="outline" onClick={() => onEdit(ov)}>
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
                if (parsed) onDelete(parsed)
              }}
            >
              <Trash2 className="h-4 w-4 text-[var(--app-danger)]" />
            </Button>
          </div>
        ) : (
          <span className="text-xs text-[var(--app-fg-faint)]">—</span>
        ),
    },
  ]
}

export function RepoOverrideRow({
  override: ov,
  canWritePolicies,
  t,
  onEdit,
  onDelete,
}: {
  override: RepoOverride
  canWritePolicies: boolean
  t: ReturnType<typeof getMessages>
  onEdit: (ov: RepoOverride) => void
  onDelete: (target: { owner: string; repo: string }) => void
}) {
  const parsedRepo = splitRepoPath(ov.repo_full_name)
  const renderMergeMethodLabel = (method: string) => formatMergeMethodLabel(method, t.policies)

  return (
    <div className="app-surface-card px-4 sm:px-5 py-3.5 sm:py-4 flex flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 items-center flex-wrap gap-2">
        <span className="font-mono text-sm font-semibold text-[var(--app-fg)] break-all">{ov.repo_full_name}</span>
        {ov.red_main_paused && (
          <Badge variant="danger" dot>
            {t.queues.redMainPausedBadge}
          </Badge>
        )}
        {ov.paused && (
          <Badge variant="warning" dot>
            {t.status.paused}
          </Badge>
        )}
        {ov.enrollment_mode && (
          <Badge variant="info">
            {t.policies.badgeMode.replace(
              '{value}',
              ov.enrollment_mode === 'auto_ready' ? t.dashboard.enrollmentAutoReady : t.dashboard.enrollmentLabel,
            )}
          </Badge>
        )}
        {ov.dry_run !== null && ov.dry_run !== undefined && (
          <Badge variant={ov.dry_run ? 'warning' : 'success'}>
            {t.policies.badgeDryRun.replace('{value}', ov.dry_run ? t.status.dryRun : t.status.live)}
          </Badge>
        )}
        {ov.merge_method && (
          <Badge variant="neutral">
            {t.policies.badgeMerge.replace('{value}', renderMergeMethodLabel(ov.merge_method))}
          </Badge>
        )}
        {ov.batch_enabled !== null && ov.batch_enabled !== undefined && (
          <Badge variant={ov.batch_enabled ? 'primary' : 'neutral'}>
            {t.policies.badgeBatch.replace(
              '{value}',
              ov.batch_enabled ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.cancel_queued_pr_ci !== null && ov.cancel_queued_pr_ci !== undefined && (
          <Badge variant="info">
            {t.policies.badgeCancelQueued.replace(
              '{value}',
              ov.cancel_queued_pr_ci ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.preempt_on_urgent !== null && ov.preempt_on_urgent !== undefined && (
          <Badge variant={ov.preempt_on_urgent ? 'warning' : 'neutral'}>
            {t.policies.badgePreemptOnUrgent.replace(
              '{value}',
              ov.preempt_on_urgent ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.ci_timeout_min !== null && ov.ci_timeout_min !== undefined && (
          <Badge variant="neutral">{t.policies.badgeCiTimeout.replace('{value}', String(ov.ci_timeout_min))}</Badge>
        )}
        {ov.ci_queue_wait_timeout_min !== null && ov.ci_queue_wait_timeout_min !== undefined && (
          <Badge variant="neutral">
            {t.policies.badgeCIQueueWaitTimeoutMin.replace('{value}', String(ov.ci_queue_wait_timeout_min))}
          </Badge>
        )}
        {ov.ci_early_fail_fast !== null && ov.ci_early_fail_fast !== undefined && (
          <Badge variant={ov.ci_early_fail_fast ? 'warning' : 'neutral'}>
            {t.policies.badgeCIEarlyFailFast.replace(
              '{value}',
              ov.ci_early_fail_fast ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.ci_flaky_retry_max !== null && ov.ci_flaky_retry_max !== undefined && (
          <Badge variant="info">
            {t.policies.badgeCIFlakyRetryMax.replace('{value}', String(ov.ci_flaky_retry_max))}
          </Badge>
        )}
        {ov.update_style && (
          <Badge variant="neutral">
            {t.policies.badgeUpdateStyle.replace(
              '{value}',
              ov.update_style === 'rebase' ? t.policies.updateStyleRebase : t.policies.updateStyleMerge,
            )}
          </Badge>
        )}
        {ov.delete_branch_after_merge && (
          <Badge variant="neutral">
            {t.policies.badgeDeleteBranch.replace(
              '{value}',
              ov.delete_branch_after_merge === 'true'
                ? t.policies.deleteBranchTrue
                : ov.delete_branch_after_merge === 'false'
                  ? t.policies.deleteBranchFalse
                  : t.policies.deleteBranchRepoDefault,
            )}
          </Badge>
        )}
        {ov.batch_max_size !== null && ov.batch_max_size !== undefined && (
          <Badge variant="neutral">{t.policies.badgeBatchMaxSize.replace('{value}', String(ov.batch_max_size))}</Badge>
        )}
        {ov.speculative_depth !== null && ov.speculative_depth !== undefined && (
          <Badge variant="info">
            {t.policies.badgeSpeculativeDepth.replace('{value}', String(ov.speculative_depth))}
          </Badge>
        )}
        {ov.runner_backpressure_enabled !== null && ov.runner_backpressure_enabled !== undefined && (
          <Badge variant={ov.runner_backpressure_enabled ? 'warning' : 'neutral'}>
            {t.policies.badgeRunnerBackpressureEnabled.replace(
              '{value}',
              ov.runner_backpressure_enabled ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.runner_backpressure_waiting_threshold !== null &&
          ov.runner_backpressure_waiting_threshold !== undefined && (
            <Badge variant="neutral">
              {t.policies.badgeRunnerBackpressureThreshold.replace(
                '{value}',
                String(ov.runner_backpressure_waiting_threshold),
              )}
            </Badge>
          )}
        {ov.pr_status_comment_enabled !== null && ov.pr_status_comment_enabled !== undefined && (
          <Badge variant={ov.pr_status_comment_enabled ? 'info' : 'neutral'}>
            {t.policies.badgePRStatusComment.replace(
              '{value}',
              ov.pr_status_comment_enabled ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.auto_ready_skip_failed_ci !== null && ov.auto_ready_skip_failed_ci !== undefined && (
          <Badge variant={ov.auto_ready_skip_failed_ci ? 'warning' : 'neutral'}>
            {t.policies.badgeAutoReadySkipFailedCI.replace(
              '{value}',
              ov.auto_ready_skip_failed_ci ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.pr_commands_enabled !== null && ov.pr_commands_enabled !== undefined && (
          <Badge variant={ov.pr_commands_enabled ? 'info' : 'neutral'}>
            {t.policies.badgePRCommandsEnabled.replace(
              '{value}',
              ov.pr_commands_enabled ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {(ov.bot_authors?.length ?? 0) > 0 && (
          <Badge variant="neutral">
            {t.policies.badgeBotAuthors.replace('{count}', String(ov.bot_authors?.length ?? 0))}
          </Badge>
        )}
        {ov.author_priority_weights && Object.keys(ov.author_priority_weights).length > 0 && (
          <Badge variant="neutral">
            {t.policies.badgeAuthorPriorityWeights.replace(
              '{count}',
              String(Object.keys(ov.author_priority_weights).length),
            )}
          </Badge>
        )}
        {ov.require_codeowners_approval !== null && ov.require_codeowners_approval !== undefined && (
          <Badge variant={ov.require_codeowners_approval ? 'info' : 'neutral'}>
            {t.wave3.badgeCodeowners.replace(
              '{value}',
              ov.require_codeowners_approval ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {ov.auto_pause_on_red_main !== null && ov.auto_pause_on_red_main !== undefined && (
          <Badge variant={ov.auto_pause_on_red_main ? 'danger' : 'neutral'}>
            {t.wave3.badgeRedMainCircuit.replace(
              '{value}',
              ov.auto_pause_on_red_main ? t.policies.optionTrue : t.policies.optionFalse,
            )}
          </Badge>
        )}
        {(ov.lanes?.length ?? 0) > 0 && (
          <Badge variant="info">{t.policies.badgeLanes.replace('{count}', String(ov.lanes?.length ?? 0))}</Badge>
        )}
        {countNamingOverrides(ov.naming) > 0 && (
          <Badge variant="primary">
            {t.policies.badgeNaming.replace('{count}', String(countNamingOverrides(ov.naming)))}
          </Badge>
        )}
      </div>
      {canWritePolicies && (
        <div className="flex flex-wrap items-center gap-1.5">
          <Button size="sm" variant="outline" onClick={() => onEdit(ov)}>
            <Pencil className="h-3.5 w-3.5" />
            <span>{t.policies.edit}</span>
          </Button>
          <Button
            size="iconSm"
            variant="danger"
            className="h-9 w-9 sm:h-8 sm:w-8"
            aria-label={`${t.policies.delete} ${ov.repo_full_name}`}
            onClick={() => parsedRepo && onDelete(parsedRepo)}
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      )}
    </div>
  )
}

export interface PendingBulkPauseOverrides {
  rows: readonly RepoOverride[]
  paused: boolean
}

export function RepoOverridesConfirmDialogs({
  t,
  deleteTarget,
  deleting,
  onCloseDelete,
  onConfirmDelete,
  pendingBulkPause,
  bulkPending,
  onCloseBulkPause,
  onConfirmBulkPause,
}: {
  t: ReturnType<typeof getMessages>
  deleteTarget: { owner: string; repo: string } | null
  deleting: boolean
  onCloseDelete: () => void
  onConfirmDelete: (target: { owner: string; repo: string }) => void
  pendingBulkPause: PendingBulkPauseOverrides | null
  bulkPending: boolean
  onCloseBulkPause: () => void
  onConfirmBulkPause: (bulk: PendingBulkPauseOverrides) => void
}) {
  return (
    <>
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && onCloseDelete()}
        title={t.policies.deleteOverrideConfirmTitle}
        description={
          deleteTarget
            ? `${deleteTarget.owner}/${deleteTarget.repo} — ${t.policies.deleteOverrideConfirmDesc}`
            : t.policies.deleteOverrideConfirmDesc
        }
        confirmLabel={t.policies.delete}
        cancelLabel={t.status.cancel}
        danger
        loading={deleting}
        onConfirm={() => deleteTarget && onConfirmDelete(deleteTarget)}
      />

      <ConfirmDialog
        open={Boolean(pendingBulkPause)}
        onOpenChange={(open) => !open && onCloseBulkPause()}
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
        loading={bulkPending}
        onConfirm={() => pendingBulkPause && onConfirmBulkPause(pendingBulkPause)}
      />
    </>
  )
}
