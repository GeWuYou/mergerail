import { createElement } from 'react'
import { ClipboardCheck, Copy, ExternalLink, History, Layers, ScrollText, ShieldCheck, Tag, Unlink } from 'lucide-react'
import { MENU_GROUPS, type MenuAction } from '@gewuyou/gkit-ui'
import type { RepoDiagnostic } from '@/api/client'
import { getMessages, type Locale } from '@/locales'
import { openExternalUrl } from '@/platform/browser'

export interface RepoRowActionDeps {
  locale: Locale
  canWriteRepos: boolean
  canLinkRepos: boolean
  canReadPolicies?: boolean
  syncPending: boolean
  enableBatchPending: boolean
  onOpenOnboarding: (fullName: string, trigger?: HTMLButtonElement | null) => void
  onInspectPolicy?: (fullName: string) => void
  onNavigateHistory: (fullName: string) => void
  onNavigateEvents: (fullName: string) => void
  onCopyRepo: (fullName: string) => void
  onSyncLabels: (fullName: string) => void
  onEnableBatch: (fullName: string) => void
  onUnlink: (fullName: string) => void
}

export interface BuildRepoRowActionsOptions extends RepoRowActionDeps {
  includeInlinePrimary?: boolean
}

const ICON_CLASS = 'h-3.5 w-3.5'

export function buildRepoRowActions(repo: RepoDiagnostic, opts: BuildRepoRowActionsOptions): MenuAction[] {
  const {
    locale,
    canWriteRepos,
    canLinkRepos,
    canReadPolicies = true,
    syncPending,
    enableBatchPending,
    onOpenOnboarding,
    onInspectPolicy,
    onNavigateHistory,
    onNavigateEvents,
    onCopyRepo,
    onSyncLabels,
    onEnableBatch,
    onUnlink,
    includeInlinePrimary = true,
  } = opts
  const t = getMessages(locale)
  const actions: MenuAction[] = []

  if (includeInlinePrimary) {
    actions.push({
      key: 'onboarding',
      group: MENU_GROUPS.primary,
      order: 10,
      label: t.repos.onboarding.action,
      icon: createElement(ClipboardCheck, { className: ICON_CLASS }),
      onSelect: () => onOpenOnboarding(repo.full_name),
    })
    if (canReadPolicies && onInspectPolicy) {
      actions.push({
        key: 'effective-policy',
        group: MENU_GROUPS.primary,
        order: 20,
        label: t.policies.effectivePolicy.triggerBtn,
        icon: createElement(ShieldCheck, { className: ICON_CLASS }),
        onSelect: () => onInspectPolicy(repo.full_name),
      })
    }
    actions.push({
      key: 'view-history',
      group: MENU_GROUPS.primary,
      order: 30,
      label: t.repos.viewHistory,
      icon: createElement(History, { className: ICON_CLASS }),
      onSelect: () => onNavigateHistory(repo.full_name),
    })
  }

  actions.push({
    key: 'view-events',
    group: MENU_GROUPS.primary,
    order: 40,
    label: t.repos.viewEvents,
    icon: createElement(ScrollText, { className: ICON_CLASS }),
    onSelect: () => onNavigateEvents(repo.full_name),
  })

  actions.push({
    key: 'copy-repo',
    group: MENU_GROUPS.share,
    order: 10,
    label: t.contextMenu.copyRepo,
    icon: createElement(Copy, { className: ICON_CLASS }),
    onSelect: () => onCopyRepo(repo.full_name),
  })

  if (repo.html_url) {
    const forgeUrl = repo.html_url
    actions.push({
      key: 'open-forge',
      group: MENU_GROUPS.share,
      order: 20,
      label: t.contextMenu.openInForge,
      icon: createElement(ExternalLink, { className: ICON_CLASS }),
      onSelect: () => openExternalUrl(forgeUrl),
    })
  }

  if (canWriteRepos) {
    actions.push({
      key: 'sync-labels',
      group: MENU_GROUPS.edit,
      order: 10,
      label: t.repos.syncLabels,
      icon: createElement(Tag, { className: ICON_CLASS }),
      disabled: syncPending,
      onSelect: () => onSyncLabels(repo.full_name),
    })
    if (!repo.batch_compatible && (repo.required_approvals ?? 0) === 0) {
      actions.push({
        key: 'enable-batch',
        group: MENU_GROUPS.edit,
        order: 20,
        label: t.repos.enableBatchPrereq,
        icon: createElement(Layers, { className: ICON_CLASS }),
        disabled: enableBatchPending,
        onSelect: () => onEnableBatch(repo.full_name),
      })
    }
  }

  if (canLinkRepos && repo.managed) {
    actions.push({
      key: 'unlink',
      group: MENU_GROUPS.danger,
      order: 90,
      label: t.repos.unlinkRepo,
      icon: createElement(Unlink, { className: ICON_CLASS }),
      destructive: true,
      onSelect: () => onUnlink(repo.full_name),
    })
  }

  return actions
}
