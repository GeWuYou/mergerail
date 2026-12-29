import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppFormValidationFeedback,
  AppScrollArea,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Skeleton,
} from '@gewuyou/gkit-ui'
import { GitPullRequest, Plus } from 'lucide-react'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { cn, splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export function EnqueuePrDialog({
  repoFullName,
  locale,
  onClose,
  onEnqueued,
}: {
  repoFullName: string | null
  locale: Locale
  onClose: () => void
  onEnqueued: () => void
}) {
  const t = getMessages(locale)
  const ep = t.wave3.enqueuePr
  const showToast = useUIStore((s) => s.showToast)
  const qc = useQueryClient()
  const parsed = repoFullName ? splitRepoPath(repoFullName) : null

  const [prText, setPrText] = useState('')
  const [validationError, setValidationError] = useState<string | null>(null)

  useEffect(() => {
    setPrText('')
    setValidationError(null)
  }, [repoFullName])

  const { data: openPullsData, isLoading } = useQuery({
    queryKey: ['repo-open-pulls', repoFullName ?? ''],
    queryFn: () => p2Api.listRepoOpenPulls(parsed!.owner, parsed!.repo),
    enabled: Boolean(repoFullName && parsed),
    staleTime: 15_000,
  })

  const enqueueMut = useMutation({
    mutationFn: (prNumber: number) => {
      if (!parsed) return Promise.reject(new Error(t.policies.invalidRepoFormat))
      return p2Api.enqueuePullRequest(parsed.owner, parsed.repo, prNumber)
    },
    onSuccess: (_res, prNumber) => {
      showToast('success', ep.enqueuedToast.replace('{pr}', String(prNumber)))
      void qc.invalidateQueries({ queryKey: ['queues'] })
      void qc.invalidateQueries({ queryKey: ['repo-open-pulls', repoFullName ?? ''] })
      onEnqueued()
      onClose()
    },
    onError: (err: Error) => {
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const num = Number.parseInt(prText.trim().replace(/^#/, ''), 10)
    if (!Number.isFinite(num) || num <= 0) {
      setValidationError(ep.prRequired)
      return
    }
    setValidationError(null)
    enqueueMut.mutate(num)
  }

  const pulls = openPullsData?.pulls ?? []

  return (
    <Dialog
      open={Boolean(repoFullName)}
      onOpenChange={(open) => {
        if (!open && !enqueueMut.isPending) onClose()
      }}
    >
      <DialogContent className="sm:max-w-lg" data-testid="enqueue-pr-dialog">
        <DialogHeader>
          <DialogTitle>{ep.dialogTitle}</DialogTitle>
          <DialogDescription>{repoFullName ? ep.dialogDesc.replace('{repo}', repoFullName) : ''}</DialogDescription>
        </DialogHeader>

        <form id="enqueue-pr-form" onSubmit={handleSubmit} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label htmlFor="enqueue-pr-number">{ep.prNumberLabel}</Label>
            <Input
              id="enqueue-pr-number"
              value={prText}
              onChange={(e) => {
                setPrText(e.target.value)
                if (validationError) setValidationError(null)
              }}
              placeholder={ep.prNumberPlaceholder}
              aria-invalid={validationError ? true : undefined}
              className="font-mono"
            />
            {validationError && <AppFormValidationFeedback error={validationError} fieldId="enqueue-pr-number" />}
          </div>

          <div className="space-y-1.5">
            <Label>{ep.openPullsLabel}</Label>
            {isLoading ? (
              <div className="space-y-2">
                <Skeleton className="h-11 w-full rounded-lg" />
                <Skeleton className="h-11 w-full rounded-lg" />
              </div>
            ) : pulls.length === 0 ? (
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{ep.openPullsEmpty}</p>
            ) : (
              <AppScrollArea
                type="hover"
                className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/25"
                viewportClassName="max-h-56"
              >
                <ul className="divide-y divide-[var(--app-border)] m-0 p-0 list-none">
                  {pulls.map((pr) => {
                    const selected = prText.trim().replace(/^#/, '') === String(pr.pr_number)
                    return (
                      <li key={pr.pr_number}>
                        <button
                          type="button"
                          data-action-layout="tile"
                          disabled={pr.already_queued}
                          data-testid={`open-pr-option-${pr.pr_number}`}
                          onClick={() => {
                            setPrText(String(pr.pr_number))
                            setValidationError(null)
                          }}
                          className={cn(
                            'w-full text-left px-3 py-2 flex items-start justify-between gap-2 text-xs transition-colors',
                            pr.already_queued
                              ? 'opacity-55 cursor-not-allowed'
                              : 'cursor-pointer hover:bg-[var(--app-surface-hover)]',
                            selected && 'bg-[var(--app-primary-soft)]',
                          )}
                        >
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <GitPullRequest className="h-3.5 w-3.5 text-[var(--app-primary)] shrink-0" />
                              <span className="font-mono font-semibold text-[var(--app-fg)]">#{pr.pr_number}</span>
                              <span className="font-medium text-[var(--app-fg)] truncate">{pr.title}</span>
                            </div>
                            <div className="font-mono text-[var(--app-fg-muted)] truncate">
                              {pr.head_branch} → {pr.base_branch}
                              {pr.author ? ` · @${pr.author}` : ''}
                            </div>
                          </div>
                          <div className="flex items-center gap-1 shrink-0">
                            {pr.draft && <Badge variant="neutral">{ep.draftBadge}</Badge>}
                            {pr.already_queued && <Badge variant="info">{ep.alreadyQueuedBadge}</Badge>}
                          </div>
                        </button>
                      </li>
                    )
                  })}
                </ul>
              </AppScrollArea>
            )}
          </div>
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" size="sm" onClick={onClose} disabled={enqueueMut.isPending}>
            {t.status.cancel}
          </Button>
          <Button type="submit" form="enqueue-pr-form" size="sm" disabled={enqueueMut.isPending}>
            <Plus className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{ep.submitBtn}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
