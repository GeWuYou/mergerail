import { ConfirmDialog } from '@gewuyou/gkit-ui'
import type { RepoDiagnostic } from '@/api/client'
import { getMessages, type Locale } from '@/locales'
import { EffectivePolicyDrawer } from '@/modules/policies/EffectivePolicyDrawer'
import { LinkRepoDialog } from './LinkRepoDialog'
import { RepoOnboardingDialog } from './RepoOnboardingDialog'

export interface PendingBulkRepoAction {
  mode: 'sync' | 'batch'
  targets: readonly RepoDiagnostic[]
}

export function ReposPageDialogs({
  locale,
  canLinkRepos,
  linkOpen,
  onLinkOpenChange,
  onLinked,
  onboardingTarget,
  onCloseOnboarding,
  onRestoreOnboardingFocus,
  effectivePolicyTarget,
  onCloseEffectivePolicy,
  unlinkTarget,
  unlinkPending,
  onCloseUnlink,
  onConfirmUnlink,
  pendingBulk,
  bulkPending,
  onCloseBulk,
  onConfirmBulk,
}: {
  locale: Locale
  canLinkRepos: boolean
  linkOpen: boolean
  onLinkOpenChange: (open: boolean) => void
  onLinked: (fullName: string) => void
  onboardingTarget: string | null
  onCloseOnboarding: () => void
  onRestoreOnboardingFocus: () => void
  effectivePolicyTarget: string | null
  onCloseEffectivePolicy: () => void
  unlinkTarget: string | null
  unlinkPending: boolean
  onCloseUnlink: () => void
  onConfirmUnlink: (fullName: string) => void
  pendingBulk: PendingBulkRepoAction | null
  bulkPending: boolean
  onCloseBulk: () => void
  onConfirmBulk: (bulk: PendingBulkRepoAction) => void
}) {
  const t = getMessages(locale)
  return (
    <>
      {canLinkRepos && <LinkRepoDialog open={linkOpen} onOpenChange={onLinkOpenChange} onLinked={onLinked} />}

      {onboardingTarget !== null && (
        <RepoOnboardingDialog
          initialRepo={onboardingTarget}
          onClose={onCloseOnboarding}
          onRestoreFocus={onRestoreOnboardingFocus}
        />
      )}

      <EffectivePolicyDrawer repoFullName={effectivePolicyTarget} onClose={onCloseEffectivePolicy} />

      <ConfirmDialog
        open={Boolean(unlinkTarget)}
        onOpenChange={(open) => !open && onCloseUnlink()}
        title={t.repos.unlinkConfirmTitle}
        description={unlinkTarget ? `${unlinkTarget} — ${t.repos.unlinkConfirmDesc}` : t.repos.unlinkConfirmDesc}
        confirmLabel={t.repos.unlinkRepo}
        cancelLabel={t.status.cancel}
        danger
        loading={unlinkPending}
        onConfirm={() => unlinkTarget && onConfirmUnlink(unlinkTarget)}
      />

      <ConfirmDialog
        open={Boolean(pendingBulk)}
        onOpenChange={(open) => !open && onCloseBulk()}
        title={pendingBulk?.mode === 'batch' ? t.p1.bulkEnableBatchConfirmTitle : t.p1.bulkSyncLabelsConfirmTitle}
        description={
          pendingBulk
            ? (pendingBulk.mode === 'batch' ? t.p1.bulkEnableBatchConfirmDesc : t.p1.bulkSyncLabelsConfirmDesc).replace(
                '{count}',
                String(pendingBulk.targets.length),
              )
            : ''
        }
        confirmLabel={t.status.confirm}
        cancelLabel={t.status.cancel}
        loading={bulkPending}
        onConfirm={() => pendingBulk && onConfirmBulk(pendingBulk)}
      />
    </>
  )
}
