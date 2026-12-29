import { AppMeter, Badge, Button } from '@gewuyou/gkit-ui'
import { ArrowRight, ExternalLink, Hand, LogOut, Play, RotateCw, Undo2, XCircle } from 'lucide-react'
import type { QueueItemDiagnostics } from '@/api/client'
import { formatDateTime, formatDuration } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'

export function PoolSaturationCard({
  pool,
  queueWaitSec,
  locale,
}: {
  pool: { name: string; active: number; max_active: number }
  queueWaitSec?: number
  locale: Locale
}) {
  const t = getMessages(locale)
  const slotsLabel = t.p1.queues.poolSlots
    .replace('{active}', String(pool.active))
    .replace('{max}', String(pool.max_active))
  return (
    <section className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-2">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-semibold text-[var(--app-fg)]">
          {t.p1.queues.poolSaturationTitle} · <span className="font-mono">{pool.name}</span>
        </span>
        <Badge variant={pool.active >= pool.max_active ? 'warning' : 'success'} className="tabular-nums">
          {slotsLabel}
        </Badge>
      </div>
      <AppMeter
        value={pool.active}
        max={Math.max(pool.max_active, 1)}
        ariaLabel={`${t.p1.queues.poolSaturationTitle} ${pool.name}`}
        valueText={slotsLabel}
        tone={pool.active >= pool.max_active ? 'warning' : 'default'}
        size="sm"
      />
      {queueWaitSec !== undefined && queueWaitSec > 0 && (
        <div className="text-xs text-[var(--app-fg-muted)] tabular-nums">{formatDuration(queueWaitSec)}</div>
      )}
    </section>
  )
}

export function DiagnosticMetadataList({ diag, locale }: { diag: QueueItemDiagnostics; locale: Locale }) {
  const t = getMessages(locale).queues.diagnostics
  return (
    <dl className="space-y-1 text-xs text-[var(--app-fg-muted)]" data-testid="diagnostic-metadata-list">
      <div className="flex flex-wrap gap-x-2">
        <dt className="font-medium text-[var(--app-fg)]">{t.observed}</dt>
        <dd>
          <time dateTime={diag.observed_at}>{formatDateTime(diag.observed_at, locale)}</time>
        </dd>
      </div>
      {diag.since && (
        <div className="flex flex-wrap gap-x-2">
          <dt className="font-medium text-[var(--app-fg)]">{t.since}</dt>
          <dd>
            <time dateTime={diag.since}>{formatDateTime(diag.since, locale)}</time>
          </dd>
        </div>
      )}
      {diag.dependencies && diag.dependencies.length > 0 && (
        <div className="flex flex-wrap gap-x-2">
          <dt className="font-medium text-[var(--app-fg)]">{t.dependencies}</dt>
          <dd className="font-mono">{diag.dependencies.map((n) => `#${n}`).join(', ')}</dd>
        </div>
      )}
      {diag.candidate_sha && (
        <div className="flex flex-wrap gap-x-2">
          <dt className="font-medium text-[var(--app-fg)]">{t.candidate}</dt>
          <dd className="font-mono break-all">
            {diag.candidate_pr_number ? `#${diag.candidate_pr_number} ` : ''}
            {diag.candidate_sha}
          </dd>
        </div>
      )}
    </dl>
  )
}

export function NextActionCtaCard({
  label,
  locale,
  onAction,
}: {
  label: string
  locale: Locale
  onAction: () => void
}) {
  const t = getMessages(locale)
  return (
    <div className="rounded-xl border border-[var(--app-primary-border)] bg-[var(--app-primary-soft)]/35 p-3 flex flex-wrap items-center justify-between gap-2.5">
      <div className="space-y-0.5 min-w-0">
        <div className="text-xs font-semibold uppercase tracking-wide text-[var(--app-primary-text)]">
          {t.p1.queues.nextActionCta}
        </div>
        <p className="text-xs text-[var(--app-fg)] m-0">{label}</p>
      </div>
      <Button type="button" size="sm" onClick={onAction}>
        <span>{t.p1.dashboard.recommendationGo}</span>
        <ArrowRight className="h-3.5 w-3.5" />
      </Button>
    </div>
  )
}

export function DiagnosticEvidenceSection({
  evidence,
  locale,
}: {
  evidence: readonly QueueItemDiagnostics['evidence'][number][]
  locale: Locale
}) {
  const t = getMessages(locale)
  if (evidence.length === 0) return null
  return (
    <section className="space-y-2 border-t border-[var(--app-border)] pt-3">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
        {t.queues.diagnostics.evidence}
      </h3>
      <ul className="space-y-2 m-0 p-0 list-none text-xs text-[var(--app-fg-muted)]">
        {evidence.map((ev, idx) => (
          <li key={`${ev.kind}-${ev.observed_at ?? ''}-${idx}`} className="space-y-0.5">
            <p className="m-0 break-words">
              {resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)}
            </p>
            {ev.observed_at && (
              <time className="block text-xs text-[var(--app-fg-faint)]" dateTime={ev.observed_at}>
                {formatDateTime(ev.observed_at, locale)}
              </time>
            )}
            {ev.url && (
              <a
                href={ev.url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[var(--app-primary-text)] hover:underline"
              >
                {t.queues.diagnostics.open}
                <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
              </a>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

export function QueueItemDrawerFooter({
  state,
  isHeld,
  locale,
  holdPending,
  unholdPending,
  dequeuePending,
  retryPending,
  onHold,
  onUnhold,
  onDequeue,
  onEject,
  onRetry,
  onRevert,
}: {
  state?: string
  isHeld: boolean
  locale: Locale
  holdPending: boolean
  unholdPending: boolean
  dequeuePending: boolean
  retryPending: boolean
  onHold: () => void
  onUnhold: () => void
  onDequeue: () => void
  onEject: () => void
  onRetry: () => void
  onRevert?: () => void
}) {
  const t = getMessages(locale)
  if (!state) return null
  if (state === 'MERGED') {
    if (!onRevert) return null
    return (
      <div className="flex flex-wrap items-center justify-end gap-2 w-full">
        <Button type="button" size="sm" variant="outline" data-testid="drawer-revert-btn" onClick={onRevert}>
          <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{t.queues.revert.button}</span>
        </Button>
      </div>
    )
  }
  if (state === 'EJECTED' || state === 'REMOVED') {
    return (
      <div className="flex flex-wrap items-center justify-end gap-2 w-full">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={retryPending}
          data-testid="drawer-retry-btn"
          onClick={onRetry}
        >
          <RotateCw className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{t.queues.retry}</span>
        </Button>
      </div>
    )
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 w-full">
      <div className="flex flex-wrap items-center gap-1.5">
        {isHeld ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={unholdPending}
            data-testid="drawer-unhold-btn"
            onClick={onUnhold}
          >
            <Play className="h-3.5 w-3.5" />
            <span>{t.p1.queues.actionUnhold}</span>
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={holdPending}
            data-testid="drawer-hold-btn"
            onClick={onHold}
          >
            <Hand className="h-3.5 w-3.5" />
            <span>{t.p1.queues.actionHold}</span>
          </Button>
        )}
        <Button type="button" size="sm" variant="outline" disabled={dequeuePending} onClick={onDequeue}>
          <LogOut className="h-3.5 w-3.5" />
          <span>{t.p1.queues.actionDequeue}</span>
        </Button>
      </div>
      <Button type="button" size="sm" variant="danger" onClick={onEject}>
        <XCircle className="h-3.5 w-3.5" />
        <span>{t.dashboard.eject}</span>
      </Button>
    </div>
  )
}
