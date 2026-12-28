import { useMemo } from 'react'
import { AppStageProgress, type StageProgressStatus } from '@gewuyou/gkit-ui'
import { RefreshCw } from 'lucide-react'
import type { UpdateOperationState, UpdateOperationStatus } from '@/api/client'
import { Button } from '@/components/ui/button'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

const STAGES: { key: UpdateOperationState; labelKey: 'backing_up' | 'pulling' | 'recreating' | 'verifying' }[] = [
  { key: 'backing_up', labelKey: 'backing_up' },
  { key: 'pulling', labelKey: 'pulling' },
  { key: 'recreating', labelKey: 'recreating' },
  { key: 'verifying', labelKey: 'verifying' },
]

interface UpdateProgressPanelProps {
  activeOp?: UpdateOperationStatus
  isSucceeded: boolean
  reconnecting: boolean
  upgradedReady: boolean
}

export function UpdateProgressPanel({ activeOp, isSucceeded, reconnecting, upgradedReady }: UpdateProgressPanelProps) {
  const { locale } = useUIStore()
  const t = getMessages(locale)
  const cleanupSummary = activeOp?.cleanup_summary

  const cleanupSummaryText = useMemo(() => {
    if (!cleanupSummary) return null
    if (cleanupSummary.skipped) return t.update.cleanupRetained
    if (cleanupSummary.removed_containers > 0 || cleanupSummary.removed_images > 0) {
      return t.update.cleanupResult
        .replace('{containers}', String(cleanupSummary.removed_containers))
        .replace('{images}', String(cleanupSummary.removed_images))
    }
    return t.update.cleanupResultNone
  }, [cleanupSummary, t.update.cleanupResult, t.update.cleanupResultNone, t.update.cleanupRetained])

  const status: StageProgressStatus = isSucceeded
    ? 'succeeded'
    : activeOp?.state === 'rolled_back'
      ? 'warning'
      : activeOp?.state === 'failed'
        ? 'failed'
        : 'running'

  const title = isSucceeded
    ? t.update.progressTitleSucceeded
    : status === 'warning'
      ? t.update.progressTitleRolledBack
      : status === 'failed'
        ? t.update.progressTitleFailed
        : t.update.progressTitle

  const badge = isSucceeded
    ? '100%'
    : status === 'warning'
      ? t.update.statusRolledBackBadge
      : status === 'failed'
        ? t.update.statusFailedBadge
        : `${activeOp?.progress ?? 0}%`

  const failedStepKey =
    status === 'warning' || status === 'failed'
      ? activeOp?.failed_stage || (status === 'warning' ? 'verifying' : undefined)
      : undefined

  const description = isSucceeded
    ? t.update.succeeded
    : reconnecting
      ? t.update.reconnecting
      : activeOp?.state === 'rolled_back'
        ? `${t.update.rolledBack} ${activeOp.error ?? ''}`
        : activeOp?.error || activeOp?.message

  const footer =
    (isSucceeded && cleanupSummaryText) || upgradedReady ? (
      <div className="space-y-2.5">
        {isSucceeded && cleanupSummaryText && (
          <p data-testid="update-cleanup-summary" className="text-xs text-[var(--app-fg-muted)]">
            {cleanupSummaryText}
          </p>
        )}
        {upgradedReady && (
          <Button size="sm" onClick={() => window.location.reload()}>
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{t.update.reloadNow}</span>
          </Button>
        )}
      </div>
    ) : undefined

  return (
    <AppStageProgress
      title={title}
      badge={badge}
      status={status}
      steps={STAGES.map((st) => ({ key: st.key, label: t.update.stages[st.labelKey] }))}
      activeStepKey={activeOp?.state}
      failedStepKey={failedStepKey}
      description={description}
      footer={footer}
    />
  )
}
