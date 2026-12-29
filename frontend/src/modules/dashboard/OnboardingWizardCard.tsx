import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Badge, Button, DomainCard } from '@gewuyou/gkit-ui'
import { ArrowRight, CheckCircle2, Circle, Rocket, X } from 'lucide-react'
import type { AnalyticsResponse, OverviewResponse } from '@/api/client'
import { cn } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

const DISMISS_KEY = 'mq_onboarding_wizard_dismissed_v1'

export function OnboardingWizardCard({
  overview,
  analytics,
}: {
  overview?: OverviewResponse
  analytics?: AnalyticsResponse
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const [dismissed, setDismissed] = useState(() => {
    try {
      return typeof window !== 'undefined' && window.localStorage.getItem(DISMISS_KEY) === 'true'
    } catch {
      return false
    }
  })

  const managedCount = overview?.managed_repos ?? analytics?.runtime.managed_repos ?? 0
  const hasActivity = (overview?.active_heads ?? 0) > 0 || (overview?.merged_24h ?? 0) > 0
  if (dismissed || !overview) {
    return null
  }

  const steps = [
    {
      id: 'forge',
      title: t.p1.dashboard.onboardingStep1,
      desc: t.p1.dashboard.onboardingStep1Desc,
      done: Boolean(overview.forge_url && overview.bot_login),
      to: '/settings?section=diagnostics',
    },
    {
      id: 'link-repo',
      title: t.p1.dashboard.onboardingStep2,
      desc: t.p1.dashboard.onboardingStep2Desc,
      done: managedCount > 0,
      to: '/repos',
    },
    {
      id: 'protection',
      title: t.p1.dashboard.onboardingStep3,
      desc: t.p1.dashboard.onboardingStep3Desc,
      done: managedCount > 0 && (analytics?.runtime.unprotected_repos ?? 0) === 0,
      to: '/repos',
    },
    {
      id: 'policy',
      title: t.p1.dashboard.onboardingStep4,
      desc: t.p1.dashboard.onboardingStep4Desc,
      done: Boolean(overview.global_enabled && (overview.pools?.length ?? 0) > 0),
      to: '/policies',
    },
    {
      id: 'webhooks',
      title: t.p1.dashboard.onboardingStep5,
      desc: t.p1.dashboard.onboardingStep5Desc,
      done: (overview.webhook_received_24h ?? analytics?.webhook.received_24h ?? 0) > 0,
      to: '/settings?section=diagnostics',
    },
  ]

  const completed = steps.filter((s) => s.done).length
  if (completed === steps.length && hasActivity) {
    return null
  }

  function handleDismiss() {
    setDismissed(true)
    try {
      window.localStorage.setItem(DISMISS_KEY, 'true')
    } catch {
      // Ignore storage errors.
    }
  }

  return (
    <DomainCard
      title={t.p1.dashboard.onboardingTitle}
      description={t.p1.dashboard.onboardingDesc}
      icon={Rocket}
      actions={
        <div className="flex items-center gap-2">
          <Badge variant="primary" className="tabular-nums">
            {t.p1.dashboard.onboardingProgress
              .replace('{done}', String(completed))
              .replace('{total}', String(steps.length))}
          </Badge>
          <Button
            type="button"
            size="iconSm"
            variant="ghost"
            aria-label={t.p1.dashboard.onboardingDismiss}
            onClick={handleDismiss}
          >
            <X className="h-4 w-4" />
          </Button>
        </div>
      }
    >
      <ol
        className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-5 gap-2.5 m-0 p-0 list-none"
        data-testid="onboarding-wizard"
      >
        {steps.map((step, idx) => (
          <li
            key={step.id}
            className={cn(
              'rounded-xl border p-3 flex flex-col justify-between gap-2.5',
              step.done
                ? 'border-[var(--app-success-border)] bg-[var(--app-success-soft)]/30'
                : 'border-[var(--app-border)] bg-[var(--app-surface-muted)]/30',
            )}
          >
            <div className="space-y-1">
              <div className="flex items-center justify-between gap-1">
                <span className="font-mono text-xs font-semibold text-[var(--app-fg-faint)]">0{idx + 1}</span>
                {step.done ? (
                  <CheckCircle2 className="h-4 w-4 text-[var(--app-success)]" aria-hidden="true" />
                ) : (
                  <Circle className="h-4 w-4 text-[var(--app-fg-faint)]" aria-hidden="true" />
                )}
              </div>
              <div className="text-xs font-semibold text-[var(--app-fg)]">{step.title}</div>
              <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed m-0">{step.desc}</p>
            </div>
            <Button
              size="sm"
              variant={step.done ? 'ghost' : 'outline'}
              asChild
              data-action-layout="block"
              className="w-full justify-between"
            >
              <Link to={step.to}>
                <span>{t.p1.dashboard.recommendationGo}</span>
                <ArrowRight className="h-3 w-3" />
              </Link>
            </Button>
          </li>
        ))}
      </ol>
    </DomainCard>
  )
}
