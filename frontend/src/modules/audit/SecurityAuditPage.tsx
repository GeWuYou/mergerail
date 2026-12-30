import { useCallback, useEffect, useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExportMenu,
  Badge,
  EmptyState,
  PageHeader,
  useCopyWithFeedback,
  useDebouncedValue,
  useDeferredPending,
  type AdaptiveFilterField,
  type AppDataTableSort,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { Lock, ShieldCheck } from 'lucide-react'
import { api, type SecurityAuditCategory, type SecurityAuditLog, type SecurityAuditResult } from '@/api/client'
import {
  createDateRangeFilterField,
  ExportBatchBar,
  parseDateRangeParamValue,
} from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { RealtimePauseBanner } from '@/components/layout/AppShellParts'
import {
  ALL_AUDIT_ACTIONS,
  ALL_AUDIT_CATEGORIES,
  ALL_AUDIT_RESULTS,
  getAuditActionMeta,
  getAuditCategoryMeta,
  getAuditResultMeta,
} from '@/lib/auditMeta'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval } from '@/lib/useRealtimeStream'
import { useServerPageBounds, useUrlPagination } from '@/lib/useUrlPagination'
import { cn } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { buildSecurityAuditColumns, buildSecurityAuditRowContextActions } from './securityAuditColumns'
import {
  exportSecurityAuditRows,
  formatAuditTarget,
  SECURITY_AUDIT_EXPORT_COLUMNS,
  SecurityAuditMobileCard,
} from './SecurityAuditMobileCard'
import { SecurityAuditSiemExportButton } from './SecurityAuditSiemExportButton'

const PAGE_SIZES = [10, 20, 50, 100] as const
const DEFAULT_PAGE_SIZE = 50
const DEFAULT_SORT: AppDataTableSort = { key: 'time', direction: 'desc' }
const AUDIT_API_SORT_KEYS = ['time', 'category', 'action', 'outcome', 'actor', 'target'] as const
const getAuditRowKey = (rec: SecurityAuditLog) => rec.id

function toApiSortBy(colKey: string): string {
  return colKey === 'result' ? 'outcome' : colKey
}

function toColumnSortKey(rawKey: string): string {
  return rawKey === 'outcome' ? 'result' : rawKey
}

function parseAuditSortParam(rawKey: string | null, rawDir: string | null): AppDataTableSort {
  if (!rawKey) return DEFAULT_SORT
  const apiKey = toApiSortBy(rawKey)
  if (!(AUDIT_API_SORT_KEYS as readonly string[]).includes(apiKey)) {
    return DEFAULT_SORT
  }
  const colKey = toColumnSortKey(apiKey)
  const direction = rawDir === 'asc' || rawDir === 'desc' ? rawDir : colKey === 'time' ? 'desc' : 'asc'
  return { key: colKey, direction }
}

export function SecurityAuditPage() {
  const locale = useUIStore((s) => s.locale)
  const displayTimezone = useUIStore((s) => s.displayTimezone)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const { auth, isAdmin } = useAuthCapabilities()
  const authResolved = auth !== undefined
  const { searchParams, page, pageSize, setPage, updateParams, buildPagination } = useUrlPagination(
    PAGE_SIZES,
    DEFAULT_PAGE_SIZE,
  )
  const { copiedKey: copiedReqId, copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

  const queryFilter = searchParams.get('q') ?? ''
  const [queryInput, setQueryInput] = useState(queryFilter)
  useEffect(() => setQueryInput(queryFilter), [queryFilter])
  const debouncedQuery = useDebouncedValue(queryInput, 200)
  const categoryRaw = searchParams.get('category') ?? ''
  const categoryFilter = (ALL_AUDIT_CATEGORIES as readonly string[]).includes(categoryRaw)
    ? (categoryRaw as SecurityAuditCategory)
    : ''
  const actionFilter = searchParams.get('action') ?? ''
  const resultRaw = searchParams.get('result') ?? ''
  const resultFilter = (ALL_AUDIT_RESULTS as readonly string[]).includes(resultRaw)
    ? (resultRaw as SecurityAuditResult)
    : ''
  const sinceParam = searchParams.get('since') ?? ''
  const untilParam = searchParams.get('until') ?? ''
  const sort = useMemo(
    () => parseAuditSortParam(searchParams.get('sort_by'), searchParams.get('sort_dir')),
    [searchParams],
  )
  const apiSortBy = toApiSortBy(sort.key)

  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly SecurityAuditLog[]>([])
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

  const pollMs = useAdaptiveRefetchInterval(10_000)
  const { data, isLoading, isFetching, isPlaceholderData, isError, refetch } = useQuery({
    queryKey: [
      'security-audit-logs',
      categoryFilter,
      actionFilter,
      resultFilter,
      debouncedQuery,
      sinceParam,
      untilParam,
      apiSortBy,
      sort.direction,
      page,
      pageSize,
    ],
    queryFn: () =>
      api.getSecurityAuditLogs({
        category: categoryFilter || undefined,
        action: actionFilter || undefined,
        result: resultFilter || undefined,
        q: debouncedQuery.trim() || undefined,
        since: sinceParam || undefined,
        until: untilParam || undefined,
        sort_by: apiSortBy,
        sort_dir: sort.direction,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    enabled: authResolved && isAdmin,
    placeholderData: keepPreviousData,
    refetchInterval: pollMs,
  })

  const showPending = useDeferredPending(isFetching && isPlaceholderData)
  useServerPageBounds(page, pageSize, data?.total, setPage, isPlaceholderData)
  const items = useMemo(() => data?.items ?? [], [data?.items])
  const total = data?.total ?? items.length

  const handleSortModelChange = useCallback(
    (next: AppDataTableSort | null) => {
      if (!next || (next.key === DEFAULT_SORT.key && next.direction === DEFAULT_SORT.direction)) {
        updateParams({ sort_by: null, sort_dir: null, page: null, cursor: null })
        return
      }
      updateParams({ sort_by: toApiSortBy(next.key), sort_dir: next.direction, page: null, cursor: null })
    },
    [updateParams],
  )

  const copyRequestId = useCallback((reqId: string) => void copy(reqId, reqId), [copy])

  const exportAudit = useCallback(
    (format: 'csv' | 'json', subset: readonly SecurityAuditLog[]) => {
      if (subset.length === 0) return
      exportSecurityAuditRows(format, subset)
      showToast('success', t.p1.exportedToast.replace('{count}', String(subset.length)))
    },
    [showToast, t.p1.exportedToast],
  )

  const categoryOptions = useMemo(
    () => [
      { value: '', label: t.audit.filterCategory },
      ...ALL_AUDIT_CATEGORIES.map((c) => ({ value: c, label: getAuditCategoryMeta(c, locale).label })),
    ],
    [locale, t.audit.filterCategory],
  )

  const actionOptions = useMemo(() => {
    const filtered = categoryFilter
      ? ALL_AUDIT_ACTIONS.filter((a) => getAuditActionMeta(a, locale).category === categoryFilter)
      : ALL_AUDIT_ACTIONS
    return [
      { value: '', label: t.audit.filterAction },
      ...filtered.map((a) => ({ value: a, label: getAuditActionMeta(a, locale).label })),
    ]
  }, [categoryFilter, locale, t.audit.filterAction])

  const resultOptions = useMemo(
    () => [
      { value: '', label: t.audit.filterResult },
      ...ALL_AUDIT_RESULTS.map((r) => ({ value: r, label: getAuditResultMeta(r, locale).label })),
    ],
    [locale, t.audit.filterResult],
  )

  const filterFields = useMemo<AdaptiveFilterField[]>(
    () => [
      {
        key: 'category',
        label: t.audit.filterCategory,
        control: 'select',
        value: categoryFilter,
        defaultValue: '',
        options: categoryOptions,
      },
      {
        key: 'action',
        label: t.audit.filterAction,
        control: 'select',
        value: actionFilter,
        defaultValue: '',
        options: actionOptions,
      },
      {
        key: 'result',
        label: t.audit.filterResult,
        control: 'select',
        value: resultFilter,
        defaultValue: '',
        options: resultOptions,
      },
      createDateRangeFilterField({
        sinceIso: sinceParam,
        untilIso: untilParam,
        locale,
      }),
    ],
    [
      actionFilter,
      actionOptions,
      categoryFilter,
      categoryOptions,
      locale,
      resultFilter,
      resultOptions,
      sinceParam,
      t.audit,
      untilParam,
    ],
  )

  const columns = useMemo(() => {
    void displayTimezone
    return buildSecurityAuditColumns({
      locale,
      copiedReqId,
      onCopyRequestId: copyRequestId,
    })
  }, [copiedReqId, copyRequestId, displayTimezone, locale])

  const columnSettings = useTableColumnSettings('security-audit-log', columns)

  const rowContextMenu = useMemo(
    () => ({
      label: t.contextMenu.rowActions,
      getActions: (rec: SecurityAuditLog) =>
        buildSecurityAuditRowContextActions(rec, {
          locale,
          onCopy: (key, value) => void copy(key, value),
          onFilterCategory: (category) => updateParams({ category, action: null, page: null, cursor: null }),
          onFilterAction: (action) => updateParams({ action, page: null, cursor: null }),
          onFilterResult: (result) => updateParams({ result, page: null, cursor: null }),
          onSearchActor: (actor) => {
            setQueryInput(actor)
            updateParams({ q: actor, page: null, cursor: null })
          },
        }),
    }),
    [copy, locale, t.contextMenu.rowActions, updateParams],
  )

  if (authResolved && !isAdmin) {
    return (
      <div className="space-y-4 sm:space-y-6" data-testid="security-audit-access-denied">
        <PageHeader title={t.audit.title} description={t.audit.subtitle} />
        <EmptyState icon={Lock} title={t.audit.accessDeniedTitle} description={t.audit.accessDeniedDesc} />
      </div>
    )
  }

  return (
    <div className="space-y-4 sm:space-y-6">
      <PageHeader
        title={t.audit.title}
        description={t.audit.subtitle}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <RealtimePauseBanner />
            <Badge variant="neutral">{t.audit.totalCount.replace('{count}', String(total))}</Badge>
          </div>
        }
      />

      <AppListPanel
        toolbar={
          <AppAdaptiveFilterToolbar
            label={t.audit.filterCategory}
            fields={filterFields}
            onFieldChange={(key, val) => {
              const s = typeof val === 'string' ? val : ''
              if (key === 'category') updateParams({ category: s || null, action: null, page: null, cursor: null })
              else if (key === 'action') updateParams({ action: s || null, page: null, cursor: null })
              else if (key === 'result') updateParams({ result: s || null, page: null, cursor: null })
              else if (key === 'dateRange') {
                const { since, until } = parseDateRangeParamValue(s)
                updateParams({ since, until, page: null, cursor: null })
              }
            }}
            searchValue={queryInput}
            onSearchChange={(val) => {
              setQueryInput(val)
              updateParams({ q: val || null, page: null, cursor: null })
            }}
            searchPlaceholder={t.audit.searchPlaceholder}
            trailing={
              <div className="flex items-center gap-1.5">
                <SecurityAuditSiemExportButton
                  locale={locale}
                  category={categoryFilter || undefined}
                  action={actionFilter || undefined}
                  result={resultFilter || undefined}
                  q={debouncedQuery.trim() || undefined}
                  since={sinceParam || undefined}
                  until={untilParam || undefined}
                />
                <AppTableExportMenu
                  rows={items}
                  columns={SECURITY_AUDIT_EXPORT_COLUMNS}
                  filename="mergerail-security-audit"
                  label={t.p1.export}
                  csvLabel={t.p1.exportCsv}
                  jsonLabel={t.p1.exportJson}
                  disabled={items.length === 0}
                  onExport={() => showToast('success', t.p1.exportedToast.replace('{count}', String(items.length)))}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
              </div>
            }
            onResetAll={() => {
              setQueryInput('')
              updateParams({
                q: null,
                category: null,
                action: null,
                result: null,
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
        <div className={cn('transition-opacity duration-[var(--app-motion-ui)]', showPending && 'opacity-60')}>
          <AppDataTable
            columns={columns}
            columnSettings={columnSettings}
            rows={items}
            rowKey={getAuditRowKey}
            sort={sort}
            defaultSort={DEFAULT_SORT}
            onSortModelChange={handleSortModelChange}
            rowContextMenu={rowContextMenu}
            selection={tableSelection}
            loading={isLoading || !authResolved}
            error={isError ? t.dataTable.errorTitle : undefined}
            onRetry={() => void refetch()}
            empty={<EmptyState icon={ShieldCheck} title={t.audit.empty} />}
            responsiveBreakpoint="md"
            mobileCardsTestId="security-audit-mobile-cards"
            renderMobileCard={(rec) => (
              <SecurityAuditMobileCard record={rec} locale={locale} formatTarget={formatAuditTarget} />
            )}
            pagination={buildPagination(total)}
          />
        </div>
      </AppListPanel>

      <ExportBatchBar
        selectedCount={selectedKeys.length}
        locale={locale}
        onClear={clearSelection}
        onExportJson={() => exportAudit('json', selectedRows.length > 0 ? selectedRows : items)}
        onExportCsv={() => exportAudit('csv', selectedRows.length > 0 ? selectedRows : items)}
      />
    </div>
  )
}
