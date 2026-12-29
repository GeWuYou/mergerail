import { Link } from 'react-router-dom'
import { Badge, Button, DomainCard, EmptyState, Skeleton } from '@gewuyou/gkit-ui'
import { AlertTriangle, ArrowRight, CheckCircle2, Info, Lightbulb } from 'lucide-react'
import type { DiagnosticRecommendation } from '@/api/client'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

function recommendationRoute(rec: DiagnosticRecommendation): string {
  const code = rec.code.toLowerCase()
  if (code.includes('webhook') || code.includes('sig')) return '/settings?section=diagnostics'
  if (code.includes('runner') || code.includes('pool')) return '/policies?tab=pools'
  if (code.includes('protect') || code.includes('batch') || code.includes('repo')) return '/repos'
  if (code.includes('flaky') || code.includes('policy') || code.includes('freeze')) return '/policies'
  if (rec.repo) return `/queues?repo=${encodeURIComponent(rec.repo)}`
  return '/queues'
}

export function RecommendationsCard({
  recommendations,
  isLoading,
}: {
  recommendations: readonly DiagnosticRecommendation[]
  isLoading: boolean
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)

  if (!isLoading && recommendations.length === 0) {
    return null
  }

  return (
    <DomainCard
      title={t.p1.dashboard.recommendationsTitle}
      description={t.p1.dashboard.recommendationsDesc}
      icon={Lightbulb}
    >
      {isLoading && recommendations.length === 0 ? (
        <div className="space-y-2.5">
          <Skeleton className="h-16 w-full rounded-xl" />
          <Skeleton className="h-16 w-full rounded-xl" />
        </div>
      ) : recommendations.length === 0 ? (
        <EmptyState icon={CheckCircle2} title={t.p1.dashboard.recommendationsEmpty} />
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3" data-testid="recommendations-cards">
          {recommendations.map((rec, idx) => {
            const tone = rec.severity === 'action' ? 'danger' : rec.severity === 'warning' ? 'warning' : 'info'
            const Icon = rec.severity === 'info' ? Info : AlertTriangle
            return (
              <div
                key={`${rec.code}-${rec.repo ?? idx}`}
                className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 flex flex-col justify-between gap-3"
              >
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant={tone} dot>
                      <Icon className="h-3 w-3" aria-hidden="true" />
                      <span>{rec.severity}</span>
                    </Badge>
                    {rec.repo && (
                      <Badge variant="neutral" className="font-mono text-[10px]">
                        {rec.repo}
                      </Badge>
                    )}
                  </div>
                  <div className="text-sm font-semibold text-[var(--app-fg)]">{rec.title}</div>
                  <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed m-0">{rec.message}</p>
                </div>
                <div className="flex items-center justify-between gap-2 pt-2 border-t border-[var(--app-border)]/70">
                  <span className="text-[11px] text-[var(--app-fg-faint)] truncate">{rec.suggested_action}</span>
                  <Button size="sm" variant="outline" asChild className="shrink-0">
                    <Link to={recommendationRoute(rec)}>
                      <span>{t.p1.dashboard.recommendationGo}</span>
                      <ArrowRight className="h-3 w-3" />
                    </Link>
                  </Button>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </DomainCard>
  )
}
