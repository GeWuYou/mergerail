import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppErrorFeedback,
  AppFormValidationFeedback,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DomainCard,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Input,
  Label,
  Skeleton,
  useCopyWithFeedback,
} from '@gewuyou/gkit-ui'
import { Check, Copy, Flame, ShieldAlert } from 'lucide-react'
import { api, type FlakyJobStat, type QuarantinedCheck } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { formatNumber, formatRelativeTime } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface FlakyJobsCardProps {
  timeWindow: '24h' | '7d' | '30d' | 'all'
  selectedRepo: string
  refetchInterval: number | false
}

function upsertQuarantinedCheck(
  current: readonly QuarantinedCheck[] | undefined,
  entry: QuarantinedCheck,
): QuarantinedCheck[] {
  const next = [...(current ?? [])]
  const idx = next.findIndex((item) => item.name.toLowerCase() === entry.name.toLowerCase())
  if (idx >= 0) next[idx] = entry
  else next.push(entry)
  return next
}

export function FlakyJobsCard({ timeWindow, selectedRepo, refetchInterval }: FlakyJobsCardProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)
  const qMsg = t.wave3.quarantine
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canWritePolicies = can('policies.write')

  const { copiedKey, copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

  const [customTarget, setCustomTarget] = useState<FlakyJobStat | null>(null)
  const [customHoursText, setCustomHoursText] = useState('48')
  const [customReason, setCustomReason] = useState('')
  const [customError, setCustomError] = useState<string | null>(null)

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['flaky-jobs', timeWindow, selectedRepo],
    queryFn: () =>
      api.getFlakyJobs({
        window: timeWindow,
        repo: selectedRepo || undefined,
        limit: 8,
      }),
    refetchInterval,
  })

  const quarantineMut = useMutation({
    mutationFn: async ({
      pattern,
      reason,
      expiresAt,
    }: {
      pattern: string
      reason: string
      expiresAt: string | null
    }) => {
      const currentPolicy = await api.getGlobalPolicy()
      const nextChecks = upsertQuarantinedCheck(currentPolicy.quarantined_checks, {
        name: pattern,
        reason,
        expires_at: expiresAt,
      })
      return api.updateGlobalPolicy({ ...currentPolicy, quarantined_checks: nextChecks })
    },
    onSuccess: (_saved, vars) => {
      showToast('success', qMsg.quickQuarantinedToast.replace('{name}', vars.pattern))
      setCustomTarget(null)
      void qc.invalidateQueries({ queryKey: ['flaky-jobs'] })
      void qc.invalidateQueries({ queryKey: ['policy-global'] })
      void qc.invalidateQueries({ queryKey: ['queues'] })
      void qc.invalidateQueries({ queryKey: ['queue-item-diagnostics'] })
    },
    onError: (err: Error) => {
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  function triggerQuickQuarantine(job: FlakyJobStat, hours: number) {
    const pattern = job.suggested_glob || job.job_name
    const expiresAt = new Date(Date.now() + hours * 3600_000).toISOString()
    quarantineMut.mutate({
      pattern,
      reason: qMsg.quickDefaultReason.replace('{repo}', job.repo_full_name),
      expiresAt,
    })
  }

  function handleCustomSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!customTarget) return
    const hours = Number.parseInt(customHoursText.trim(), 10)
    if (!Number.isFinite(hours) || hours < 1 || hours > 2160) {
      setCustomError(qMsg.customHoursError)
      return
    }
    setCustomError(null)
    const pattern = customTarget.suggested_glob || customTarget.job_name
    quarantineMut.mutate({
      pattern,
      reason: customReason.trim() || qMsg.quickDefaultReason.replace('{repo}', customTarget.repo_full_name),
      expiresAt: new Date(Date.now() + hours * 3600_000).toISOString(),
    })
  }

  const jobs = data?.jobs ?? []

  return (
    <>
      <DomainCard
        title={t.dashboard.flakyJobsTitle}
        description={t.dashboard.flakyJobsDesc}
        icon={Flame}
        actions={
          jobs.length > 0 ? (
            <Badge variant="warning" className="tabular-nums">
              {formatNumber(jobs.length, locale)}
            </Badge>
          ) : undefined
        }
      >
        {isError && !data ? (
          <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={() => void refetch()} />
        ) : isLoading && !data ? (
          <div className="space-y-2.5">
            <Skeleton className="h-14 w-full rounded-xl" />
            <Skeleton className="h-14 w-full rounded-xl" />
          </div>
        ) : jobs.length === 0 ? (
          <EmptyState icon={Flame} title={t.dashboard.flakyJobsEmpty} />
        ) : (
          <ul data-testid="flaky-jobs-list" className="space-y-2.5">
            {jobs.map((job) => {
              const copyKey = `${job.repo_full_name}:${job.job_name}`
              const copied = copiedKey === copyKey
              return (
                <li
                  key={copyKey}
                  className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 px-3.5 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 min-w-0"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2 min-w-0">
                      <span className="font-mono text-xs font-semibold text-[var(--app-fg)] truncate max-w-full">
                        {job.job_name}
                      </span>
                      <span className="font-mono text-xs text-[var(--app-fg-muted)] truncate">
                        {job.repo_full_name}
                      </span>
                      {job.quarantined && (
                        <Badge variant="warning" data-testid={`flaky-quarantined-badge-${job.job_name}`}>
                          <ShieldAlert className="h-3 w-3" aria-hidden="true" />
                          <span>{qMsg.badge}</span>
                        </Badge>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                      <Badge variant="warning" className="tabular-nums text-xs px-1.5 py-0">
                        {t.dashboard.flakyRetriesCount.replace('{count}', formatNumber(job.retry_count, locale))}
                      </Badge>
                      <Badge variant="danger" className="tabular-nums text-xs px-1.5 py-0">
                        {t.dashboard.flakyFailedCount.replace('{count}', formatNumber(job.failed_count, locale))}
                      </Badge>
                      <span className="text-[var(--app-fg-faint)] tabular-nums">
                        {formatRelativeTime(job.last_seen_at, locale)}
                      </span>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5 shrink-0 min-w-0">
                    <code className="rounded-md border border-[var(--app-border)] bg-[var(--app-surface)] px-2 py-1 font-mono text-xs text-[var(--app-fg)] min-w-0 flex-1 sm:flex-none sm:max-w-[160px] truncate">
                      {job.suggested_glob}
                    </code>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-9 sm:h-7 px-2 text-xs shrink-0"
                      aria-label={t.dashboard.flakyCopyGlobAria.replace('{glob}', job.suggested_glob)}
                      onClick={() => void copy(copyKey, job.suggested_glob)}
                    >
                      {copied ? (
                        <Check className="h-3.5 w-3.5 text-[var(--app-success)]" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>{copied ? t.status.copied : t.dashboard.flakyCopyGlob}</span>
                    </Button>
                    {canWritePolicies && (
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={quarantineMut.isPending}
                            data-testid={`flaky-quarantine-btn-${job.job_name}`}
                            className="h-9 sm:h-7 px-2 text-xs shrink-0"
                          >
                            <ShieldAlert className="h-3.5 w-3.5 text-[var(--app-warning)]" aria-hidden="true" />
                            <span>{qMsg.quickAction}</span>
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => triggerQuickQuarantine(job, 24)}>
                            {qMsg.quick24h}
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => triggerQuickQuarantine(job, 168)}>
                            {qMsg.quick7d}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => {
                              setCustomTarget(job)
                              setCustomHoursText('48')
                              setCustomReason('')
                              setCustomError(null)
                            }}
                          >
                            {qMsg.quickCustom}
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </DomainCard>

      <Dialog
        open={Boolean(customTarget)}
        onOpenChange={(open) => {
          if (!open && !quarantineMut.isPending) setCustomTarget(null)
        }}
      >
        <DialogContent className="sm:max-w-sm" data-testid="flaky-quarantine-custom-dialog">
          <DialogHeader>
            <DialogTitle>{qMsg.customDialogTitle}</DialogTitle>
            <DialogDescription>
              {customTarget ? customTarget.suggested_glob || customTarget.job_name : ''}
            </DialogDescription>
          </DialogHeader>
          <form id="flaky-quarantine-custom-form" onSubmit={handleCustomSubmit} className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="flaky-quarantine-hours">{qMsg.customHoursLabel}</Label>
              <Input
                id="flaky-quarantine-hours"
                type="number"
                min={1}
                max={2160}
                value={customHoursText}
                onChange={(e) => {
                  setCustomHoursText(e.target.value)
                  if (customError) setCustomError(null)
                }}
                aria-invalid={customError ? true : undefined}
                className="font-mono"
              />
              {customError && <AppFormValidationFeedback error={customError} fieldId="flaky-quarantine-hours" />}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="flaky-quarantine-reason">{qMsg.reasonLabel}</Label>
              <Input
                id="flaky-quarantine-reason"
                value={customReason}
                onChange={(e) => setCustomReason(e.target.value)}
                placeholder={qMsg.reasonPlaceholder}
              />
            </div>
          </form>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={quarantineMut.isPending}
              onClick={() => setCustomTarget(null)}
            >
              {t.status.cancel}
            </Button>
            <Button type="submit" form="flaky-quarantine-custom-form" size="sm" disabled={quarantineMut.isPending}>
              <ShieldAlert className="h-3.5 w-3.5" aria-hidden="true" />
              <span>{qMsg.quickAction}</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
