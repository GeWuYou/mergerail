import { Check } from 'lucide-react'
import type { ActiveBatchView, QueueState } from '@/api/client'
import { cn } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export type StepperState = QueueState | ActiveBatchView['state']

export function StateStepper({ state, variant = 'serial' }: { state: StepperState; variant?: 'serial' | 'batch' }) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const isBatch = variant === 'batch' || state === 'BUILDING'
  const steps: { key: StepperState; label: string }[] = isBatch
    ? [
        { key: 'BUILDING', label: t.dashboard.stepperBuild },
        { key: 'WAITING_CI', label: t.dashboard.stepperCI },
        { key: 'MERGING', label: t.dashboard.stepperMerge },
      ]
    : [
        { key: 'CHECKING_HEAD', label: t.dashboard.stepperCheck },
        { key: 'UPDATING', label: t.dashboard.stepperUpdate },
        { key: 'WAITING_CI', label: t.dashboard.stepperCI },
        { key: 'MERGING', label: t.dashboard.stepperMerge },
      ]
  const normalizedState: StepperState = !isBatch && state === 'AUTO_RESOLVE' ? 'UPDATING' : state
  const activeIdx = steps.findIndex((s) => s.key === normalizedState)
  const activeLabel = steps[activeIdx]?.label ?? state
  return (
    <div
      className="flex flex-wrap items-center gap-1 sm:gap-1.5"
      aria-label={t.dashboard.stepperAria.replace('{state}', activeLabel)}
    >
      {steps.map((step, idx) => {
        const done = activeIdx > idx
        const current = activeIdx === idx
        return (
          <div key={step.key} className="flex items-center gap-1 sm:gap-1.5">
            <div
              className={cn(
                'inline-flex items-center gap-1 sm:gap-1.5 px-2 py-0.5 sm:px-2.5 sm:py-1 rounded-full text-[11px] sm:text-xs font-medium border transition-colors whitespace-nowrap',
                current &&
                  'border-[var(--app-primary-border)] bg-[var(--app-primary-soft)] text-[var(--app-primary-text)]',
                done && 'border-[var(--app-success-border)] bg-[var(--app-success-soft)] text-[var(--app-success)]',
                !current &&
                  !done &&
                  'border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 text-[var(--app-fg-faint)]',
              )}
            >
              {done ? (
                <Check className="h-3 w-3 shrink-0" />
              ) : current ? (
                <span className="h-1.5 w-1.5 rounded-full bg-current app-status-pulse shrink-0" />
              ) : (
                <span className="h-1.5 w-1.5 rounded-full bg-current opacity-40 shrink-0" />
              )}
              <span>{step.label}</span>
            </div>
            {idx < steps.length - 1 && (
              <span className="hidden sm:inline-block h-px w-3 bg-[var(--app-border-strong)]" aria-hidden="true" />
            )}
          </div>
        )
      })}
    </div>
  )
}
