import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock, RotateCw } from 'lucide-react'
import { api } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  Skeleton,
} from '@gewuyou/gkit-ui'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { cn, splitRepoPath } from '@/lib/utils'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { CheckRunsMatrix } from './CheckRunsMatrix'
import { DiagnosticEvidenceSection, DiagnosticMetadataList } from './QueueDrawerSections'

type DiagnosticProps = {
  repo: string
  pr: number
  attemptId?: string
  compact?: boolean
  variant?: 'ghost' | 'outline'
  className?: string
}

export interface QueueDiagnosticTarget {
  repo: string
  pr: number
  attemptId?: string
}

export function QueueDiagnosticDialog({
  target,
  onClose,
}: {
  target: QueueDiagnosticTarget | null
  onClose: () => void
}) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale).queues.diagnostics
  return (
    <Dialog open={Boolean(target)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent data-testid="queue-diagnostics-dialog">
        <DialogHeader>
          <DialogTitle>{t.button}</DialogTitle>
          {target && (
            <DialogDescription className="break-words">
              {target.repo} #{target.pr}
            </DialogDescription>
          )}
        </DialogHeader>
        {target && <DiagnosticDetails repo={target.repo} pr={target.pr} attemptId={target.attemptId} locale={locale} />}
      </DialogContent>
    </Dialog>
  )
}

export function QueueDiagnosticButton({ repo, pr, attemptId, compact, variant = 'ghost', className }: DiagnosticProps) {
  const locale = useUIStore((s) => s.locale)
  const [open, setOpen] = useState(false)
  const t = getMessages(locale).queues.diagnostics
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button type="button" variant={variant} size="sm" className={className} aria-label={`${t.button} #${pr}`}>
          {compact ? `#${pr}` : t.button}
        </Button>
      </DialogTrigger>
      <DialogContent data-testid="queue-diagnostics-dialog">
        <DialogHeader>
          <DialogTitle>{t.button}</DialogTitle>
          <DialogDescription className="break-words">
            {repo} #{pr}
          </DialogDescription>
        </DialogHeader>
        {open && <DiagnosticDetails repo={repo} pr={pr} attemptId={attemptId} locale={locale} />}
      </DialogContent>
    </Dialog>
  )
}

function DiagnosticDetails({ repo, pr, attemptId, locale }: DiagnosticProps & { locale: Locale }) {
  const messages = getMessages(locale)
  const t = messages.queues.diagnostics
  const showToast = useUIStore((s) => s.showToast)
  const qc = useQueryClient()
  const { can } = useAuthCapabilities()
  const canOperate = can('queues.operate')
  const parsed = splitRepoPath(repo)
  const owner = parsed?.owner ?? ''
  const name = parsed?.repo ?? ''
  const diagPollMs = useAdaptiveRefetchInterval(5000)
  const { data, error, refetch } = useQuery({
    queryKey: ['queue-item-diagnostics', repo, pr, attemptId],
    queryFn: ({ signal }) => api.getQueueItemDiagnostics(owner, name, pr, attemptId, signal),
    enabled: Boolean(owner && name),
    gcTime: 0,
    refetchInterval: attemptId === undefined ? diagPollMs : false,
  })
  const rerunFailedMut = useMutation({
    mutationFn: () => api.rerunFailedItem(owner, name, pr),
    onSuccess: () => {
      showToast('success', t.rerunFailedDone)
      void refetch()
      void qc.invalidateQueries({ queryKey: ['queues'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, messages.apiErrors)),
  })
  if (error) {
    return (
      <div className="mt-4 space-y-3">
        <p
          role="alert"
          className="rounded-xl border border-[var(--app-danger-border)] bg-[var(--app-danger-soft)] px-3.5 py-2.5 text-xs text-[var(--app-danger)]"
        >
          {t.failure}
        </p>
        <Button type="button" variant="outline" size="sm" onClick={() => void refetch()}>
          {t.refresh}
        </Button>
      </div>
    )
  }
  if (!data) {
    return <Skeleton className="mt-4 h-24 w-full" />
  }

  const next = data.next_action === 'none' ? '' : t.actions[data.next_action]
  const failedJobs = data.failed_jobs ?? []
  const canRerunFailed = canOperate && attemptId === undefined && data.state === 'WAITING_CI'
  return (
    <div className="mt-4 space-y-4 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="font-semibold">{t.reasons[data.reason] ?? t.reasons.unknown}</p>
        {canRerunFailed && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={rerunFailedMut.isPending}
            onClick={() => rerunFailedMut.mutate()}
          >
            <RotateCw className={cn('h-3.5 w-3.5', rerunFailedMut.isPending && 'animate-spin')} />
            <span>{t.rerunFailed}</span>
          </Button>
        )}
      </div>
      {data.waiting_for_runner && (
        <Badge variant="warning" className="inline-flex items-center gap-1.5">
          <Clock className="h-3.5 w-3.5" />
          <span>{t.waitingForRunner.replace('{seconds}', String(data.queue_wait_sec ?? 0))}</span>
        </Badge>
      )}
      <DiagnosticMetadataList diag={data} locale={locale} />
      {((data.check_runs?.length ?? 0) > 0 || failedJobs.length > 0) && (
        <div className="border-t border-[var(--app-border)] pt-3">
          <CheckRunsMatrix checkRuns={data.check_runs ?? []} failedJobs={failedJobs} locale={locale} />
        </div>
      )}
      <DiagnosticEvidenceSection evidence={data.evidence} locale={locale} />
      {next && (
        <div className="space-y-1 border-t border-[var(--app-border)] pt-3">
          <h3 className="font-medium">{t.next}</h3>
          <p>{next}</p>
        </div>
      )}
    </div>
  )
}
