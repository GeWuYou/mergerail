import { Badge } from '@gewuyou/gkit-ui'
import { CheckCircle2, Clock, ExternalLink, Loader2, ShieldAlert, XCircle } from 'lucide-react'
import type { CheckRunSummary, FailedJobSummary } from '@/api/client'
import { formatDuration } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { AnsiLogViewer } from './AnsiLogViewer'

function computeElapsedSec(run: CheckRunSummary): number | null {
  if (!run.started_at) return null
  const startMs = Date.parse(run.started_at)
  if (Number.isNaN(startMs)) return null
  const endMs = run.completed_at ? Date.parse(run.completed_at) : Date.now()
  if (Number.isNaN(endMs) || endMs < startMs) return null
  return Math.max(0, Math.round((endMs - startMs) / 1000))
}

function resolveRunStatusMeta(
  run: CheckRunSummary,
  labels: ReturnType<typeof getMessages>['wave3']['checkMatrix'],
): {
  variant: 'success' | 'danger' | 'warning' | 'info' | 'neutral'
  label: string
  kind: 'passed' | 'failed' | 'running' | 'pending' | 'neutral'
} {
  const c = (run.conclusion ?? '').toLowerCase()
  const s = (run.status ?? '').toLowerCase()
  if (c === 'success') return { variant: 'success', label: labels.statusPassed, kind: 'passed' }
  if (c === 'failure' || c === 'timed_out' || c === 'cancelled' || c === 'action_required') {
    return { variant: 'danger', label: c === 'timed_out' ? labels.statusTimedOut : labels.statusFailed, kind: 'failed' }
  }
  if (c === 'skipped' || c === 'neutral') return { variant: 'neutral', label: labels.statusSkipped, kind: 'neutral' }
  if (s === 'in_progress') return { variant: 'info', label: labels.statusRunning, kind: 'running' }
  return { variant: 'warning', label: labels.statusPending, kind: 'pending' }
}

function StatusIcon({ kind }: { kind: 'passed' | 'failed' | 'running' | 'pending' | 'neutral' }) {
  if (kind === 'passed') return <CheckCircle2 className="h-3.5 w-3.5 text-[var(--app-success)] shrink-0" />
  if (kind === 'failed') return <XCircle className="h-3.5 w-3.5 text-[var(--app-danger)] shrink-0" />
  if (kind === 'running') return <Loader2 className="h-3.5 w-3.5 text-[var(--app-info)] animate-spin shrink-0" />
  return <Clock className="h-3.5 w-3.5 text-[var(--app-warning)] shrink-0" />
}

export function CheckRunsMatrix({
  checkRuns,
  failedJobs,
  locale,
}: {
  checkRuns: readonly CheckRunSummary[]
  failedJobs: readonly FailedJobSummary[]
  locale: Locale
}) {
  const t = getMessages(locale)
  const cm = t.wave3.checkMatrix

  const failedByName = new Map<string, FailedJobSummary>()
  for (const job of failedJobs) {
    failedByName.set(job.name.trim().toLowerCase(), job)
  }

  const matchedFailedIds = new Set<string>()
  const passedCount = checkRuns.filter((r) => (r.conclusion ?? '').toLowerCase() === 'success').length
  const failedCount = checkRuns.filter((r) =>
    ['failure', 'timed_out', 'cancelled', 'action_required'].includes((r.conclusion ?? '').toLowerCase()),
  ).length

  return (
    <div className="space-y-3" data-testid="check-runs-matrix">
      {checkRuns.length > 0 && (
        <section className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
              {cm.title} ({checkRuns.length})
            </h3>
            <div className="flex items-center gap-1.5 text-xs tabular-nums">
              {passedCount > 0 && (
                <Badge variant="success">{cm.passedSummary.replace('{count}', String(passedCount))}</Badge>
              )}
              {failedCount > 0 && (
                <Badge variant="danger">{cm.failedSummary.replace('{count}', String(failedCount))}</Badge>
              )}
            </div>
          </div>

          <ul className="divide-y divide-[var(--app-border)] rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] m-0 p-0 list-none overflow-hidden">
            {checkRuns.map((run, idx) => {
              const meta = resolveRunStatusMeta(run, cm)
              const elapsedSec = computeElapsedSec(run)
              const matchedJob = failedByName.get(run.name.trim().toLowerCase())
              if (matchedJob) matchedFailedIds.add(`${matchedJob.id}:${matchedJob.name}`)
              return (
                <li key={`${run.name}-${idx}`} data-testid={`check-run-row-${idx}`} className="p-2.5 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                      <StatusIcon kind={meta.kind} />
                      <span className="font-mono text-xs font-medium text-[var(--app-fg)] break-all">{run.name}</span>
                      <Badge variant={meta.variant}>{meta.label}</Badge>
                      {run.quarantined && (
                        <Badge variant="warning" data-testid={`check-run-quarantined-${idx}`}>
                          <ShieldAlert className="h-3 w-3" aria-hidden="true" />
                          <span>{t.wave3.quarantine.badge}</span>
                        </Badge>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--app-fg-muted)] shrink-0 tabular-nums">
                      {run.runner_name && <span className="font-mono">{run.runner_name}</span>}
                      {elapsedSec !== null && <span>{formatDuration(elapsedSec)}</span>}
                      {run.url && (
                        <a
                          href={run.url}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex items-center gap-1 text-[var(--app-primary-text)] hover:underline"
                        >
                          <span>{t.queues.diagnostics.open}</span>
                          <ExternalLink className="h-3 w-3" aria-hidden="true" />
                        </a>
                      )}
                    </div>
                  </div>
                  {matchedJob && (
                    <ul className="m-0 p-0 list-none">
                      <AnsiLogViewer
                        job={run.quarantined ? { ...matchedJob, quarantined: true } : matchedJob}
                        locale={locale}
                        defaultExpanded={idx === 0}
                      />
                    </ul>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
      )}

      {(() => {
        const unmatchedFailed = failedJobs.filter((j) => !matchedFailedIds.has(`${j.id}:${j.name}`))
        if (checkRuns.length === 0 || unmatchedFailed.length > 0) {
          return (
            <section className="space-y-2">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
                {t.p1.queues.jobsTitle} ({unmatchedFailed.length})
              </h3>
              {unmatchedFailed.length === 0 ? (
                <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.p1.queues.jobsEmpty}</p>
              ) : (
                <ul className="space-y-2 m-0 p-0 list-none">
                  {unmatchedFailed.map((job, idx) => (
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
          )
        }
        return null
      })()}
    </div>
  )
}
