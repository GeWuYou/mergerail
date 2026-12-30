import { useCallback, useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExpandButton,
  AppTableExportMenu,
  Badge,
  EmptyState,
  exportRowsAsCsv,
  exportRowsAsJson,
  PageHeader,
  Tooltip,
  useCopyWithFeedback,
  useDebouncedValue,
  type AdaptiveFilterField,
  type AppDataTableSort,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { ScrollText } from 'lucide-react'
import { api, type AuditEvent } from '@/api/client'
import {
  createDateRangeFilterField,
  ExportBatchBar,
  parseDateRangeParamValue,
} from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { RealtimePauseBanner } from '@/components/layout/AppShellParts'
import { ALL_EVENT_KINDS, getEventMeta } from '@/lib/eventMeta'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds, useUrlPagination } from '@/lib/useUrlPagination'
import { cn, formatDateTime, formatRelativeTime, shortSha } from '@/lib/utils'
import { getMessages } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { useUIStore } from '@/stores/uiStore'
import { buildAuditLogColumns, buildEventRowContextActions, EVENT_EXPORT_COLUMNS } from './auditLogColumns'
import {
  extractEventConflictDetails,
  formatCompactEventSummary,
  hasExpandableEventDetails,
} from './eventConflictDetails'
import { EventDetailPanel } from './EventDetailPanel'

const PAGE_SIZES = [10, 20, 50, 100] as const
const DEFAULT_PAGE_SIZE = 50
const DEFAULT_SORT: AppDataTableSort = { key: 'time', direction: 'desc' }
const EVENT_SORT_KEYS = ['time', 'repo', 'kind', 'actor'] as const
const getEventRowKey = (ev: AuditEvent) => ev.id

function parseEventSortParam(rawKey: string | null, rawDir: string | null): AppDataTableSort {
  if (!rawKey || !(EVENT_SORT_KEYS as readonly string[]).includes(rawKey)) {
    return DEFAULT_SORT
  }
  const direction = rawDir === 'asc' || rawDir === 'desc' ? rawDir : rawKey === 'time' ? 'desc' : 'asc'
  return { key: rawKey, direction }
}

export function AuditLogPage() {
  const locale = useUIStore((s) => s.locale)
  const displayTimezone = useUIStore((s) => s.displayTimezone)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const [expandedKeys, setExpandedKeys] = useState<(string | number)[]>([])
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly AuditEvent[]>([])
  const { copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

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
  const sort = useMemo(
    () => parseEventSortParam(searchParams.get('sort_by'), searchParams.get('sort_dir')),
    [searchParams],
  )
  const prNum = Number.parseInt(prParam, 10)
  const validPR = Number.isFinite(prNum) && prNum > 0 ? prNum : undefined

  const eventsPollMs = useAdaptiveRefetchInterval(8000)
  const { data, isLoading, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: [
      'events',
      debouncedRepo,
      kindFilter,
      validPR ?? 0,
      sinceParam,
      untilParam,
      sort.key,
      sort.direction,
      page,
      pageSize,
    ],
    queryFn: () =>
      api.listEvents({
        repo: debouncedRepo.trim() || undefined,
        pr: validPR,
        kind: kindFilter || undefined,
        since: sinceParam || undefined,
        until: untilParam || undefined,
        sort_by: sort.key,
        sort_dir: sort.direction,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    placeholderData: keepPreviousData,
    refetchInterval: eventsPollMs,
  })

  useServerPageBounds(page, pageSize, data?.total, setPage, isPlaceholderData)
  const events = useMemo(() => data?.events ?? [], [data?.events])
  const total = data?.total ?? events.length

  const handleSortModelChange = useCallback(
    (next: AppDataTableSort | null) => {
      if (!next || (next.key === DEFAULT_SORT.key && next.direction === DEFAULT_SORT.direction)) {
        updateParams({ sort_by: null, sort_dir: null, page: null, cursor: null })
        return
      }
      updateParams({ sort_by: next.key, sort_dir: next.direction, page: null, cursor: null })
    },
    [updateParams],
  )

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
        exportRowsAsJson(subset, { filename: 'mergerail-events' })
      } else {
        exportRowsAsCsv(subset, { filename: 'mergerail-events', columns: EVENT_EXPORT_COLUMNS })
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
    ],
  )

  const columns = useMemo(() => {
    void displayTimezone
    return buildAuditLogColumns(locale)
  }, [displayTimezone, locale])

  const columnSettings = useTableColumnSettings('audit-log', columns)

  const rowContextMenu = useMemo(
    () => ({
      label: t.contextMenu.rowActions,
      getActions: (ev: AuditEvent) =>
        buildEventRowContextActions(ev, {
          locale,
          expandedKeySet,
          onToggleExpand: toggleExpandedKey,
          onFilterRepo: (repo) => {
            setRepoInput(repo)
            updateParams({ repo, page: null, cursor: null })
          },
          onFilterPr: (pr) => updateParams({ pr: String(pr), page: null, cursor: null }),
          onFilterKind: (kind) => updateParams({ kind, page: null, cursor: null }),
          onCopy: (key, value) => void copy(key, value),
        }),
    }),
    [copy, expandedKeySet, locale, t.contextMenu.rowActions, toggleExpandedKey, updateParams],
  )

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
              if (key === 'kind') updateParams({ kind: s || null, page: null, cursor: null })
              else if (key === 'pr') updateParams({ pr: s.replace(/[^0-9]/g, '') || null, page: null, cursor: null })
              else if (key === 'dateRange') {
                const { since, until } = parseDateRangeParamValue(s)
                updateParams({ since, until, page: null, cursor: null })
              }
            }}
            searchValue={repoInput}
            onSearchChange={(val) => {
              setRepoInput(val)
              updateParams({ repo: val || null, page: null, cursor: null })
            }}
            searchPlaceholder={t.events.filterRepo}
            trailing={
              <div className="flex items-center gap-1.5">
                <AppTableExportMenu
                  rows={events}
                  columns={EVENT_EXPORT_COLUMNS}
                  filename="mergerail-events"
                  label={t.p1.export}
                  csvLabel={t.p1.exportCsv}
                  jsonLabel={t.p1.exportJson}
                  disabled={events.length === 0}
                  onExport={() => showToast('success', t.p1.exportedToast.replace('{count}', String(events.length)))}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
              </div>
            }
            onResetAll={() => {
              setRepoInput('')
              updateParams({
                repo: null,
                kind: null,
                pr: null,
                since: null,
                until: null,
                sort_by: null,
                sort_dir: null,
                page: null,
                cursor: null,
              })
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
            sort={sort}
            defaultSort={DEFAULT_SORT}
            onSortModelChange={handleSortModelChange}
            rowContextMenu={rowContextMenu}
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
                        <AppTableExpandButton
                          expanded={isExpanded}
                          label={isExpanded ? t.events.hideDetails : t.events.viewDetails}
                          onClick={() => toggleExpandedKey(ev.id)}
                        />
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
