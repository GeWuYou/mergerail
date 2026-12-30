import { Link } from 'react-router-dom'
import {
  CheckCircle2,
  ClipboardCheck,
  ExternalLink,
  FolderGit2,
  History,
  Layers,
  MoreHorizontal,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-react'
import type { RepoDiagnostic } from '@/api/client'
import { AppActionMenu, Badge, Button, Card } from '@gewuyou/gkit-ui'
import { enrollmentModeBadgeVariant, enrollmentModeLabel } from '@/lib/enrollmentMode'
import { getMessages, type Locale } from '@/locales'
import { formatBatchIncompatibility } from '@/locales/runtimeMessages'
import { buildRepoRowActions, type RepoRowActionDeps } from './repoRowActions'

export function RepoEnrollmentBadges({ repo: r, locale }: { repo: RepoDiagnostic; locale: Locale }) {
  const t = getMessages(locale)
  if (!r.managed) {
    return <Badge variant="neutral">{t.repos.unmanaged}</Badge>
  }
  return (
    <>
      {r.enrollment_mode && (
        <Badge variant={enrollmentModeBadgeVariant(r.enrollment_mode)}>
          {enrollmentModeLabel(r.enrollment_mode, t)}
        </Badge>
      )}
      {r.dry_run && <Badge variant="warning">{t.status.dryRun}</Badge>}
      {r.paused && (
        <Badge variant="warning" dot>
          {t.status.paused}
        </Badge>
      )}
    </>
  )
}

export function RepoProtectionBadges({ repo: r, locale }: { repo: RepoDiagnostic; locale: Locale }) {
  const t = getMessages(locale)
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {r.has_branch_protection ? (
        <>
          <Badge variant={r.status_check_enabled ? 'success' : 'warning'}>
            <ShieldCheck className="h-3.5 w-3.5" />
            {t.repos.statusCheck}
          </Badge>
          <Badge variant={r.block_on_outdated_branch ? 'success' : 'warning'}>
            <CheckCircle2 className="h-3.5 w-3.5" />
            {t.repos.outdatedBlock}
          </Badge>
          <Badge variant={r.block_admin_merge_override ? 'success' : 'neutral'}>{t.repos.adminBlock}</Badge>
        </>
      ) : (
        <Badge variant="danger">
          <ShieldAlert className="h-3.5 w-3.5" />
          {t.repos.noProtection}
        </Badge>
      )}
      <Badge variant={r.batch_compatible ? 'success' : 'neutral'}>
        <Layers className="h-3 w-3" />
        {r.batch_compatible ? t.repos.batchReady : t.repos.batchNotReady}
      </Badge>
    </div>
  )
}

export function RepoSummaryCards({
  hasData,
  totalCount,
  managedCount,
  healthyCount,
  locale,
}: {
  hasData: boolean
  totalCount: number
  managedCount: number
  healthyCount: number
  locale: Locale
}) {
  const t = getMessages(locale)
  return (
    <div className="grid grid-cols-3 gap-2 sm:gap-4">
      <Card className="h-full p-2.5 sm:p-4 flex items-start sm:items-center justify-between gap-2">
        <div className="min-w-0 flex flex-col justify-between h-full">
          <div className="text-xs text-[var(--app-fg-muted)] leading-tight">{t.repos.summaryTotal}</div>
          <div className="text-xl sm:text-2xl font-bold tabular-nums mt-1 text-[var(--app-fg)]">
            {hasData ? totalCount : '—'}
          </div>
        </div>
        <span className="hidden sm:flex h-9 w-9 shrink-0 rounded-xl bg-[var(--app-primary-soft)] text-[var(--app-primary-text)] border border-[var(--app-primary-border)] items-center justify-center">
          <FolderGit2 className="h-4.5 w-4.5" />
        </span>
      </Card>
      <Card className="h-full p-2.5 sm:p-4 flex items-start sm:items-center justify-between gap-2">
        <div className="min-w-0 flex flex-col justify-between h-full">
          <div className="text-xs text-[var(--app-fg-muted)] leading-tight">{t.repos.summaryManaged}</div>
          <div className="text-xl sm:text-2xl font-bold tabular-nums mt-1 text-[var(--app-info)]">
            {hasData ? managedCount : '—'}
          </div>
        </div>
        <span className="hidden sm:flex h-9 w-9 shrink-0 rounded-xl bg-[var(--app-info-soft)] text-[var(--app-info)] border border-[var(--app-info-border)] items-center justify-center">
          <CheckCircle2 className="h-4.5 w-4.5" />
        </span>
      </Card>
      <Card className="h-full p-2.5 sm:p-4 flex items-start sm:items-center justify-between gap-2">
        <div className="min-w-0 flex flex-col justify-between h-full">
          <div className="text-xs text-[var(--app-fg-muted)] leading-tight">{t.repos.summaryHealthy}</div>
          <div className="text-xl sm:text-2xl font-bold tabular-nums mt-1 text-[var(--app-success)]">
            {hasData ? healthyCount : '—'}
          </div>
        </div>
        <span className="hidden sm:flex h-9 w-9 shrink-0 rounded-xl bg-[var(--app-success-soft)] text-[var(--app-success)] border border-[var(--app-success-border)] items-center justify-center">
          <ShieldCheck className="h-4.5 w-4.5" />
        </span>
      </Card>
    </div>
  )
}

export function RepoMobileCard({ repo: r, actionDeps }: { repo: RepoDiagnostic; actionDeps: RepoRowActionDeps }) {
  const { locale, canReadPolicies = true, onOpenOnboarding, onInspectPolicy } = actionDeps
  const t = getMessages(locale)
  const moreLabel = `${r.full_name} — ${t.status.moreActions}`
  const batchNote = !r.batch_compatible
    ? formatBatchIncompatibility(r.batch_incompatibility_code, r.batch_incompatibility_reason, t)
    : ''
  return (
    <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-3">
      <div className="space-y-1.5">
        {r.html_url ? (
          <a
            href={r.html_url}
            target="_blank"
            rel="noreferrer"
            className="font-mono text-sm font-semibold text-[var(--app-fg)] hover:text-[var(--app-primary-text)] hover:underline inline-flex items-center gap-1.5 break-all"
          >
            <span>{r.full_name}</span>
            <ExternalLink className="h-3.5 w-3.5 text-[var(--app-fg-faint)] shrink-0" />
          </a>
        ) : (
          <span className="font-mono text-sm font-semibold text-[var(--app-fg)] break-all">{r.full_name}</span>
        )}
        <div className="flex items-center flex-wrap gap-1.5 text-xs text-[var(--app-fg-muted)]">
          <span className="font-mono">
            {r.default_branch} · {r.default_merge_style || 'merge'}
          </span>
          <Badge variant="neutral" className="font-mono text-xs px-1.5 py-0">
            {r.pool_name || '—'}
          </Badge>
          <RepoEnrollmentBadges repo={r} locale={locale} />
        </div>
      </div>

      <RepoProtectionBadges repo={r} locale={locale} />
      {batchNote && <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed">{batchNote}</p>}

      <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-[var(--app-border)]/70">
        <Button
          size="sm"
          variant="outline"
          data-action-layout="block"
          className="flex-1 min-w-0"
          onClick={(event) => onOpenOnboarding(r.full_name, event.currentTarget)}
        >
          <ClipboardCheck className="h-3.5 w-3.5 shrink-0" />
          <span className="truncate">{t.repos.onboarding.action}</span>
        </Button>
        {canReadPolicies && onInspectPolicy && (
          <Button
            size="sm"
            variant="outline"
            data-action-layout="block"
            data-testid={`repo-mobile-effective-policy-btn-${r.full_name}`}
            className="flex-1 min-w-0"
            onClick={() => onInspectPolicy(r.full_name)}
          >
            <ShieldCheck className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">{t.policies.effectivePolicy.triggerBtn}</span>
          </Button>
        )}
        <Button size="sm" variant="outline" data-action-layout="block" className="flex-1 min-w-0" asChild>
          <Link to={`/queues?tab=history&repo=${encodeURIComponent(r.full_name)}`}>
            <History className="h-3.5 w-3.5 shrink-0" />
            <span className="truncate">{t.repos.viewHistory}</span>
          </Link>
        </Button>
        <AppActionMenu
          actions={buildRepoRowActions(r, { ...actionDeps, includeInlinePrimary: false })}
          label={moreLabel}
        >
          <Button size="iconSm" variant="outline" className="h-9 w-9 sm:h-8 sm:w-8 shrink-0" aria-label={moreLabel}>
            <MoreHorizontal className="h-4 w-4" />
          </Button>
        </AppActionMenu>
      </div>
    </article>
  )
}
