import { createElement } from 'react'
import { Copy, History, Pencil, ShieldCheck, Trash2 } from 'lucide-react'
import { MENU_GROUPS, type CsvExportColumn, type MenuAction } from '@gewuyou/gkit-ui'
import type { RepoOverride } from '@/api/client'
import { splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'

export const REPO_OVERRIDE_EXPORT_COLUMNS: readonly CsvExportColumn<RepoOverride>[] = [
  { key: 'repo_full_name', header: 'Repository', value: (r) => r.repo_full_name },
  { key: 'paused', header: 'Paused', value: (r) => r.paused },
  { key: 'enrollment_mode', header: 'Enrollment', value: (r) => r.enrollment_mode ?? '' },
  { key: 'merge_method', header: 'Merge Method', value: (r) => r.merge_method ?? '' },
  { header: 'Lanes', value: (r) => r.lanes?.length ?? 0 },
  { header: 'Freeze Windows', value: (r) => r.freeze_windows?.length ?? 0 },
]

const ICON_CLASS = 'h-3.5 w-3.5'

export function buildRepoOverrideContextActions({
  override: ov,
  locale,
  canWritePolicies,
  onInspectPolicy,
  onNavigateHistory,
  onCopyRepo,
  onEdit,
  onDelete,
}: {
  override: RepoOverride
  locale: Locale
  canWritePolicies: boolean
  onInspectPolicy: (repoFullName: string) => void
  onNavigateHistory: (repoFullName: string) => void
  onCopyRepo: (repoFullName: string) => void
  onEdit: (ov: RepoOverride) => void
  onDelete: (target: { owner: string; repo: string }) => void
}): MenuAction[] {
  const t = getMessages(locale)
  const actions: MenuAction[] = [
    {
      key: 'inspect-policy',
      group: MENU_GROUPS.primary,
      order: 10,
      label: t.policies.effectivePolicy.triggerBtn,
      icon: createElement(ShieldCheck, { className: ICON_CLASS }),
      onSelect: () => onInspectPolicy(ov.repo_full_name),
    },
    {
      key: 'view-history',
      group: MENU_GROUPS.primary,
      order: 20,
      label: t.repos.viewHistory,
      icon: createElement(History, { className: ICON_CLASS }),
      onSelect: () => onNavigateHistory(ov.repo_full_name),
    },
    {
      key: 'copy-repo',
      group: MENU_GROUPS.share,
      order: 10,
      label: t.contextMenu.copyRepo,
      icon: createElement(Copy, { className: ICON_CLASS }),
      onSelect: () => onCopyRepo(ov.repo_full_name),
    },
  ]

  if (canWritePolicies) {
    actions.push({
      key: 'edit',
      group: MENU_GROUPS.edit,
      order: 10,
      label: t.policies.edit,
      icon: createElement(Pencil, { className: ICON_CLASS }),
      onSelect: () => onEdit(ov),
    })
    const parsed = splitRepoPath(ov.repo_full_name)
    if (parsed) {
      actions.push({
        key: 'delete',
        group: MENU_GROUPS.danger,
        order: 90,
        label: t.policies.delete,
        icon: createElement(Trash2, { className: ICON_CLASS }),
        destructive: true,
        onSelect: () => onDelete(parsed),
      })
    }
  }

  return actions
}
