import { Badge, Button } from '@gewuyou/gkit-ui'
import { ArrowRight } from 'lucide-react'
import type { QueueItemDiagnostics } from '@/api/client'
import { cn, formatDateTime, formatDuration } from '@/lib/utils'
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
  const poolPct = pool.max_active > 0 ? Math.min(100, Math.round((pool.active / pool.max_active) * 100)) : 0
  return (
    <section className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 p-3 space-y-2">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-semibold text-[var(--app-fg)]">
          {t.p1.queues.poolSaturationTitle} · <span className="font-mono">{pool.name}</span>
        </span>
        <Badge variant={pool.active >= pool.max_active ? 'warning' : 'success'} className="tabular-nums">
          {t.p1.queues.poolSlots.replace('{active}', String(pool.active)).replace('{max}', String(pool.max_active))}
        </Badge>
      </div>
      <div className="h-2 rounded-full bg-[var(--app-border)]/70 overflow-hidden">
        <div
          className={cn(
            'h-full rounded-full transition-all duration-300',
            pool.active >= pool.max_active ? 'bg-[var(--app-warning)]' : 'bg-[var(--app-primary)]',
          )}
          style={{ width: `${Math.max(poolPct, pool.active > 0 ? 8 : 0)}%` }}
        />
      </div>
      {queueWaitSec !== undefined && queueWaitSec > 0 && (
        <div className="text-[11px] text-[var(--app-fg-muted)] tabular-nums">{formatDuration(queueWaitSec)}</div>
      )}
    </section>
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
        <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--app-primary-text)]">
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
          <li key={`${ev.kind}-${idx}`} className="space-y-0.5">
            <p className="m-0 break-words">
              {resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)}
            </p>
            {ev.observed_at && (
              <time className="block text-[11px] text-[var(--app-fg-faint)]" dateTime={ev.observed_at}>
                {formatDateTime(ev.observed_at, locale)}
              </time>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
