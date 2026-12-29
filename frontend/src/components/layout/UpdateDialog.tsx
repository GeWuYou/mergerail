import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppCheckbox,
  AppReleaseUpdateDialog,
  AppSelect,
  Label,
  useReleaseUpdateController,
  type AppStageProgressProps,
  type ReleaseUpdateCheckStatus,
  type StageProgressStatus,
} from '@gewuyou/gkit-ui'
import { AlertTriangle } from 'lucide-react'
import { api, type UpdateOperationState, type UpdateStrategy } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { UpdaterSidecarSelfUpdateBanner, UpdateStrategyBadge } from '@/components/layout/UpdaterSidecarSelfUpdateBanner'
import { formatRelativeTime } from '@/lib/utils'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

type UpdateStageKey = 'backing_up' | 'pulling' | 'staging_green' | 'recreating' | 'verifying'

const BLUE_GREEN_STAGES: { key: UpdateOperationState; labelKey: UpdateStageKey }[] = [
  { key: 'backing_up', labelKey: 'backing_up' },
  { key: 'pulling', labelKey: 'pulling' },
  { key: 'staging_green', labelKey: 'staging_green' },
  { key: 'recreating', labelKey: 'recreating' },
  { key: 'verifying', labelKey: 'verifying' },
]

const RECREATE_STAGES: { key: UpdateOperationState; labelKey: UpdateStageKey }[] = [
  { key: 'backing_up', labelKey: 'backing_up' },
  { key: 'pulling', labelKey: 'pulling' },
  { key: 'recreating', labelKey: 'recreating' },
  { key: 'verifying', labelKey: 'verifying' },
]

function normalizeVer(v?: string): string {
  return (v ?? '').trim().replace(/^v/, '')
}

function isRunningState(state?: UpdateOperationState): boolean {
  return (
    state === 'backing_up' ||
    state === 'pulling' ||
    state === 'staging_green' ||
    state === 'recreating' ||
    state === 'verifying'
  )
}

export function UpdateDialog() {
  const { locale, updateModalOpen, setUpdateModalOpen, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canUpdateSystem = can('system.update')

  const [forceWhenBusy, setForceWhenBusy] = useState(false)
  const [cleanupOldArtifacts, setCleanupOldArtifacts] = useState(true)
  const [strategy, setStrategy] = useState<UpdateStrategy>('blue_green')
  const [watchingTarget, setWatchingTarget] = useState<string | null>(null)
  const [upgradedReady, setUpgradedReady] = useState(false)
  const cleanupInitializedForOpenRef = useRef(false)

  const { data: info, isLoading } = useQuery({
    queryKey: ['system-update'],
    queryFn: api.getSystemUpdate,
    enabled: updateModalOpen,
    refetchInterval: updateModalOpen && !watchingTarget ? 30000 : false,
  })

  const controller = useReleaseUpdateController({
    check: async () => {
      try {
        const next = await api.checkSystemUpdate()
        qc.setQueryData(['system-update'], next)
        showToast('info', next.update_available ? `${t.update.updateAvailable}: ${next.latest_tag}` : t.update.upToDate)
        return {
          status: next.check_error ? 'check-failed' : next.update_available ? 'available' : 'up-to-date',
          currentVersion: next.current_version,
          latestVersion: next.latest_tag,
          commit: next.git_commit,
          manifestVerified: next.latest_tag ? Boolean(next.manifest_verified) : null,
          releaseNotes: next.release_notes ?? null,
          releaseUrl: next.release_url ?? null,
          canApply: Boolean(canUpdateSystem && next.can_apply),
        }
      } catch (e) {
        showToast('error', resolveApiErrorMessage(e, t.apiErrors))
        throw e
      }
    },
    apply: canUpdateSystem
      ? async (targetVersion) => {
          try {
            const op = await api.applySystemUpdate({
              target_version: info?.latest_version ?? targetVersion ?? undefined,
              force_when_busy: forceWhenBusy,
              cleanup_old_artifacts: cleanupOldArtifacts,
              strategy,
            })
            setWatchingTarget(op.target_version)
            setUpgradedReady(false)
            void qc.invalidateQueries({ queryKey: ['system-update'] })
            return { targetVersion: op.target_version, awaitArrival: true }
          } catch (e) {
            showToast('error', resolveApiErrorMessage(e, t.apiErrors))
            throw e
          }
        }
      : undefined,
    pollVersion: async () => {
      const health = await api.getHealth()
      return { ok: health.status === 'ok', version: health.version }
    },
    pollIntervalMs: 1500,
    onArrived: () => {
      setUpgradedReady(true)
      setWatchingTarget(null)
      void qc.invalidateQueries({ queryKey: ['system-update'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
    },
    formatError: (e) => resolveApiErrorMessage(e, t.apiErrors),
  })
  const { reset: resetController } = controller

  useEffect(() => {
    if (!updateModalOpen) {
      cleanupInitializedForOpenRef.current = false
      if (!watchingTarget && !upgradedReady) {
        resetController()
      }
      return
    }
    if (!cleanupInitializedForOpenRef.current && typeof info?.cleanup_old_artifacts === 'boolean') {
      setCleanupOldArtifacts(info.cleanup_old_artifacts)
      cleanupInitializedForOpenRef.current = true
    }
  }, [updateModalOpen, info?.cleanup_old_artifacts, resetController, upgradedReady, watchingTarget])

  const activeOp = info?.operation
  const operationRunning = Boolean(watchingTarget) || isRunningState(activeOp?.state)

  // Poll updater status while running.
  useEffect(() => {
    if (!updateModalOpen || !operationRunning) return
    let cancelled = false
    const poll = async () => {
      try {
        const st = await api.getSystemUpdateStatus()
        if (cancelled) return
        qc.setQueryData(['system-update'], (prev: typeof info) => (prev ? { ...prev, operation: st } : prev))
        if (st.state === 'succeeded') {
          setUpgradedReady(true)
          setWatchingTarget(null)
          void qc.invalidateQueries({ queryKey: ['overview'] })
        } else if (st.state === 'rolled_back' || st.state === 'failed') {
          setWatchingTarget(null)
        }
      } catch {
        // Container may be restarting; controller.arrival tracks reconnection.
      }
    }
    const timer = window.setInterval(() => void poll(), 1500)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [updateModalOpen, operationRunning, qc])

  const manualCommand = useMemo(() => {
    const tag = info?.latest_tag || 'latest'
    return `docker compose pull && docker compose up -d  # target ${tag}`
  }, [info?.latest_tag])

  const isStaleSucceeded =
    activeOp?.state === 'succeeded' &&
    Boolean(info?.update_available) &&
    normalizeVer(activeOp.target_version) !== normalizeVer(info?.latest_version)
  const isSucceeded = upgradedReady || (activeOp?.state === 'succeeded' && !isStaleSucceeded)
  const showProgress =
    operationRunning || isSucceeded || activeOp?.state === 'rolled_back' || activeOp?.state === 'failed'

  const progressProps = useMemo<AppStageProgressProps | null>(() => {
    if (!showProgress) return null
    const cleanupSummary = activeOp?.cleanup_summary
    let cleanupSummaryText: string | null = null
    if (cleanupSummary) {
      if (cleanupSummary.skipped) cleanupSummaryText = t.update.cleanupRetained
      else if (cleanupSummary.removed_containers > 0 || cleanupSummary.removed_images > 0) {
        cleanupSummaryText = t.update.cleanupResult
          .replace('{containers}', String(cleanupSummary.removed_containers))
          .replace('{images}', String(cleanupSummary.removed_images))
      } else {
        cleanupSummaryText = t.update.cleanupResultNone
      }
    }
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
      : controller.arrival.reconnecting
        ? t.update.reconnecting
        : activeOp?.state === 'rolled_back'
          ? `${t.update.rolledBack} ${activeOp.error ?? ''}`
          : activeOp?.error || activeOp?.message
    const footer =
      activeOp?.strategy || (isSucceeded && cleanupSummaryText) ? (
        <div className="flex flex-wrap items-center gap-2">
          {activeOp?.strategy && <UpdateStrategyBadge strategy={activeOp.strategy} />}
          {isSucceeded && cleanupSummaryText && (
            <p data-testid="update-cleanup-summary" className="text-xs text-[var(--app-fg-muted)] m-0">
              {cleanupSummaryText}
            </p>
          )}
        </div>
      ) : undefined

    const activeStages =
      activeOp?.strategy === 'blue_green' || activeOp?.state === 'staging_green' ? BLUE_GREEN_STAGES : RECREATE_STAGES

    return {
      title,
      badge,
      status,
      steps: activeStages.map((st) => ({ key: st.key, label: t.update.stages[st.labelKey] })),
      activeStepKey: activeOp?.state,
      failedStepKey,
      description,
      footer,
    }
  }, [activeOp, controller.arrival.reconnecting, isSucceeded, showProgress, t.update])

  const status: ReleaseUpdateCheckStatus = info?.check_error
    ? 'check-failed'
    : info?.update_available
      ? 'available'
      : info
        ? 'up-to-date'
        : 'unknown'

  const showApply = Boolean(canUpdateSystem && info?.can_apply && !operationRunning && !upgradedReady)
  const showSidecarBanner = Boolean(info?.executor_update_recommended)

  const extraContent =
    showApply || showSidecarBanner ? (
      <div className="space-y-3">
        {showSidecarBanner && (
          <UpdaterSidecarSelfUpdateBanner
            updateInfo={info}
            canUpdateSystem={canUpdateSystem}
            cleanupOldArtifacts={cleanupOldArtifacts}
          />
        )}

        {showApply && (
          <>
            {info && info.active_heads > 0 && (
              <div className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] p-3.5 space-y-2.5">
                <div className="flex items-start gap-2.5">
                  <AlertTriangle className="h-4 w-4 text-[var(--app-warning)] shrink-0 mt-0.5" />
                  <div className="text-xs space-y-1">
                    <div className="font-semibold text-[var(--app-warning)]">
                      {t.update.busyWarningTitle} ({info.active_heads})
                    </div>
                    <p className="text-[var(--app-fg-muted)]">{t.update.busyWarningDesc}</p>
                  </div>
                </div>
                <label className="flex items-center gap-2 text-xs font-medium text-[var(--app-fg)] cursor-pointer select-none">
                  <AppCheckbox
                    checked={forceWhenBusy}
                    onCheckedChange={setForceWhenBusy}
                    ariaLabel={t.update.forceCheckbox}
                  />
                  <span>{t.update.forceCheckbox}</span>
                </label>
              </div>
            )}

            <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 px-3.5 py-2.5 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Label htmlFor="update-strategy-select" className="text-xs">
                  {t.update.strategyLabel}
                </Label>
                <UpdateStrategyBadge strategy={strategy} />
              </div>
              <AppSelect
                id="update-strategy-select"
                layout="field"
                value={strategy}
                ariaLabel={t.update.strategyLabel}
                onValueChange={(v) => setStrategy(v as UpdateStrategy)}
                options={[
                  { value: 'blue_green', label: t.update.strategyBlueGreen },
                  { value: 'recreate', label: t.update.strategyRecreate },
                ]}
              />
            </div>

            <label className="flex items-center gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 px-3.5 py-2.5 text-xs font-medium text-[var(--app-fg)] cursor-pointer select-none">
              <AppCheckbox
                data-testid="update-cleanup-checkbox"
                checked={cleanupOldArtifacts}
                onCheckedChange={(checked) => {
                  cleanupInitializedForOpenRef.current = true
                  setCleanupOldArtifacts(checked)
                }}
                ariaLabel={t.update.cleanupCheckbox}
              />
              <span>{t.update.cleanupCheckbox}</span>
            </label>
          </>
        )}
      </div>
    ) : undefined

  const arrivalState = upgradedReady
    ? { ...controller.arrival, status: 'arrived' as const, arrived: true }
    : controller.arrival

  return (
    <AppReleaseUpdateDialog
      open={updateModalOpen}
      onOpenChange={setUpdateModalOpen}
      title={t.update.title}
      description={t.update.subtitle}
      currentVersion={info?.current_version}
      latestVersion={info?.latest_tag}
      commit={info?.git_commit}
      channel={info?.channel}
      status={status}
      checking={isLoading || controller.checking}
      manifestVerified={info?.latest_tag ? Boolean(info.manifest_verified) : undefined}
      lastCheckedLabel={
        info?.last_checked_at ? `${t.update.checkedAt} ${formatRelativeTime(info.last_checked_at, locale)}` : undefined
      }
      checkError={info?.check_error ?? controller.checkError}
      releaseNotes={info?.release_notes}
      releaseUrl={info?.release_url}
      manualCommand={info?.update_available && !info.can_apply ? manualCommand : undefined}
      canApply={showApply}
      applying={controller.applying}
      applyDisabled={Boolean(info && info.active_heads > 0 && !forceWhenBusy)}
      applyLabel={info?.latest_tag ? `${t.update.applyButton} ${info.latest_tag}` : t.update.applyButton}
      progress={progressProps}
      arrival={arrivalState}
      onReload={controller.reload}
      reloadLabel={t.update.reloadNow}
      onCheckNow={canUpdateSystem ? () => void controller.checkNow() : undefined}
      onApplyNow={showApply ? () => void controller.applyNow() : undefined}
      extraContent={extraContent}
    />
  )
}
