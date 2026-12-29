import { Link } from 'react-router-dom'
import { Badge, Button, DomainCard, EmptyState, Skeleton } from '@gewuyou/gkit-ui'
import { AlertTriangle, ArrowRight, CheckCircle2, Info, Lightbulb } from 'lucide-react'
import type { DiagnosticRecommendation } from '@/api/client'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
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
            const severityLabel = t.p1.dashboard.severityLabels[rec.severity] ?? rec.severity
            const titleText = resolveLocalizedMessage(rec.title_key, rec.title_params, rec.title, locale)
            const messageText = resolveLocalizedMessage(rec.message_key, rec.message_params, rec.message, locale)
            const actionText = resolveLocalizedMessage(
              rec.suggested_action_key,
              rec.suggested_action_params,
              rec.suggested_action,
              locale,
            )
            return (
              <div
                key={`${rec.code}-${rec.repo ?? idx}`}
                className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 flex flex-col justify-between gap-3"
              >
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant={tone} dot>
                      <Icon className="h-3 w-3" aria-hidden="true" />
                      <span>{severityLabel}</span>
                    </Badge>
                    {rec.repo && (
                      <Badge variant="neutral" className="font-mono text-xs">
                        {rec.repo}
                      </Badge>
                    )}
                  </div>
                  <div className="text-sm font-semibold text-[var(--app-fg)]">{titleText}</div>
                  <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed m-0">{messageText}</p>
                </div>
                <div className="flex items-center justify-between gap-2 pt-2 border-t border-[var(--app-border)]/70">
                  <span className="text-xs text-[var(--app-fg-faint)] truncate">{actionText}</span>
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
