import { AppDrawer, Badge, EmptyState } from '@gewuyou/gkit-ui'
import { Activity, Cpu } from 'lucide-react'
import type { OverviewResponse, RunnerTopologyResponse } from '@/api/client'
import { cn, formatDuration, formatNumber, formatRelativeTime } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function RunnerTopologyDrawer({
  open,
  onOpenChange,
  topology,
  pools,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  topology?: RunnerTopologyResponse
  pools: OverviewResponse['pools']
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const repoBacklogs = topology?.repo_backlogs ?? []
  const labelBacklogs = topology?.label_backlogs ?? []
  const runners = topology?.runners ?? []

  return (
    <AppDrawer
      open={open}
      onOpenChange={onOpenChange}
      side="right"
      size="lg"
      title={t.p1.dashboard.runnerTopologyTitle}
      description={t.p1.dashboard.runnerTopologyDesc}
    >
      <div className="space-y-5" data-testid="runner-topology-drawer">
        {/* Pool Utilization */}
        <section className="space-y-2.5">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] flex items-center gap-1.5">
            <Cpu className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{t.p1.dashboard.runnerPoolUtilization}</span>
          </h3>
          {pools.length === 0 ? (
            <p className="text-xs text-[var(--app-fg-muted)] m-0">—</p>
          ) : (
            <div className="space-y-2">
              {pools.map((pool) => {
                const pct = Math.min(100, Math.round((pool.active_count / Math.max(1, pool.max_active)) * 100))
                const saturated = pool.active_count >= pool.max_active
                return (
                  <div
                    key={pool.name}
                    className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3 space-y-2"
                  >
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="font-mono font-semibold text-[var(--app-fg)]">{pool.name}</span>
                      <div className="flex items-center gap-1.5">
                        <Badge variant={saturated ? 'warning' : 'success'} dot>
                          {pool.active_count} / {pool.max_active}
                        </Badge>
                        <span className="text-[var(--app-fg-muted)] tabular-nums">
                          {pool.queued_count} {t.dashboard.waiting}
                        </span>
                      </div>
                    </div>
                    <div className="h-2 rounded-full bg-[var(--app-border)]/70 overflow-hidden">
                      <div
                        className={cn(
                          'h-full rounded-full transition-all duration-300',
                          saturated ? 'bg-[var(--app-warning)]' : 'bg-[var(--app-primary)]',
                        )}
                        style={{ width: `${Math.max(pct, pool.active_count > 0 ? 8 : 0)}%` }}
                      />
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </section>

        {/* Repository Job Backlogs */}
        <section className="space-y-2.5">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] flex items-center gap-1.5">
            <Activity className="h-3.5 w-3.5" aria-hidden="true" />
            <span>
              {t.p1.dashboard.runnerRepoBacklogs} ({repoBacklogs.length})
            </span>
          </h3>
          {repoBacklogs.length === 0 ? (
            <EmptyState icon={Activity} title={t.p1.dashboard.runnerRepoBacklogsEmpty} />
          ) : (
            <div className="divide-y divide-[var(--app-border)] rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] overflow-hidden">
              {repoBacklogs.map((rb) => (
                <div
                  key={rb.repo_full_name}
                  className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs"
                >
                  <span className="font-mono font-semibold text-[var(--app-fg)] break-all">{rb.repo_full_name}</span>
                  <div className="flex items-center gap-2 tabular-nums">
                    <Badge variant={rb.waiting_jobs > 0 ? 'warning' : 'neutral'}>
                      {t.p1.dashboard.runnerColWaiting}: {formatNumber(rb.waiting_jobs, locale)}
                    </Badge>
                    <Badge variant={rb.running_jobs > 0 ? 'primary' : 'neutral'}>
                      {t.p1.dashboard.runnerColRunning}: {formatNumber(rb.running_jobs, locale)}
                    </Badge>
                    <span className="text-[var(--app-fg-muted)] font-mono">
                      {t.p1.dashboard.runnerColMaxWait}: {formatDuration(rb.max_wait_sec)}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Label Backlogs */}
        {labelBacklogs.length > 0 && (
          <section className="space-y-2">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
              {t.dashboard.runnerPulseLabelBreakdown} ({labelBacklogs.length})
            </h3>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {labelBacklogs.map((lb) => (
                <div
                  key={lb.label}
                  className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 px-3 py-2 flex items-center justify-between gap-2 text-xs"
                >
                  <span className="font-mono font-medium text-[var(--app-fg)] truncate">{lb.label}</span>
                  <span className="font-mono tabular-nums text-[var(--app-fg-muted)] shrink-0">
                    {lb.online_runners}↑ · {lb.waiting_jobs}
                    {t.dashboard.runnerPulseWaitingShort}/{lb.running_jobs}
                    {t.dashboard.runnerPulseRunningShort}
                  </span>
                </div>
              ))}
            </div>
          </section>
        )}

        {/* All Runners */}
        <section className="space-y-2">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
            {t.p1.dashboard.runnerAllRunners} ({runners.length})
          </h3>
          {runners.length === 0 ? (
            <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.dashboard.runnerPulseUnavailable}</p>
          ) : (
            <div className="space-y-1.5">
              {runners.map((r) => {
                const variant = r.online ? (r.busy ? 'warning' : 'success') : r.stale ? 'danger' : 'neutral'
                const label = r.online
                  ? r.busy
                    ? t.dashboard.runnerPulseBusy
                    : t.dashboard.runnerPulseIdle
                  : r.stale
                    ? t.dashboard.runnerPulseStale
                    : t.dashboard.runnerPulseOffline
                return (
                  <div
                    key={`${r.id}-${r.name}`}
                    className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-xs"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center flex-wrap gap-1.5">
                        <span className="font-mono font-semibold text-[var(--app-fg)] truncate">{r.name}</span>
                        {r.version && (
                          <span className="font-mono text-[10px] text-[var(--app-fg-faint)]">v{r.version}</span>
                        )}
                      </div>
                      {r.labels.length > 0 && (
                        <div className="flex flex-wrap gap-1">
                          {r.labels.slice(0, 4).map((l) => (
                            <Badge key={l} variant="neutral" className="font-mono text-[10px] px-1.5 py-0">
                              {l}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      {r.last_online && (
                        <span className="text-[10px] text-[var(--app-fg-faint)] tabular-nums">
                          {formatRelativeTime(r.last_online, locale)}
                        </span>
                      )}
                      <Badge variant={variant} dot>
                        {label}
                      </Badge>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </section>
      </div>
    </AppDrawer>
  )
}
