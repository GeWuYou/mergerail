import { Link } from 'react-router-dom'
import { AppMeter, Badge, Button, DomainCard, EmptyState } from '@gewuyou/gkit-ui'
import { Cpu, Sliders } from 'lucide-react'
import type { OverviewResponse } from '@/api/client'
import { getMessages, type Locale } from '@/locales'

export function DashboardRunnerPoolsCard({ pools, locale }: { pools: OverviewResponse['pools']; locale: Locale }) {
  const t = getMessages(locale)
  return (
    <DomainCard
      title={t.dashboard.runnerPools}
      description={t.dashboard.runnerPoolsDesc}
      icon={Cpu}
      actions={
        <Button variant="outline" size="sm" asChild>
          <Link to="/policies?tab=pools">
            <Sliders className="h-3.5 w-3.5" />
            <span>{t.dashboard.managePools}</span>
          </Link>
        </Button>
      }
    >
      {pools.length === 0 ? (
        <EmptyState icon={Cpu} title={t.dashboard.runnerPools} description={t.dashboard.runnerPoolsDesc} />
      ) : (
        <div className="space-y-3">
          {pools.map((pool) => {
            const saturated = pool.active_count >= pool.max_active
            const ratioLabel = `${pool.active_count} / ${pool.max_active}`
            return (
              <div
                key={pool.name}
                className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-3.5 space-y-2"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-sm font-semibold font-mono text-[var(--app-fg)]">{pool.name}</span>
                  <Badge variant={!pool.enabled ? 'neutral' : saturated ? 'warning' : 'success'} dot>
                    {ratioLabel}
                  </Badge>
                </div>
                <AppMeter
                  value={pool.active_count}
                  max={Math.max(1, pool.max_active)}
                  ariaLabel={`${pool.name} ${ratioLabel}`}
                  valueText={ratioLabel}
                  tone={saturated ? 'warning' : 'default'}
                  size="sm"
                />
                <div className="flex items-center justify-between gap-2 text-xs text-[var(--app-fg-muted)]">
                  <span className="font-mono text-xs truncate">
                    {(pool.repo_patterns.length ? pool.repo_patterns : ['*']).slice(0, 3).join(', ')}
                  </span>
                  <span className="tabular-nums shrink-0">
                    {pool.queued_count} {t.dashboard.waiting}
                  </span>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </DomainCard>
  )
}
