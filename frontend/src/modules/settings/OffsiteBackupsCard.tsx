import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AppErrorFeedback, Badge, Button, ConfirmDialog, DomainCard, EmptyState, Skeleton } from '@gewuyou/gkit-ui'
import { AlertTriangle, CloudUpload, RefreshCw, RotateCcw, ShieldCheck } from 'lucide-react'
import type { OffsiteBackupObject } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { cn, formatBytes, formatDateTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function OffsiteBackupsCard({ locale }: { locale: Locale }) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const to = t.p2.offsite
  const qc = useQueryClient()
  const [restoreTarget, setRestoreTarget] = useState<OffsiteBackupObject | null>(null)
  const [verifyingKey, setVerifyingKey] = useState<string | null>(null)

  const { data, isLoading, isError, isFetching, refetch } = useQuery({
    queryKey: ['offsite-backups'],
    queryFn: p2Api.listOffsiteBackups,
    refetchOnWindowFocus: false,
  })

  const pushMut = useMutation({
    mutationFn: p2Api.pushOffsiteBackup,
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['offsite-backups'] })
      showToast('success', to.pushedToast.replace('{key}', res.key))
    },
    onError: (err: Error) => showToast('error', resolveApiErrorMessage(err, t.apiErrors)),
  })

  const verifyMut = useMutation({
    mutationFn: (key: string) => {
      setVerifyingKey(key)
      return p2Api.restoreOffsiteBackup({ key, verify_only: true })
    },
    onSuccess: (res) => {
      showToast('success', to.verifiedToast.replace('{key}', res.key))
    },
    onError: (err: Error) => showToast('error', resolveApiErrorMessage(err, t.apiErrors)),
    onSettled: () => setVerifyingKey(null),
  })

  const restoreMut = useMutation({
    mutationFn: (key: string) => p2Api.restoreOffsiteBackup({ key, verify_only: false }),
    onSuccess: (res) => {
      setRestoreTarget(null)
      showToast('success', to.restoredToast.replace('{key}', res.key))
    },
    onError: (err: Error) => showToast('error', resolveApiErrorMessage(err, t.apiErrors)),
  })

  const status = data?.status
  const objects = data?.objects ?? []

  return (
    <>
      <DomainCard
        title={to.title}
        description={to.desc}
        icon={CloudUpload}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" size="sm" variant="outline" disabled={isFetching} onClick={() => void refetch()}>
              <RefreshCw className={cn('h-3.5 w-3.5', isFetching && 'animate-spin')} />
              <span>{to.refreshBtn}</span>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!status?.enabled || pushMut.isPending}
              data-testid="push-offsite-backup-btn"
              onClick={() => pushMut.mutate()}
            >
              <CloudUpload className="h-3.5 w-3.5" />
              <span>{pushMut.isPending ? to.pushing : to.pushBtn}</span>
            </Button>
          </div>
        }
      >
        {isError && !data ? (
          <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={() => void refetch()} />
        ) : isLoading && !data ? (
          <Skeleton className="h-14 w-full rounded-xl" />
        ) : !status?.enabled ? (
          <p className="text-xs text-[var(--app-fg-muted)] m-0">{to.notConfigured}</p>
        ) : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2 text-xs">
              {status.provider && (
                <Badge variant="info">{`${to.providerLabel}: ${status.provider.toUpperCase()}`}</Badge>
              )}
              {status.bucket && (
                <Badge variant="neutral" className="font-mono">
                  {`${to.bucketLabel}: ${status.bucket}`}
                </Badge>
              )}
              {status.prefix && (
                <Badge variant="neutral" className="font-mono">
                  {`${to.prefixLabel}: ${status.prefix}`}
                </Badge>
              )}
              {status.encrypted && <Badge variant="success">{to.encryptedBadge}</Badge>}
              {status.schedule && (
                <Badge variant="neutral" className="font-mono">
                  {`${to.scheduleLabel}: ${status.schedule}`}
                </Badge>
              )}
              <Badge variant="neutral">{to.retentionCount.replace('{count}', String(status.retention_count))}</Badge>
            </div>

            {status.last_error && (
              <div
                role="alert"
                data-testid="offsite-backup-last-error"
                className="rounded-xl border border-[var(--app-danger-border)] bg-[var(--app-danger-soft)]/50 px-3 py-2 flex items-start gap-2 text-xs text-[var(--app-danger)]"
              >
                <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" aria-hidden="true" />
                <div className="min-w-0">
                  <span className="font-semibold">{to.lastErrorLabel}: </span>
                  <span className="break-all">{status.last_error}</span>
                </div>
              </div>
            )}

            <p className="text-xs text-[var(--app-fg-muted)] m-0">{to.postRestoreHint}</p>

            {objects.length === 0 ? (
              <EmptyState icon={CloudUpload} title={to.empty} />
            ) : (
              <ul data-testid="offsite-backups-list" className="space-y-2">
                {objects.map((obj) => (
                  <li
                    key={obj.key}
                    className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/30 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="font-mono font-medium text-[var(--app-fg)] break-all">{obj.key}</div>
                      <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--app-fg-muted)]">
                        <span className="tabular-nums">{formatBytes(obj.size_bytes, locale)}</span>
                        <span>{formatDateTime(obj.last_modified, locale)}</span>
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={verifyingKey === obj.key}
                        onClick={() => verifyMut.mutate(obj.key)}
                      >
                        <ShieldCheck className="h-3.5 w-3.5" />
                        <span>{to.verifyBtn}</span>
                      </Button>
                      <Button type="button" size="sm" variant="danger" onClick={() => setRestoreTarget(obj)}>
                        <RotateCcw className="h-3.5 w-3.5" />
                        <span>{to.restoreBtn}</span>
                      </Button>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </DomainCard>

      <ConfirmDialog
        open={restoreTarget !== null}
        onOpenChange={(next) => {
          if (!next) setRestoreTarget(null)
        }}
        title={to.restoreConfirmTitle}
        description={`${to.restoreConfirmDesc.replace('{key}', restoreTarget?.key ?? '')} ${to.postRestoreHint}`}
        confirmLabel={to.restoreBtn}
        cancelLabel={t.status.cancel}
        danger
        loading={restoreMut.isPending}
        onConfirm={() => {
          if (restoreTarget) restoreMut.mutate(restoreTarget.key)
        }}
      />
    </>
  )
}
