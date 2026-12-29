import { Link } from 'react-router-dom'
import {
  ClipboardCheck,
  ExternalLink,
  History,
  Layers,
  MoreHorizontal,
  ScrollText,
  ShieldCheck,
  Tag,
  Unlink,
} from 'lucide-react'
import type { RepoDiagnostic } from '@/api/client'
import {
  type AdaptiveFilterField,
  Badge,
  Button,
  type DataTableColumn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@gewuyou/gkit-ui'
import { exportRowsAsCsv, exportRowsAsJson } from '@/lib/tableExport'
import { getMessages, type Locale } from '@/locales'
import { formatBatchIncompatibility } from '@/locales/runtimeMessages'
import { RepoEnrollmentBadges, RepoProtectionBadges } from './RepoDiagnosticsWidgets'

export function isRepoUnprotected(r: RepoDiagnostic): boolean {
  return !(r.has_branch_protection && r.status_check_enabled && r.block_on_outdated_branch)
}

export function filterAndCountRepos(
  repos: readonly RepoDiagnostic[],
  query: string,
  poolFilter: string,
  statusFilter: 'all' | 'managed' | 'unprotected' | 'batch_pending',
) {
  const q = query.trim().toLowerCase()
  const matched = repos.filter((r) => {
    if (poolFilter && (r.pool_name || '') !== poolFilter) return false
    if (!q) return true
    return r.full_name.toLowerCase().includes(q) || (r.pool_name || '').toLowerCase().includes(q)
  })
  let managed = 0
  let unprotected = 0
  let batchPending = 0
  for (const r of matched) {
    if (r.managed) managed += 1
    if (isRepoUnprotected(r)) unprotected += 1
    if (!r.batch_compatible) batchPending += 1
  }
  const filtered =
    statusFilter === 'managed'
      ? matched.filter((r) => r.managed)
      : statusFilter === 'unprotected'
        ? matched.filter(isRepoUnprotected)
        : statusFilter === 'batch_pending'
          ? matched.filter((r) => !r.batch_compatible)
          : matched
  return {
    filtered,
    counts: { all: matched.length, managed, unprotected, batch_pending: batchPending },
  }
}

export function buildRepoPoolFilterFields(
  repos: readonly RepoDiagnostic[],
  poolFilter: string,
  t: ReturnType<typeof getMessages>,
): AdaptiveFilterField[] {
  const names = Array.from(new Set(repos.map((r) => r.pool_name).filter((n): n is string => Boolean(n)))).sort()
  if (names.length === 0) return []
  return [
    {
      key: 'pool',
      label: t.repos.pool,
      control: 'select',
      value: poolFilter,
      defaultValue: '',
      options: [{ value: '', label: t.repos.filterPoolAll }, ...names.map((name) => ({ value: name, label: name }))],
    },
  ]
}

export function exportRepoDiagnostics(format: 'csv' | 'json', subset: readonly RepoDiagnostic[]): void {
  if (format === 'json') {
    exportRowsAsJson('mergerail-repos.json', subset)
    return
  }
  exportRowsAsCsv('mergerail-repos.csv', subset, [
    { key: 'full_name', header: 'Repository', value: (r) => r.full_name },
    { key: 'managed', header: 'Managed', value: (r) => r.managed },
    { key: 'pool', header: 'Pool', value: (r) => r.pool_name },
    { key: 'branch', header: 'Default Branch', value: (r) => r.default_branch },
    { key: 'protected', header: 'Protected', value: (r) => !isRepoUnprotected(r) },
    { key: 'batch_compatible', header: 'Batch Ready', value: (r) => Boolean(r.batch_compatible) },
  ])
}

interface CreateRepoColumnsOptions {
  locale: Locale
  canWriteRepos: boolean
  canLinkRepos: boolean
  canReadPolicies?: boolean
  syncPending: boolean
  enableBatchPending: boolean
  onOpenOnboarding: (fullName: string, trigger: HTMLButtonElement) => void
  onInspectPolicy?: (fullName: string) => void
  onNavigateEvents: (fullName: string) => void
  onSyncLabels: (fullName: string) => void
  onEnableBatch: (fullName: string) => void
  onUnlink: (fullName: string) => void
}

export function createRepoColumns({
  locale,
  canWriteRepos,
  canLinkRepos,
  canReadPolicies = true,
  syncPending,
  enableBatchPending,
  onOpenOnboarding,
  onInspectPolicy,
  onNavigateEvents,
  onSyncLabels,
  onEnableBatch,
  onUnlink,
}: CreateRepoColumnsOptions): DataTableColumn<RepoDiagnostic>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'repo',
      label: t.repos.repo,
      pinned: true,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (r) =>
        r.html_url ? (
          <a
            href={r.html_url}
            target="_blank"
            rel="noreferrer"
            className="font-mono font-semibold text-[var(--app-fg)] hover:text-[var(--app-primary-text)] hover:underline inline-flex items-center gap-1.5 whitespace-nowrap"
          >
            <span>{r.full_name}</span>
            <ExternalLink className="h-3.5 w-3.5 text-[var(--app-fg-faint)] shrink-0" />
          </a>
        ) : (
          <span className="font-mono font-semibold text-[var(--app-fg)] whitespace-nowrap">{r.full_name}</span>
        ),
    },
    {
      key: 'enrollment',
      label: t.repos.colEnrollmentStatus,
      sortable: true,
      render: (r) => (
        <div className="flex flex-wrap items-center gap-1.5">
          <RepoEnrollmentBadges repo={r} locale={locale} />
        </div>
      ),
    },
    {
      key: 'branch',
      label: t.repos.branch,
      sortable: true,
      cellClassName: 'font-mono text-xs text-[var(--app-fg-muted)] whitespace-nowrap',
      render: (r) => `${r.default_branch} · ${r.default_merge_style || 'merge'}`,
    },
    {
      key: 'pool',
      label: t.repos.pool,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (r) => (
        <Badge variant="neutral" className="font-mono">
          {r.pool_name || '—'}
        </Badge>
      ),
    },
    {
      key: 'protection',
      label: t.repos.protection,
      sortable: true,
      render: (r) => <RepoProtectionBadges repo={r} locale={locale} />,
    },
    {
      key: 'approvals',
      label: t.repos.colApprovals,
      sortable: true,
      defaultHidden: true,
      align: 'right',
      cellClassName: 'tabular-nums text-xs text-[var(--app-fg-muted)] whitespace-nowrap',
      render: (r) => String(r.required_approvals ?? 0),
    },
    {
      key: 'batch_note',
      label: t.repos.colBatchNote,
      defaultHidden: true,
      cellClassName: 'text-xs text-[var(--app-fg-muted)]',
      render: (r) => (
        <div className="min-w-0 max-w-[16rem] break-words">
          {formatBatchIncompatibility(r.batch_incompatibility_code, r.batch_incompatibility_reason, t) || '—'}
        </div>
      ),
    },
    {
      key: 'actions',
      label: t.repos.actions,
      pinned: true,
      align: 'right',
      cellClassName: 'whitespace-nowrap',
      render: (r) => (
        <div className="inline-flex items-center justify-end gap-1.5">
          <Button size="sm" variant="outline" onClick={(event) => onOpenOnboarding(r.full_name, event.currentTarget)}>
            <ClipboardCheck className="h-3.5 w-3.5" />
            {t.repos.onboarding.action}
          </Button>
          {canReadPolicies && onInspectPolicy && (
            <Button
              size="sm"
              variant="ghost"
              data-testid={`repo-effective-policy-btn-${r.full_name}`}
              onClick={() => onInspectPolicy(r.full_name)}
            >
              <ShieldCheck className="h-3.5 w-3.5" />
              <span>{t.policies.effectivePolicy.triggerBtn}</span>
            </Button>
          )}
          <Button size="sm" variant="ghost" asChild>
            <Link to={`/queues?tab=history&repo=${encodeURIComponent(r.full_name)}`}>
              <History className="h-3.5 w-3.5" />
              <span>{t.repos.viewHistory}</span>
            </Link>
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="iconSm" variant="ghost" aria-label={`${t.status.moreActions}: ${r.full_name}`}>
                <MoreHorizontal className="h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-48">
              <DropdownMenuItem onSelect={() => onNavigateEvents(r.full_name)}>
                <ScrollText className="h-3.5 w-3.5 text-[var(--app-fg-muted)]" />
                <span>{t.repos.viewEvents}</span>
              </DropdownMenuItem>
              {canWriteRepos && (
                <DropdownMenuItem disabled={syncPending} onSelect={() => onSyncLabels(r.full_name)}>
                  <Tag className="h-3.5 w-3.5 text-[var(--app-fg-muted)]" />
                  <span>{t.repos.syncLabels}</span>
                </DropdownMenuItem>
              )}
              {canWriteRepos && !r.batch_compatible && (r.required_approvals ?? 0) === 0 && (
                <DropdownMenuItem disabled={enableBatchPending} onSelect={() => onEnableBatch(r.full_name)}>
                  <Layers className="h-3.5 w-3.5 text-[var(--app-fg-muted)]" />
                  <span>{t.repos.enableBatchPrereq}</span>
                </DropdownMenuItem>
              )}
              {canLinkRepos && r.managed && (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem destructive onSelect={() => onUnlink(r.full_name)}>
                    <Unlink className="h-3.5 w-3.5" />
                    <span>{t.repos.unlinkRepo}</span>
                  </DropdownMenuItem>
                </>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      ),
    },
  ]
}
