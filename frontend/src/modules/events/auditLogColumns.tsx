import {
  Badge,
  MENU_GROUPS,
  Tooltip,
  type CsvExportColumn,
  type DataTableColumn,
  type MenuAction,
} from '@gewuyou/gkit-ui'
import { ChevronDown, ChevronRight, Copy, Filter } from 'lucide-react'
import type { AuditEvent } from '@/api/client'
import { getEventMeta } from '@/lib/eventMeta'
import { formatDateTime, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import {
  extractEventConflictDetails,
  formatCompactEventSummary,
  hasExpandableEventDetails,
} from './eventConflictDetails'

export const EVENT_EXPORT_COLUMNS: readonly CsvExportColumn<AuditEvent>[] = [
  { key: 'created_at', header: 'Time', value: (e) => e.created_at },
  { key: 'repo_full_name', header: 'Repository', value: (e) => e.repo_full_name },
  { key: 'pr_number', header: 'PR', value: (e) => e.pr_number },
  { key: 'kind', header: 'Kind', value: (e) => e.kind },
  { key: 'actor', header: 'Actor', value: (e) => e.actor ?? '' },
  { key: 'message', header: 'Message', value: (e) => e.message },
]

export function buildAuditLogColumns(locale: Locale): DataTableColumn<AuditEvent>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'time',
      label: t.events.time,
      pinned: true,
      sortable: true,
      defaultSortDirection: 'desc',
      cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (ev) => (
        <Tooltip content={formatDateTime(ev.created_at, locale)} side="top">
          <time
            tabIndex={0}
            dateTime={ev.created_at}
            className="cursor-default rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            {formatRelativeTime(ev.created_at, locale)}
          </time>
        </Tooltip>
      ),
    },
    {
      key: 'repo',
      label: t.events.repo,
      sortable: true,
      cellClassName: 'whitespace-nowrap font-mono text-xs font-semibold text-[var(--app-fg)]',
      render: (ev) => {
        const text = `${ev.repo_full_name}${ev.pr_number > 0 ? `#${ev.pr_number}` : ''}`
        return (
          <Tooltip content={text} side="top">
            <span className="block max-w-[18rem] truncate">{text}</span>
          </Tooltip>
        )
      },
    },
    {
      key: 'kind',
      label: t.events.kind,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (ev) => {
        const meta = getEventMeta(ev.kind, locale)
        return <Badge variant={meta.tone}>{meta.label}</Badge>
      },
    },
    {
      key: 'actor',
      label: t.events.actor,
      sortable: true,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)]',
      render: (ev) => (ev.actor ? `@${ev.actor}` : t.status.bot),
    },
    {
      key: 'transition',
      label: t.events.transition,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)]',
      render: (ev) =>
        `${ev.from_state || ev.to_state ? `${ev.from_state || '·'} → ${ev.to_state || '·'}` : '—'}${ev.head_sha ? ` (${shortSha(ev.head_sha)})` : ''}`,
    },
    {
      key: 'message',
      label: t.events.message,
      headerClassName: 'min-w-[16rem]',
      cellClassName: 'min-w-[16rem] text-sm text-[var(--app-fg)]',
      render: (ev) => {
        const resolved = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
        const conflict = extractEventConflictDetails(ev)
        const summary = formatCompactEventSummary(ev, resolved, conflict, t.events)
        return (
          <div className="flex items-center gap-2 min-w-0 max-w-[30rem] overflow-hidden">
            <span className="min-w-0 flex-1 line-clamp-1 break-words">{summary}</span>
            {conflict && conflict.conflictFiles.length > 0 && (
              <Badge variant="danger" className="shrink-0 tabular-nums">
                {t.events.conflictFilesCount.replace('{count}', String(conflict.conflictFiles.length))}
              </Badge>
            )}
          </div>
        )
      },
    },
  ]
}

export interface BuildEventContextActionsOptions {
  locale: Locale
  expandedKeySet: ReadonlySet<string | number>
  onToggleExpand: (id: string | number) => void
  onFilterRepo: (repo: string) => void
  onFilterPr: (pr: number) => void
  onFilterKind: (kind: string) => void
  onCopy: (key: string, value: string) => void
}

export function buildEventRowContextActions(
  ev: AuditEvent,
  opts: BuildEventContextActionsOptions,
): readonly MenuAction[] {
  const { locale, expandedKeySet, onToggleExpand, onFilterRepo, onFilterPr, onFilterKind, onCopy } = opts
  const t = getMessages(locale)
  const resolved = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
  const conflict = extractEventConflictDetails(ev)
  const summary = formatCompactEventSummary(ev, resolved, conflict, t.events)
  const canExpand = hasExpandableEventDetails(ev, resolved, conflict)
  const isExpanded = expandedKeySet.has(ev.id)
  const repoPrText = ev.pr_number > 0 ? `${ev.repo_full_name}#${ev.pr_number}` : ev.repo_full_name

  const actions: MenuAction[] = []

  if (canExpand) {
    actions.push({
      key: 'toggle-details',
      group: MENU_GROUPS.primary,
      order: 10,
      label: isExpanded ? t.contextMenu.collapseDetails : t.contextMenu.expandDetails,
      icon: isExpanded ? (
        <ChevronDown className="h-3.5 w-3.5" aria-hidden="true" />
      ) : (
        <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
      ),
      onSelect: () => onToggleExpand(ev.id),
    })
  }

  actions.push({
    key: 'filter-repo',
    group: MENU_GROUPS.organize,
    order: 10,
    label: t.contextMenu.filterByRepo,
    icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
    onSelect: () => onFilterRepo(ev.repo_full_name),
  })

  if (ev.pr_number > 0) {
    actions.push({
      key: 'filter-pr',
      group: MENU_GROUPS.organize,
      order: 20,
      label: t.contextMenu.filterByPr,
      icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onFilterPr(ev.pr_number),
    })
  }

  actions.push({
    key: 'filter-kind',
    group: MENU_GROUPS.organize,
    order: 30,
    label: t.contextMenu.filterByKind,
    icon: <Filter className="h-3.5 w-3.5" aria-hidden="true" />,
    onSelect: () => onFilterKind(ev.kind),
  })

  actions.push({
    key: 'copy-repo-pr',
    group: MENU_GROUPS.share,
    order: 10,
    label: ev.pr_number > 0 ? t.contextMenu.copyRepoPr : t.contextMenu.copyRepo,
    icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
    onSelect: () => onCopy(`repo-${ev.id}`, repoPrText),
  })

  if (ev.head_sha) {
    actions.push({
      key: 'copy-sha',
      group: MENU_GROUPS.share,
      order: 20,
      label: t.contextMenu.copySha,
      icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
      onSelect: () => onCopy(`sha-${ev.id}`, ev.head_sha!),
    })
  }

  actions.push({
    key: 'copy-summary',
    group: MENU_GROUPS.share,
    order: 30,
    label: t.contextMenu.copySummary,
    icon: <Copy className="h-3.5 w-3.5" aria-hidden="true" />,
    onSelect: () => onCopy(`summary-${ev.id}`, summary),
  })

  return actions
}
