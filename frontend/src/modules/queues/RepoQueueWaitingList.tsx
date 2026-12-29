import { AppCheckbox, Badge, Button } from '@gewuyou/gkit-ui'
import { ArrowUp, Clock, ExternalLink, Loader2, PanelRightOpen, SlidersHorizontal, XCircle } from 'lucide-react'
import type { QueueItem, RepoQueueView } from '@/api/client'
import { formatDuration, formatElapsedSince, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import type { PriorityAdjustTarget } from './PriorityWeightDialog'
import { QueueDiagnosticButton } from './QueueDiagnosticButton'
import { buildWaitingItemSelectionKey } from './useLiveQueueBulkTriage'

export function LaneBadge({ lane, template }: { lane?: string; template: string }) {
  if (!lane) return null
  return (
    <Badge variant={lane === 'shared' ? 'warning' : 'neutral'} className="font-mono">
      {template.replace('{lane}', lane)}
    </Badge>
  )
}

export function StageElapsedFooter({
  summary,
  stateEnteredAt,
  ciTimeoutMin,
  ciUrl,
  updatedAt,
  nowMs,
  locale,
}: {
  summary: string
  stateEnteredAt?: string
  ciTimeoutMin?: number
  ciUrl?: string
  updatedAt?: string
  nowMs: number
  locale: Locale
}) {
  const t = getMessages(locale)
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 pt-2 border-t border-[var(--app-border)]/70 text-xs text-[var(--app-fg-muted)] min-w-0">
      <span className="min-w-0 max-w-full font-mono break-words line-clamp-2 sm:truncate">{summary}</span>
      <div className="flex min-w-0 max-w-full items-center flex-wrap gap-x-3 gap-y-1.5 tabular-nums">
        <span className="inline-flex flex-wrap items-center gap-1 min-w-0">
          <Clock className="h-3.5 w-3.5 text-[var(--app-fg-faint)] shrink-0" />
          <span>{t.queues.stageElapsed}:</span>
          <strong className="text-[var(--app-fg)]">{formatElapsedSince(stateEnteredAt, nowMs)}</strong>
          {Boolean(ciTimeoutMin) && (
            <span className="text-[var(--app-fg-faint)]">
              ({t.queues.timeoutLimit} {ciTimeoutMin}m)
            </span>
          )}
        </span>
        {ciUrl && (
          <a
            href={ciUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-[var(--app-primary-text)] font-medium hover:underline whitespace-nowrap"
          >
            {t.dashboard.viewCI}
            <ExternalLink className="h-3.5 w-3.5 shrink-0" />
          </a>
        )}
        {updatedAt && <span className="whitespace-nowrap">{formatRelativeTime(updatedAt, locale)}</span>}
      </div>
    </div>
  )
}

export function collectQueueInspectTargets(
  queues: readonly RepoQueueView[],
  getBatches: (q: RepoQueueView) => NonNullable<RepoQueueView['active_batches']>,
): Array<{ repo: string; pr: number; item?: QueueItem }> {
  const out: Array<{ repo: string; pr: number; item?: QueueItem }> = []
  for (const q of queues) {
    const seen = new Set<number>()
    if (q.active_head) {
      seen.add(q.active_head.pr_number)
      out.push({ repo: q.repo_full_name, pr: q.active_head.pr_number, item: q.active_head })
    }
    for (const batch of getBatches(q)) {
      for (const pr of batch.member_prs) {
        if (!seen.has(pr)) {
          seen.add(pr)
          out.push({ repo: q.repo_full_name, pr })
        }
      }
    }
    for (const item of q.items) {
      if (!seen.has(item.pr_number)) {
        seen.add(item.pr_number)
        out.push({ repo: q.repo_full_name, pr: item.pr_number, item })
      }
    }
  }
  return out
}

export function findLiveQueueItem(queues: readonly RepoQueueView[], repo: string, pr: number): QueueItem | undefined {
  const repoLower = repo.toLowerCase()
  const repoQueue = queues.find((q) => q.repo_full_name.toLowerCase() === repoLower)
  if (!repoQueue) return undefined
  if (repoQueue.active_head?.pr_number === pr) return repoQueue.active_head
  return repoQueue.items.find((it) => it.pr_number === pr)
}

export function RepoQueueWaitingList({
  repoFullName,
  items,
  activeAheadCount,
  avgLeadSec,
  locale,
  canOperate,
  promotePending,
  pendingKey,
  selectedKeys,
  onToggleSelect,
  onToggleSelectMany,
  onAdjustPriority,
  onPromote,
  onEject,
  onInspectItem,
}: {
  repoFullName: string
  items: readonly QueueItem[]
  activeAheadCount: number
  avgLeadSec?: number | null
  locale: Locale
  canOperate: boolean
  promotePending: boolean
  pendingKey: string | null
  selectedKeys?: ReadonlySet<string>
  onToggleSelect?: (key: string, checked: boolean) => void
  onToggleSelectMany?: (keys: readonly string[], checked: boolean) => void
  onAdjustPriority?: (target: PriorityAdjustTarget) => void
  onPromote: (full: string, pr: number) => void
  onEject: (target: { full: string; pr: number }) => void
  onInspectItem?: (repo: string, pr: number, item?: QueueItem) => void
}) {
  const t = getMessages(locale)
  if (items.length === 0) return null

  const allRepoKeys = items.map((item) => buildWaitingItemSelectionKey(repoFullName, item.pr_number))
  const selectedInRepoCount = selectedKeys ? allRepoKeys.filter((k) => selectedKeys.has(k)).length : 0
  const allRepoSelected = allRepoKeys.length > 0 && selectedInRepoCount === allRepoKeys.length
  const someRepoSelected = selectedInRepoCount > 0 && !allRepoSelected

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-semibold text-[var(--app-fg-muted)]">
        <div className="flex items-center gap-2">
          {canOperate && onToggleSelectMany && (
            <AppCheckbox
              checked={allRepoSelected}
              indeterminate={someRepoSelected}
              onCheckedChange={(checked) => onToggleSelectMany(allRepoKeys, checked === true)}
              data-testid={`select-all-waiting-${repoFullName}`}
              ariaLabel={t.queues.bulkTriage.selectAllAria.replace('{repo}', repoFullName)}
            />
          )}
          <span>
            {t.dashboard.waitingQueue} ({items.length})
          </span>
        </div>
      </div>
      <div className="divide-y divide-[var(--app-border)] rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] overflow-hidden">
        {items.map((item, idx) => {
          const queuePosition = idx + 1 + activeAheadCount
          const etaUnits = Math.max(1, idx + activeAheadCount)
          const etaSec = avgLeadSec ? Math.round(avgLeadSec * etaUnits) : null
          const selectionKey = buildWaitingItemSelectionKey(repoFullName, item.pr_number)
          const isPromotingItem = promotePending || pendingKey === `promote:${repoFullName}#${item.pr_number}`
          return (
            <div
              key={item.id}
              className="px-2.5 sm:px-4 py-2.5 sm:py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 text-sm hover:bg-[var(--app-surface-hover)] transition-colors"
            >
              <div className="flex items-start sm:items-center flex-wrap gap-1.5 sm:gap-2 min-w-0">
                {canOperate && onToggleSelect && (
                  <AppCheckbox
                    checked={selectedKeys?.has(selectionKey) ?? false}
                    onCheckedChange={(checked) => onToggleSelect(selectionKey, checked === true)}
                    ariaLabel={t.queues.bulkTriage.selectItemAria
                      .replace('{repo}', repoFullName)
                      .replace('{pr}', String(item.pr_number))}
                  />
                )}
                <Badge variant={item.state === 'WAITING_DEP' ? 'warning' : 'neutral'}>#{item.pr_number}</Badge>
                {item.held && (
                  <Badge variant="warning" title={item.hold_reason} data-testid={`held-badge-${item.pr_number}`}>
                    {t.queues.heldBadge}
                  </Badge>
                )}
                <span
                  data-testid={`queue-pos-${item.pr_number}`}
                  className="font-mono text-xs text-[var(--app-fg-faint)] tabular-nums"
                >
                  {t.queues.queuePosition.replace('{pos}', String(queuePosition))}
                </span>
                {item.lane && (
                  <Badge variant={item.lane === 'shared' ? 'warning' : 'neutral'} className="font-mono text-xs">
                    {t.queues.laneBadge.replace('{lane}', item.lane)}
                  </Badge>
                )}
                {item.html_url ? (
                  <a
                    href={item.html_url}
                    target="_blank"
                    rel="noreferrer"
                    className="font-medium text-[var(--app-fg)] hover:text-[var(--app-primary-text)] hover:underline line-clamp-2 sm:truncate min-w-0"
                  >
                    {item.title}
                  </a>
                ) : (
                  <span className="font-medium text-[var(--app-fg)] line-clamp-2 sm:truncate min-w-0">
                    {item.title}
                  </span>
                )}
                {item.priority_label && <Badge variant="info">{item.priority_label}</Badge>}
                {(item.depends_on?.length ?? 0) > 0 && (
                  <Badge variant="warning">
                    {t.dashboard.dependsOn}: {item.depends_on!.map((d) => `#${d}`).join(', ')}
                  </Badge>
                )}
                {etaSec !== null && (
                  <span
                    data-testid={`queue-eta-${item.pr_number}`}
                    className="text-xs text-[var(--app-fg-faint)] tabular-nums"
                  >
                    · {t.queues.etaPrefix} ~{formatDuration(etaSec)}
                  </span>
                )}
              </div>
              <div className="flex flex-wrap items-center sm:justify-end gap-1.5 pt-1 sm:pt-0 border-t sm:border-t-0 border-[var(--app-border)]/60">
                {canOperate && onAdjustPriority ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    data-testid={`adjust-priority-btn-${item.pr_number}`}
                    aria-label={t.wave3.priorityAdjust.triggerAria.replace('{pr}', String(item.pr_number))}
                    onClick={() =>
                      onAdjustPriority({
                        repo: repoFullName,
                        pr: item.pr_number,
                        currentWeight: item.priority_weight,
                      })
                    }
                    className="h-7 px-2 font-mono text-xs text-[var(--app-fg-muted)]"
                  >
                    <SlidersHorizontal className="h-3 w-3" aria-hidden="true" />
                    <span>{t.queues.weightPrefix.replace('{weight}', String(item.priority_weight))}</span>
                  </Button>
                ) : (
                  <span className="font-mono text-xs text-[var(--app-fg-faint)] mr-1">
                    {t.queues.weightPrefix.replace('{weight}', String(item.priority_weight))}
                  </span>
                )}
                {onInspectItem ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => onInspectItem(repoFullName, item.pr_number, item)}
                  >
                    <PanelRightOpen className="h-3.5 w-3.5" />
                    <span>{t.p1.queues.inspectBtn}</span>
                  </Button>
                ) : (
                  <QueueDiagnosticButton repo={repoFullName} pr={item.pr_number} />
                )}
                {canOperate && (
                  <div className="flex items-center gap-1.5">
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={isPromotingItem}
                      onClick={() => onPromote(repoFullName, item.pr_number)}
                    >
                      {isPromotingItem ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <ArrowUp className="h-3.5 w-3.5" />
                      )}
                      <span>{t.dashboard.promote}</span>
                    </Button>
                    <Button
                      size="iconSm"
                      variant="ghost"
                      className="h-9 w-9 sm:h-8 sm:w-8"
                      aria-label={`${t.dashboard.eject} #${item.pr_number}`}
                      onClick={() => onEject({ full: repoFullName, pr: item.pr_number })}
                    >
                      <XCircle className="h-4 w-4 text-[var(--app-danger)]" />
                    </Button>
                  </div>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
