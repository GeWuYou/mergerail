import { useCallback, useMemo, useState } from 'react'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppSegmentedControl,
  AppTableColumnSettings,
  AppTableExportMenu,
  Badge,
  Button,
  DomainCard,
  EmptyState,
  Popover,
  PopoverContent,
  PopoverTrigger,
  sortRowsByAccessor,
  type AppDataTableSort,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { ChevronDown, KeyRound, Plus } from 'lucide-react'
import type { APITokenView, UserRole } from '@/api/client'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { getTokenStatus, type TokenHealthStatus } from './rbacCatalog'
import { buildServiceTokenColumns } from './serviceTokenColumns'
import {
  API_TOKENS_EXPORT_COLUMNS,
  getTokenExpiryTextClass,
  getTokenRoleBadgeVariant,
  getTokenStatusDotClass,
  ServiceTokenConfirmDialogs,
  ServiceTokenMobileCard,
} from './ServiceTokenMobileCard'

export { getTokenStatus }

interface ServiceTokensSectionProps {
  tokens: readonly APITokenView[]
  isLoading?: boolean
  isError?: boolean
  onRetry?: () => void
  onCreateClick: () => void
  onRevokeToken: (id: string) => void | Promise<unknown>
  onBulkRevokeToken?: (id: string) => Promise<unknown>
  onBulkRevokeComplete?: () => void
  onRotateToken?: (id: string) => void | Promise<unknown>
  isRevoking?: boolean
  isRotating?: boolean
}

const getTokenRowKey = (tok: APITokenView) => tok.id
const DEFAULT_TOKEN_SORT: AppDataTableSort = { key: 'name', direction: 'asc' }

export function ServiceTokensSection({
  tokens,
  isLoading = false,
  isError = false,
  onRetry,
  onCreateClick,
  onRevokeToken,
  onBulkRevokeToken,
  onBulkRevokeComplete,
  onRotateToken,
  isRevoking = false,
  isRotating = false,
}: ServiceTokensSectionProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)

  const [filter, setFilter] = useState<'active' | 'all'>('active')
  const [sort, setSort] = useState<AppDataTableSort | null>(DEFAULT_TOKEN_SORT)
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly APITokenView[]>([])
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
  const [bulkRevoking, setBulkRevoking] = useState(false)
  const [pendingRevoke, setPendingRevoke] = useState<APITokenView | null>(null)
  const [pendingRotate, setPendingRotate] = useState<APITokenView | null>(null)
  const [pendingBulkRevoke, setPendingBulkRevoke] = useState<readonly APITokenView[] | null>(null)

  const activeTokens = useMemo(() => tokens.filter((tok) => !tok.revoked_at), [tokens])
  const visibleTokens = useMemo(
    () =>
      sortRowsByAccessor(filter === 'active' ? activeTokens : tokens, sort, {
        name: (tok) => tok.name,
        access: (tok) => tok.role,
        usage: (tok) => tok.last_used_at ?? null,
        expires: (tok) => tok.expires_at ?? null,
      }),
    [activeTokens, filter, sort, tokens],
  )
  const selectedActiveTokens = useMemo(() => selectedRows.filter((tok) => !tok.revoked_at), [selectedRows])

  async function handleBulkRevoke(targets: readonly APITokenView[]) {
    if (targets.length === 0) return
    setBulkRevoking(true)
    const revokeSingle = onBulkRevokeToken ?? ((id: string) => Promise.resolve(onRevokeToken(id)))
    try {
      const result = await runSettledBulk(targets, (tok) => revokeSingle(tok.id))
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => t.p1.bulkRevokeTokensDone.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        clearSelection()
        onBulkRevokeComplete?.()
      }
    } finally {
      setBulkRevoking(false)
      setPendingBulkRevoke(null)
    }
  }

  const roleLabel = useCallback(
    (role: UserRole) =>
      role === 'admin'
        ? t.access.roleAdmin
        : role === 'operator'
          ? t.access.roleOperator
          : role === 'viewer'
            ? t.access.roleViewer
            : role,
    [t.access.roleAdmin, t.access.roleOperator, t.access.roleViewer],
  )

  const runAndClose = (fn: (() => void | Promise<unknown>) | undefined, close: () => void) => {
    void Promise.resolve(fn?.())
      .catch(() => {})
      .finally(close)
  }

  const renderStatusBadge = useCallback(
    (status: TokenHealthStatus) => {
      if (status === 'expiring') return <Badge variant="warning">{t.access.tokenStatusExpiring}</Badge>
      if (status === 'expired') return <Badge variant="danger">{t.access.tokenStatusExpired}</Badge>
      if (status === 'revoked') return <Badge variant="neutral">{t.access.tokenStatusRevoked}</Badge>
      return null
    },
    [t.access.tokenStatusExpired, t.access.tokenStatusExpiring, t.access.tokenStatusRevoked],
  )

  const renderScopePopover = useCallback(
    (tok: APITokenView) => {
      const label =
        tok.scopes.length === 0
          ? t.access.scopeAllRole
          : tok.scopes.length === 1 && tok.scopes[0] === 'metrics.read'
            ? t.access.tokenPresetMetrics
            : t.access.tokenScopesCount.replace('{count}', String(tok.scopes.length))
      return (
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="inline-flex items-center gap-1 rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-2 py-0.5 text-xs font-medium text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] hover:border-[var(--app-border-strong)] transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
            >
              <span>{label}</span>
              <ChevronDown className="h-3 w-3 shrink-0" />
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-72 space-y-2.5 p-3.5">
            <div className="text-xs font-semibold text-[var(--app-fg)]">{t.access.tokenScopesPopoverTitle}</div>
            {tok.scopes.length === 0 ? (
              <p className="text-xs text-[var(--app-fg-muted)]">{t.access.scopeAllRole}</p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {tok.scopes.map((cap) => (
                  <Badge key={cap} variant="neutral" className="font-mono text-xs">
                    {cap}
                  </Badge>
                ))}
              </div>
            )}
          </PopoverContent>
        </Popover>
      )
    },
    [t.access.scopeAllRole, t.access.tokenPresetMetrics, t.access.tokenScopesCount, t.access.tokenScopesPopoverTitle],
  )

  const canRotate = Boolean(onRotateToken)
  const columns = useMemo(
    () =>
      buildServiceTokenColumns({
        locale,
        roleLabel,
        renderStatusBadge,
        renderScopePopover,
        canRotate,
        isRotating,
        isRevoking,
        onRotate: setPendingRotate,
        onRevoke: setPendingRevoke,
      }),
    [canRotate, isRevoking, isRotating, locale, renderScopePopover, renderStatusBadge, roleLabel],
  )
  const columnSettings = useTableColumnSettings('service-tokens', columns)

  const emptyState =
    tokens.length === 0 ? (
      <EmptyState
        icon={KeyRound}
        title={t.access.noTokens}
        action={
          <Button type="button" size="sm" onClick={onCreateClick}>
            <Plus className="h-4 w-4" />
            <span>{t.access.createToken}</span>
          </Button>
        }
      />
    ) : (
      <EmptyState
        icon={KeyRound}
        title={t.access.allTokensRevokedHidden}
        action={
          <Button type="button" size="sm" variant="outline" onClick={() => setFilter('all')}>
            {t.access.tokensFilterAll.replace('{count}', String(tokens.length))}
          </Button>
        }
      />
    )

  return (
    <>
      <DomainCard
        title={t.access.tabTokens}
        description={t.access.tokensSectionDesc}
        icon={KeyRound}
        contentClassName="p-0 sm:p-0"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {tokens.length > 0 && (
              <div data-testid="tokens-status-filter">
                <AppSegmentedControl
                  value={filter}
                  onValueChange={setFilter}
                  size="xs"
                  ariaLabel={t.access.tabTokens}
                  options={[
                    {
                      value: 'active',
                      label: t.access.tokensFilterActive.replace('{count}', String(activeTokens.length)),
                    },
                    {
                      value: 'all',
                      label: t.access.tokensFilterAll.replace('{count}', String(tokens.length)),
                    },
                  ]}
                />
              </div>
            )}
            <AppTableExportMenu
              rows={visibleTokens}
              columns={API_TOKENS_EXPORT_COLUMNS}
              filename="mergerail-api-tokens"
              label={t.p1.export}
              csvLabel={t.p1.exportCsv}
              jsonLabel={t.p1.exportJson}
              disabled={visibleTokens.length === 0}
              onExport={() => showToast('success', t.p1.exportedToast.replace('{count}', String(visibleTokens.length)))}
            />
            <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
            <Button type="button" size="sm" onClick={onCreateClick} data-testid="open-create-token-btn">
              <Plus className="h-4 w-4" />
              <span>{t.access.createToken}</span>
            </Button>
          </div>
        }
      >
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={visibleTokens}
          rowKey={getTokenRowKey}
          sort={sort}
          defaultSort={DEFAULT_TOKEN_SORT}
          onSortModelChange={setSort}
          selection={tableSelection}
          loading={isLoading && tokens.length === 0}
          error={isError ? t.status.loadFailed : undefined}
          onRetry={onRetry}
          mobileCardsTestId="access-tokens-mobile-cards"
          responsiveBreakpoint="md"
          empty={emptyState}
          renderMobileCard={(tok) => (
            <ServiceTokenMobileCard
              token={tok}
              locale={locale}
              statusDotClass={getTokenStatusDotClass}
              renderStatusBadge={renderStatusBadge}
              roleBadgeVariant={getTokenRoleBadgeVariant}
              roleLabel={roleLabel}
              renderScopePopover={renderScopePopover}
              expiryTextClass={getTokenExpiryTextClass}
              canRotate={canRotate}
              isRotating={isRotating}
              isRevoking={isRevoking}
              onRotate={setPendingRotate}
              onRevoke={setPendingRevoke}
            />
          )}
        />
      </DomainCard>

      <AppFloatingBatchBar
        visible={selectedActiveTokens.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedActiveTokens.length))}
        onClear={clearSelection}
        clearLabel={t.p1.bulkClear}
        primaryAction={{
          label: t.p1.bulkRevokeTokens,
          variant: 'danger',
          loading: bulkRevoking || isRevoking,
          onClick: () => setPendingBulkRevoke(selectedActiveTokens),
        }}
      />

      <ServiceTokenConfirmDialogs
        locale={locale}
        pendingRevoke={pendingRevoke}
        pendingRotate={pendingRotate}
        pendingBulkRevoke={pendingBulkRevoke}
        isRevoking={isRevoking}
        isRotating={isRotating}
        bulkRevoking={bulkRevoking}
        onCloseRevoke={() => setPendingRevoke(null)}
        onConfirmRevoke={(tok) =>
          runAndClose(
            () => onRevokeToken(tok.id),
            () => setPendingRevoke(null),
          )
        }
        onCloseRotate={() => setPendingRotate(null)}
        onConfirmRotate={(tok) =>
          runAndClose(onRotateToken ? () => onRotateToken(tok.id) : undefined, () => setPendingRotate(null))
        }
        onCloseBulkRevoke={() => setPendingBulkRevoke(null)}
        onConfirmBulkRevoke={(targets) => void handleBulkRevoke(targets)}
      />
    </>
  )
}
