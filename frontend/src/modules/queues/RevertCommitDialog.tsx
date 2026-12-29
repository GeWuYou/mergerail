import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppFormValidationFeedback,
  AppSelect,
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
} from '@gewuyou/gkit-ui'
import { ExternalLink, Undo2, X } from 'lucide-react'
import { api, type CreateRepoRevertRequest, type CreateRepoRevertResponse, type QueueHistoryItem } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { p2Api } from '@/api/p2'
import { formatRelativeTime, shortSha, splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

function useRevertMergeMutation(locale: Locale, onSuccessResult: (res: CreateRepoRevertResponse) => void) {
  const showToast = useUIStore((s) => s.showToast)
  const qc = useQueryClient()
  const t = getMessages(locale)

  return useMutation({
    mutationFn: ({ repoFullName, body }: { repoFullName: string; body: CreateRepoRevertRequest }) => {
      const parsed = splitRepoPath(repoFullName)
      if (!parsed) return Promise.reject(new Error(t.policies.invalidRepoFormat))
      return p2Api.revertRepoMerge(parsed.owner, parsed.repo, body)
    },
    onSuccess: (res) => {
      showToast(
        'success',
        t.queues.revert.createdToast.replace('{pr}', String(res.pr_number)).replace('{url}', res.pr_url),
      )
      void qc.invalidateQueries({ queryKey: ['queues'] })
      void qc.invalidateQueries({ queryKey: ['queue-history'] })
      void qc.invalidateQueries({ queryKey: ['events'] })
      void qc.invalidateQueries({ queryKey: ['notifications-recent-events'] })
      onSuccessResult(res)
    },
    onError: (err: Error) => {
      showToast('error', resolveApiErrorMessage(err, t.apiErrors))
    },
  })
}

export function CreatedRevertBanner({
  result,
  locale,
  onDismiss,
}: {
  result: CreateRepoRevertResponse | null
  locale: Locale
  onDismiss: () => void
}) {
  const t = getMessages(locale)
  if (!result) return null
  return (
    <div
      role="status"
      data-testid="created-revert-pr-banner"
      className="rounded-xl border border-[var(--app-success-border)] bg-[var(--app-success-soft)] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--app-fg)]"
    >
      <div className="flex flex-wrap items-center gap-2 min-w-0">
        <Undo2 className="h-3.5 w-3.5 text-[var(--app-success)] shrink-0" aria-hidden="true" />
        <span className="font-mono font-semibold">{result.repo_full_name}</span>
        <span className="text-[var(--app-fg-muted)] truncate">{result.title}</span>
        {result.pr_url && (
          <a
            href={result.pr_url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 font-semibold text-[var(--app-primary-text)] hover:underline"
          >
            <span>{t.queues.revert.openCreatedLink.replace('{pr}', String(result.pr_number))}</span>
            <ExternalLink className="h-3 w-3" aria-hidden="true" />
          </a>
        )}
      </div>
      <Button
        type="button"
        size="iconSm"
        variant="ghost"
        aria-label={t.status.close}
        onClick={onDismiss}
        className="h-7 w-7 shrink-0"
      >
        <X className="h-3.5 w-3.5" aria-hidden="true" />
      </Button>
    </div>
  )
}

export function RevertHistoryConfirmDialog({
  target,
  locale,
  onClose,
  onCreated,
}: {
  target: QueueHistoryItem | null
  locale: Locale
  onClose: () => void
  onCreated: (res: CreateRepoRevertResponse) => void
}) {
  const t = getMessages(locale)
  const revertMut = useRevertMergeMutation(locale, (res) => {
    onClose()
    onCreated(res)
  })
  const mergeSha = target?.merge_commit_sha?.trim() ?? ''

  if (target && !mergeSha) {
    return (
      <RepoRevertCommitDialog
        repoFullName={target.repo_full_name}
        initialPrNumber={target.pr_number}
        notice={t.queues.revert.missingMergeShaNotice.replace('{pr}', String(target.pr_number))}
        locale={locale}
        onClose={onClose}
        onCreated={onCreated}
      />
    )
  }

  return (
    <ConfirmDialog
      open={Boolean(target && mergeSha)}
      onOpenChange={(open) => {
        if (!open && !revertMut.isPending) onClose()
      }}
      title={t.queues.revert.confirmTitle}
      description={
        target && mergeSha
          ? t.queues.revert.confirmDesc
              .replace('{repo}', target.repo_full_name)
              .replace('{pr}', String(target.pr_number))
              .replace('{sha}', shortSha(mergeSha))
          : ''
      }
      confirmLabel={t.queues.revert.submitLabel}
      cancelLabel={t.status.cancel}
      danger
      loading={revertMut.isPending}
      reasonField={{
        label: t.queues.revert.reasonLabel,
        placeholder: t.queues.revert.reasonPlaceholder,
      }}
      onConfirm={(reason) => {
        if (!target || !mergeSha) return
        revertMut.mutate({
          repoFullName: target.repo_full_name,
          body: {
            commit_sha: mergeSha,
            pr_number: target.pr_number,
            reason: reason?.trim() || undefined,
          },
        })
      }}
    />
  )
}

export function RepoRevertCommitDialog({
  repoFullName,
  initialPrNumber,
  initialCommitSha,
  notice,
  locale,
  onClose,
  onCreated,
}: {
  repoFullName: string | null
  initialPrNumber?: number
  initialCommitSha?: string
  notice?: string
  locale: Locale
  onClose: () => void
  onCreated: (res: CreateRepoRevertResponse) => void
}) {
  const t = getMessages(locale)
  const [commitSha, setCommitSha] = useState('')
  const [prNumberText, setPrNumberText] = useState(() =>
    initialPrNumber && initialPrNumber > 0 ? String(initialPrNumber) : '',
  )
  const [reason, setReason] = useState('')
  const [validationError, setValidationError] = useState<string | null>(null)

  const { data: recentMergedData } = useQuery({
    queryKey: ['recent-merged-commits', repoFullName ?? ''],
    queryFn: () => api.listQueueHistory({ repo: repoFullName ?? undefined, state: 'MERGED', limit: 15 }),
    enabled: Boolean(repoFullName),
    staleTime: 15_000,
  })

  const recentMergedItems = useMemo(
    () => (recentMergedData?.items ?? []).filter((it) => Boolean(it.merge_commit_sha?.trim())),
    [recentMergedData?.items],
  )

  const recentSelectOptions = useMemo(
    () => [
      { value: '', label: t.queues.revert.recentMergedPlaceholder },
      ...recentMergedItems.map((it) => {
        const sha = it.merge_commit_sha!.trim()
        const rel = formatRelativeTime(it.completed_at, locale)
        return {
          value: sha,
          label: `${shortSha(sha)} · #${it.pr_number} ${it.title} (${rel})`,
        }
      }),
    ],
    [locale, recentMergedItems, t.queues.revert.recentMergedPlaceholder],
  )

  useEffect(() => {
    if (!repoFullName) {
      setCommitSha('')
      setPrNumberText('')
      setReason('')
      setValidationError(null)
    } else {
      setPrNumberText(initialPrNumber && initialPrNumber > 0 ? String(initialPrNumber) : '')
      setCommitSha(initialCommitSha?.trim() ?? '')
      setReason('')
      setValidationError(null)
    }
  }, [initialCommitSha, initialPrNumber, repoFullName])

  const revertMut = useRevertMergeMutation(locale, (res) => {
    onClose()
    onCreated(res)
  })

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    if (!repoFullName) return
    const trimmedSha = commitSha.trim()
    if (!trimmedSha) {
      setValidationError(t.queues.revert.commitShaRequired)
      return
    }
    setValidationError(null)
    const parsedPr = Number.parseInt(prNumberText.trim(), 10)
    revertMut.mutate({
      repoFullName,
      body: {
        commit_sha: trimmedSha,
        pr_number: Number.isFinite(parsedPr) && parsedPr > 0 ? parsedPr : undefined,
        reason: reason.trim() || undefined,
      },
    })
  }

  return (
    <Dialog
      open={Boolean(repoFullName)}
      onOpenChange={(open) => {
        if (!open && !revertMut.isPending) onClose()
      }}
    >
      <DialogContent className="sm:max-w-md" data-testid="repo-revert-commit-dialog">
        <DialogHeader>
          <DialogTitle>{t.queues.revert.dialogTitle}</DialogTitle>
          <DialogDescription>
            {repoFullName ? t.queues.revert.dialogDesc.replace('{repo}', repoFullName) : ''}
          </DialogDescription>
        </DialogHeader>

        <form id="repo-revert-commit-form" onSubmit={handleSubmit} className="space-y-3.5">
          {notice && (
            <div
              role="note"
              data-testid="revert-missing-sha-notice"
              className="rounded-lg border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] px-3 py-2 text-xs text-[var(--app-fg)]"
            >
              {notice}
            </div>
          )}
          {recentMergedItems.length > 0 && (
            <div className="space-y-1.5" data-testid="revert-recent-merged-picker">
              <Label>{t.queues.revert.recentMergedLabel}</Label>
              <AppSelect
                layout="field"
                value={recentMergedItems.some((it) => it.merge_commit_sha?.trim() === commitSha) ? commitSha : ''}
                ariaLabel={t.queues.revert.recentMergedLabel}
                onValueChange={(nextSha) => {
                  if (!nextSha) return
                  setCommitSha(nextSha)
                  const matched = recentMergedItems.find((it) => it.merge_commit_sha?.trim() === nextSha)
                  if (matched) setPrNumberText(String(matched.pr_number))
                  if (validationError) setValidationError(null)
                }}
                options={recentSelectOptions}
              />
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="revert-commit-sha">{t.queues.revert.commitShaLabel}</Label>
            <Input
              id="revert-commit-sha"
              value={commitSha}
              onChange={(e) => {
                setCommitSha(e.target.value)
                if (validationError) setValidationError(null)
              }}
              placeholder={t.queues.revert.commitShaPlaceholder}
              aria-invalid={validationError ? true : undefined}
              className="font-mono"
            />
            {validationError && <AppFormValidationFeedback error={validationError} fieldId="revert-commit-sha" />}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="revert-pr-number">{t.queues.revert.prNumberLabel}</Label>
            <Input
              id="revert-pr-number"
              type="number"
              min={1}
              value={prNumberText}
              onChange={(e) => setPrNumberText(e.target.value)}
              placeholder={t.queues.revert.prNumberPlaceholder}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="revert-reason">{t.queues.revert.reasonLabel}</Label>
            <Input
              id="revert-reason"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder={t.queues.revert.reasonPlaceholder}
            />
          </div>
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" size="sm" onClick={onClose} disabled={revertMut.isPending}>
            {t.status.cancel}
          </Button>
          <Button
            type="submit"
            form="repo-revert-commit-form"
            variant="danger"
            size="sm"
            disabled={revertMut.isPending}
          >
            <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{t.queues.revert.submitLabel}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
