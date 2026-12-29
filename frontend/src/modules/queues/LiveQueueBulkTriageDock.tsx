import { AppFloatingBatchDock, ConfirmDialog } from '@gewuyou/gkit-ui'
import { getMessages, type Locale } from '@/locales'
import type { BulkTriageAction, LiveQueueBulkTarget } from './useLiveQueueBulkTriage'

interface LiveQueueBulkTriageDockProps {
  canOperate: boolean
  locale: Locale
  selectedTargets: readonly LiveQueueBulkTarget[]
  pendingAction: BulkTriageAction | null
  isPending: boolean
  onClearSelection: () => void
  onRequestAction: (action: BulkTriageAction) => void
  onCloseAction: () => void
  onConfirmAction: (reason?: string) => void
}

export function LiveQueueBulkTriageDock({
  canOperate,
  locale,
  selectedTargets,
  pendingAction,
  isPending,
  onClearSelection,
  onRequestAction,
  onCloseAction,
  onConfirmAction,
}: LiveQueueBulkTriageDockProps) {
  const t = getMessages(locale)
  if (!canOperate) return null

  const count = selectedTargets.length
  const hasUnheld = selectedTargets.some((target) => !target.held)
  const hasHeld = selectedTargets.some((target) => Boolean(target.held))
  const bt = t.queues.bulkTriage

  const dialogConfig: Record<
    BulkTriageAction,
    { title: string; desc: string; confirmLabel: string; danger: boolean; includeReason?: boolean }
  > = {
    hold: {
      title: bt.holdConfirmTitle,
      desc: bt.holdConfirmDesc.replace('{count}', String(count)),
      confirmLabel: bt.holdAction,
      danger: false,
    },
    unhold: {
      title: bt.unholdConfirmTitle,
      desc: bt.unholdConfirmDesc.replace('{count}', String(count)),
      confirmLabel: bt.unholdAction,
      danger: false,
    },
    promote: {
      title: bt.promoteConfirmTitle,
      desc: bt.promoteConfirmDesc.replace('{count}', String(count)),
      confirmLabel: bt.promoteAction,
      danger: false,
    },
    eject: {
      title: bt.ejectConfirmTitle,
      desc: bt.ejectConfirmDesc.replace('{count}', String(count)),
      confirmLabel: bt.ejectAction,
      danger: true,
      includeReason: true,
    },
  }

  const activeConfig = pendingAction ? dialogConfig[pendingAction] : null

  return (
    <>
      <AppFloatingBatchDock
        selectedCount={count}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(count))}
        onClear={onClearSelection}
        clearLabel={t.p1.bulkClear}
        data-testid="live-queue-bulk-dock"
        primaryAction={{
          label: bt.holdAction,
          disabled: !hasUnheld,
          loading: isPending && pendingAction === 'hold',
          onClick: () => onRequestAction('hold'),
        }}
        secondaryActions={[
          {
            key: 'bulk-unhold',
            label: bt.unholdAction,
            disabled: !hasHeld,
            loading: isPending && pendingAction === 'unhold',
            onClick: () => onRequestAction('unhold'),
          },
          {
            key: 'bulk-promote',
            label: bt.promoteAction,
            loading: isPending && pendingAction === 'promote',
            onClick: () => onRequestAction('promote'),
          },
          {
            key: 'bulk-eject',
            label: bt.ejectAction,
            variant: 'danger',
            loading: isPending && pendingAction === 'eject',
            onClick: () => onRequestAction('eject'),
          },
        ]}
      />

      <ConfirmDialog
        open={Boolean(activeConfig && count > 0)}
        onOpenChange={(open) => {
          if (!open && !isPending) onCloseAction()
        }}
        title={activeConfig?.title ?? ''}
        description={activeConfig?.desc ?? ''}
        confirmLabel={activeConfig?.confirmLabel ?? t.status.confirm}
        cancelLabel={t.status.cancel}
        danger={Boolean(activeConfig?.danger)}
        loading={isPending}
        reasonField={
          activeConfig?.includeReason
            ? { label: t.dashboard.ejectReasonLabel, placeholder: t.dashboard.ejectReasonPlaceholder }
            : undefined
        }
        onConfirm={(reason) => onConfirmAction(reason)}
      />
    </>
  )
}
