import { Badge, MENU_GROUPS, Tooltip, type DataTableColumn, type MenuAction } from '@gewuyou/gkit-ui'
import { Check, Copy, Filter, Search } from 'lucide-react'
import type { SecurityAuditLog } from '@/api/client'
import { getAuditActionMeta, getAuditCategoryMeta, getAuditResultMeta } from '@/lib/auditMeta'
import { formatDateTime, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { AuditMetadataCell } from './AuditMetadataCell'
import { AuditActorCell, formatAuditTarget, shortRequestId } from './SecurityAuditMobileCard'

export function buildSecurityAuditColumns({
  locale,
  copiedReqId,
  onCopyRequestId,
}: {
  locale: Locale
  copiedReqId: string | null
  onCopyRequestId: (reqId: string) => void
}): DataTableColumn<SecurityAuditLog>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'time',
      label: t.audit.time,
      pinned: true,
      sortable: true,
      defaultSortDirection: 'desc',
      cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (rec) => (
        <Tooltip content={formatDateTime(rec.created_at, locale)} side="top">
          <time
            tabIndex={0}
            dateTime={rec.created_at}
            className="cursor-default rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            {formatRelativeTime(rec.created_at, locale)}
          </time>
        </Tooltip>
      ),
    },
    {
      key: 'category',
      label: t.audit.category,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditCategoryMeta(rec.category, locale)
        return <Badge variant={meta.tone}>{meta.label}</Badge>
      },
    },
    {
      key: 'action',
      label: t.audit.action,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditActionMeta(rec.action, locale)
        return (
          <Tooltip content={rec.action} side="top">
            <Badge variant={meta.tone}>{meta.label}</Badge>
          </Tooltip>
        )
      },
    },
    {
      key: 'result',
      label: t.audit.result,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditResultMeta(rec.result, locale)
        return (
          <Badge variant={meta.tone} dot>
            {meta.label}
          </Badge>
        )
      },
    },
    {
      key: 'actor',
      label: t.audit.actor,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => <AuditActorCell record={rec} locale={locale} />,
    },
    {
      key: 'target',
      label: t.audit.target,
      sortable: true,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)]',
      render: (rec) => {
        const target = formatAuditTarget(rec)
        return (
          <Tooltip content={target} side="top">
            <span className="block max-w-[240px] truncate">{target}</span>
          </Tooltip>
        )
      },
    },
    {
      key: 'ip',
      label: t.audit.ipAddress,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (rec) => rec.ip_address || '—',
    },
    {
      key: 'requestId',
      label: t.audit.requestId,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        if (!rec.request_id) return <span className="text-xs text-[var(--app-fg-faint)]">—</span>
        const copied = copiedReqId === rec.request_id
        return (
          <Tooltip content={`${t.audit.copyRequestId}: ${rec.request_id}`} side="top">
            <button
              type="button"
              onClick={() => onCopyRequestId(rec.request_id!)}
              aria-label={`${t.audit.copyRequestId} ${rec.request_id}`}
              className="inline-flex items-center gap-1 rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-2 py-0.5 font-mono text-xs text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] cursor-pointer transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
            >
              <span>{shortRequestId(rec.request_id)}</span>
              {copied ? <Check className="h-3 w-3 text-[var(--app-success)]" /> : <Copy className="h-3 w-3" />}
            </button>
          </Tooltip>
        )
      },
    },
    {
      key: 'summary',
      label: t.audit.summary,
      cellClassName: 'min-w-[16rem]',
      render: (rec) => (
        <AuditMetadataCell
          id={rec.id}
          summary={resolveLocalizedMessage(rec.summary_key, rec.summary_params, rec.summary, locale)}
          metadataJson={rec.metadata_json}
        />
      ),
    },
  ]
}

export interface BuildSecurityAuditContextActionsOptions {
  locale: Locale
  onCopy: (key: string, value: string) => void
  onFilterCategory: (category: SecurityAuditLog['category']) => void
  onFilterAction: (action: string) => void
  onFilterResult: (result: SecurityAuditLog['result']) => void
  onSearchActor: (actor: string) => void
}

export function buildSecurityAuditRowContextActions(
  rec: SecurityAuditLog,
  opts: BuildSecurityAuditContextActionsOptions,
): readonly MenuAction[] {
  const { locale, onCopy, onFilterCategory, onFilterAction, onFilterResult, onSearchActor } = opts
  const t = getMessages(locale)
  const actions: MenuAction[] = []

  if (rec.request_id) {
    actions.push({
      key: 'copy-request-id',
      group: MENU_GROUPS.share,
      order: 10,
      label: t.contextMenu.copyRequestId,
      icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onCopy(rec.request_id!, rec.request_id!),
    })
  }

  if (rec.actor_name) {
    actions.push({
      key: 'copy-actor',
      group: MENU_GROUPS.share,
      order: 20,
      label: t.contextMenu.copyActor,
      icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onCopy(`actor-${rec.id}`, rec.actor_name!),
    })
  }

  if (rec.ip_address) {
    actions.push({
      key: 'copy-ip',
      group: MENU_GROUPS.share,
      order: 30,
      label: t.contextMenu.copyIp,
      icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onCopy(`ip-${rec.id}`, rec.ip_address!),
    })
  }

  actions.push(
    {
      key: 'filter-category',
      group: MENU_GROUPS.organize,
      order: 10,
      label: t.contextMenu.filterByCategory,
      icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onFilterCategory(rec.category),
    },
    {
      key: 'filter-action',
      group: MENU_GROUPS.organize,
      order: 20,
      label: t.contextMenu.filterByAction,
      icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onFilterAction(rec.action),
    },
    {
      key: 'filter-result',
      group: MENU_GROUPS.organize,
      order: 30,
      label: t.contextMenu.filterByResult,
      icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onFilterResult(rec.result),
    },
  )

  if (rec.actor_name) {
    actions.push({
      key: 'search-actor',
      group: MENU_GROUPS.organize,
      order: 40,
      label: t.contextMenu.searchActor,
      icon: <Search className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onSearchActor(rec.actor_name!),
    })
  }

  return actions
}
