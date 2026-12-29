import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppCheckbox,
  AppReleaseUpdateDialog,
  Button,
  useVersionArrivalPoll,
  type AppStageProgressProps,
  type ReleaseUpdateCheckStatus,
  type StageProgressStatus,
} from '@gewuyou/gkit-ui'
import { AlertTriangle, RefreshCw } from 'lucide-react'
import { api, type UpdateOperationState } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { formatRelativeTime } from '@/lib/utils'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

const STAGES: { key: UpdateOperationState; labelKey: 'backing_up' | 'pulling' | 'recreating' | 'verifying' }[] = [
  { key: 'backing_up', labelKey: 'backing_up' },
  { key: 'pulling', labelKey: 'pulling' },
  { key: 'recreating', labelKey: 'recreating' },
  { key: 'verifying', labelKey: 'verifying' },
]

function normalizeVer(v?: string): string {
  return (v ?? '').trim().replace(/^v/, '')
}

function isRunningState(state?: UpdateOperationState): boolean {
  return state === 'backing_up' || state === 'pulling' || state === 'recreating' || state === 'verifying'
}

export function UpdateDialog() {
  const { locale, updateModalOpen, setUpdateModalOpen, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canUpdateSystem = can('system.update')

  const [forceWhenBusy, setForceWhenBusy] = useState(false)
  const [cleanupOldArtifacts, setCleanupOldArtifacts] = useState(true)
  const [watchingTarget, setWatchingTarget] = useState<string | null>(null)
  const [upgradedReady, setUpgradedReady] = useState(false)
  const cleanupInitializedForOpenRef = useRef(false)

  const { data: info, isLoading } = useQuery({
    queryKey: ['system-update'],
    queryFn: api.getSystemUpdate,
    enabled: updateModalOpen,
    refetchInterval: updateModalOpen && !watchingTarget ? 30000 : false,
  })

  useEffect(() => {
    if (!updateModalOpen) {
      cleanupInitializedForOpenRef.current = false
      return
    }
    if (!cleanupInitializedForOpenRef.current && typeof info?.cleanup_old_artifacts === 'boolean') {
      setCleanupOldArtifacts(info.cleanup_old_artifacts)
      cleanupInitializedForOpenRef.current = true
    }
  }, [updateModalOpen, info?.cleanup_old_artifacts])

  const checkMut = useMutation({
    mutationFn: api.checkSystemUpdate,
    onSuccess: (next) => {
      qc.setQueryData(['system-update'], next)
      showToast('info', next.update_available ? `${t.update.updateAvailable}: ${next.latest_tag}` : t.update.upToDate)
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const applyMut = useMutation({
    mutationFn: () =>
      api.applySystemUpdate({
        target_version: info?.latest_version,
        force_when_busy: forceWhenBusy,
        cleanup_old_artifacts: cleanupOldArtifacts,
      }),
    onSuccess: (op) => {
      setWatchingTarget(op.target_version)
      setUpgradedReady(false)
      void qc.invalidateQueries({ queryKey: ['system-update'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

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
        // Container may be restarting; useVersionArrivalPoll tracks reconnection.
      }
    }
    const timer = window.setInterval(() => void poll(), 1500)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [updateModalOpen, operationRunning, qc])

  const fetchVersion = useCallback(async () => {
    const health = await api.getHealth()
    return { ok: health.status === 'ok', version: health.version }
  }, [])

  const arrival = useVersionArrivalPoll({
    active: updateModalOpen && operationRunning,
    targetVersion: watchingTarget ?? activeOp?.target_version ?? info?.latest_version,
    fetchVersion,
    intervalMs: 1500,
    onArrived: () => {
      setUpgradedReady(true)
      setWatchingTarget(null)
      void qc.invalidateQueries({ queryKey: ['system-update'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
    },
  })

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
      : arrival.reconnecting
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

    return {
      title,
      badge,
      status,
      steps: STAGES.map((st) => ({ key: st.key, label: t.update.stages[st.labelKey] })),
      activeStepKey: activeOp?.state,
      failedStepKey,
      description,
      footer,
    }
  }, [activeOp, arrival.reconnecting, isSucceeded, showProgress, t.update, upgradedReady])

  const status: ReleaseUpdateCheckStatus = info?.check_error
    ? 'check-failed'
    : info?.update_available
      ? 'available'
      : info
        ? 'up-to-date'
        : 'unknown'

  const showApply = Boolean(canUpdateSystem && info?.can_apply && !operationRunning && !upgradedReady)

  const extraContent = showApply ? (
    <div className="space-y-3">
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
    </div>
  ) : undefined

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
      checking={isLoading || checkMut.isPending}
      manifestVerified={info?.latest_tag ? Boolean(info.manifest_verified) : undefined}
      lastCheckedLabel={
        info?.last_checked_at ? `${t.update.checkedAt} ${formatRelativeTime(info.last_checked_at, locale)}` : undefined
      }
      checkError={info?.check_error}
      releaseNotes={info?.release_notes}
      releaseUrl={info?.release_url}
      manualCommand={info?.update_available && !info.can_apply ? manualCommand : undefined}
      canApply={showApply}
      applying={applyMut.isPending}
      applyDisabled={Boolean(info && info.active_heads > 0 && !forceWhenBusy)}
      applyLabel={info?.latest_tag ? `${t.update.applyButton} ${info.latest_tag}` : t.update.applyButton}
      progress={progressProps}
      onCheckNow={canUpdateSystem ? () => checkMut.mutate() : undefined}
      onApplyNow={showApply ? () => applyMut.mutate() : undefined}
      extraContent={extraContent}
    />
  )
}
