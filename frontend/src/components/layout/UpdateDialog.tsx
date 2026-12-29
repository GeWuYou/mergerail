import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppCodeBlock, AppStatCard } from '@gewuyou/gkit-ui'
import { AlertTriangle, ArrowUpCircle, Loader2, RefreshCw, ShieldAlert, ShieldCheck, Sparkles } from 'lucide-react'
import { api, type UpdateOperationState } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { AppCheckbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/controls'
import { formatRelativeTime, shortSha } from '@/lib/utils'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { UpdateProgressPanel } from './UpdateProgressPanel'
import { UpdateReleaseNotes } from './UpdateReleaseNotes'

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
  const [reconnecting, setReconnecting] = useState(false)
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
      setReconnecting(false)
      void qc.invalidateQueries({ queryKey: ['system-update'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const activeOp = info?.operation
  const operationRunning = Boolean(watchingTarget) || isRunningState(activeOp?.state)

  // Poll status & probe /api/v1/health via serialized timeouts while container restarts gracefully.
  useEffect(() => {
    if (!updateModalOpen || !operationRunning) return
    let cancelled = false
    let timerId: number | null = null
    let healthMatched = false
    let postHealthTicks = 0
    const MAX_POST_HEALTH_TICKS = 5
    const targetNorm = normalizeVer(watchingTarget ?? activeOp?.target_version ?? info?.latest_version)

    const scheduleNext = () => {
      if (cancelled) return
      timerId = window.setTimeout(() => void runTick(), 1500)
    }

    const runTick = async () => {
      let done = false
      try {
        try {
          const st = await api.getSystemUpdateStatus()
          if (cancelled) return
          setReconnecting(false)
          qc.setQueryData(['system-update'], (prev: typeof info) => (prev ? { ...prev, operation: st } : prev))
          if (st.state === 'succeeded') {
            setUpgradedReady(true)
            setWatchingTarget(null)
            void qc.invalidateQueries({ queryKey: ['overview'] })
            done = true
            return
          }
          if (st.state === 'rolled_back' || st.state === 'failed') {
            setWatchingTarget(null)
            done = true
            return
          }
        } catch {
          if (!cancelled && !healthMatched) setReconnecting(true)
        }

        if (healthMatched) {
          postHealthTicks += 1
          if (postHealthTicks >= MAX_POST_HEALTH_TICKS) {
            setWatchingTarget(null)
            void qc.invalidateQueries({ queryKey: ['system-update'] })
            void qc.invalidateQueries({ queryKey: ['overview'] })
            done = true
            return
          }
        } else if (targetNorm) {
          // Also probe lightweight /api/v1/health directly to detect instant arrival of the new version.
          try {
            const health = await api.getHealth()
            if (cancelled) return
            if (health.status === 'ok' && normalizeVer(health.version) === targetNorm) {
              healthMatched = true
              postHealthTicks = 0
              setReconnecting(false)
              setUpgradedReady(true)
              void qc.invalidateQueries({ queryKey: ['overview'] })
            }
          } catch {
            if (!cancelled) setReconnecting(true)
          }
        }
      } finally {
        if (!cancelled && !done) {
          scheduleNext()
        }
      }
    }

    scheduleNext()
    return () => {
      cancelled = true
      if (timerId !== null) window.clearTimeout(timerId)
    }
  }, [updateModalOpen, operationRunning, watchingTarget, activeOp?.target_version, info?.latest_version, qc])

  const manualCommand = useMemo(() => {
    const tag = info?.latest_tag || 'latest'
    return `docker compose pull && docker compose up -d  # target ${tag}`
  }, [info?.latest_tag])

  const isStaleSucceeded =
    activeOp?.state === 'succeeded' &&
    Boolean(info?.update_available) &&
    normalizeVer(activeOp.target_version) !== normalizeVer(info?.latest_version)
  const isSucceeded = upgradedReady || (activeOp?.state === 'succeeded' && !isStaleSucceeded)
  const hasUpdateTag = Boolean(info?.update_available && info.latest_tag)

  return (
    <Dialog open={updateModalOpen} onOpenChange={setUpdateModalOpen}>
      <DialogContent scrollable={false} size="xl">
        <DialogHeader sticky>
          <div className="flex items-center gap-2.5">
            <span className="inline-flex h-9 w-9 items-center justify-center rounded-xl bg-[var(--app-primary-soft)] text-[var(--app-primary-text)] border border-[var(--app-primary-border)]">
              <Sparkles className="h-4 w-4" />
            </span>
            <div>
              <DialogTitle>{t.update.title}</DialogTitle>
              <DialogDescription className="text-xs mt-0.5">{t.update.subtitle}</DialogDescription>
            </div>
          </div>
        </DialogHeader>

        <DialogBody>
          <div className="space-y-4">
            {/* Version summary grid */}
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <AppStatCard label={t.update.currentVersion} value={info?.current_version || '—'} mono />
              <AppStatCard
                label={t.update.latestVersion}
                value={info?.latest_tag || '—'}
                mono
                valueEmphasis={hasUpdateTag ? 'gold-shimmer' : 'default'}
                valueTooltip={
                  hasUpdateTag && info?.latest_tag
                    ? t.update.availableTooltip.replace('{version}', info.latest_tag)
                    : undefined
                }
              />
              <AppStatCard
                label={t.update.commit}
                value={info?.git_commit && info.git_commit !== 'unknown' ? shortSha(info.git_commit) : '—'}
                mono
              />
              <AppStatCard
                label={t.update.channel}
                value={
                  info?.channel === 'beta'
                    ? t.update.channelBeta
                    : info?.channel && info.channel !== 'stable'
                      ? info.channel
                      : t.update.channelStable
                }
              />
            </div>

            {/* Status strip */}
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface)] px-4 py-3">
              <div className="flex flex-wrap items-center gap-2">
                {isLoading ? (
                  <Badge variant="neutral">{t.update.checking}</Badge>
                ) : info?.update_available ? (
                  <Badge variant="primary" dot pulse>
                    {t.update.updateAvailable}: {info.latest_tag}
                  </Badge>
                ) : (
                  <Badge variant="success" dot>
                    {t.update.upToDate}
                  </Badge>
                )}
                {info?.latest_tag && (
                  <Badge variant={info.manifest_verified ? 'success' : 'warning'}>
                    {info.manifest_verified ? (
                      <>
                        <ShieldCheck className="h-3.5 w-3.5" />
                        {t.update.verifiedManifest}
                      </>
                    ) : (
                      <>
                        <ShieldAlert className="h-3.5 w-3.5" />
                        {t.update.unverifiedManifest}
                      </>
                    )}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-2">
                {info?.last_checked_at && (
                  <span className="text-xs text-[var(--app-fg-faint)]">
                    {t.update.checkedAt} {formatRelativeTime(info.last_checked_at, locale)}
                  </span>
                )}
                {canUpdateSystem && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => checkMut.mutate()}
                    disabled={checkMut.isPending || operationRunning}
                  >
                    <RefreshCw className={`h-3.5 w-3.5 ${checkMut.isPending ? 'animate-spin' : ''}`} />
                    <span>{t.update.checkNow}</span>
                  </Button>
                )}
              </div>
            </div>

            {info?.check_error && (
              <div className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] px-4 py-3 text-xs text-[var(--app-warning)]">
                {info.check_error}
              </div>
            )}

            {/* Live progress when self-update is active */}
            {(operationRunning || isSucceeded || activeOp?.state === 'rolled_back' || activeOp?.state === 'failed') && (
              <UpdateProgressPanel
                activeOp={activeOp}
                isSucceeded={isSucceeded}
                reconnecting={reconnecting}
                upgradedReady={upgradedReady}
              />
            )}

            {/* Release notes */}
            <UpdateReleaseNotes
              releaseNotes={info?.release_notes}
              releaseUrl={info?.release_url}
              title={t.update.releaseNotes}
              viewOnGitHubLabel={t.update.viewOnGitHub}
            />

            {/* Busy queue warning before one-click update */}
            {canUpdateSystem && info?.can_apply && info.active_heads > 0 && !operationRunning && (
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

            {/* Post-update artifact cleanup override */}
            {canUpdateSystem && info?.can_apply && !operationRunning && !upgradedReady && (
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
            )}

            {/* Manual command fallback when executor sidecar is not enabled */}
            {info?.update_available && !info.can_apply && !operationRunning && (
              <div className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/50 p-3.5 space-y-2">
                <div className="text-xs font-semibold text-[var(--app-fg)]">{t.update.manualTitle}</div>
                <p className="text-xs text-[var(--app-fg-muted)]">{t.update.manualDesc}</p>
                <AppCodeBlock
                  code={manualCommand}
                  scrollable
                  copyLabel={t.status.copy}
                  onCopied={() => showToast('success', t.status.copied)}
                />
              </div>
            )}
          </div>
        </DialogBody>

        <DialogFooter sticky>
          <Button variant="outline" onClick={() => setUpdateModalOpen(false)}>
            {t.status.close}
          </Button>
          {canUpdateSystem && info?.can_apply && !operationRunning && !upgradedReady && (
            <Button
              onClick={() => applyMut.mutate()}
              disabled={applyMut.isPending || (info.active_heads > 0 && !forceWhenBusy)}
            >
              {applyMut.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <ArrowUpCircle className="h-4 w-4" />
              )}
              <span>
                {t.update.applyButton} {info.latest_tag}
              </span>
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
