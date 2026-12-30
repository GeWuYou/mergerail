import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AppCodeBlock, Badge, Button, ConfirmDialog } from '@gewuyou/gkit-ui'
import { AlertTriangle, RefreshCw } from 'lucide-react'
import { api, type UpdateInfoResponse, type UpdateStrategy } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

const SIDECAR_UPDATE_COMMAND =
  'docker compose --profile self-update pull mergerail-updater && docker compose --profile self-update up -d mergerail-updater'

function formatUpdateStrategyLabel(strategy: UpdateStrategy | undefined, t: ReturnType<typeof getMessages>): string {
  return strategy === 'recreate' ? t.update.strategyRecreate : t.update.strategyBlueGreen
}

export function UpdateStrategyBadge({ strategy }: { strategy?: UpdateStrategy }) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const effective: UpdateStrategy = strategy ?? 'blue_green'
  return (
    <Badge variant={effective === 'blue_green' ? 'info' : 'neutral'} data-testid="update-strategy-badge">
      {formatUpdateStrategyLabel(effective, t)}
    </Badge>
  )
}

interface UpdaterSidecarSelfUpdateBannerProps {
  updateInfo?: UpdateInfoResponse
  canUpdateSystem: boolean
  cleanupOldArtifacts?: boolean
  showSyncedCard?: boolean
}

export function UpdaterSidecarSelfUpdateBanner({
  updateInfo,
  canUpdateSystem,
  cleanupOldArtifacts,
  showSyncedCard = false,
}: UpdaterSidecarSelfUpdateBannerProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()
  const [confirmOpen, setConfirmOpen] = useState(false)

  const selfUpdateMut = useMutation({
    mutationFn: () =>
      api.applyUpdaterSelfUpdate({
        target_version: updateInfo?.latest_version || undefined,
        ...(typeof cleanupOldArtifacts === 'boolean' ? { cleanup_old_artifacts: cleanupOldArtifacts } : {}),
      }),
    onSuccess: (op) => {
      setConfirmOpen(false)
      showToast('success', t.update.sidecarSelfUpdateStarted.replace('{version}', op.target_version))
      void qc.invalidateQueries({ queryKey: ['system-update'] })
    },
    onError: (err: Error) => {
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  if (!updateInfo) return null

  const selfUpdateSupported = updateInfo.executor_self_update_supported !== false
  const canOneClickSelfUpdate = Boolean(
    canUpdateSystem &&
    updateInfo.executor_update_recommended &&
    updateInfo.updater_manifest_verified &&
    selfUpdateSupported,
  )

  if (updateInfo.executor_update_recommended) {
    const execVer = updateInfo.executor_version || 'unknown'
    const serverVer = updateInfo.current_version
    const targetVer = updateInfo.latest_version || updateInfo.current_version
    return (
      <>
        <div
          role="alert"
          data-testid="updater-sidecar-drift-warning"
          className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] p-4 space-y-2.5 min-w-0"
        >
          <div className="flex flex-wrap items-start justify-between gap-2.5 min-w-0">
            <div className="flex items-start gap-2.5 min-w-0 flex-1">
              <AlertTriangle className="h-4 w-4 text-[var(--app-warning)] shrink-0 mt-0.5" aria-hidden="true" />
              <div className="min-w-0 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold text-[var(--app-warning)]">
                    {t.settings.updates.sidecarDriftTitle}
                  </span>
                  <UpdateStrategyBadge strategy={updateInfo.operation?.strategy} />
                </div>
                <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed m-0">
                  {t.settings.updates.sidecarDriftDesc
                    .replace('{executorVersion}', execVer)
                    .replace('{serverVersion}', serverVer)}
                </p>
                {!selfUpdateSupported && (
                  <p
                    data-testid="updater-self-update-unsupported-hint"
                    className="text-xs text-[var(--app-warning)] leading-relaxed m-0 pt-0.5"
                  >
                    {t.update.sidecarSelfUpdateUnsupportedHint.replace('{executorVersion}', execVer)}
                  </p>
                )}
              </div>
            </div>
            {canOneClickSelfUpdate && (
              <Button
                type="button"
                size="sm"
                variant="default"
                disabled={selfUpdateMut.isPending}
                data-testid="updater-self-update-btn"
                onClick={() => setConfirmOpen(true)}
              >
                <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
                <span>
                  {selfUpdateMut.isPending ? t.update.sidecarSelfUpdateApplying : t.update.sidecarSelfUpdateBtn}
                </span>
              </Button>
            )}
          </div>
          <div className="space-y-1.5">
            <p className="text-xs text-[var(--app-fg-muted)] m-0">{t.update.sidecarManualFallbackHint}</p>
            <AppCodeBlock code={SIDECAR_UPDATE_COMMAND} scrollable />
          </div>
        </div>

        <ConfirmDialog
          open={confirmOpen}
          onOpenChange={setConfirmOpen}
          title={t.update.sidecarSelfUpdateConfirmTitle}
          description={t.update.sidecarSelfUpdateConfirmDesc
            .replace('{executorVersion}', execVer)
            .replace('{serverVersion}', targetVer)}
          confirmLabel={t.update.sidecarSelfUpdateBtn}
          cancelLabel={t.status.cancel}
          loading={selfUpdateMut.isPending}
          onConfirm={() => selfUpdateMut.mutate()}
        />
      </>
    )
  }

  if (showSyncedCard && updateInfo.executor_version) {
    return (
      <div
        data-testid="updater-sidecar-version"
        className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 px-4 py-3 min-w-0"
      >
        <span className="text-xs font-medium text-[var(--app-fg-muted)]">{t.settings.updates.sidecarVersion}</span>
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs font-mono font-semibold text-[var(--app-fg)]">{updateInfo.executor_version}</span>
          <Badge variant="success">{t.settings.updates.sidecarSynced}</Badge>
          <UpdateStrategyBadge strategy={updateInfo.operation?.strategy} />
        </div>
      </div>
    )
  }

  return null
}
