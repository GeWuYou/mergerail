import { ConfirmDialog } from '@gewuyou/gkit-ui'
import type { CreateRepoRevertResponse } from '@/api/client'
import { buildEjectConfirmProps } from '@/lib/useQueueControlMutations'
import { getMessages, type Locale } from '@/locales'
import { QueueItemDrawer, type QueueInspectTarget } from './QueueItemDrawer'
import { RepoRevertCommitDialog } from './RevertCommitDialog'

export function QueuesPageOverlays({
  locale,
  inspectTarget,
  allInspectTargets,
  onSelectInspectTarget,
  ejectTarget,
  ejectPending,
  onCloseEject,
  onConfirmEject,
  abortBatchTarget,
  abortBatchPending,
  onCloseAbortBatch,
  onConfirmAbortBatch,
  revertRepoTarget,
  onCloseRevertRepo,
  onCreatedRevert,
  onOpenRevertPr,
  onActivateDag,
  onRefresh,
  onEjectFromDrawer,
}: {
  locale: Locale
  inspectTarget: QueueInspectTarget | null
  allInspectTargets: readonly QueueInspectTarget[]
  onSelectInspectTarget: (next: QueueInspectTarget | null) => void
  ejectTarget: { full: string; pr: number } | null
  ejectPending: boolean
  onCloseEject: () => void
  onConfirmEject: (target: { full: string; pr: number; reason?: string }) => void
  abortBatchTarget: string | null
  abortBatchPending: boolean
  onCloseAbortBatch: () => void
  onConfirmAbortBatch: (full: string) => void
  revertRepoTarget: { repo: string; pr?: number } | null
  onCloseRevertRepo: () => void
  onCreatedRevert: (res: CreateRepoRevertResponse) => void
  onOpenRevertPr: (repo: string, pr: number) => void
  onActivateDag: (repo: string) => void
  onRefresh: () => void
  onEjectFromDrawer: (target: { full: string; pr: number }) => void
}) {
  const t = getMessages(locale)
  return (
    <>
      <QueueItemDrawer
        target={inspectTarget}
        allTargets={allInspectTargets}
        onSelectTarget={onSelectInspectTarget}
        onEject={onEjectFromDrawer}
        onRevertPr={onOpenRevertPr}
        onActivateDag={onActivateDag}
        onRefresh={onRefresh}
      />

      <RepoRevertCommitDialog
        repoFullName={revertRepoTarget?.repo ?? null}
        initialPrNumber={revertRepoTarget?.pr}
        locale={locale}
        onClose={onCloseRevertRepo}
        onCreated={onCreatedRevert}
      />

      <ConfirmDialog
        {...buildEjectConfirmProps({
          target: ejectTarget,
          loading: ejectPending,
          t,
          onClose: onCloseEject,
          onConfirm: (target, reason) => onConfirmEject({ ...target, reason }),
        })}
      />

      <ConfirmDialog
        open={Boolean(abortBatchTarget)}
        onOpenChange={(open) => !open && onCloseAbortBatch()}
        title={t.queues.batchAbortConfirmTitle}
        description={
          abortBatchTarget ? `${abortBatchTarget} — ${t.queues.batchAbortConfirmDesc}` : t.queues.batchAbortConfirmDesc
        }
        confirmLabel={t.queues.batchAbort}
        cancelLabel={t.status.cancel}
        danger
        loading={abortBatchPending}
        onConfirm={() => {
          if (abortBatchTarget) onConfirmAbortBatch(abortBatchTarget)
        }}
      />
    </>
  )
}
