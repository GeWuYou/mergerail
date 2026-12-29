import { useCallback, useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppListPanel,
  AppTableColumnSettings,
  Badge,
  Button,
  EmptyState,
  PageHeader,
  Tooltip,
  type AdaptiveFilterField,
  type AppDataTableSort,
  type DataTableColumn,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { ChevronDown, ChevronRight, ScrollText } from 'lucide-react'
import { api, type AuditEvent } from '@/api/client'
import { createDateRangeFilterField, ExportBatchBar, ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { RealtimePauseBanner } from '@/components/layout/AppShellParts'
import { ALL_EVENT_KINDS, getEventMeta } from '@/lib/eventMeta'
import { exportRowsAsCsv, exportRowsAsJson, sortRowsByAccessor, useDebouncedValue } from '@/lib/tableExport'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds, useUrlPagination } from '@/lib/useUrlPagination'
import { cn, formatDateTime, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { useUIStore } from '@/stores/uiStore'
import {
  extractEventConflictDetails,
  formatCompactEventSummary,
  hasExpandableEventDetails,
} from './eventConflictDetails'
import { EventDetailPanel } from './EventDetailPanel'

const PAGE_SIZES = [10, 20, 50, 100] as const
const DEFAULT_PAGE_SIZE = 50
const getEventRowKey = (ev: AuditEvent) => ev.id

export function AuditLogPage() {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const [expandedKeys, setExpandedKeys] = useState<(string | number)[]>([])
  const [sort, setSort] = useState<AppDataTableSort | null>({ key: 'time', direction: 'desc' })
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly AuditEvent[]>([])
  const clearSelection = useCallback(() => {
    setSelectedKeys([])
    setSelectedRows([])
  }, [])
  const tableSelection = useMemo(
    () => ({
      selectedKeys,
      onSelectionChange: setSelectedKeys,
      onSelectedRowsChange: setSelectedRows,
      preserveOffPage: true,
    }),
    [selectedKeys],
  )
  const expandedKeySet = useMemo(() => new Set(expandedKeys), [expandedKeys])
  const toggleExpandedKey = useCallback((id: string | number) => {
    setExpandedKeys((prev) => (prev.includes(id) ? prev.filter((k) => k !== id) : [...prev, id]))
  }, [])
  const { searchParams, page, pageSize, setPage, updateParams, buildPagination } = useUrlPagination(
    PAGE_SIZES,
    DEFAULT_PAGE_SIZE,
  )

  const repoFilter = searchParams.get('repo') ?? ''
  const [repoInput, setRepoInput] = useState(repoFilter)
  useEffect(() => setRepoInput(repoFilter), [repoFilter])
  const debouncedRepo = useDebouncedValue(repoInput, 200)
  const kindFilter = searchParams.get('kind') ?? ''
  const prParam = searchParams.get('pr') ?? ''
  const sinceParam = searchParams.get('since') ?? ''
  const untilParam = searchParams.get('until') ?? ''
  const prNum = Number.parseInt(prParam, 10)
  const validPR = Number.isFinite(prNum) && prNum > 0 ? prNum : undefined

  const eventsPollMs = useAdaptiveRefetchInterval(8000)
  const { data, isLoading, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: ['events', debouncedRepo, kindFilter, validPR ?? 0, sinceParam, untilParam, page, pageSize],
    queryFn: () =>
      api.listEvents({
        repo: debouncedRepo.trim() || undefined,
        pr: validPR,
        kind: kindFilter || undefined,
        since: sinceParam || undefined,
        until: untilParam || undefined,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    placeholderData: keepPreviousData,
    refetchInterval: eventsPollMs,
  })

  useServerPageBounds(page, pageSize, data?.total, setPage, isPlaceholderData)
  const events = useMemo(
    () =>
      sortRowsByAccessor(data?.events ?? [], sort, {
        time: (ev) => ev.created_at,
        repo: (ev) => ev.repo_full_name,
        kind: (ev) => ev.kind,
        actor: (ev) => ev.actor ?? '',
      }),
    [data?.events, sort],
  )
  const total = data?.total ?? events.length

  const kindOptions = useMemo(
    () => [
      { value: '', label: t.events.filterKind },
      ...ALL_EVENT_KINDS.map((k) => ({
        value: k,
        label: getEventMeta(k, locale).label,
      })),
    ],
    [locale, t.events.filterKind],
  )

  const exportEvents = useCallback(
    (format: 'csv' | 'json', subset: readonly AuditEvent[]) => {
      if (subset.length === 0) return
      if (format === 'json') {
        exportRowsAsJson('mergerail-events.json', subset)
      } else {
        exportRowsAsCsv('mergerail-events.csv', subset, [
          { key: 'time', header: 'Time', value: (e) => e.created_at },
          { key: 'repo', header: 'Repository', value: (e) => e.repo_full_name },
          { key: 'pr', header: 'PR', value: (e) => e.pr_number },
          { key: 'kind', header: 'Kind', value: (e) => e.kind },
          { key: 'actor', header: 'Actor', value: (e) => e.actor ?? '' },
          { key: 'message', header: 'Message', value: (e) => e.message },
        ])
      }
      showToast('success', t.p1.exportedToast.replace('{count}', String(subset.length)))
    },
    [showToast, t.p1.exportedToast],
  )

  const filterFields = useMemo<AdaptiveFilterField[]>(
    () => [
      {
        key: 'kind',
        label: t.events.filterKind,
        control: 'select',
        value: kindFilter,
        defaultValue: '',
        options: kindOptions,
      },
      {
        key: 'pr',
        label: t.events.filterPrLabel,
        control: 'text',
        value: prParam,
        defaultValue: '',
        placeholder: t.events.filterPrPlaceholder,
        estimatedWidth: 120,
      },
      createDateRangeFilterField({
        sinceIso: sinceParam,
        untilIso: untilParam,
        locale,
        onChange: ({ since, until }) => updateParams({ since, until, page: null }),
      }),
    ],
    [
      kindFilter,
      kindOptions,
      locale,
      prParam,
      sinceParam,
      t.events.filterKind,
      t.events.filterPrLabel,
      t.events.filterPrPlaceholder,
      untilParam,
      updateParams,
    ],
  )

  const columns = useMemo<DataTableColumn<AuditEvent>[]>(
    () => [
      {
        key: 'time',
        label: t.events.time,
        pinned: true,
        sortable: true,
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
            <span className="block max-w-[18rem] truncate" title={text}>
              {text}
            </span>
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
    ],
    [locale, t.events, t.status.bot],
  )

  const columnSettings = useTableColumnSettings('audit-log', columns)

  return (
    <div className="space-y-4 sm:space-y-6">
      <PageHeader
        title={t.events.title}
        description={t.events.subtitle}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <RealtimePauseBanner />
            <Badge variant="neutral">{t.events.totalCount.replace('{count}', String(total))}</Badge>
          </div>
        }
      />

      <AppListPanel
        toolbar={
          <AppAdaptiveFilterToolbar
            label={t.events.filterKind}
            fields={filterFields}
            onFieldChange={(key, val) => {
              const s = typeof val === 'string' ? val : ''
              if (key === 'kind') updateParams({ kind: s || null, page: null })
              else if (key === 'pr') updateParams({ pr: s.replace(/[^0-9]/g, '') || null, page: null })
              else if (key === 'dateRange' && !s) updateParams({ since: null, until: null, page: null })
            }}
            searchValue={repoInput}
            onSearchChange={(val) => {
              setRepoInput(val)
              updateParams({ repo: val || null, page: null })
            }}
            searchPlaceholder={t.events.filterRepo}
            trailing={
              <div className="flex items-center gap-1.5">
                <ExportMenuButton
                  locale={locale}
                  disabled={events.length === 0}
                  onExportCsv={() => exportEvents('csv', events)}
                  onExportJson={() => exportEvents('json', events)}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
              </div>
            }
            onResetAll={() => {
              setRepoInput('')
              updateParams({ repo: null, kind: null, pr: null, since: null, until: null, page: null })
            }}
          />
        }
      >
        <div className={cn('transition-opacity duration-[var(--app-motion-ui)]', isPlaceholderData && 'opacity-60')}>
          <AppDataTable
            columns={columns}
            columnSettings={columnSettings}
            rows={events}
            rowKey={getEventRowKey}
            sort={sort ?? undefined}
            onSortChange={(key, direction) => setSort({ key, direction })}
            selection={tableSelection}
            loading={isLoading}
            error={isError ? t.dataTable.errorTitle : undefined}
            onRetry={() => void refetch()}
            empty={<EmptyState icon={ScrollText} title={t.events.empty} />}
            responsiveBreakpoint="md"
            expandable={{
              expandedRowKeys: expandedKeys,
              onExpandedRowKeysChange: setExpandedKeys,
              isRowExpandable: (ev) => {
                const resolved = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
                return hasExpandableEventDetails(ev, resolved, extractEventConflictDetails(ev))
              },
              expandLabel: () => t.events.viewDetails,
              collapseLabel: () => t.events.hideDetails,
              renderExpandedRow: (ev) => {
                const resolved = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
                return (
                  <EventDetailPanel
                    resolvedMessage={resolved}
                    conflictDetails={extractEventConflictDetails(ev)}
                    locale={locale}
                  />
                )
              },
            }}
            mobileCardsTestId="audit-events-mobile-cards"
            renderMobileCard={(ev) => {
              const meta = getEventMeta(ev.kind, locale)
              const resolved = resolveLocalizedMessage(ev.message_key, ev.message_params, ev.message, locale)
              const conflict = extractEventConflictDetails(ev)
              const summary = formatCompactEventSummary(ev, resolved, conflict, t.events)
              const canExpand = hasExpandableEventDetails(ev, resolved, conflict)
              const isExpanded = expandedKeySet.has(ev.id)
              return (
                <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-2 min-w-0">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center flex-wrap gap-1.5 min-w-0">
                      <Badge variant={meta.tone}>{meta.label}</Badge>
                      <Badge variant="neutral" className="font-mono text-xs">
                        {ev.actor ? `@${ev.actor}` : t.status.bot}
                      </Badge>
                    </div>
                    <Tooltip content={formatDateTime(ev.created_at, locale)} side="top">
                      <time
                        tabIndex={0}
                        dateTime={ev.created_at}
                        className="text-xs text-[var(--app-fg-faint)] tabular-nums shrink-0 cursor-default rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
                      >
                        {formatRelativeTime(ev.created_at, locale)}
                      </time>
                    </Tooltip>
                  </div>
                  <div className="space-y-1 font-mono text-xs">
                    <div className="flex items-center justify-between gap-2 min-w-0">
                      <span className="font-semibold text-[var(--app-fg)] break-all">
                        {ev.repo_full_name}
                        {ev.pr_number > 0 ? `#${ev.pr_number}` : ''}
                      </span>
                      {ev.head_sha && (
                        <span className="text-xs text-[var(--app-fg-faint)] shrink-0">{shortSha(ev.head_sha)}</span>
                      )}
                    </div>
                    {(ev.from_state || ev.to_state) && (
                      <div className="text-xs text-[var(--app-fg-muted)]">
                        {ev.from_state || '·'} → {ev.to_state || '·'}
                      </div>
                    )}
                  </div>
                  <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed line-clamp-2 break-words">
                    {summary}
                  </p>
                  {((conflict && conflict.conflictFiles.length > 0) || canExpand) && (
                    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                      {conflict && conflict.conflictFiles.length > 0 ? (
                        <Badge variant="danger" className="tabular-nums">
                          {t.events.conflictFilesCount.replace('{count}', String(conflict.conflictFiles.length))}
                        </Badge>
                      ) : (
                        <span />
                      )}
                      {canExpand && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs"
                          aria-expanded={isExpanded}
                          onClick={() => toggleExpandedKey(ev.id)}
                        >
                          {isExpanded ? (
                            <ChevronDown className="h-3.5 w-3.5" aria-hidden="true" />
                          ) : (
                            <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
                          )}
                          <span>{isExpanded ? t.events.hideDetails : t.events.viewDetails}</span>
                        </Button>
                      )}
                    </div>
                  )}
                  {isExpanded && (
                    <div className="pt-2 border-t border-[var(--app-border)]">
                      <EventDetailPanel resolvedMessage={resolved} conflictDetails={conflict} locale={locale} />
                    </div>
                  )}
                </article>
              )
            }}
            pagination={buildPagination(total)}
          />
        </div>
      </AppListPanel>

      <ExportBatchBar
        selectedCount={selectedKeys.length}
        locale={locale}
        onClear={clearSelection}
        onExportJson={() => exportEvents('json', selectedRows.length > 0 ? selectedRows : events)}
        onExportCsv={() => exportEvents('csv', selectedRows.length > 0 ? selectedRows : events)}
      />
    </div>
  )
}
